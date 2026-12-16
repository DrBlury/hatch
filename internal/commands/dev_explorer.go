package commands

import (
	"bytes"
	"context"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/dev"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

// Build the URL from the current project's config. No browser invitation,
// credentials, redirects, proxy settings or hostnames from the environment.
func devExplorer(ctx context.Context, dir string, p scaffold.Project, c *serviceconfig.Config, open func(string) error) *dev.Explorer {
	if !p.WithInfraEndpoints || !p.WithAPIWeaver || p.ProjectName == "" || c.ServerPort < 1 || c.ServerPort > 65535 {
		return nil
	}
	address := scaffold.LoopbackAddress(c.Protoflow.HTTPBindHost, c.ServerPort)
	url := "http://" + address + "/info/openapi.html"
	fragment := firstOperation(ctx, dir, p)
	return &dev.Explorer{
		Address: address,
		Ready: func(ctx context.Context) bool {
			return explorerReady(ctx, url, p.ProjectName)
		},
		Open: func() error { return open(url + fragment) },
	}
}

// Use the checked-in operation name. A project may have its own routes
// alongside the default examples. The fragment never submits a request.
func firstOperation(ctx context.Context, dir string, p scaffold.Project) string {
	sample := p.FirstRequest()
	if sample.Method == "" {
		return ""
	}
	spec, err := scaffold.ReadOpenAPI(ctx, dir)
	if err != nil {
		return ""
	}
	for _, route := range scaffold.HTTPRoutes(spec) {
		if route.Method == sample.Method && route.Path == sample.Path && scaffold.ValidateIdentifier(route.OperationID) == nil {
			return "#" + route.OperationID
		}
	}
	return ""
}

// A freshly launched process may still be binding its socket. Retry a
// connection failure briefly. Any actual reply must be the named Hatch page.
func explorerReady(ctx context.Context, url, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err == nil {
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
				return false
			}
			// The title precedes all styles, schema content and scripts.
			start, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
			title := "<title>" + html.EscapeString(name) + " · API explorer</title>"
			return err == nil && bytes.Contains(start, []byte(title)) && bytes.Contains(start, []byte(" data-hatch>"))
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(150 * time.Millisecond):
		}
	}
}

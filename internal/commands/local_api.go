package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
)

// localAPI only contacts the current project on loopback. URLs in a server
// response, proxy settings and redirects never choose where credentials go.
type localAPI struct {
	address, token string
	client         http.Client
}

type localResponse struct {
	code   int
	status string
	header http.Header
	body   []byte
}

func projectAPI(ctx context.Context, dir string, p scaffold.Project) (*localAPI, error) {
	if !p.WithAPIWeaver {
		return nil, errors.New("this service has no HTTP API")
	}
	cfg, err := effectiveConfig(filepath.Join(dir, ".env"), false)
	if err != nil {
		return nil, err
	}
	if cfg.ServerPort == 0 {
		return nil, errors.New("set a fixed API port with hatch setup --port api=8080")
	}
	cfg = publishedConfig(ctx, dir, cfg)
	api := &localAPI{address: localAddress(cfg.Protoflow.HTTPBindHost, cfg.ServerPort),
		client: http.Client{
			Timeout:       cfg.ServerTimeout + time.Second,
			Transport:     &http.Transport{DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if p.Bearer() {
		api.token = cfg.APIToken
	}
	return api, nil
}

func localPath(path string) (*url.URL, error) {
	u, err := url.ParseRequestURI(path)
	if err != nil || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n\x00") || u.IsAbs() || u.Host != "" {
		return nil, errors.New("use a local path beginning with one slash, such as /orders")
	}
	return u, nil
}

func (a *localAPI) call(ctx context.Context, method, path string, body io.Reader, match string) (localResponse, error) {
	var result localResponse
	u, err := localPath(path)
	if err != nil {
		return result, err
	}
	u.Scheme, u.Host = "http", a.address
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return result, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if match != "" {
		req.Header.Set("If-Match", match)
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	res, err := a.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		var network *url.Error
		if errors.As(err, &network) {
			err = network.Err
		}
		return result, fmt.Errorf("local API on %s did not respond, check hatch dev or hatch up: %w", a.address, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil {
		return result, err
	}
	if len(raw) > 8<<20 {
		return result, errors.New("response larger than 8 MiB, use an HTTP client for downloads")
	}
	result = localResponse{code: res.StatusCode, status: res.Status, header: res.Header, body: raw}
	return result, nil
}

// Receipt URLs are constructed from the expected collection and an opaque ID.
// Never follow an arbitrary Location, even on loopback.
var safeLocalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func (r localResponse) recordPath(base string) (string, error) {
	var record struct{ ID, Location string }
	if err := json.Unmarshal(r.body, &record); err != nil || !safeLocalID.MatchString(record.ID) {
		return "", errors.New("expected a record ID in the response")
	}
	path := base + "/" + record.ID
	if len(r.header.Values("Location")) != 1 || r.header.Get("Location") != path || record.Location != "" && record.Location != path {
		return "", errors.New("the response did not contain a matching local record location")
	}
	return path, nil
}

func (a *localAPI) receipt(ctx context.Context, path string) (localResponse, error) {
	interval := 50 * time.Millisecond
	for {
		reply, err := a.call(ctx, http.MethodGet, path, nil, "")
		if err != nil {
			return localResponse{}, err
		}
		if reply.code != http.StatusNotFound {
			return reply, nil
		}
		select {
		case <-ctx.Done():
			return localResponse{}, ctx.Err()
		case <-time.After(interval):
			interval = min(interval*2, time.Second)
		}
	}
}

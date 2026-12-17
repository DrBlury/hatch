package commands

import (
	"context"
	"crypto/rand"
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
	transactional, kv bool
	address, token    string
	commandBase       string
	client            http.Client
}

type localResponse struct {
	code   int
	status string
	header http.Header
	body   []byte
	scope  string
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
	api := &localAPI{transactional: p.Distributed(), kv: p.WithKVAPI, address: scaffold.LoopbackAddress(cfg.Protoflow.HTTPBindHost, cfg.ServerPort), commandBase: p.ScenarioPath(),
		client: http.Client{
			Timeout:   cfg.ServerTimeout + time.Second,
			Transport: &http.Transport{DisableKeepAlives: true},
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
	return a.callWithKey(ctx, method, path, body, match, "")
}

var operationScope = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Match the exact raw path. Escapes, extra segments and query parameters
// must never redirect a command key to a different endpoint.
func commandScope(base, path string) string {
	scope, ok := strings.CutPrefix(path, base+"/")
	if base == "" || !ok {
		return ""
	}
	scope, ok = strings.CutSuffix(scope, "/commands")
	if !ok || !operationScope.MatchString(scope) {
		return ""
	}
	return scope
}

func writeMethod(method string) bool {
	switch method {
	case "POST", "PUT", "DELETE", "PATCH":
		return true
	}
	return false
}

func transactionalWrite(kv bool, scenario, method, path string) bool {
	if !writeMethod(method) {
		return false
	}
	target, _, _ := strings.Cut(path, "?")
	if kv && (method == "PUT" || method == "DELETE") {
		if key, ok := strings.CutPrefix(target, "/kv/"); ok && key != "" && !strings.Contains(key, "/") {
			return false
		}
	}
	if method == "POST" && strings.HasSuffix(target, "/validate") && commandScope(scenario, strings.TrimSuffix(target, "/validate")) != "" {
		return false
	}
	return true
}

func (a *localAPI) callWithKey(ctx context.Context, method, path string, body io.Reader, match, key string) (localResponse, error) {
	return a.callWithHeaders(ctx, method, path, body, match, key, nil)
}

func (a *localAPI) callWithHeaders(ctx context.Context, method, path string, body io.Reader, match, key string, headers map[string]string) (localResponse, error) {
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
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	scope := commandScope(a.commandBase, path)
	if method == http.MethodPost && scope != "" {
		if !scaffold.ValidRequestID(key) {
			return result, errors.New("a command requires --key with 1–128 letters, digits, dots, underscores, colons or hyphens, starting with a letter or digit")
		}
		if req.Body == nil || req.Body == http.NoBody {
			return result, errors.New("a command requires a JSON body, use --data or -d -")
		}
		// net/http treats a rewindable Idempotency-Key POST as replayable.
		// Send once, even when NewRequest recognized a strings.Reader.
		req.GetBody = nil
		req.Close = true
		req.Header.Set("Idempotency-Key", key)
	} else if a.transactional && transactionalWrite(a.kv, a.commandBase, method, path) {
		if key == "" {
			key = rand.Text()
		}
		if !scaffold.ValidRequestID(key) {
			return result, errors.New("use a 1–128 character key starting with a letter or digit")
		}
		req.GetBody = nil
		req.Close = true
		req.Header.Set("Idempotency-Key", key)
	} else if key != "" {
		return result, errors.New("--key requires POST to this project's /{collection}/{scope}/commands route")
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
	// A redirect could otherwise forward the command key to a different
	// path, even when the target is served by the same loopback listener.
	client := a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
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
	result = localResponse{code: res.StatusCode, status: res.Status, header: res.Header, body: raw, scope: scope}
	return result, nil
}

// Receipt URLs are constructed from the expected collection and an opaque ID.
// Never follow an arbitrary Location, even on loopback.
func (r localResponse) recordPath(base string) (string, error) {
	var record struct{ ID, Location string }
	if err := json.Unmarshal(r.body, &record); err != nil || !scaffold.ValidRecordID(record.ID) {
		return "", errors.New("expected a record ID in the response")
	}
	path := base + "/" + record.ID
	if len(r.header.Values("Location")) != 1 || r.header.Get("Location") != path || record.Location != "" && record.Location != path {
		return "", errors.New("the response did not contain a matching local record location")
	}
	return path, nil
}

func (a *localAPI) receipt(ctx context.Context, path string) (localResponse, error) {
	return a.pollReceipt(ctx, path, func(reply localResponse) (bool, error) {
		return reply.code == http.StatusNotFound, nil
	})
}

func (a *localAPI) pollReceipt(ctx context.Context, path string, pending func(localResponse) (bool, error)) (localResponse, error) {
	interval := 50 * time.Millisecond
	for {
		reply, err := a.call(ctx, http.MethodGet, path, nil, "")
		if err != nil {
			return localResponse{}, err
		}
		again, err := pending(reply)
		if err != nil {
			return localResponse{}, err
		}
		if !again {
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

package commands

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestDevExplorerUsesNamedLocalPage(t *testing.T) {
	dir := t.TempDir()
	p := scaffold.Project{ProjectName: "repair-intake"}
	p.WithInfraEndpoints, p.WithAPIWeaver = true, true
	var calls atomic.Int32
	// tests/browser checks these markers on the generated application.
	const page = `<!doctype html><html lang="en" data-hatch><title>repair-intake · API explorer</title></html>`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.RequestURI() != "/info/openapi.html" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request to explorer")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, page)
	}))
	defer s.Close()
	c := &serviceconfig.Config{ServerPort: s.Listener.Addr().(*net.TCPAddr).Port, APIToken: traceTestAPI}
	c.Protoflow.HTTPBindHost = "0.0.0.0"
	c.Protoflow.OperationsReadToken = traceTestReader
	var opened string
	open := func(url string) error { opened = url; return nil }
	link := devExplorer(t.Context(), dir, p, c, open)
	if link == nil || link.Address != s.Listener.Addr().String() || !link.Ready(t.Context()) || calls.Load() != 1 || opened != "" {
		t.Fatal("expected a single uncredentialed check against the local Hatch explorer")
	}
	if err := link.Open(); err != nil || opened != s.URL+"/info/openapi.html" {
		t.Fatal("wrong API explorer URL")
	}
	p.ProjectName = "another-service"
	if devExplorer(t.Context(), dir, p, c, open).Ready(t.Context()) {
		t.Fatal("accepted a different project on the selected port")
	}
	c.Protoflow.HTTPBindHost = "::"
	v6 := devExplorer(t.Context(), dir, p, c, open)
	if err := v6.Open(); err != nil || opened != fmt.Sprintf("http://[::1]:%d/info/openapi.html", c.ServerPort) {
		t.Fatal("expected a loopback IPv6 address")
	}
	p.WithInfraEndpoints = false
	if devExplorer(t.Context(), dir, p, c, open) != nil {
		t.Fatal("missing infrastructure routes")
	}
	p.WithInfraEndpoints, p.WithAPIWeaver = true, false
	if devExplorer(t.Context(), dir, p, c, open) != nil {
		t.Fatal("worker has no explorer")
	}
	p.WithAPIWeaver = true
	c.ServerPort = 0
	if devExplorer(t.Context(), dir, p, c, open) != nil {
		t.Fatal("invalid port")
	}
}

func TestDevExplorerSelectsFirstOperation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	runCLI(t, "init", "repairs", "--template", "orders", "--profile", "local", "--skip-tidy")
	t.Chdir("repairs")
	cwd, project, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	if got := firstOperation(t.Context(), cwd, project); got != "#createOrder" {
		t.Fatalf("wrong link target %q", got)
	}
	if got := firstOperation(t.Context(), dir, project); got != "" {
		t.Fatal("guessed an operation without a local contract")
	}
}

func TestDevExplorerDeclinesRedirectsAndUnrelatedPages(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/redirected", http.StatusFound)
		case "/unrelated":
			_, _ = fmt.Fprint(w, "<html><title>dispatch · API explorer</title></html>")
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"name":"dispatch"}`)
		default:
			t.Error("followed a redirect or used a canceled context")
		}
	}))
	defer s.Close()
	for _, path := range []string{"/redirect", "/unrelated", "/json"} {
		if explorerReady(t.Context(), s.URL+path, "dispatch") {
			t.Errorf("unexpectedly accepted %s", path)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if explorerReady(ctx, s.URL, "dispatch") || hits.Load() != 3 {
		t.Fatal("expected one GET per live check")
	}
}

package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestContractsExportAndRoutes(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--profile", "local", "--skip-tidy")
	t.Chdir("shop")
	runCLI(t, "api", "add-resource", "Ticket", "--path", "/tickets", "--properties", "title:string:required", "--publish", "tickets.changed")
	runCLI(t, "api", "add-endpoint", "Approve", "--method", "post", "--path", "/approve", "--request-body", "--publish", "tickets.approved")
	// No Go, Docker, credentials or application process should be needed here.
	t.Setenv("PATH", t.TempDir())
	if err := os.Rename(".env", "original.env"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("main.go", []byte("this source must not run"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir("internal")
	var report contractSet
	out := runCLI(t, "contracts", "--json")
	if err := json.Unmarshal([]byte(out), &report); err != nil || !report.HTTP || report.Live || report.Links != 5 || report.Topics < 4 {
		t.Fatalf("report: %v %s", err, out)
	}
	var routes []scaffold.HTTPRoute
	out = runCLI(t, "api", "routes", "TICKETS.Changed", "--json")
	if err := json.Unmarshal([]byte(out), &routes); err != nil || len(routes) != 3 {
		t.Fatalf("routes: %v %s", err, out)
	}
	for _, r := range routes {
		if r.Auth != "bearer" || r.Publishes != "tickets.changed" {
			t.Fatal(r)
		}
	}
	if out := runCLI(t, "api", "routes", "readyz"); !strings.Contains(out, "public") || !strings.Contains(out, "GET") {
		t.Error(out)
	}
	if out := runCLI(t, "api", "routes", "does-not-exist", "--json"); strings.TrimSpace(out) != "[]" {
		t.Error(out)
	}
	a := runCLI(t, "api", "export")
	b := runCLI(t, "api", "export", "--from", "../hatch.yaml")
	if !json.Valid([]byte(a)) || !sameDocument([]byte(a), []byte(b)) || strings.Contains(a, "../schemas/") || !strings.Contains(a, "tickets.approved") {
		t.Fatal("failed to export a reproducible self-contained document")
	}
	t.Chdir("..")
	const file = "api/resources/examples/create.yml"
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	edit := func(from, to string) {
		t.Helper()
		text := strings.Replace(string(raw), from, to, 1)
		if text == string(raw) {
			t.Fatal("edit did not apply")
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	edit("Submit an order", "Submit custom order")
	if !strings.Contains(runCLI(t, "api", "export"), "Submit custom order") || strings.Contains(runCLI(t, "api", "export", "--from", "hatch.yaml"), "Submit custom order") {
		t.Fatal("live edits and recipe replay should differ")
	}
	runCLI(t, "contracts")
	for _, change := range []struct{ old, new, want string }{
		{"orders.created", "orders.unwired", "x-hatch-publish"},
		{"createOrder", "wrongID", "operationId"},
		{"post:", "post:\n  security: []", "auth"},
		{"../../schemas/_index.yml#/OrderRequest", "https://example.invalid/remote.yml", "local"},
	} {
		edit(change.old, change.new)
		for _, args := range [][]string{{"contracts"}, {"doctor", "--skip-tests"}} {
			_, err := execute(t, args...)
			if err == nil || !strings.Contains(err.Error(), change.want) {
				t.Errorf("%v expected %q, got %v", args, change.want, err)
			}
		}
	}
}

func TestContractsLiveIsReadOnly(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--profile", "local", "--skip-tidy")
	t.Chdir("shop")
	openAPI := runCLI(t, "api", "export")
	events := runCLI(t, "events", "--json")
	var step, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "" || r.Method != "GET" {
			t.Error("expected a public GET")
		}
		var body string
		switch r.URL.Path {
		case "/info/openapi.json":
			body = openAPI
			if step.Load() == 1 {
				body = strings.Replace(body, "orders.created", "other", 1)
			}
		case "/info/asyncapi.json":
			body = events
			if step.Load() == 2 {
				body = "{}"
			}
		default:
			t.Error("unexpected request")
		}
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	out := runCLI(t, "contracts", "--live", "--json")
	var report contractSet
	if json.Unmarshal([]byte(out), &report) != nil || !report.Live || calls.Load() != 2 {
		t.Fatal(out)
	}
	for i, contract := range []string{"OpenAPI", "AsyncAPI"} {
		step.Store(int32(i + 1))
		if _, err := execute(t, "contracts", "--live"); err == nil || !strings.Contains(err.Error(), contract) {
			t.Errorf("missed stale %s: %v", contract, err)
		}
	}
}

func TestWorkerContracts(t *testing.T) {
	path, err := filepath.Abs("../../examples/relay.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	runCLI(t, "contracts", "--from", path)
	for _, cmd := range []string{"routes", "export"} {
		if _, err := execute(t, "api", cmd, "--from", path); err == nil || !strings.Contains(err.Error(), "no HTTP API") {
			t.Fatal(err)
		}
	}
	runCLI(t, "init", "--from", path, "--skip-tidy")
	t.Chdir("relay")
	runCLI(t, "contracts")
	for _, args := range [][]string{{"contracts", "--live"}, {"contracts", "--from", "hatch.yaml", "--live"}, {"api", "export"}, {"api", "routes"}} {
		if _, err := execute(t, args...); err == nil {
			t.Errorf("allowed %v in a worker", args)
		}
	}
}

func TestCompareContractsWithoutRounding(t *testing.T) {
	const id = 9007199254740992
	doc := func(n int64) []byte { return fmt.Appendf(nil, `{"id":%d,"visible":true}`, n) }
	if !sameDocument(doc(id), []byte(`{ "visible":true, "id":9007199254740992 }`)) || sameDocument(doc(id), doc(id+1)) || sameDocument(doc(id), append(doc(id), '1')) {
		t.Fatal("incorrect contract comparison")
	}
}

func TestContractsOnWindowsCheckout(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "billing", "--template", "orders", "--skip-tidy")
	t.Chdir("billing")
	for _, name := range []string{scaffold.Manifest, scaffold.AsyncAPIFile, "api/resources/_index.yml", "api/schemas/_index.yml", "handlers/registry.go"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		crlf := strings.ReplaceAll(string(data), "\n", "\r\n")
		if err = os.WriteFile(name, []byte(crlf), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runCLI(t, "contracts")
	runCLI(t, "events", "--check")
	runCLI(t, "api", "export")
	runCLI(t, "add", "PrintEvent", "--type", "json", "--consume", "print.queue")
	runCLI(t, "contracts")
}

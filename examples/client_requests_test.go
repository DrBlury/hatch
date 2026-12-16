package examples

import (
	"bytes"
	_ "embed"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
)

//go:embed testdata/client_requests_test.go
var clientChecks []byte

// Build the optional file inside a real generated module, then run that
// exact test binary in isolated folders without an environment or server.
func TestClientChecks(t *testing.T) {
	if src, err := format.Source(clientChecks); err != nil || !bytes.Equal(src, clientChecks) {
		t.Errorf("format examples/testdata/client_requests_test.go with gofmt: %v", err)
	}
	if testing.Short() {
		t.Skip("requires generated module dependencies")
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("APP_SERVER_BODY_LIMIT", "1")
	const good = `{"lines":[{"count":3}],"ref":"private-client-value"}`
	const bad = `{"lines":[{"count":0}],"ref":"private-client-value"}`
	for _, multiple := range []bool{false, true} {
		p, err := scaffold.Preset("minimal")
		if err != nil {
			t.Fatal(err)
		}
		p.ProjectName, p.Module = "receipts", "example.org/receipts"
		p.WithAPIWeaver = true
		p.Runtime.Auth = "bearer"
		p.Runtime.Settings = map[string]string{"body-limit": "1024"}
		p.Schemas = []scaffold.Schema{{Name: "Delivery", Type: "requests", Fields: []scaffold.Field{
			{Name: "ref", Type: "string"},
			{Name: "lines", Type: "objects", Required: true, Min: "1", Fields: []scaffold.Field{
				{Name: "count", Type: "integer", Required: true, Min: "1"},
			}},
		}}}
		p.Endpoints = []scaffold.Endpoint{{Name: "Receive", Path: "/intake", Method: "post", Request: "Delivery", Publish: "intake.in"}}
		if multiple {
			p.WithDatabase = true
			p.Database = "memory"
			p.Resources = []scaffold.Resource{{Name: "Note", Path: "/notes", Properties: "title:string:required"}}
		}
		plan, err := p.Render()
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		plan["api/client_requests_test.go"] = clientChecks
		if err = plan.WriteNew(dir); err != nil {
			t.Fatal(err)
		}
		if err = gomodule.Tidy(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "client.exe")
		cmd := exec.CommandContext(t.Context(), "go", "test", "-c", "-mod=readonly", "-o", bin, "./api")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build client test: %v\n%s", err, out)
		}
		// Keep the relative layout used by go test ./api. Fresh cases
		// exercise the same compiled API with independent test data.
		run := func(name string, files map[string]string, want string) {
			t.Helper()
			t.Run(name, func(t *testing.T) {
				root := t.TempDir()
				if err := os.WriteFile(filepath.Join(root, ".env.example"), plan[".env.example"], 0600); err != nil {
					t.Fatal(err)
				}
				work := filepath.Join(root, "api")
				if err := os.Mkdir(work, 0700); err != nil {
					t.Fatal(err)
				}
				for file, data := range files {
					file = filepath.Join(work, "testdata", "requests", file)
					if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(file, []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
				}
				check := exec.CommandContext(t.Context(), bin, "-test.v", "-test.run=^TestClientRequests$")
				check.Dir = work
				out, err := check.CombinedOutput()
				if bytes.Contains(out, []byte("private-client")) {
					t.Fatal("request name or value leaked into test output")
				}
				if (err == nil) != (want == "") || !strings.Contains(string(out), want) || (want == "" && !strings.Contains(string(out), "--- PASS: TestClientRequests/")) {
					t.Fatalf("wanted %q, got %v\n%s", want, err, out)
				}
			})
		}
		if multiple {
			run("choose route", map[string]string{"accept/x.json": good}, "Available paths: /intake, /notes")
			run("two routes", map[string]string{
				"deliveries/path.txt": "/intake\n", "deliveries/accept/order.json": good, "deliveries/reject/zero.json": bad,
				"notes/path.txt": "/notes\r\n", "notes/accept/title.json": `{"title":"test"}`, "notes/reject/missing.json": "{}",
			}, "")
			continue
		}
		exact := good + strings.Repeat(" ", 1024-len(good))
		run("automatic route", map[string]string{
			"accept/valid.json": good, "accept/limit.json": exact, "reject/zero.json": bad, "reject/no-body.json": "",
			"reject/duplicate.json": `{"lines":[{"count":1,"count":3}]}`, "reject/trailing.json": good + "{}",
			"too-large/limit.json": exact + " ",
		}, "")
		run("empty", nil, "Start by saving")
		run("need control", map[string]string{"reject/no.json": bad}, "a request your app accepts")
		run("do not ignore files", map[string]string{"accept/y.json": good, "reject/oops.txt": bad}, "only regular .json")
		run("wrong path", map[string]string{"path.txt": "/changed", "accept/x.json": good}, "Available paths: /intake")
		run("explain field", map[string]string{"accept/x.json": bad}, "lines[].count in the request schema (minimum)")
		run("extra key", map[string]string{"accept/x.json": `{"lines":[{"count":3,"private-client-name":true}]}`}, "extra field in lines[]")
		run("explain mismatch", map[string]string{"accept/x.json": good, "reject/y.json": good}, "My app rejects this")
		run("wrong size", map[string]string{"accept/x.json": exact + " "}, "1025 bytes")
		run("size vs invalid", map[string]string{"accept/x.json": good, "too-large/z.json": bad}, "rejected by the contract (400)")
	}
}

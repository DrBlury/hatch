package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var output bytes.Buffer
	root := Root("test")
	root.SetOut(&output)
	root.SetErr(&output)
	root.SetArgs(args)
	err := root.ExecuteContext(t.Context())
	return output.String(), err
}
func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	output, err := execute(t, args...)
	if err != nil {
		t.Fatalf("hatch %v: %v\n%s", args, err, output)
	}
	return output
}

func TestInitAndReplay(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	name := "test-project"
	output := runCLI(t, "init", name, "--template", "pipeline", "--dry-run")
	if !strings.Contains(output, "handlers/simulator_handler.go") || strings.Contains(output, "\x1b") {
		t.Errorf("bad dry run: %s", output)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a project")
	}
	runCLI(t, "init", name, "--skip-tidy", "--module", "example.org/store", "--with-api", "--with-probes", "--with-database=false", "--with-otel=false")
	p, err := scaffold.LoadProject(filepath.Join(name, scaffold.Manifest))
	if err != nil {
		t.Fatal(err)
	}
	if p.WithDatabase || p.WithOTEL || !p.WithAPIWeaver || !p.WithInfraEndpoints || p.Module != "example.org/store" || p.Transport != "channel" {
		t.Fatalf("flags ignored: %+v", p)
	}
	if _, err = execute(t, "init", name, "--skip-tidy"); err == nil {
		t.Fatal("overwrote a project")
	}
	if err = os.WriteFile(filepath.Join(name, ".env"), []byte("CUSTOM=personal"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(name, "internal", "app"))
	runCLI(t, "add", "Check", "--type", "json", "--consume", "orders.in", "--publish", "orders.out")
	runCLI(t, "handler", "add", "Save", "--type", "raw", "--consume", "orders.out")
	runCLI(t, "api", "generate-schema", "Ticket", "--properties", "id:string:required")
	runCLI(t, "api", "add-endpoint", "Submit", "--method", "post", "--path", "/tickets", "--request", "Ticket", "--publish", "orders.in")
	runCLI(t, "api", "regenerate-indexes")
	if data := runCLI(t, "inspect", "--json"); json.Unmarshal([]byte(data), &p) != nil || len(p.Handlers) != 2 || len(p.Endpoints) != 1 || len(p.Schemas) != 1 {
		t.Fatalf("incorrect recipe: %s", data)
	}
	runCLI(t, "doctor", "--skip-tests")
	t.Chdir(dir)
	runCLI(t, "init", "copy", "--from", filepath.Join(name, scaffold.Manifest), "--skip-tidy", "--module", "example.org/copy")
	for _, file := range []string{"handlers/registry.go", "handlers/check.go", "api/resources/_index.yml", "api/schemas/_index.yml", "internal/server/handler/apihandler/postsubmit.go"} {
		if _, err = os.Stat(filepath.Join("copy", file)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join("copy", ".env"))
	if err != nil || bytes.Contains(data, []byte("personal")) {
		t.Fatal("copied local secrets")
	}
}

func TestDoctorVerifiesRegistrationsInCleanClone(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--template", "catalog", "--skip-tidy")
	t.Chdir("shop")
	if err := os.Remove(".env"); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "validate")
	runCLI(t, "doctor", "--skip-tests")
	if _, err := execute(t, "validate", ".env"); err == nil {
		t.Fatal("explicit missing env was ignored")
	}
	for _, test := range []struct{ path, registration string }{
		{"handlers/registry.go", "RegisterInventory"},
		{"internal/server/handler/apihandler/api.go", "mountProduct"},
	} {
		data, err := os.ReadFile(test.path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(test.path, bytes.ReplaceAll(data, []byte(test.registration), []byte("anotherFunction")), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err = execute(t, "doctor", "--skip-tests"); err == nil || !strings.Contains(err.Error(), test.registration) {
			t.Errorf("missed %s: %v", test.registration, err)
		}
		if err = os.WriteFile(test.path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	runCLI(t, "doctor", "--skip-tests")
}

func TestInitFailuresLeaveNoFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"--interactive=false"}, {"bad/name"}, {".."}, {"valid", "--template", "typo"}, {"valid", "--transport", "missing"}, {"valid", "--module", "bad/name\nrequire foo"},
		{"valid", "--with-api=false", "--with-probes"}, {"valid", "--template", "orders", "--with-api=false"},
	} {
		if _, err := execute(t, append([]string{"init"}, args...)...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := execute(t, "init", "failed"); err == nil || !strings.Contains(err.Error(), "go mod tidy") {
		t.Fatalf("missing tidy error: %v", err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := installProject(ctx, "stopped", scaffold.Files{"a": []byte("a")}, true, true); err == nil {
		t.Fatal("ignored cancellation")
	}
	if items, err := os.ReadDir("."); err != nil || len(items) != 0 {
		t.Fatalf("leftovers: %v %v", items, err)
	}
}

func TestTemplates(t *testing.T) {
	var starters []scaffold.Starter
	if err := json.Unmarshal([]byte(runCLI(t, "templates", "list", "--json")), &starters); err != nil || len(starters) != len(scaffold.Starters) {
		t.Fatal(err)
	}
	for _, starter := range starters {
		if output := runCLI(t, "templates", "show", starter.Name); !strings.Contains(output, starter.Flow) {
			t.Fatalf("missing flow: %s", output)
		}
	}
	if _, err := execute(t, "templates", "unknown"); err == nil {
		t.Fatal("unknown preset accepted")
	}
}

package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
)

func TestVerifiedBundleSource(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	runCLI(t, "init", "parcels", "--scenario", "inventory", "--operations", "replay", "--transport", "sqlite", "--secret", "SESSION_KEY", "--skip-tidy")
	t.Chdir("parcels")
	runCLI(t, "add", "Dispatch", "--type", "json", "--consume", "web,store", "--publish", "stock,audit")
	env := readBundleFile(t, ".env")
	var summary bundle.Summary
	path := filepath.Join(dir, "service.ZIP")
	if err := json.Unmarshal([]byte(runCLI(t, "bundle", path, "--json")), &summary); err != nil {
		t.Fatal(err)
	}
	entries := bundleFiles(t, readBundleFile(t, path))
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	run := func(args ...string) string {
		return runCLI(t, append(args, "--from", path, "--sha256", strings.ToUpper(summary.SHA256))...)
	}
	report := run("contracts", "--json")
	var got contractSet
	if err := json.Unmarshal([]byte(report), &got); err != nil || got.Project != "parcels" || got.Topics != summary.Topics || got.Routes != summary.Routes || got.Live || !got.HTTP {
		t.Fatal(report)
	}
	if raw := run("events", "--json"); raw != string(entries["asyncapi.json"]) {
		t.Fatal("changed the original event contract")
	}
	if raw := run("events"); !strings.Contains(raw, "stock, audit") || strings.Contains(raw, "hatch try") {
		t.Fatal(raw)
	}
	if raw := run("api", "routes", "POST"); !strings.Contains(raw, "inventory.commands") {
		t.Fatal(raw)
	}
	if raw := run("api", "export"); !json.Valid([]byte(raw)) || !strings.Contains(raw, "/operations/{id}") {
		t.Fatal("missing HTTP document")
	}
	for _, args := range [][]string{{"contracts"}, {"events"}, {"api", "export"}, {"api", "routes"}, {"init", "new", "--skip-tidy"}} {
		for _, extra := range [][]string{
			{"--from", path, "--sha256", ""},
			{"--from", path, "--sha256", strings.Repeat("0", 64)},
			{"--from", path, "--sha256", "bad"},
			{"--sha256", summary.SHA256},
			{"--from", filepath.Join(dir, "parcels", scaffold.Manifest), "--sha256", summary.SHA256},
			{"--from", ""},
		} {
			if _, err := execute(t, append(args, extra...)...); err == nil {
				t.Fatalf("accepted %v %v", args, extra)
			}
		}
	}
	for _, args := range [][]string{{"init", "copy", "--profile", "full"}, {"init", "copy", "--template", "api"}, {"init", "copy", "--scenario", "rollout"}, {"events", "--write"}, {"contracts", "--live"}} {
		if _, err := execute(t, append(args, "--from", path)...); err == nil {
			t.Fatal(args)
		}
	}
	dry := run("init", "copy", "--dry-run")
	if !strings.Contains(dry, summary.SHA256) || !strings.Contains(dry, "handlers/dispatch.go") || strings.Contains(dry, "Warning") {
		t.Fatal(dry)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatal("checks must not create or extract files")
	}
	run("init", "copy", "--skip-tidy")
	files, err := os.ReadDir(".")
	if err != nil || len(files) != 1 || files[0].Name() != "copy" {
		t.Fatal(files, err)
	}
	t.Chdir("copy")
	runCLI(t, "contracts")
	p, err := scaffold.LoadProject(scaffold.Manifest)
	if err != nil || p.Module != "copy" || p.Operations() != "replay" || p.Scenario != "inventory" || len(p.Handlers) != 1 || p.Handlers[0].Publish != "stock,audit" {
		t.Fatal(p, err)
	}
	copyEnv := readBundleFile(t, ".env")
	for _, line := range strings.Split(string(env), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && (strings.Contains(key, "TOKEN") || key == "SESSION_KEY") && (len(value) < 16 || bytes.Contains(copyEnv, []byte(value)) || !bytes.Contains(copyEnv, []byte(key+"="))) {
			t.Fatalf("did not regenerate %s", key)
		}
	}
}

func TestBundleSourceRetainsEditedContracts(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--template", "orders", "--skip-tidy")
	t.Chdir("shop")
	const page = "api/resources/examples/create.yml"
	before := readBundleFile(t, page)
	if err := os.WriteFile(page, bytes.Replace(before, []byte("Submit an order"), []byte("Special fulfillment"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "bundle", "../shop.zip")
	t.Chdir("..")
	for _, args := range [][]string{{"api", "export"}, {"api", "routes", "--json"}} {
		raw := runCLI(t, append(args, "--from", "shop.zip")...)
		if !strings.Contains(raw, "Special fulfillment") {
			t.Fatalf("missing edited OpenAPI in %v", args)
		}
	}
	if _, err := execute(t, "contracts", "--from", "shop.zip"); err == nil || !strings.Contains(err.Error(), "openapi.json") {
		t.Fatal("missed manual edits", err)
	}
	if msg := runCLI(t, "init", "copy", "--from", "shop.zip", "--skip-tidy"); !strings.Contains(msg, "Warning: openapi.json") {
		t.Fatal(msg)
	}
	if !bytes.Equal(before, readBundleFile(t, filepath.Join("copy", page))) {
		t.Fatal("restored files other than recipe")
	}
}

func TestBundleEventOnly(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "worker", "--template", "worker", "--skip-tidy")
	t.Chdir("worker")
	runCLI(t, "bundle", "../noapi.zip")
	t.Chdir("..")
	runCLI(t, "contracts", "--from", "noapi.zip")
	if _, err := execute(t, "api", "export", "--from", "noapi.zip"); err == nil || !strings.Contains(err.Error(), "no HTTP API") {
		t.Fatal(err)
	}
	raw := readBundleFile(t, "noapi.zip")
	if err := os.WriteFile("bad.zip", append(raw, '!'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(t, "init", "bad", "--from", "bad.zip", "--skip-tidy"); err == nil {
		t.Fatal("accepted a modified ZIP")
	}
	runCLI(t, "init", "new", "--from", "noapi.zip", "--module", "example.org/event", "--skip-tidy")
	if p, err := scaffold.LoadProject(filepath.Join("new", scaffold.Manifest)); err != nil || p.WithAPIWeaver || p.Module != "example.org/event" {
		t.Fatal(err)
	}
}

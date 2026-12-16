package commands

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
)

func bundleFiles(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, entry := range r.File {
		part, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(part)
		if closeErr := part.Close(); err != nil || closeErr != nil {
			t.Fatal("reading bundle failed")
		}
		out[entry.Name] = raw
	}
	return out
}

func readBundleFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBundlePreservesRemovedCatalogDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, tc := range []struct {
		name, override      string
		resources, handlers int
	}{
		{"default", "", 1, 1},
		{"no-consumer", "handlers: []\n", 1, 0},
		{"no-collection", "resources: []\n", 0, 1},
		{"empty", "handlers: []\nresources: []\n", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := "name: desk\ntemplate: catalog\n" + tc.override
			if err := os.WriteFile("input.yaml", []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			path := tc.name + ".zip"
			runCLI(t, "bundle", path, "--from", "input.yaml")
			runCLI(t, "bundle", "verify", path)
			runCLI(t, "contracts", "--from", path)
			runCLI(t, "init", tc.name, "--from", path, "--skip-tidy")
			p, err := scaffold.LoadProject(filepath.Join(tc.name, scaffold.Manifest))
			if err != nil || len(p.Resources) != tc.resources || len(p.Handlers) != tc.handlers {
				t.Fatalf("unexpected catalog after import: %d resources, %d handlers: %v", len(p.Resources), len(p.Handlers), err)
			}
			readme := readBundleFile(t, filepath.Join(tc.name, "README.md"))
			if bytes.Contains(readme, []byte("hatch smoke --json")) != (tc.resources > 0) {
				t.Fatal("documented a write to a missing collection or lost the supported smoke check")
			}
		})
	}
}

func TestBundleGeneratedService(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	runCLI(t, "init", "warehouse", "--scenario", "inventory", "--transport", "sqlite", "--operations", "replay", "--port", "api=8181", "--secret", "SESSION_KEY", "--skip-tidy")
	t.Chdir("warehouse")
	runCLI(t, "add", "Relay", "--type", "json", "--consume", "stock.web,stock.shop", "--publish", "stock.reserve,audit.orders")
	const marker = "LOCAL_ONLY_PRIVATE_VALUE"
	t.Setenv("HATCH_API_TOKEN", marker)
	t.Setenv("PATH", t.TempDir())
	env := readBundleFile(t, ".env")
	for _, key := range []string{"SESSION_KEY", "HATCH_API_TOKEN", "PROTOFLOW_OPERATIONS_READ_TOKEN", "PROTOFLOW_OPERATIONS_TOKEN"} {
		if !bytes.Contains(env, []byte(key+"=")) {
			t.Fatalf("missing generated credential %s", key)
		}
	}
	if err := os.WriteFile("private.txt", []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	recipe := readBundleFile(t, scaffold.Manifest)
	if err := os.WriteFile(scaffold.Manifest, append(recipe, []byte("\n# "+marker+"\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir("internal")
	first := filepath.Join(dir, "one.zip")
	out := runCLI(t, "bundle", first, "--json")
	data := readBundleFile(t, first)
	var got bundle.Summary
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Project != "warehouse" || got.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || got.Files != 5 || got.Topics < 5 {
		t.Fatalf("unexpected summary: %s (%v)", out, err)
	}
	for _, line := range strings.Split(string(env), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && (key == "SESSION_KEY" || strings.Contains(key, "TOKEN")) && len(value) > 12 && bytes.Contains(data, []byte(value)) {
			t.Fatalf("included a local value for %s", key)
		}
	}
	if bytes.Contains(data, []byte(marker)) || strings.Contains(out, marker) {
		t.Fatal("included a local file, comment or environment value")
	}
	assertBundleContents(t, bundleFiles(t, data), got)
	planned := filepath.Join(dir, "planned.zip")
	runCLI(t, "bundle", planned, "--from", filepath.Join(dir, "warehouse", scaffold.Manifest))
	if !bytes.Equal(data, readBundleFile(t, planned)) {
		t.Fatal("the YAML-only producer changed the archive")
	}
	if _, err := execute(t, "bundle", filepath.Join(dir, "empty.zip"), "--from", ""); err == nil {
		t.Fatal("empty --from silently exported a checkout")
	}
	if err := os.Remove("../.env"); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "bundle", filepath.Join(dir, "two.zip"))
	if !bytes.Equal(data, readBundleFile(t, filepath.Join(dir, "two.zip"))) {
		t.Fatal("same contracts must produce identical ZIP bytes without local credentials")
	}
	t.Chdir(dir)
	if runCLI(t, "bundle", "verify", "--sha256", got.SHA256, first, "--json") != out {
		t.Fatal("verification in an unrelated directory changed the report")
	}
	if _, err := execute(t, "bundle", "verify", first, "--sha256", ""); err == nil {
		t.Fatal("empty pin silently disabled verification")
	}
}

func assertBundleContents(t *testing.T, files map[string][]byte, summary bundle.Summary) {
	t.Helper()
	want := []string{"asyncapi.json", "hatch.postman_collection.json", "hatch.yaml", "manifest.json", "openapi.json"}
	if !slices.Equal(slices.Sorted(maps.Keys(files)), want) {
		t.Fatalf("unexpected handoff files: %v", slices.Sorted(maps.Keys(files)))
	}
	p, err := scaffold.DecodeProject(files[scaffold.Manifest])
	if err != nil || p.Operations() != "replay" || p.Transport != "sqlite" || !slices.Contains(p.Runtime.Secrets, "SESSION_KEY") {
		t.Fatal("lost runtime settings or secret names in replayable recipe")
	}
	var m struct {
		Format string
		Files  []struct {
			Path, SHA256 string
			Bytes        int
		}
		Routes []scaffold.HTTPRoute
		Topics []struct {
			Name, Handler      string
			Upstream, Forwards []string
		}
	}
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil || m.Format != "hatch.bundle.v1" || len(m.Files) != 4 || len(m.Routes) != summary.Routes || len(m.Topics) != summary.Topics {
		t.Fatal("invalid manifest")
	}
	for _, entry := range m.Files {
		data := files[entry.Path]
		if len(data) == 0 || len(data) != entry.Bytes || entry.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Fatalf("bad checksum for %s", entry.Path)
		}
	}
	var inputs, outputs int
	for _, topic := range m.Topics {
		switch topic.Name {
		case "stock.web", "stock.shop":
			if topic.Handler == "relay" && slices.Equal(topic.Forwards, []string{"stock.reserve", "audit.orders"}) {
				inputs++
			}
		case "stock.reserve", "audit.orders":
			if slices.Equal(topic.Upstream, []string{"stock.shop", "stock.web"}) {
				outputs++
			}
		}
	}
	if inputs != 2 || outputs != 2 {
		t.Fatalf("lost fan-in/out routes: %+v", m.Topics)
	}
	if !slices.ContainsFunc(m.Routes, func(r scaffold.HTTPRoute) bool {
		return r.Path == "/warehouses/{scope}/commands" && r.Method == "POST" && r.Auth == "bearer" && r.Publishes != ""
	}) {
		t.Fatal("missing HTTP publisher")
	}
	for _, text := range []string{"http://127.0.0.1:8181", "{{base_url}}/warehouses/{{path_scope}}/commands", "{{HATCH_API_TOKEN}}", "Idempotency-Key", "{{idempotency_key}}", "noauth"} {
		if !bytes.Contains(files["hatch.postman_collection.json"], []byte(text)) {
			t.Errorf("missing collection field %q", text)
		}
	}
}

func TestBundleIndependentDistributedWrites(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--target", "kubernetes", "--skip-tidy")
	t.Chdir("shop")
	runCLI(t, "api", "add-resource", "Ticket", "--path", "/tickets", "--properties", "title:string:required", "--publish", "tickets.changed")
	runCLI(t, "bundle", "handoff.zip")
	raw := bundleFiles(t, readBundleFile(t, "handoff.zip"))["hatch.postman_collection.json"]
	type pair struct{ Key, Value string }
	var c struct {
		Variable []pair
		Item     []struct {
			Request struct {
				Method string
				Header []pair
			}
		}
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	for _, v := range c.Variable {
		vars["{{"+v.Key+"}}"] = v.Value
	}
	seen := map[string]bool{}
	for _, item := range c.Item {
		r := item.Request
		if r.Method == "GET" {
			continue
		}
		found := false
		for _, h := range r.Header {
			if strings.EqualFold(h.Key, "Idempotency-Key") {
				if found || !strings.HasPrefix(h.Value, "{{idempotency_key_") || vars[h.Value] == "" || seen[vars[h.Value]] {
					t.Fatalf("missing or repeated write identity %v", h)
				}
				found = true
				seen[vars[h.Value]] = true
			}
		}
		if !found {
			t.Fatalf("missing header on %s", r.Method)
		}
	}
	if len(seen) < 4 {
		t.Fatalf("wanted independent keys for orders and ticket create, update and delete, got %v", seen)
	}
}

func TestBundleUsesCheckedLocalContracts(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--template", "orders", "--skip-tidy")
	t.Chdir("shop")
	const resource = "api/resources/examples/create.yml"
	original := readBundleFile(t, resource)
	edit := func(from, to string) {
		t.Helper()
		next := strings.Replace(string(original), from, to, 1)
		if next == string(original) {
			t.Fatal("no change to API resource")
		}
		if err := os.WriteFile(resource, []byte(next), 0600); err != nil {
			t.Fatal(err)
		}
	}
	edit("Submit an order", "Submit a custom order")
	runCLI(t, "bundle", "service.zip")
	if !bytes.Contains(bundleFiles(t, readBundleFile(t, "service.zip"))["openapi.json"], []byte("Submit a custom order")) {
		t.Fatal("ignored local contract edits")
	}
	reject := func() {
		t.Helper()
		if _, err := execute(t, "bundle", "bad.zip"); err == nil {
			t.Fatal("exported broken contracts")
		}
		if _, err := os.Stat("bad.zip"); !os.IsNotExist(err) {
			t.Fatal("wrote an invalid bundle")
		}
	}
	edit("orders.created", "orders.disconnected")
	reject()
	edit("../../schemas/_index.yml#/OrderRequest", "https://example.invalid/never-load.yml")
	reject()
	edit("Submit an order", "Submit a custom order")
	if err := os.WriteFile(scaffold.AsyncAPIFile, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	reject()
}

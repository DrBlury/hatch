package scaffold

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func extensionScenario(t *testing.T, name string) Project {
	t.Helper()
	p, err := ScenarioProject(name, "local")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "sample", "example.com/sample"
	return p
}

func TestScenarioReservedRoutes(t *testing.T) {
	for _, name := range ScenarioNames() {
		p := extensionScenario(t, name)
		base := p.ScenarioPath()
		for _, path := range []string{
			base + "/alpha", base + "/alpha/history", "/operations/id",
			base + "/alpha/commands", base + "/alpha/commands/validate",
			base + "/{other}", base + "/{other}/history", "/operations/{other}",
			"/{collection}/alpha", base + "/alpha/{action}", base + "/alpha/commands/{action}",
		} {
			for _, method := range []string{"GET", "HEAD", "POST"} {
				// Relative endpoint paths are automatically prefixed with a slash.
				p.Endpoints = []Endpoint{{Name: "Extra", Method: method, Path: path[1:]}}
				if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "reserved") {
					t.Errorf("%s %s should conflict, got %v", method, path, err)
				}
			}
		}
		p.Endpoints = nil
		for _, path := range []string{base, base + "/alpha", base + "/alpha/commands", "/operations"} {
			p.Resources = []Resource{{Name: "Extra", Path: path, Properties: "note:string"}}
			if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "reserved") {
				t.Errorf("resource at %s should conflict, got %v", path, err)
			}
		}
	}
}

func TestScenarioRejectsConflictingEditsAtomically(t *testing.T) {
	p := extensionScenario(t, "inventory")
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := plan.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	topic := p.ScenarioTopic()
	for _, tc := range []struct {
		folders []string
		edit    Change
	}{
		{[]string{"handlers"}, Handler{Name: "Forward", Type: "json", Consume: "custom.in", Publish: topic}.Add},
		{APIFolders, Endpoint{Name: "Submit", Method: "post", Publish: topic}.Add},
		{[]string{"api", "internal"}, Resource{Name: "Ticket", Properties: "note:string", Publish: topic}.Add},
		{APIFolders, Endpoint{Name: "Shadow", Path: "/warehouses/demo"}.Add},
		{APIFolders, Endpoint{Name: "Shadow", Method: "post", Path: "/warehouses/demo/history"}.Add},
		{APIFolders, Endpoint{Name: "Shadow", Path: "/warehouses/demo/commands"}.Add},
	} {
		if _, err := Edit(dir, tc.folders, false, tc.edit); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Fatalf("expected a reservation error, got %v", err)
		}
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := read(".env")
	if _, err := p.Configure(dir, SetupOptions{Settings: []string{"poison-queue=" + topic}}); err == nil || !strings.Contains(err.Error(), topic) {
		t.Fatalf("accepted reserved poison queue: %v", err)
	}
	p.Runtime.Settings = map[string]string{"poison-queue": topic}
	if err := p.Validate(); err == nil || !strings.Contains(err.Error(), topic) {
		t.Fatalf("accepted recipe with reserved poison queue: %v", err)
	}
	if !bytes.Equal(before, read(".env")) {
		t.Fatal("local settings changed after a failed setup")
	}
	for _, name := range []string{Manifest, registry, AsyncAPIFile, apiHandlers + "/api.go", resources + "_index.yml"} {
		if !bytes.Equal(plan[name], read(name)) {
			t.Errorf("failed edit changed %s", name)
		}
	}
}

func TestScenarioAllowsIndependentExtensions(t *testing.T) {
	p := extensionScenario(t, "inventory")
	p.Handlers = []Handler{{Name: "Audit", Type: "json", Consume: "audit.events"}}
	p.Endpoints = []Endpoint{
		{Name: "Extra", Method: "post", Path: "/warehouses/{scope}/audit", Publish: "audit.events"},
		{Name: "Amend", Method: "patch", Path: "/warehouses/{scope}", Publish: "audit.events"},
	}
	p.Resources = []Resource{{Name: "Ticket", Properties: "note:string", Publish: "audit.events"}}
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := plan.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	if err := CheckEvents(dir, plan); err != nil {
		t.Fatal(err)
	}
	if err := CheckWiring(dir, plan); err != nil {
		t.Fatal(err)
	}
	spec, err := plan.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	routes := HTTPRoutes(spec)
	if err := CheckHTTPRoutes(routes, append(routes, HTTPRoute{Method: "GET", Path: "/extra/{id}"})); err != nil {
		t.Fatal(err)
	}
	for _, r := range []HTTPRoute{
		{Method: "HEAD", Path: "/warehouses/{scope}"},
		{Method: "HEAD", Path: "/operations/{id}"},
		{Method: "POST", Path: "/warehouses/demo"},
		{Method: "GET", Path: "/warehouses/demo/commands/validate"},
	} {
		if err := CheckHTTPRoutes(routes, append(routes, r)); err == nil {
			t.Errorf("missed manual OpenAPI shadow %s %s", r.Method, r.Path)
		}
	}
}

func TestScenarioDetectsLocalShadowing(t *testing.T) {
	p := extensionScenario(t, "inventory")
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	const api = apiHandlers + "/api.go"
	for _, statement := range []string{
		`mux.HandleFunc("GET /warehouses/demo", h.GetHistory)`,
		`mux.HandleFunc("HEAD /warehouses/{scope}", func(http.ResponseWriter,*http.Request){})`,
		`mux.Handle("HEAD /operations/demo", http.NotFoundHandler())`,
	} {
		dir := t.TempDir()
		edited := maps.Clone(plan)
		edited[api] = bytes.Replace(edited[api], []byte("return mux"), []byte(statement+"\n return mux"), 1)
		if err := edited.WriteNew(dir); err != nil {
			t.Fatal(err)
		}
		if err := CheckWiring(dir, plan); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("missed local override %s: %v", statement, err)
		}
	}

	const commands = apiHandlers + "/scenario.go"
	for file, extra := range map[string]string{
		"handlers/other.go": `package handlers
import "github.com/drblury/protoflow"
var other = protoflow.JSONHandlerRegistration[*struct{}, *struct{}]{Name:"forward",ConsumeQueue:"other.in",PublishQueue:"inventory.commands"}`,
		commands: strings.Replace(string(plan[commands]), "keys := r.Header", `h.AppLogic.Publish(r.Context(), "inventory.commands", nil)
	keys := r.Header`, 1),
	} {
		dir := t.TempDir()
		edited := maps.Clone(plan)
		edited[file] = []byte(extra)
		if err := edited.WriteNew(dir); err != nil {
			t.Fatal(err)
		}
		if err := CheckEvents(dir, plan); err == nil || !strings.Contains(err.Error(), p.ScenarioTopic()) {
			t.Errorf("missed manual publisher in %s: %v", file, err)
		}
	}
}

package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
)

func upload(s *Server, kind string, payload []byte, pins ...string) *httptest.ResponseRecorder {
	return invoke(s, "/api/import", string(payload), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/"+kind)
		for _, pin := range pins {
			r.Header.Add("X-Hatch-SHA256", pin)
		}
	})
}

func importedPlan(t *testing.T, s *Server, kind string, payload []byte, pins ...string) imported {
	t.Helper()
	w := upload(s, kind, payload, pins...)
	var got imported
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || strings.Contains(w.Body.String(), s.key) || strings.Contains(w.Body.String(), `"review"`) {
		t.Fatalf("unexpected import reply %d: %.200s", w.Code, w.Body.String())
	}
	return got
}

func TestImportRecipesAndExport(t *testing.T) {
	paths, err := filepath.Glob("../../examples/*.yaml")
	if err != nil || len(paths) < 11 {
		t.Fatal(paths, err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			s, calls := studio(t)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := importedPlan(t, s, "yaml", raw)
			if got.Source != nil || got.Pinned {
				t.Fatal("recipe received ZIP verification status")
			}
			p, err := scaffold.DecodeProject(raw)
			if err != nil {
				t.Fatal(err)
			}
			normalized, err := p.Encode()
			if err != nil {
				t.Fatal(err)
			}
			in := request{Create: &got.Draft}
			view := parsed(t, invoke(s, "/api/preview", in), 200)
			if view.Recipe != string(normalized) || len(view.Topics) != len(got.Topics) || len(view.Routes) != len(got.Routes) {
				t.Fatal("recipe drift after upload")
			}
			in.Review = view.Review
			w := invoke(s, "/api/bundle", in)
			raw = w.Body.Bytes()
			pin := w.Header().Get("X-Hatch-SHA256")
			if w.Code != 200 || len(pin) != 64 || w.Header().Get("Content-Type") != "application/zip" ||
				w.Header().Get("Content-Disposition") != fmt.Sprintf(`attachment; filename="%s.zip"`, p.ProjectName) {
				t.Fatalf("download: %d", w.Code)
			}
			if again := invoke(s, "/api/bundle", in); !bytes.Equal(raw, again.Body.Bytes()) {
				t.Fatal("unstable archive bytes")
			}
			checked, err := bundle.Decode(t.Context(), raw, pin)
			if err != nil || checked.Project.ProjectName != p.ProjectName || checked.Summary.Topics != len(view.Topics) || checked.Summary.Routes != len(view.Routes) {
				t.Fatal("invalid download", err)
			}
			again := importedPlan(t, s, "zip", raw, pin)
			if !again.Pinned || again.Source == nil || again.Source.SHA256 != pin || len(again.Changes) != 0 {
				t.Fatal("wrong integrity or changed files", again.Changes)
			}
			if preview := parsed(t, invoke(s, "/api/preview", request{Create: &again.Draft}), 200); preview.Recipe != view.Recipe {
				t.Fatal("changed the received recipe")
			}
			if entries, err := os.ReadDir(s.space.Root); err != nil || len(entries) != 0 || calls.Load() != 0 {
				t.Fatal("handoff wrote to disk")
			}
		})
	}
}

func TestImportPreservesStarterRoutes(t *testing.T) {
	s, _ := studio(t)
	for _, starter := range append(scaffold.StarterNames(), scaffold.ScenarioNames()...) {
		t.Run(starter, func(t *testing.T) {
			p, err := base(starter)
			if err != nil {
				t.Fatal(err)
			}
			p.ProjectName, p.Module = "starter", "starter"
			p.Handlers = append(p.Handlers, scaffold.Handler{Name: "Relay", Type: "json", Consume: "shop,web", Publish: "stock,audit"})
			raw, err := p.Encode()
			if err != nil {
				t.Fatal(err)
			}
			got := importedPlan(t, s, "yaml", raw)
			if got.Draft.Starter != starter || !slices.Equal(got.Draft.Routes, p.Handlers) || !slices.EqualFunc(got.Draft.Resources, p.Resources, equalResource) || got.Draft.Module != "" {
				t.Fatalf("unexpected import of %s", starter)
			}
			got.Draft.Name = "fresh"
			out := parsed(t, invoke(s, "/api/preview", request{Create: &got.Draft}), 200)
			if !strings.Contains(out.Recipe, "module: fresh") {
				t.Fatal("default module did not follow new name")
			}
			for _, name := range []string{"web", "shop"} {
				if !slices.ContainsFunc(out.Topics, func(entry bundle.Topic) bool {
					return entry.Name == name && slices.Equal(entry.Forwards, []string{"stock", "audit"})
				}) {
					t.Fatalf("lost topic %s", name)
				}
			}
		})
	}
}

func equalResource(a, b scaffold.Resource) bool { return reflect.DeepEqual(a, b) }

func TestStudioCatalogRoutesAreEditable(t *testing.T) {
	s, _ := studio(t)
	d := presets()["catalog"]["starter"]
	d.Name = "parts"
	if len(d.Resources) != 1 || len(d.Routes) != 1 {
		t.Fatal("catalog defaults must be editable")
	}
	d.Resources[0].Path = "/parts"
	d.Routes[0].Name = "Notify"
	for _, empty := range []bool{false, true} {
		if empty {
			d.Resources, d.Routes = nil, nil
		}
		in := request{Create: &d}
		a := parsed(t, invoke(s, "/api/preview", in), 200)
		if strings.Contains(a.Recipe, "/products") || strings.Contains(a.Recipe, "Inventory") || strings.Contains(a.Request, "/products") {
			t.Fatal("retained the original catalog")
		}
		in.Review = a.Review
		w := invoke(s, "/api/bundle", in)
		got := importedPlan(t, s, "zip", w.Body.Bytes())
		if !slices.EqualFunc(d.Resources, got.Draft.Resources, equalResource) || !slices.Equal(d.Routes, got.Draft.Routes) {
			t.Fatal("import changed custom catalog")
		}
	}
}

func TestStructuredInputsSurviveHandoff(t *testing.T) {
	s, _ := studio(t)
	in := newPlan()
	row := &in.Create.Inputs[0]
	row.Properties = ""
	row.Fields = []scaffold.Field{
		{Name: "speed", Type: "string", Choices: []string{"slow", "fast"}},
		{Name: "boxes", Type: "objects", Min: "1", Fields: []scaffold.Field{
			{Name: "box", Type: "string", Nonblank: true, Required: true},
		}},
	}
	view := parsed(t, invoke(s, "/api/preview", in), 200)
	in.Review = view.Review
	bundleFile := invoke(s, "/api/bundle", in)
	if bundleFile.Code != 200 {
		t.Fatal(bundleFile.Code)
	}
	for kind, data := range map[string][]byte{"zip": bundleFile.Body.Bytes(), "yaml": []byte(view.Recipe)} {
		got := importedPlan(t, s, kind, data)
		if !reflect.DeepEqual(got.Draft.Inputs, in.Create.Inputs) {
			t.Errorf("%s changed structured fields", kind)
		}
		check := parsed(t, invoke(s, "/api/preview", request{Create: &got.Draft}), 200)
		if check.Recipe != view.Recipe || check.Body != view.Body {
			t.Errorf("%s changed the request", kind)
		}
	}
}

func TestHandoffBoundary(t *testing.T) {
	s, calls := studio(t)
	second, _ := studio(t)
	in := newPlan()
	a := parsed(t, invoke(s, "/api/preview", in), 200)
	w := invoke(s, "/api/bundle", in)
	if w.Code != 409 {
		t.Fatal("unsigned download")
	}
	in.Review = a.Review
	if invoke(second, "/api/bundle", in).Code != 409 {
		t.Fatal("download crossed sessions")
	}
	in.Create.Name = "different"
	if invoke(s, "/api/bundle", in).Code != 409 {
		t.Fatal("stale download")
	}
	if invoke(s, "/api/bundle", request{Setup: &settings{}}).Code != 400 {
		t.Fatal("setup was downloadable")
	}
	in.Create.Name = a.Name
	w = invoke(s, "/api/bundle", in)
	pin := w.Header().Get("X-Hatch-SHA256")
	if w.Code != 200 || pin == "" {
		t.Fatal(w.Code)
	}
	got := importedPlan(t, s, "zip", w.Body.Bytes())
	if got.Source == nil || got.Pinned || len(got.Draft.Inputs) != 2 || len(got.Draft.Schemas) != 0 || len(got.Draft.Endpoints) != 0 || !slices.Equal(got.Draft.Runtime.Secrets, []string{"SESSION_KEY"}) {
		t.Fatal("lost POST inputs, pin state or key names")
	}
	if !slices.ContainsFunc(got.Routes, func(r scaffold.HTTPRoute) bool {
		return r.Path == "/parcels/web" && r.Publishes == "orders.web" && r.Auth == "bearer"
	}) {
		t.Fatal("missing HTTP links")
	}
	for _, bad := range []struct {
		kind string
		data []byte
		pins []string
		code int
	}{
		{"json", nil, nil, 415},
		{"yaml", []byte(a.Recipe), []string{pin}, 400},
		{"yaml", []byte(a.Recipe + "---\nname: PRIVATE_MARKER\n"), nil, 422},
		{"yaml", []byte("TOKEN=PRIVATE_MARKER\n"), nil, 422},
		{"yaml", []byte(a.Recipe + "github: PRIVATE_MARKER"), nil, 422},
		{"yaml", bytes.Repeat([]byte("a"), bundle.MaxRecipe+1), nil, 413},
		{"zip", []byte("PRIVATE_MARKER"), nil, 422},
		{"zip", w.Body.Bytes(), []string{pin, pin}, 400},
		{"zip", w.Body.Bytes(), []string{""}, 400},
		{"zip", w.Body.Bytes(), []string{strings.Repeat("0", 64)}, 422},
		{"zip", append(slices.Clone(w.Body.Bytes()), '!'), nil, 422},
	} {
		r := upload(s, bad.kind, bad.data, bad.pins...)
		if bad.kind == "zip" && bad.code == 422 && len(bad.pins) == 0 && !strings.Contains(r.Body.String(), "hatch.yaml") {
			t.Error("unrecognized ZIP must explain how to open a Starter project")
		}
		if r.Code != bad.code || strings.Contains(r.Body.String(), "PRIVATE_MARKER") || strings.Contains(r.Body.String(), s.key) {
			t.Fatalf("unexpected reply %d for %s", r.Code, bad.kind)
		}
	}
	// An existing directory blocks creation but does not prevent reading a shared plan.
	if err := os.Mkdir(filepath.Join(s.space.Root, "warehouse"), 0700); err != nil {
		t.Fatal(err)
	}
	got = importedPlan(t, s, "yaml", []byte(a.Recipe))
	parsed(t, invoke(s, "/api/preview", request{Create: &got.Draft}), 422)
	if calls.Load() != 0 {
		t.Fatal("unexpected install")
	}
}

func TestStudioShowsBundleEdits(t *testing.T) {
	s, _ := studio(t)
	d := presets()["orders"]["local"]
	d.Name = "shop"
	plan, err := d.render(t.Context(), new(preview))
	if err != nil {
		t.Fatal(err)
	}
	api := bytes.Replace(plan.api, []byte("Submit an order"), []byte("Updated descriptions"), 1)
	raw, summary, err := bundle.Encode(t.Context(), plan.project, api, plan.files[scaffold.AsyncAPIFile])
	if err != nil {
		t.Fatal(err)
	}
	got := importedPlan(t, s, "zip", raw, summary.SHA256)
	if !slices.Equal(got.Changes, []string{"openapi.json"}) {
		t.Fatal("missed changed bytes", got.Changes)
	}
}

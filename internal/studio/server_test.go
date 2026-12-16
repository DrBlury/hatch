package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

const origin = "http://127.0.0.1:8123"

func invoke(s *Server, path string, v any, patch ...func(*http.Request)) *httptest.ResponseRecorder {
	method := "GET"
	var body []byte
	if v != nil {
		method = "POST"
		if text, ok := v.(string); ok {
			body = []byte(text)
		} else {
			body, _ = json.Marshal(v)
		}
	}
	r := httptest.NewRequest(method, origin+path, bytes.NewReader(body))
	r.Header.Set("X-Hatch-Session", s.key)
	r.Header.Set("Origin", origin)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Content-Type", "application/json")
	for _, fn := range patch {
		fn(r)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func parsed(t *testing.T, w *httptest.ResponseRecorder, want int) preview {
	t.Helper()
	var reply preview
	if w.Code != want || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
		t.Fatalf("expected %d, received status %d", want, w.Code)
	}
	return reply
}
func studio(t *testing.T) (*Server, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	called := new(atomic.Int32)
	return New("127.0.0.1:8123", Workspace{Root: dir, Install: func(_ context.Context, root, name string, files scaffold.Files, skip bool) error {
		called.Add(1)
		if !skip || root != dir {
			return fmt.Errorf("unexpected install options")
		}
		folder := filepath.Join(root, name)
		if err := os.Mkdir(folder, 0700); err != nil {
			return err
		}
		return files.WriteNew(folder)
	}}), called
}
func newPlan() request {
	d := presets()["inventory"]["local"]
	d.Name = "warehouse"
	d.Offline = true
	d.Transport = "sqlite"
	d.Runtime.Operations = "replay"
	d.Runtime.Secrets = []string{"SESSION_KEY"}
	for _, source := range []string{"Web", "Shop"} {
		id := strings.ToLower(source)
		d.Inputs = append(d.Inputs, input{Name: "Submit" + source, Path: "/parcels/" + id, Properties: "sku:string:required,quantity:integer:required", Publish: "orders." + id})
	}
	d.Routes = []scaffold.Handler{
		{Name: "Dispatch", Type: "json", Consume: "orders.web, orders.shop", Publish: "stock.reserve, audit.orders"},
		{Name: "Stock", Type: "json", Consume: "stock.reserve"},
		{Name: "AuditLog", Type: "json", Consume: "audit.orders"}}
	return request{Create: &d}
}
func TestStudioBoundary(t *testing.T) {
	s, calls := studio(t)
	if s.URL() != origin+"/#"+s.key || len(s.key) < 32 {
		t.Fatal("invitation")
	}
	for _, path := range []string{"/", "/studio.js", "/handoff.js", "/compare.js", "/compare.css", "/studio.css", "/visuals.js", "/onboarding.js", "/onboarding.css", "/blueprint.js", "/js-yaml.js", "/hatch.svg"} {
		w := invoke(s, path, nil, func(r *http.Request) { r.Header.Del("X-Hatch-Session") })
		if w.Code != 200 || w.Body.Len() == 0 || strings.Contains(w.Body.String(), s.key) ||
			w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("unprotected asset %s", path)
		}
	}
	for _, mutate := range []func(*http.Request){
		func(r *http.Request) { r.Host = "attacker.example" },
		func(r *http.Request) { r.Header.Del("X-Hatch-Session") },
		func(r *http.Request) { r.Header.Add("X-Hatch-Session", s.key) },
		func(r *http.Request) { r.Header.Set("Origin", "null") },
		func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:8124") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.Header.Add("Origin", origin) },
		func(r *http.Request) { r.URL.RawQuery = "key=" + s.key },
	} {
		for _, path := range []string{"/api/catalog", "/api/preview", "/api/apply", "/api/import", "/api/bundle"} {
			w := invoke(s, path, newPlan(), mutate)
			if w.Code != 403 || strings.Contains(w.Body.String(), s.key) {
				t.Fatalf("unexpected access to %s", path)
			}
		}
	}
	for _, body := range []string{"", "null", "{}", "[]", `{"create":{},"setup":{}}`, `{"create":{}}{}`, `{"create":{},"create":{}}`, `{"create":{"github":"x/y"}}`, `{"setup":{"path":"other"}}`} {
		parsed(t, invoke(s, "/api/apply", body), 400)
	}
	parsed(t, invoke(s, "/api/apply", strings.Repeat("x", 100<<10)), 413)
	parsed(t, invoke(s, "/api/apply", newPlan(), func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }), 415)
	parsed(t, invoke(s, "/api/apply", nil), 405)
	parsed(t, invoke(s, "/api/catalog", newPlan()), 405)
	parsed(t, invoke(s, "/api/file", newPlan()), 404)
	if calls.Load() != 0 {
		t.Fatal("unexpected install")
	}
}

func TestStudioDraftDefaultsAndIdentityErrors(t *testing.T) {
	s, _ := studio(t)
	in := newPlan()
	in.Create.Runtime.Ports = map[string]int{"api": 8181}
	in.Create.Runtime.Settings = map[string]string{"level": "debug"}
	plan := parsed(t, invoke(s, "/api/preview", in), 200)
	defaults := map[string]string{}
	for _, field := range plan.Fields {
		defaults[field.ID] = field.Value
	}
	if defaults["api"] != "8080" || defaults["level"] != "info" || defaults["poison-queue"] != "" {
		t.Fatal("preview replaced the stack defaults with overrides")
	}
	if !strings.Contains(plan.Recipe, "api: 8181") || !strings.Contains(plan.Recipe, "level: debug") {
		t.Fatal("shared recipe lost an override")
	}
	if err := os.Mkdir(filepath.Join(s.space.Root, "taken"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, module, field string }{
		{"../escape", "", "name"},
		{"taken", "", "name"},
		{"service", "invalid path", "module"},
	} {
		in.Create.Name, in.Create.Module = tc.name, tc.module
		got := parsed(t, invoke(s, "/api/preview", in), 422)
		if got.Invalid != tc.field || got.Review != "" {
			t.Errorf("%s: wrong invalid field %q", tc.name, got.Invalid)
		}
	}
}

func TestStudioPreviewAndConcurrentCreate(t *testing.T) {
	s, calls := studio(t)
	for _, m := range []func(*draft){
		func(d *draft) { d.Name = "../escape" },
		func(d *draft) { d.Name = "folder/name" },
		func(d *draft) { d.Routes[0].ProtoType = "elsewhere.invalid/types.Message" },
		func(d *draft) { d.Routes[0].Publish = "orders.shop" },
		func(d *draft) { d.Inputs[0].Properties = "" }, func(d *draft) { d.Runtime.Secrets = []string{"TOKEN=secret"} },
		func(d *draft) { d.Routes = make([]scaffold.Handler, 33) },
		func(d *draft) { d.Transport = "nats" },
	} {
		bad := newPlan()
		m(bad.Create)
		reply := parsed(t, invoke(s, "/api/preview", bad), 422)
		if reply.Review != "" || reply.Issue == "" {
			t.Error("invalid plan received approval")
		}
	}
	in := newPlan()
	plan := parsed(t, invoke(s, "/api/preview", in), 200)
	if !strings.Contains(plan.Recipe, "stock.reserve") || len(plan.Secrets) != 4 || len(plan.Files) < 32 || len(plan.Review) != 64 || !plan.CGO {
		t.Fatal("missing review details")
	}
	parsed(t, invoke(s, "/api/apply", in), 409)
	in.Review = plan.Review
	in.Create.Offline = false
	parsed(t, invoke(s, "/api/apply", in), 409)
	in.Create.Offline = true
	second, _ := studio(t)
	parsed(t, invoke(second, "/api/apply", in), 409)
	if entries, err := os.ReadDir(s.space.Root); err != nil || len(entries) > 0 || calls.Load() > 0 {
		t.Fatal("preview changed disk")
	}
	responses := make(chan *httptest.ResponseRecorder, 4)
	for range 4 {
		go func() { responses <- invoke(s, "/api/apply", in) }()
	}
	saved := 0
	for range 4 {
		w := <-responses
		if w.Code == 200 && parsed(t, w, 200).Saved {
			saved++
		} else if w.Code != 422 {
			t.Fatalf("race %d", w.Code)
		}
	}
	if saved != 1 || calls.Load() != 1 {
		t.Fatal("expected exactly one creation")
	}
	folder := filepath.Join(s.space.Root, in.Create.Name)
	bytes, err := os.ReadFile(filepath.Join(folder, "hatch.yaml"))
	if err != nil || string(bytes) != plan.Recipe {
		t.Fatal("review and checkout differ")
	}
	env, err := serviceconfig.ReadEnv(filepath.Join(folder, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range plan.Secrets {
		if len(env[item.Key]) < 32 || strings.Contains(plan.Recipe, env[item.Key]) {
			t.Fatal("credential leak")
		}
	}
}

func TestStudioChangedPortReview(t *testing.T) {
	s, _ := studio(t)
	in := newPlan()
	in.Review = parsed(t, invoke(s, "/api/preview", in), 200).Review
	parsed(t, invoke(s, "/api/apply", in), 200)
	s.space.ProjectDir = filepath.Join(s.space.Root, in.Create.Name)
	current, _, e := s.local()
	if e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = ln.Close() })
	port := ln.Addr().(*net.TCPAddr).Port
	if _, e = current.Configure(s.space.ProjectDir, scaffold.SetupOptions{Ports: []string{fmt.Sprintf("api=%d", port)}}); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(s.space.ProjectDir, ".env")
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	_, revision, e := s.local()
	if e != nil {
		t.Fatal(e)
	}
	edit := request{Setup: &settings{Auto: true, Revision: revision, Settings: []string{"level=warn"}}}
	plan := parsed(t, invoke(s, "/api/preview", edit), 200)
	if !slices.Contains(plan.Changes, "APP_SERVER_PORT") {
		t.Fatal("missing busy API port")
	}
	edit.Review = plan.Review
	if e = ln.Close(); e != nil {
		t.Fatal(e)
	}
	parsed(t, invoke(s, "/api/apply", edit), 409)
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("stale review modified a local file")
	}
	edit.Review = parsed(t, invoke(s, "/api/preview", edit), 200).Review
	saved := parsed(t, invoke(s, "/api/apply", edit), 200)
	if !saved.Saved || slices.Contains(saved.Changes, "APP_SERVER_PORT") || !slices.Contains(saved.Changes, "LOGGER_LEVEL") {
		t.Fatal("wrong settings changed after review")
	}
}

func TestStudioLocalSetup(t *testing.T) {
	s, _ := studio(t)
	in := newPlan()
	in.Review = parsed(t, invoke(s, "/api/preview", in), 200).Review
	parsed(t, invoke(s, "/api/apply", in), 200)
	dir := filepath.Join(s.space.Root, in.Create.Name)
	s.space.ProjectDir = dir
	s.space.Local = func(_ string, p scaffold.Project) (scaffold.Project, bool, error) { return p, false, nil }
	path := filepath.Join(dir, ".env")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	vars, err := serviceconfig.ReadEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	catalog := invoke(s, "/api/catalog", nil)
	for _, k := range []string{"SESSION_KEY", "HATCH_API_TOKEN", "PROTOFLOW_OPERATIONS_TOKEN", "PROTOFLOW_OPERATIONS_READ_TOKEN"} {
		if strings.Contains(catalog.Body.String(), vars[k]) {
			t.Fatal("secret in catalog")
		}
	}
	_, revision, e := s.local()
	if e != nil {
		t.Fatal(e)
	}
	edits := request{Setup: &settings{Revision: revision, Settings: []string{"level=warn"}}}
	plan := parsed(t, invoke(s, "/api/preview", edits), 200)
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) || len(plan.Changes) != 1 || plan.Changes[0] != "LOGGER_LEVEL" {
		t.Fatal("bad preview")
	}
	edits.Review = plan.Review
	if err = os.WriteFile(path, append(before, []byte("# external edit\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	parsed(t, invoke(s, "/api/apply", edits), 422)
	_, edits.Setup.Revision, e = s.local()
	if e != nil {
		t.Fatal(e)
	}
	parsed(t, invoke(s, "/api/apply", edits), 409)
	edits.Review = parsed(t, invoke(s, "/api/preview", edits), 200).Review
	reply := parsed(t, invoke(s, "/api/apply", edits), 200)
	after, _ := serviceconfig.ReadEnv(path)
	if !reply.Saved || after["LOGGER_LEVEL"] != "warn" || after["SESSION_KEY"] != vars["SESSION_KEY"] {
		t.Fatal("unexpected file edits")
	}
	parsed(t, invoke(s, "/api/apply", edits), 422)
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	_, edits.Setup.Revision, err = s.local()
	if err != nil {
		t.Fatal(err)
	}
	edits.Review = parsed(t, invoke(s, "/api/preview", edits), 200).Review
	if !parsed(t, invoke(s, "/api/apply", edits), 200).Fresh {
		t.Fatal("missing clone setup")
	}
	after, _ = serviceconfig.ReadEnv(path)
	if after["HATCH_API_TOKEN"] == vars["HATCH_API_TOKEN"] {
		t.Fatal("reused token")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(filepath.Join(dir, ".env.example"), path) == nil {
		if _, _, err = s.local(); err == nil {
			t.Fatal("followed .env symlink")
		}
	}
}

func TestAllStudioStarters(t *testing.T) {
	matrix := presets()
	if len(matrix) != len(scaffold.Starters)+len(scaffold.Scenarios) {
		t.Fatal("catalog is incomplete")
	}
	for name, options := range matrix {
		for _, profile := range []string{"local", "backend", "full", "starter"} {
			d := options[profile]
			d.Name = "test-app"
			p, e := d.project()
			if e != nil {
				t.Fatal(e)
			}
			if e = p.Validate(); e != nil {
				t.Errorf("%s %s: %v", name, profile, e)
			}
		}
	}
}

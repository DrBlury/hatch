//go:build !js || !wasm

// Package studio serves Hatch's local project builder. The CLI supplies the
// install and setup functions used by the terminal so both follow one plan.
package studio

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

//go:embed web/*
var assets embed.FS

// Workspace paths are chosen once by the CLI. No client-supplied path is
// used to select an existing project or the parent of a new directory.
type Workspace struct {
	Root       string
	ProjectDir string
	NoMotion   bool
	Install    func(context.Context, string, string, scaffold.Files, bool) error
	Local      func(string, scaffold.Project) (scaffold.Project, bool, error)
}

type Server struct {
	space Workspace
	host  string
	key   string
	mu    sync.Mutex
}

func New(host string, space Workspace) *Server {
	return &Server{space: space, host: host, key: rand.Text() + rand.Text()}
}

// URL is a private invitation. Fragments never travel in HTTP requests.
func (s *Server) URL() string { return "http://" + s.host + "/#" + s.key }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'none'; base-uri 'none'; object-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	if r.Host != s.host || r.URL.RawQuery != "" || r.URL.RawPath != "" {
		reject(w, 403, "Open the exact address printed by Hatch.")
		return
	}
	switch r.URL.Path {
	case "/", "/studio.css", "/studio.js", "/handoff.js", "/compare.js", "/compare.css", "/hatch.svg",
		"/visuals.js", "/deployment.js", "/onboarding.js", "/onboarding.css", "/blueprint.js", "/api-import.js", "/route-picker.js", "/js-yaml.js":
		s.asset(w, r)
		return
	case "/api/catalog", "/api/preview", "/api/apply", "/api/import", "/api/bundle", "/api/compare":
	default:
		reject(w, 404, "Unknown Studio route.")
		return
	}
	if !s.authorized(r) {
		reject(w, 403, "Session unavailable. Open the full link printed by Hatch in your terminal.")
		return
	}
	if r.URL.Path == "/api/catalog" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			reject(w, 405, "Expected GET.")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		respond(w, http.StatusOK, s.catalog())
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		reject(w, 405, "Expected POST.")
		return
	}
	if r.URL.Path == "/api/compare" {
		s.compare(w, r)
		return
	}
	if r.URL.Path == "/api/import" {
		s.importPlan(w, r)
		return
	}
	if typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || typ != "application/json" {
		reject(w, 415, "Use a JSON request.")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPlan))
	if err != nil {
		reject(w, 413, "This plan is too large. Keep the request under 96 KiB.")
		return
	}
	var input request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if !jsonutil.ValidDocument(data) || dec.Decode(&input) != nil || (input.Create == nil) == (input.Setup == nil) {
		reject(w, 400, "Send one valid service or setup plan.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	if r.URL.Path == "/api/bundle" {
		s.download(w, r, input)
		return
	}
	s.run(w, r, input, r.URL.Path == "/api/apply")
}

func (s *Server) authorized(r *http.Request) bool {
	token := r.Header.Values("X-Hatch-Session")
	origin := r.Header.Values("Origin")
	site := r.Header.Values("Sec-Fetch-Site")
	if len(origin) > 1 || len(origin) == 1 && origin[0] != "http://"+s.host {
		return false
	}
	if len(site) > 1 || len(site) == 1 && site[0] != "same-origin" && site[0] != "none" {
		return false
	}
	return len(token) == 1 && subtle.ConstantTimeCompare([]byte(token[0]), []byte(s.key)) == 1
}
func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD")
		reject(w, 405, "Expected GET.")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	content, err := assets.ReadFile("web/" + name)
	if err != nil {
		reject(w, 404, "Missing asset.")
		return
	}
	typ := map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml"}[filepath.Ext(name)]
	w.Header().Set("Content-Type", typ)
	if r.Method == "GET" {
		_, _ = w.Write(content)
	}
}

func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func reject(w http.ResponseWriter, code int, msg string) {
	respond(w, code, map[string]string{"error": msg})
}

func (s *Server) stamp(v any) string {
	hash := hmac.New(sha256.New, []byte(s.key))
	_ = json.NewEncoder(hash).Encode(v)
	return hex.EncodeToString(hash.Sum(nil))
}

func (s *Server) run(w http.ResponseWriter, r *http.Request, in request, apply bool) {
	plan := &preview{}
	token := in.Review
	in.Review = ""
	var install func() error
	var err error
	if in.Create != nil {
		install, err = s.build(r.Context(), *in.Create, plan)
	} else {
		install, err = s.configure(*in.Setup, plan)
	}
	if err != nil {
		plan.Issue = err.Error()
		respond(w, 422, plan)
		return
	}
	var reviewed any = in
	if in.Setup != nil {
		// Ports are picked on the local machine. A listener might appear
		// or go away while the user is reviewing the list of affected keys.
		reviewed = struct {
			Request request
			Keys    []string
		}{in, plan.Changes}
	}
	digest := s.stamp(reviewed)
	if !apply {
		plan.Review = digest
		respond(w, 200, plan)
		return
	}
	if !hmac.Equal([]byte(token), []byte(digest)) {
		reject(w, 409, "Your plan or available ports changed. Review the changes again before saving.")
		return
	}
	if err := install(); err != nil {
		reject(w, 409, err.Error())
		return
	}
	plan.Saved = true
	respond(w, 200, plan)
}

func (s *Server) catalog() map[string]any {
	recipes := examples.List()
	for i, item := range recipes {
		raw, err := examples.Read(item.ID)
		if err == nil {
			recipes[i].YAML = string(raw)
		}
	}
	data := map[string]any{
		"examples": recipes, "reserved_modules": scaffold.ReservedModules,
		"methods": scaffold.HTTPMethods, "schema_types": scaffold.SchemaTypes,
		"starters": scaffold.Starters, "scenarios": scaffold.Scenarios,
		"profiles": scaffold.Profiles, "transports": serviceconfig.Transports,
		"databases": scaffold.Databases, "kv": scaffold.KeyValues, "tools": scaffold.DeveloperTools,
		"no_motion": s.space.NoMotion, "formats": scaffold.HandlerKinds, "presets": presets(), "folder": filepath.Base(s.space.Root),
	}
	if s.space.ProjectDir != "" {
		p, revision, err := s.local()
		if err == nil {
			var actual scaffold.Project
			var fresh bool
			actual, fresh, err = s.space.Local(s.space.ProjectDir, p)
			if err == nil {
				data["local"] = map[string]any{"name": p.ProjectName, "revision": revision, "fresh": fresh, "auto": actual.Runtime.AutoPorts,
					"operations": p.Operations(), "fields": fields(actual), "transport": p.Transport, "target": p.Target, "scaling": p.Scaling,
					"links": serviceLinks(actual, fresh), "sample": p.SampleMessage(), "request": p.SampleRequest(), "cgo": p.CGO(),
					"dependency_labels": p.DependencyLabels(), "first": p.FirstRequest(),
					"dependencies": p.Dependencies(), "secrets": p.Secrets(), "module": p.Module}
			}
		}
		if err != nil {
			data["local_error"] = "Could not load this checkout. Run hatch validate and check hatch.yaml and .env."
		}
	} else if info, err := os.Lstat(filepath.Join(s.space.Root, "go.mod")); err == nil && info.Mode().IsRegular() {
		// Presence alone is enough. Never scan arbitrary source or read the
		// parent module, private repositories or environment into this session.
		data["existing_module"] = true
	}
	return data
}

// Keep file contents and unkeyed hashes of credentials out of the browser.
// Include permissions since setup can repair an overly permissive .env.
func (s *Server) local() (scaffold.Project, string, error) {
	var zero scaffold.Project
	if s.space.ProjectDir == "" {
		return zero, "", errors.New("start hatch studio in a generated service to edit local settings")
	}
	root, err := os.OpenRoot(s.space.ProjectDir)
	if err != nil {
		return zero, "", err
	}
	defer func() { _ = root.Close() }()
	var p scaffold.Project
	mac := hmac.New(sha256.New, []byte(s.key))
	for _, name := range []string{scaffold.Manifest, ".env.example", ".env"} {
		st, e := root.Lstat(name)
		if e != nil && name == ".env" && errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
			return zero, "", errors.New("check project files and their permissions")
		}
		b, e := root.ReadFile(name)
		if e != nil {
			return zero, "", e
		}
		_ = json.NewEncoder(mac).Encode([]any{name, st.Mode(), b})
		if name == scaffold.Manifest {
			p, e = scaffold.DecodeProject(b)
			if e != nil || p.Validate() != nil {
				return zero, "", errors.New("check hatch.yaml before starting Studio")
			}
		}
	}
	return p, hex.EncodeToString(mac.Sum(nil)), nil
}

package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestSetupAndProfileReplay(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const secretFlag = "SESSION_KEY,WEBHOOK_SECRET"
	plans := runCLI(t, "profiles", "--json")
	if !json.Valid([]byte(plans)) || !strings.Contains(plans, "backend") {
		t.Fatal("missing backend profile")
	}
	created := runCLI(t, "init", "first", "--profile", "backend", "--secret", secretFlag, "--skip-tidy", "--set", "nats-stream=SALES,retries=4", "--port", "api=8181")
	runCLI(t, "init", "copy", "--from", filepath.Join("first", "hatch.yaml"), "--skip-tidy")
	orig, copyEnv := testEnv(t, "first/.env"), testEnv(t, "copy/.env")
	t.Chdir("first")
	recipe, err := os.ReadFile(scaffold.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	p, err := scaffold.LoadProject(scaffold.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	example := testEnv(t, ".env.example")
	if !p.Bearer() || !p.Runtime.AutoPorts || copyEnv["APP_SERVER_PORT"] != "8181" || copyEnv["NATS_STREAM_NAME"] != "SALES" || orig["COMPOSE_PROJECT_NAME"] == copyEnv["COMPOSE_PROJECT_NAME"] {
		t.Fatal("recipe did not recreate choices with an isolated namespace")
	}
	reports := created + string(recipe)
	for _, cmd := range [][]string{{"secrets", "list", "--json"}, {"config", "--json"}, {"secrets", "--json"}} {
		result := runCLI(t, cmd...)
		if !json.Valid([]byte(result)) {
			t.Fatalf("invalid JSON from %v", cmd)
		}
		reports += result
	}
	for _, s := range p.Secrets() {
		v := orig[s.Key]
		if len(v) != 64 || v == copyEnv[s.Key] || example[s.Key] != "" || !strings.Contains(reports, s.Key) || strings.Contains(reports, v) {
			t.Fatalf("bad setup or reporting for %s", s.Key)
		}
	}
	if out := runCLI(t, "setup", "--port", "api=8164", "--set", "level=debug", "--dry-run"); !strings.Contains(out, "APP_SERVER_PORT") || !strings.Contains(out, "LOGGER_LEVEL") {
		t.Fatal("missing change plan")
	}
	runCLI(t, "secrets", "rotate", "HATCH_API_TOKEN", "SESSION_KEY", "--dry-run")
	if !maps.Equal(testEnv(t, ".env"), orig) {
		t.Fatal("preview edited environment")
	}
	runCLI(t, "setup", "--port", "api=8164", "--set", "level=debug", "--auto-ports")
	runCLI(t, "secrets", "rotate", "HATCH_API_TOKEN", "SESSION_KEY")
	local := testEnv(t, ".env")
	if local["APP_SERVER_PORT"] != "8164" || local["LOGGER_LEVEL"] != "debug" || local["HATCH_API_TOKEN"] == orig["HATCH_API_TOKEN"] || local["SESSION_KEY"] == orig["SESSION_KEY"] || local["WEBHOOK_SECRET"] != orig["WEBHOOK_SECRET"] {
		t.Fatal("local edits incomplete")
	}
	t.Setenv("LOGGER_LEVEL", "error")
	edit, fresh, err := setupProject(".", p)
	if err != nil || fresh || edit.Port("api") != 8164 || edit.Setting("level") != "debug" {
		t.Fatalf("interactive editor did not read file settings: %v", err)
	}
	if now, e := os.ReadFile(scaffold.Manifest); e != nil || string(recipe) != string(now) {
		t.Fatal("modified shared defaults")
	}
	for _, args := range [][]string{{"setup", "-i", "--set", "level=warn"}, {"setup", "-i", "--auto-ports"}, {"secrets", "rotate", "HATCH_DB_PASSWORD"}, {"secrets", "rotate", "SESSION_KEY", "UNKNOWN_KEY"}, {"setup", "--port", "unknown=7000"}, {"setup", "--set", "retries=invalid"}, {"setup", "--set", "nats-stream=wrong.name"}} {
		if _, err := execute(t, args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if !maps.Equal(local, testEnv(t, ".env")) {
		t.Fatal("failed requests changed disk state")
	}
	if err = os.Remove(".env"); err != nil {
		t.Fatal(err)
	}
	if _, fresh, err = setupProject(".", p); err != nil || !fresh {
		t.Fatalf("missing file: %v", err)
	}
	runCLI(t, "setup")
	clone := testEnv(t, ".env")
	if clone["APP_SERVER_PORT"] != "8181" || clone["HATCH_API_TOKEN"] == local["HATCH_API_TOKEN"] || clone["HATCH_DB_PASSWORD"] == local["HATCH_DB_PASSWORD"] {
		t.Fatal("bootstrap failed")
	}
}

func TestRequestAndReadiness(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "local", "--profile", "local", "--skip-tidy", "--with-metrics=false", "--with-webui=false")
	t.Chdir("local")
	token := testEnv(t, ".env")["HATCH_API_TOKEN"]
	var calls, redirects atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirects.Add(1) }))
	defer target.Close()
	var ready atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/readyz":
			if r.Header.Get("Authorization") != "" {
				t.Error("probe sent a bearer token")
			}
			if !ready.Load() {
				_, _ = io.WriteString(w, `{"status":"warming"}`)
				return
			}
			_, _ = io.WriteString(w, `{"status":"ready"}`)
		case "/redirect":
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
		case "/orders":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"quantity":1}` || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("If-Match") != `"v2"` || r.Method != "PUT" || r.URL.Query().Get("q") != "two words" {
				t.Error("invalid request")
			}
			w.Header().Set("ETag", `"v3"`)
			w.Header().Set("Authorization", "Bearer "+token)
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer api.Close()
	t.Setenv("HTTP_PROXY", target.URL)
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(api.URL, "http://127.0.0.1:"))
	resp := runCLI(t, "request", "put", "/orders?q=two+words", "-d", `{"quantity":1}`, "--if-match", `"v2"`, "-i")
	if !strings.Contains(resp, `ETag: "v3"`) || !strings.Contains(resp, `"ok": true`) || strings.Contains(resp, token) {
		t.Fatal("bad or unsafe response output")
	}
	if _, err := execute(t, "request", "/redirect"); err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatal("redirect accepted")
	}
	for _, bad := range []string{"//host", "/%2Fhost", "/\\host", "http://host", "example.invalid", "/%"} {
		if _, err := execute(t, "request", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if calls.Load() != 2 || redirects.Load() != 0 {
		t.Fatal("unexpected request destination")
	}
	out, err := execute(t, "status", "--json")
	if err == nil || !json.Valid([]byte(out)) || !strings.Contains(out, "unexpected readiness response") {
		t.Fatalf("accepted unready service: %v %s", err, out)
	}
	ready.Store(true)
	var checks []liveCheck
	out = runCLI(t, "status", "--wait", "1s", "--json")
	if err = json.Unmarshal([]byte(out), &checks); err != nil || len(checks) != 1 || !checks[0].OK {
		t.Fatal("expected a ready service")
	}
}

func TestComposeOutputKeepsOnlyRedactedTail(t *testing.T) {
	dir := t.TempDir()
	p := scaffold.Project{Runtime: scaffold.Runtime{Auth: "bearer"}}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("HATCH_API_TOKEN=filetoken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HATCH_API_TOKEN", "shelltoken")
	var tail composeTail
	_, _ = fmt.Fprint(&tail, "head"+strings.Repeat("x", tailLimit*2))
	_, _ = fmt.Fprint(&tail, "\nfiletoken shelltoken \x1b[31m done")
	s := composeOutput(dir, p, tail)
	if strings.Contains(s, "token") || strings.ContainsAny(s, "\x1b") || strings.Contains(s, "head") || !strings.Contains(s, "done") || len(tail) != tailLimit {
		t.Fatal("redaction or truncation failed")
	}
}

func TestBrowserAndPoisonQueueSettings(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "ui", "--profile", "local", "--skip-tidy", "--set", "cors=http://localhost:5173 https://app.example.org,poison-queue=orders.failed")
	t.Chdir("ui")
	v := testEnv(t, ".env")
	if v["APP_SERVER_CORS_ORIGINS"] != "http://localhost:5173 https://app.example.org" || v["POISON_QUEUE"] != "orders.failed" {
		t.Error("missing settings")
	}
	for _, bad := range []string{"cors=https://user:pass@example.org", "cors=*", "poison-queue=invalid..topic", "poison-queue=\nBAD=1"} {
		if msg, err := execute(t, "setup", "--set", bad); err == nil || strings.Contains(msg+err.Error(), "pass@") {
			t.Fatal("missing or unsafe configuration error")
		}
	}
	runCLI(t, "setup", "--set", "cors=off,poison-queue=off")
	c, err := effectiveConfig(".env", false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Value("APP_SERVER_CORS_ORIGINS", "absent") != "" || c.Protoflow.PoisonQueue != "" {
		t.Error("unable to disable settings")
	}
}

func TestRejectMultilineFlagsBeforeWriting(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"--secret", "API_KEY\nOTHER_SECRET"}, {"--secret", "SESSION_KEY=do-not-echo"}, {"--secret", "SESSION_KEY,\"do-not-echo"}, {"--set", "level=info\nDO_NOT_CHANGE=1"}, {"--port", "api=8181\r\ndb=5544"}, {"--tools", "grafana\nmailpit"}} {
		out, err := execute(t, "init", "reject", "--profile", "backend", "--skip-tidy", args[0], args[1])
		if err == nil || strings.Contains(out+err.Error(), "do-not-echo") {
			t.Errorf("missing or unsafe error on %s", args[0])
		}
		if _, e := os.Stat("reject"); !os.IsNotExist(e) {
			t.Fatal("wrote invalid project")
		}
	}
}

func TestConfigLinksFollowNativeBindFamilies(t *testing.T) {
	t.Chdir(t.TempDir())
	// Simulate a system without containers so even an existing Compose project
	// cannot redirect this offline configuration check to IPv4.
	t.Setenv("PATH", t.TempDir())
	out := runCLI(t, "init", "v6demo", "--profile", "local", "--skip-tidy", "--port", "api=52495,dashboard=52496,metrics=52497", "--set", "bind=::1,metrics-bind=0.0.0.0")
	t.Chdir("v6demo")
	for _, result := range []string{out, runCLI(t, "config", "--json")} {
		for _, want := range []string{"http://[::1]:52495/info/openapi.html", "http://[::1]:52496/", "http://127.0.0.1:52497/metrics"} {
			if !strings.Contains(result, want) {
				t.Errorf("missing %s", want)
			}
		}
	}
}

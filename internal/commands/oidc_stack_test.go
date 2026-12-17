package commands

import (
	"context"
	"crypto/rand"
	gosql "database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/dbplan"
	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
)

// Build a custom service rather than relying on a bundled example. The API
// never consumes the deliveries, so a replay remains observable after restart.
func TestClusterOIDCStack(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" || !postgresStackSelected() {
		t.Skip("set HATCH_TEST_STORES=postgres on Linux or macOS with Docker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	t.Chdir(t.TempDir())
	t.Setenv("GOWORK", "off")
	runCLI(t, "init", "packing", "--target", "kubernetes", "--template", "minimal", "--with-api", "--operations", "replay", "--skip-tidy")
	t.Chdir("packing")
	runCLI(t, "api", "add-resource", "Batch", "--path", "/batches", "--properties", "ref:string:required:nonblank", "--publish", "packing.batch")
	runCLI(t, "add", "Record", "--type", "json", "--consume", "packing.batch")
	runCLI(t, "add", "Label", "--type", "json", "--consume", "packing.label")
	if err := gomodule.Tidy(ctx, "."); err != nil {
		t.Fatal(err)
	}
	binary := buildGeneratedService(t)
	env := testEnv(t, ".env")
	db, sql := operatorDatabase(t, ctx)
	// Only the migration phase uses the database owner. The actual generated
	// console gets exactly the printed service grants, including the row lock
	// used to reap expired sign-in challenges.
	owner, err := gosql.Open("postgres", "postgres://hatch:"+env["HATCH_DB_PASSWORD"]+"@"+db+"/hatch?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := owner.Close(); err != nil {
			t.Error("close the migration owner connection")
		}
	}()
	if err = dbplan.Ensure(ctx, owner, dbplan.Profile{Service: "packing"}, false); err != nil {
		t.Fatal(err)
	}
	runtimeSecret := rand.Text()
	if _, err = owner.ExecContext(ctx, "CREATE ROLE packing_app LOGIN PASSWORD '"+runtimeSecret+"'"); err != nil {
		t.Fatal("create test account")
	}
	sql(runCLI(t, "cluster", "grants", "--role", "packing_app", "--oidc"))
	if sql("SELECT has_table_privilege('packing_app','protoflow.operations_sessions','UPDATE') OR has_schema_privilege('packing_app','public','CREATE')") != "f" {
		t.Fatal("unexpected broad runtime grant")
	}
	ports := ports(t)
	login := testOperatorLogin(t, ports[1], "packing", "replay", "packing.batch")
	start := func() *exec.Cmd {
		proc := exec.CommandContext(ctx, binary)
		proc.Env = []string{scenarioRaceOptions, "HATCH_ROLE=api", "APP_BIND_HOST=127.0.0.1", "HATCH_REQUIRE_SCHEMA=1", "DATABASE_URL=postgres://packing_app:" + runtimeSecret + "@" + db + "/hatch?sslmode=disable"}
		for i, key := range []string{"APP_SERVER_PORT", "WEBUI_PORT", "METRICS_PORT"} {
			proc.Env = append(proc.Env, key+"="+strconv.Itoa(ports[i]))
		}
		proc.Env = append(proc.Env, login.Env...)
		if err := proc.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if proc.ProcessState == nil {
				_ = proc.Process.Kill()
				_ = proc.Wait()
			}
			if proc.ProcessState.ExitCode() == 66 {
				t.Error("service reported a race")
			}
		})
		api := &localAPI{address: scaffold.LoopbackAddress("127.0.0.1", ports[0]), client: http.Client{Timeout: 4 * time.Second}}
		awaitReadiness(t, api, 200)
		if _, err := api.expect(ctx, "GET", "/batches", "", "", 401); err != nil {
			t.Fatalf("missing business API auth: %v", err)
		}
		return proc
	}
	first := start()
	sql(`INSERT INTO protoflow.dead_letter_queue(uuid,original_topic,payload,metadata,error_message)
 VALUES ('packed-1','packing.batch','private-payload','{}','private-diagnostic'),
 ('private-label','packing.label','private-payload','{}','private-diagnostic')`)
	client := operatorBrowser{operatorTestLogin: login}
	client.signIn(t, env[traceOperator])
	revision := client.replay(t)
	if first.Process.Kill() != nil || first.Wait() == nil {
		t.Fatal("API did not stop")
	}
	start()
	data := client.call(t, "GET", "/api/audit", "", "", 200)
	if !strings.Contains(data, revision) || !strings.Contains(data, `"result":"replayed"`) || !strings.Contains(data, `"actor":"hatch-riley"`) {
		t.Fatal("audit evidence did not survive API replacement")
	}
	if got := sql(`SELECT (SELECT COUNT(*) FROM protoflow.operations_audit WHERE actor='hatch-riley' AND result='replayed'),
 (SELECT COUNT(*) FROM protoflow.messages WHERE uuid='packed-1'),
 (SELECT COUNT(*) FROM protoflow.dead_letter_queue WHERE uuid='private-label')`); got != "1|1|1" {
		t.Fatal("expected one replay, one decision and an untouched private label")
	}
	client.call(t, "POST", "/api/auth/logout", "", "", 204)
	client.call(t, "GET", "/api/events", "", "", 401)
}

func operatorDatabase(t *testing.T, ctx context.Context) (string, func(string) string) {
	t.Helper()
	project := "hatch-operators-" + strings.ToLower(rand.Text())
	docker := func(ctx context.Context, args ...string) (string, error) {
		c := exec.CommandContext(ctx, "docker", append([]string{"compose", "-p", project}, args...)...)
		c.Env = append(os.Environ(), "HATCH_DB_PORT=0")
		if args[0] == "up" {
			// Include pull diagnostics so withPullRetry can classify a
			// transient registry failure. Keep the output out of logs.
			out, err := c.CombinedOutput()
			return string(out), err
		}
		out, err := c.Output()
		return strings.TrimSpace(string(out)), err
	}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 90*time.Second)
		defer stop()
		if _, err := docker(clean, "down", "--volumes", "--timeout", "10"); err != nil {
			t.Errorf("cleanup %s: %v", project, err)
		}
	})
	if _, err := withPullRetry(ctx, "up", func() (string, error) {
		return docker(ctx, "up", "--wait", "-d", "--wait-timeout", "120", "database")
	}); err != nil {
		t.Fatal("private database startup:", err)
	}
	host, err := docker(ctx, "port", "database", "5432")
	if err != nil || !strings.HasPrefix(host, "127.0.0.1:") {
		t.Fatalf("local database port: %v", err)
	}
	return host, func(query string) string {
		t.Helper()
		value, err := docker(ctx, "exec", "-T", "database", "psql", "-X", "-v", "ON_ERROR_STOP=1", "-Atq", "-U", "hatch", "-d", "hatch", "-c", query)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

type operatorBrowser struct {
	*operatorTestLogin
	binding string
}

func (c *operatorBrowser) call(t *testing.T, method, path, reason, bearer string, want int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, c.Origin+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Protoflow-Session", "1")
	req.Header.Set("Origin", c.Origin)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if c.binding != "" {
		req.Header.Set("X-Protoflow-Binding", c.binding)
	}
	if reason != "" {
		req.Header.Set("X-Protoflow-Reason", reason)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := c.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != want {
		t.Fatalf("%s %s returned HTTP %d instead of %d", method, path, res.StatusCode, want)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, secret := range []string{"packing.label", "private-", c.Secret} {
		if strings.Contains(body, secret) {
			t.Fatal("operator saw private content")
		}
	}
	if bind := res.Header.Get("X-Protoflow-Binding"); bind != "" {
		if c.binding != "" && c.binding != bind {
			t.Fatal("lost the original login")
		}
		c.binding = bind
	}
	return body
}

func (c *operatorBrowser) signIn(t *testing.T, oldToken string) {
	t.Helper()
	if oldToken == "" {
		t.Fatal("expected a local development token")
	}
	c.call(t, "GET", "/api/events", "", oldToken, 401)
	raw := c.call(t, "POST", "/api/auth/start", "", "", 200)
	var redirect struct{ URL string }
	if json.Unmarshal([]byte(raw), &redirect) != nil || !strings.HasPrefix(redirect.URL, c.Issuer+"/authorize?") {
		t.Fatal("unexpected authorization URL")
	}
	res, err := c.Client.Get(redirect.URL)
	if err != nil {
		t.Fatal("issuer or callback error")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 || res.Request.URL.Fragment != "stream" {
		t.Fatal("sign-in failed")
	}
	info := c.call(t, "GET", "/api/events", "", "", 200)
	for _, part := range []string{`"service":"packing"`, `"actor":"hatch-riley"`, `"replay_topics":["packing.batch"]`} {
		if !strings.Contains(info, part) {
			t.Fatal("unexpected operations role")
		}
	}
	if c.binding == "" {
		t.Fatal("missing review binding")
	}
	c.call(t, "GET", "/api/dlq?topic=packing.label", "", "", 404)
}

func (c *operatorBrowser) replay(t *testing.T) string {
	t.Helper()
	rows := c.call(t, "GET", "/api/dlq?topic=packing.batch", "", "", 200)
	var page struct {
		Items []struct{ ID, Revision string }
	}
	if json.Unmarshal([]byte(rows), &page) != nil || len(page.Items) != 1 || len(page.Items[0].Revision) != 64 {
		t.Fatal("expected one reviewable delivery")
	}
	row := page.Items[0]
	path := fmt.Sprintf("/api/dlq/%s/replay?topic=packing.batch&revision=%s", row.ID, row.Revision)
	c.call(t, "POST", path, "fault-fixed", "", 200)
	return row.Revision
}

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func testEnv(t *testing.T, name string) map[string]string {
	t.Helper()
	v, err := serviceconfig.ReadEnv(name)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Exercise the public one-command onboarding path including the generated
// password files, authenticated client and restart of a persistent installation.
func TestBackendProfile(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_COMPOSE")
	if testing.Short() || selected != "all" && !slices.Contains(strings.Split(selected, ","), "nats-jetstream") {
		t.Skip("set HATCH_TEST_COMPOSE=all or nats-jetstream")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	// Building the image leaves time for another project to bind the same
	// defaults. Keep the ports stable across restarts without sharing them
	// with a concurrent browser test or inheriting a developer's overrides.
	for _, key := range []string{"COMPOSE_PROJECT_NAME", "APP_SERVER_PORT", "WEBUI_PORT", "METRICS_PORT", "HATCH_NATS_PORT", "HATCH_DB_PORT", "HATCH_KV_PORT"} {
		if _, ok := os.LookupEnv(key); ok {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	numbers := loopbackPorts(t, 6)
	bindings := fmt.Sprintf("api=%d,dashboard=%d,metrics=%d,broker=%d,db=%d,kv=%d",
		numbers[0], numbers[1], numbers[2], numbers[3], numbers[4], numbers[5])
	service := filepath.Join(dir, "storefront")
	t.Cleanup(func() {
		v, err := serviceconfig.ReadEnv(filepath.Join(service, ".env"))
		if err != nil {
			return
		}
		id := v["COMPOSE_PROJECT_NAME"]
		if !strings.HasPrefix(id, "hatch-storefront-") {
			t.Errorf("unexpected project ID, skipping cleanup")
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		proc := exec.CommandContext(ctx, "docker", "compose", "-p", id, "down", "--volumes", "--rmi", "local", "--timeout", "10")
		proc.Dir = service
		if err := proc.Run(); err != nil {
			t.Errorf("clean up %s: %v", id, err)
		}
	})
	created := runCLI(t, "init", "storefront", "--profile", "backend", "--port", bindings, "--secret", "SESSION_KEY", "--with-kv-api", "--set", "nats-stream=SALES,nats-group=receipts,nats-ack-wait=45s,nats-max-deliver=7",
		"--set", "bind=::1,metrics-bind=::1,cors=http://localhost:5173 http://127.0.0.1:5173", "--up")
	t.Chdir(service)
	p, err := scaffold.LoadProject(scaffold.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	before := testEnv(t, ".env")
	assertHidden := func(v map[string]string, output string) {
		t.Helper()
		for _, s := range p.Secrets() {
			if len(v[s.Key]) < 32 || strings.Contains(output, v[s.Key]) {
				t.Fatalf("missing or exposed %s", s.Key)
			}
		}
	}
	checkLogs := func(environments ...map[string]string) {
		t.Helper()
		logs, err := exec.CommandContext(t.Context(), "docker", "compose", "logs", "--no-color").CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		for _, values := range environments {
			assertHidden(values, string(logs))
		}
	}
	assertHidden(before, created)
	runCLI(t, "status", "--wait", "1m")
	api := "http://127.0.0.1:" + before["APP_SERVER_PORT"]
	client := http.Client{Timeout: 10 * time.Second}
	status := func(path, token string, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, api+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(io.Discard, res.Body)
		if res.StatusCode != want {
			t.Fatalf("GET %s returned %d, want %d", path, res.StatusCode, want)
		}
	}
	status("/orders/missing", "", 401)
	status("/info/openapi.html", "", 200)
	status("/info/asyncapi.html", "", 200)
	status("/info/asyncapi.json", "", 200)
	status("/readyz", "", 200)
	var smoke smokeReport
	report := runCLI(t, "smoke", "--json")
	assertHidden(before, report)
	if err := json.Unmarshal([]byte(report), &smoke); err != nil || !smoke.OK || smoke.TotalCents != 3897 || smoke.RequestID == "" || smoke.Receipt == "" {
		t.Fatal("backend smoke test failed")
	}
	// Keep the API process running throughout a temporary broker outage.
	// The local client should decline before submitting, and direct callers
	// should never be given an accepted order ID for a failed publication.
	local, err := projectAPI(t.Context(), service, p)
	if err != nil {
		t.Fatal(err)
	}
	broker := func(action string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		if err := exec.CommandContext(ctx, "docker", "compose", "-p", before["COMPOSE_PROJECT_NAME"], action, "broker").Run(); err != nil {
			t.Fatalf("%s broker: %v", action, err)
		}
	}
	broker("stop")
	assertBrokerOffline(t, local)
	output, failure := execute(t, "status", "--json")
	assertHidden(before, output)
	var checks []liveCheck
	if failure == nil || json.Unmarshal([]byte(output), &checks) != nil {
		t.Fatal("expected failed JSON status for offline broker")
	}
	var apiDown, brokerDown bool
	for _, c := range checks {
		switch c.Name {
		case "api":
			apiDown = !c.OK && c.Result == "HTTP 503"
		case "broker":
			brokerDown = !c.OK
		}
	}
	if !apiDown || !brokerDown {
		t.Fatal("status must flag the broker and API readiness")
	}
	output, failure = execute(t, "smoke", "--json", "--timeout", "10s")
	assertHidden(before, output)
	var refused smokeReport
	if failure == nil || json.Unmarshal([]byte(output), &refused) != nil || refused.OK || refused.RequestID != "" || refused.Receipt != "" || !strings.Contains(refused.Error, "/readyz returned HTTP 503") {
		t.Fatal("smoke should stop at the failed readiness check")
	}
	broker("start")
	runCLI(t, "status", "--wait", "1m")
	runCLI(t, "contracts", "--live")
	var resumed smokeReport
	output = runCLI(t, "smoke", "--json")
	assertHidden(before, output)
	if json.Unmarshal([]byte(output), &resumed) != nil || !resumed.OK || resumed.TotalCents != 3897 || resumed.RequestID == smoke.RequestID || resumed.Receipt == smoke.Receipt {
		t.Fatal("expected a fresh, correlated receipt after JetStream reconnect")
	}
	checkSaved := func(env map[string]string) {
		t.Helper()
		output := runCLI(t, "receipt", smoke.Receipt, "--request-id", smoke.RequestID)
		assertHidden(env, output)
		var saved struct {
			Total int `json:"total_cents"`
		}
		if json.Unmarshal([]byte(output), &saved) != nil || saved.Total != 3897 {
			t.Fatal("the previous receipt was not preserved")
		}
	}
	checkSaved(before)
	var accepted struct{ Location string }
	out := runCLI(t, "request", "POST", "/orders", "-d", `{"sku":"clay","quantity":3,"unit_price_cents":1299}`)
	if json.Unmarshal([]byte(out), &accepted) != nil || !strings.HasPrefix(accepted.Location, "/orders/") {
		t.Fatal("order not accepted")
	}
	receipt := func() {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			s, err := execute(t, "request", accepted.Location)
			var v struct {
				State string
				Total int `json:"total_cents"`
			}
			if err == nil && json.Unmarshal([]byte(s), &v) == nil && v.State == "priced" && v.Total == 3897 {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatal("missing priced receipt")
	}
	receipt()
	checkLogs(before)
	runCLI(t, "down")
	oldToken := before["HATCH_API_TOKEN"]
	assertHidden(before, runCLI(t, "secrets", "rotate", "HATCH_API_TOKEN", "SESSION_KEY"))
	after := testEnv(t, ".env")
	for k, v := range before {
		if (v != after[k]) != (k == "HATCH_API_TOKEN" || k == "SESSION_KEY") {
			t.Fatalf("unexpected rotation result for %s", k)
		}
	}
	raw, err := os.ReadFile(".env")
	if err != nil {
		t.Fatal(err)
	}
	// Exercise NATS configuration quoting with a number-like password.
	password := "2e" + strings.Repeat("12", 31)
	raw = []byte(strings.Replace(string(raw), "HATCH_BROKER_PASSWORD="+before["HATCH_BROKER_PASSWORD"], "HATCH_BROKER_PASSWORD="+password, 1))
	if err = os.WriteFile(".env", raw, 0600); err != nil {
		t.Fatal(err)
	}
	after = testEnv(t, ".env")
	if after["HATCH_BROKER_PASSWORD"] != password {
		t.Fatal("test password substitution failed")
	}
	assertHidden(after, runCLI(t, "up"))
	runCLI(t, "status", "--wait", "1m")
	status(accepted.Location, oldToken, 401)
	status(accepted.Location, after["HATCH_API_TOKEN"], 200)
	checkSaved(after)
	receipt()
	checkLogs(before, after)
}

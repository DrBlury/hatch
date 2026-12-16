package commands

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
)

// Keep the service binary, credentials and all listeners local to the test.
// The API request ID must reach both physical outputs in the running router.
func TestTraceGeneratedService(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a generated Protoflow service")
	}
	t.Setenv("GOWORK", "off")
	t.Chdir(t.TempDir())
	runCLI(t, "init", "flow", "--template", "minimal", "--with-api", "--with-probes", "--operations", "read", "--skip-tidy")
	t.Chdir("flow")
	runCLI(t, "api", "add-endpoint", "Checkout", "--method", "post", "--path", "/orders", "--request-body", "--publish", "orders.web")
	runCLI(t, "add", "Route", "-t", "json", "-c", "orders.web,orders.shop", "-p", "stock.reserve,audit.orders")
	runCLI(t, "add", "Observe", "-t", "json", "-c", "stock.reserve,audit.orders")
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Minute)
	defer stop()
	if err := gomodule.Tidy(ctx, "."); err != nil {
		t.Fatal(err)
	}
	local := testEnv(t, ".env")
	token := local[traceReader]
	if token == "" {
		t.Fatal("no generated dashboard credential")
	}
	t.Setenv(traceReader, token)
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	t.Setenv("WEBUI_ENABLED", "true")
	selected := ports(t)
	proc := exec.CommandContext(ctx, buildGeneratedService(t))
	proc.Env = []string{scenarioRaceOptions, "APP_BIND_HOST=127.0.0.1"}
	for i, key := range []string{"APP_SERVER_PORT", "WEBUI_PORT", "METRICS_PORT"} {
		port := strconv.Itoa(selected[i])
		t.Setenv(key, port)
		proc.Env = append(proc.Env, key+"="+port)
	}
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		_ = proc.Wait()
		if proc.ProcessState.ExitCode() == 66 {
			t.Error("generated service exited with a race detector failure")
		}
	}()
	api := &localAPI{address: scaffold.LoopbackAddress("127.0.0.1", selected[0]), client: http.Client{
		Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
	}}
	awaitReadiness(t, api, http.StatusOK)
	reply, err := api.expect(ctx, "POST", "/orders", `{"id":"private-order"}`, "", http.StatusAccepted)
	if err != nil {
		t.Fatal(err)
	}
	id, err := api.writeID(reply)
	if err != nil || strings.Contains(id, token) {
		t.Fatal("expected a safe request ID")
	}
	raw := runCLI(t, "trace", id, "--follow", "--timeout", "1500ms", "--json")
	var snapshot traceSnapshot
	if strings.Contains(raw, "private-order") || strings.Contains(raw, token) || json.Unmarshal([]byte(raw), &snapshot) != nil {
		t.Fatal("unexpected dashboard export")
	}
	want := map[string]bool{}
	for _, topic := range []string{"orders.web", "stock.reserve", "audit.orders"} {
		want["published:"+topic], want["processed:"+topic] = true, true
	}
	for _, e := range snapshot.Items {
		key := e.Kind + ":" + e.Topic
		if !want[key] || e.CorrelationID != id || e.MessageID == "" {
			t.Fatal("unexpected or unrelated trace event")
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Fatalf("missing recorded events: %v", want)
	}
}

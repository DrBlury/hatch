package commands

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestRegistryDisconnect(t *testing.T) {
	const reset = `failed to resolve reference "docker.io/apache/kafka:3.9.1": failed to fetch oauth token: Post "https://auth.docker.io/token": read: connection reset by peer`
	for _, tc := range []struct {
		action, out string
		want        int
	}{
		{"up", reset, 2},
		{"deps", strings.Replace(reset, "connection reset by peer", "TLS handshake timeout", 1), 2},
		{"up", strings.Replace(reset, "connection reset by peer", "i/o timeout", 1), 2},
		{"logs", reset, 1},
		{"up", "denied: access forbidden\n" + reset, 1},
		{"down", reset, 1},
		{"up", "service failed to start, connection reset by peer", 1},
		{"up", "failed to resolve reference docker.io/example: denied", 1},
		{"up", "failed to resolve reference docker.io/example: denied\nservice: i/o timeout", 1},
		{"up", "failed to resolve reference local/service: i/o timeout", 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			attempts := 0
			failed := errors.New("pull")
			out, err := withPullRetry(t.Context(), tc.action, func() (string, error) {
				attempts++
				return tc.out, failed
			})
			if !errors.Is(err, failed) || out != tc.out || attempts != tc.want {
				t.Errorf("%s %q attempted %d times, wanted %d: %v", tc.action, tc.out, attempts, tc.want, err)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		count := 0
		value, err := withPullRetry(t.Context(), "up", func() (string, error) {
			count++
			if count == 1 {
				return reset, errors.New("reset")
			}
			return "ready", nil
		})
		if value != "ready" || err != nil || count != 2 {
			t.Fatal("the second pull should succeed")
		}
		ctx, cancel := context.WithCancel(t.Context())
		count = 0
		_, err = withPullRetry(ctx, "up", func() (string, error) {
			count++
			cancel()
			return reset, errors.New("reset")
		})
		if count != 1 || !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled pull retried")
		}
	})
}

// Opt in because these tests download images, build a Go binary in Docker and
// run real brokers. Each project gets its own network, image and volumes.
func TestComposeStacks(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_COMPOSE")
	if selected == "" || testing.Short() {
		t.Skip("set HATCH_TEST_COMPOSE=all or a comma-separated transport list")
	}
	values := strings.Split(selected, ",")
	if selected == "all" {
		values = serviceconfig.Transports
	}
	for _, transport := range values {
		if !slices.Contains(serviceconfig.Transports, transport) {
			t.Fatalf("unknown transport %q", transport)
		}
		t.Run(transport, func(t *testing.T) { checkStack(t, transport, "", "", false) })
	}
}

func checkStack(t *testing.T, transport, db, kv string, tools bool) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	flags := []string{"init", "shop", "--template", "orders", "--with-simulator", "--transport", transport}
	if db != "" {
		flags = append(flags, "--database", db, "--kv", kv, "--with-kv-api")
	}
	if tools {
		flags = append(flags, "--tools", "mailpit,s3,adminer,redis-commander,jaeger,grafana")
	}
	runCLI(t, flags...)
	project := "hatch-test-" + strings.ToLower(rand.Text())
	selected := ports(t)
	env := os.Environ()
	for i, name := range []string{"APP_SERVER_PORT", "WEBUI_PORT", "METRICS_PORT"} {
		env = append(env, name+"="+strconv.Itoa(selected[i]))
	}
	for _, key := range []string{"NATS", "AMQP", "KAFKA", "POSTGRES", "MOTO", "HTTP", "MONGO", "DB", "KV", "SMTP", "MAILPIT", "S3", "S3_CONSOLE", "ADMINER", "REDIS_COMMANDER", "JAEGER", "OTLP", "PROMETHEUS", "GRAFANA"} {
		env = append(env, "HATCH_"+key+"_PORT=0")
	}
	// Kafka advertises the host listener even when the service uses its
	// internal listener, so that one port must be concrete.
	if transport == "kafka" {
		env = append(env, fmt.Sprintf("HATCH_KAFKA_PORT=%d", ports(t)[0]))
	}
	opts := []string{"compose", "-p", project}
	legacyMongo := transport == "sqlite" && db == ""
	if legacyMongo || db != "" {
		t.Chdir("shop")
		addCatalog(t)
		t.Chdir(dir)
	}
	if legacyMongo {
		opts = append(opts, "--profile", "mongo")
		env = append(env, "HATCH_COMPOSE_MONGO_URL=mongodb://mongo:27017")
	}
	docker := func(ctx context.Context, args ...string) (string, error) {
		c := exec.CommandContext(ctx, "docker", append(slices.Clone(opts), args...)...)
		c.Env = env
		c.Dir = filepath.Join(dir, "shop")
		out, err := c.CombinedOutput()
		return string(out), err
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := withPullRetry(t.Context(), args[0], func() (string, error) {
			return docker(t.Context(), args...)
		})
		if err != nil {
			t.Fatalf("docker compose %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if t.Failed() {
			logs, _ := docker(ctx, "logs", "--tail", "30")
			t.Log(logs)
		}
		if out, err := docker(ctx, "down", "--volumes", "--rmi", "local", "--timeout", "10"); err != nil {
			t.Errorf("clean up %s: %v %s", project, err, out)
		}
	})
	run("config", "--quiet")
	if legacyMongo {
		run("up", "-d", "--wait", "mongo")
	}
	run("up", "--build", "-d", "--wait", "--wait-timeout", "120")
	client := &http.Client{Timeout: 15 * time.Second}
	base := fmt.Sprintf("http://127.0.0.1:%d", selected[0])
	res, err := client.Post(base+"/orders", "application/json", strings.NewReader(`{"sku":"clay","quantity":3,"unit_price_cents":1299}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	location := res.Header.Get("Location")
	submission := res.Header.Get("X-Request-ID")
	if submission == "" || res.Header.Get("Hatch-Event") != "published" {
		t.Fatal("submission lacks request ID or publication confirmation")
	}
	if res.StatusCode != 202 || !strings.HasPrefix(location, "/orders/") {
		t.Fatalf("unexpected submission (%d, %s)", res.StatusCode, location)
	}
	get := func(url string, target any) bool {
		res, err := client.Get(url)
		if err != nil {
			return false
		}
		defer func() { _ = res.Body.Close() }()
		return res.StatusCode == 200 && json.NewDecoder(res.Body).Decode(target) == nil
	}
	awaitReceipt := func() {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			var r struct {
				ID          string
				Total       int    `json:"total_cents"`
				Correlation string `json:"correlation_id"`
			}
			if get(base+location, &r) && location == "/orders/"+r.ID && r.Total == 3897 {
				if r.Correlation != submission {
					t.Fatalf("request ID lost on %s transport", transport)
				}
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatal("priced receipt not available")
	}
	awaitReceipt()
	if transport == "nats" {
		api := &localAPI{address: strings.TrimPrefix(base, "http://"), client: http.Client{Timeout: 5 * time.Second}}
		run("stop", "broker")
		assertBrokerOffline(t, api)
		run("start", "broker")
		awaitReadiness(t, api, http.StatusOK)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		report := smokeReport{Flow: "/orders"}
		if err := report.submit(ctx, api); err != nil {
			t.Fatalf("Core NATS did not resume processing: %v", err)
		}
		if report.RequestID == submission || report.Receipt == location {
			t.Fatal("expected a fresh receipt after reconnect")
		}
	}
	metrics, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/metrics", selected[2]))
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(io.Discard, metrics.Body)
	_ = metrics.Body.Close()
	if err != nil || metrics.StatusCode != 200 {
		t.Fatalf("prometheus: %d %v", metrics.StatusCode, err)
	}
	if legacyMongo {
		count := run("exec", "-T", "mongo", "mongosh", "shop", "--quiet", "--eval", `db.getSiblingDB("admin").auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD); db.outbox.countDocuments({})`)
		if n, err := strconv.Atoi(strings.TrimSpace(count)); err != nil || n < 1 {
			t.Fatalf("expected outgoing messages, got %q", count)
		}
	}
	if transport == "rabbitmq" {
		checkRabbitReadiness(t, run, docker)
	}
	if tools {
		checkDeveloperTools(t, client, filepath.Join(dir, "shop"), run)
	}
	if legacyMongo || db != "" {
		if kv != "" {
			exerciseKeys(t, client, base)
		}
		finish := exerciseCatalog(t, client, base)
		awaitNotifications(t, client, fmt.Sprintf("http://127.0.0.1:%d", selected[1]), 9)
		run("restart", "service")
		awaitReceipt()
		if kv != "" {
			want := 200
			if kv == "memory" {
				want = 404
			}
			keyRequest(t, client, base, "GET", "", want)
			keyRequest(t, client, base, "DELETE", "", 204)
			keyRequest(t, client, base, "GET", "", 404)
		}
		finish()
	}
}

// RabbitMQ's Erlang VM can answer ping before its AMQP listener exists.
// Recreate that state deterministically on the temporary Compose project.
func checkRabbitReadiness(t *testing.T, run func(...string) string, docker func(context.Context, ...string) (string, error)) {
	t.Helper()
	var config struct {
		Services map[string]struct {
			Healthcheck struct{ Test []string }
		}
	}
	if err := json.Unmarshal([]byte(run("config", "--format", "json")), &config); err != nil {
		t.Fatal(err)
	}
	check := config.Services["broker"].Healthcheck.Test
	if len(check) < 2 || check[0] != "CMD" {
		t.Fatal("expected an executable broker health check")
	}
	probe := append([]string{"exec", "-T", "broker"}, check[1:]...)
	run(probe...)
	run("stop", "service")
	run("exec", "-T", "broker", "rabbitmqctl", "stop_app")
	run("exec", "-T", "broker", "rabbitmq-diagnostics", "-q", "ping")
	if _, err := docker(t.Context(), probe...); err == nil {
		t.Fatal("broker health check passed with the AMQP application stopped")
	}
	run("exec", "-T", "broker", "rabbitmqctl", "start_app")
	run(probe...)
}

func awaitReadiness(t *testing.T, api *localAPI, want int) {
	t.Helper()
	public := *api
	public.token = ""
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		_, err := public.expect(ctx, "GET", "/readyz", "", "", want)
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("expected /readyz HTTP %d: %v", want, err)
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func assertBrokerOffline(t *testing.T, api *localAPI) {
	t.Helper()
	awaitReadiness(t, api, http.StatusServiceUnavailable)
	public := *api
	public.token = ""
	if _, err := public.expect(t.Context(), "GET", "/healthz", "", "", http.StatusOK); err != nil {
		t.Fatalf("liveness failed during broker reconnect: %v", err)
	}
	result, err := api.expect(t.Context(), "POST", "/orders", `{"sku":"clay","quantity":3,"unit_price_cents":1299}`, "", http.StatusServiceUnavailable)
	if err != nil {
		t.Fatalf("submission while disconnected: %v", err)
	}
	if result.header.Get("Hatch-Event") != "" || result.header.Get("Location") != "" {
		t.Fatal("failed publication returned a receipt or publication confirmation")
	}
}

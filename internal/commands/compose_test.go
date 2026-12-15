package commands

import (
	"context"
	"crypto/rand"
	"encoding/json"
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
	"time"

	"github.com/drblury/hatch/internal/serviceconfig"
)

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
		out, err := docker(t.Context(), args...)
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

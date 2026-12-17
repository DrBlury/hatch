package commands

import (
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
)

func postgresStackSelected() bool {
	selected := os.Getenv("HATCH_TEST_STORES")
	return selected == "all" || slices.Contains(strings.Split(selected, ","), "postgres")
}

// Pair independent database and key-value adapters so one job exercises both
// stores under load and across a service restart.
func TestStorageStacks(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_STORES")
	if selected == "" || testing.Short() {
		t.Skip("set HATCH_TEST_STORES=all or a comma-separated database list")
	}
	cases := map[string]string{"sqlite": "bbolt", "postgres": "redis", "mysql": "valkey", "mariadb": "memcached", "cockroachdb": "nats", "mongodb": "memory", "tools": "redis"}
	if selected == "all" {
		selected = "sqlite,postgres,mysql,mariadb,cockroachdb,mongodb,tools"
	}
	for _, name := range strings.Split(selected, ",") {
		kv, ok := cases[name]
		if !ok {
			t.Fatalf("unknown storage test %q", name)
		}
		t.Run(name+"-"+kv, func(t *testing.T) {
			db := name
			if name == "tools" {
				db = "postgres"
			}
			checkStack(t, "channel", db, kv, name == "tools")
		})
	}
}

func keyRequest(t *testing.T, client *http.Client, base, method, data string, status int) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, base+"/kv/greeting", strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if data != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("%s /kv/greeting: %d want %d: %s (%v)", method, res.StatusCode, status, b, err)
	}
	if status == 200 {
		var item struct{ Key, Value string }
		if err = json.Unmarshal(b, &item); err != nil || item.Key != "greeting" || item.Value != "hello" {
			t.Fatalf("key: %s %v", b, err)
		}
	}
}
func exerciseKeys(t *testing.T, client *http.Client, base string) {
	t.Helper()
	keyRequest(t, client, base, "GET", "", 404)
	for _, bad := range []string{`{}`, `{"value":12}`, `{"value":"no","ttl_seconds":2592001}`, `{"value":"no","ttl_seconds":-1}`} {
		keyRequest(t, client, base, "PUT", bad, 400)
	}
	keyRequest(t, client, base, "PUT", `{"value":"hello","ttl_seconds":2}`, 204)
	keyRequest(t, client, base, "GET", "", 200)
	time.Sleep(2200 * time.Millisecond)
	keyRequest(t, client, base, "GET", "", 404)
	keyRequest(t, client, base, "PUT", `{"value":"first"}`, 204)
	keyRequest(t, client, base, "PUT", `{"value":"hello"}`, 204)
	keyRequest(t, client, base, "GET", "", 200)
}

// Exercise a sample message and a temporary object only in the isolated
// Compose fixtures. No SMTP delivery or cloud credentials are needed.
func checkDeveloperTools(t *testing.T, client *http.Client, dir string, run func(...string) string) {
	t.Helper()
	address := func(service, port string) string {
		addr := strings.TrimSpace(run("port", service, port))
		if !strings.HasPrefix(addr, "127.0.0.1:") {
			t.Fatalf("%s port: %q", service, addr)
		}
		return addr
	}
	demo := filepath.Join(t.TempDir(), "demo")
	build := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-o", demo, "./cmd/demo")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build tool demo: %v %s", err, out)
	}
	for _, mode := range []string{"mail", "s3"} {
		cmd := exec.CommandContext(t.Context(), demo, mode)
		cmd.Dir = dir
		cmd.Env = []string{"SMTP_ADDRESS=" + address("mailpit", "1025"), "S3_ENDPOINT=http://" + address("s3", "9000")}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("demo %s: %v %s", mode, err, out)
		}
	}
	for _, c := range []struct{ name, port, path, contains string }{
		{"adminer", "8080", "/", "Adminer"},
		{"redis-commander", "8081", "/", "redis-commander"},
		{"s3", "9001", "/rustfs/console/", "html"},
		{"mailpit", "8025", "/api/v1/messages", "shop preview"},
		{"jaeger", "16686", "/api/traces?service=shop&limit=5", "traceID"},
		{"prometheus", "9090", "/api/v1/query?query=protoflow_channel_handler_execution_time_seconds_count", "receipts"},
		{"grafana", "3000", "/api/dashboards/uid/hatch-overview", "handler_execution_time_seconds_count"},
	} {
		endpoint := "http://" + address(c.name, c.port) + c.path
		deadline := time.Now().Add(45 * time.Second)
		for {
			req, err := http.NewRequestWithContext(t.Context(), "GET", endpoint, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Accept", "text/html, application/json")
			res, err := client.Do(req)
			if err == nil {
				body, readErr := io.ReadAll(io.LimitReader(res.Body, 1<<20))
				_ = res.Body.Close()
				if readErr == nil && res.StatusCode == 200 && strings.Contains(string(body), c.contains) {
					break
				}
				err = fmt.Errorf("response %d missing %q", res.StatusCode, c.contains)
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %v", c.name, err)
			}
			time.Sleep(time.Second)
		}
		t.Log(c.name, "ready")
	}
}

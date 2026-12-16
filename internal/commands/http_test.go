package commands

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Choose distinct loopback ports for the service and its monitoring endpoints.
func ports(t *testing.T) []int {
	t.Helper()
	return loopbackPorts(t, 3)
}

// Hold all listeners until the last port has been picked. The service must
// still be started promptly after the ports are released.
func loopbackPorts(t *testing.T, count int) []int {
	t.Helper()
	var result []int
	for range count {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		result = append(result, l.Addr().(*net.TCPAddr).Port)
	}
	return result
}

func TestOrdersEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("requires generated module dependencies")
	}
	if runtime.GOOS == "windows" {
		t.Skip("checks SIGTERM and interrupt semantics")
	}
	t.Setenv("GOWORK", "off")
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--template", "orders", "--module", "example.com/retail")
	t.Chdir("shop")
	addCatalog(t)
	runCLI(t, "add", "Ticket", "--type", "json", "--consume", "tickets.in", "--publish", "tickets.saved")
	runCLI(t, "add", "Receipt", "--type", "raw", "--consume", "tickets.saved")
	runCLI(t, "api", "generate-schema", "Ticket", "--properties", "id:string:required:min=1:max=8,count:integer:min=0:max=42,pieces:int32,sequence:uint32,labels:array:max=2")
	runCLI(t, "api", "add-endpoint", "Ticket", "--path", "/tickets", "--method", "post", "--request", "Ticket", "--publish", "tickets.in")
	runCLI(t, "api", "add-endpoint", "Ticket", "--path", "/tickets/{id}")
	// An intentionally permissive HTTP object still has to decode as a
	// ParcelScan before the local handler receives it.
	runCLI(t, "add", "CheckScan", "--consume", "legacy.in", "--type", "proto", "--proto-type", "ParcelScan")
	runCLI(t, "api", "add-endpoint", "Legacy", "--path", "/legacy", "--method", "post", "--request-body", "--publish", "legacy.in")
	runCLI(t, "api", "regenerate-indexes")
	runCLI(t, "doctor")
	binary := buildGeneratedService(t)

	// A real local OTLP/HTTP receiver. Check the protobuf payloads as well as
	// successful requests so an empty placeholder export cannot satisfy the test.
	var mu sync.Mutex
	signals := map[string]bool{}
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			reader, err := gzip.NewReader(in)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = reader.Close() }()
			in = reader
		}
		data, err := io.ReadAll(in)
		if err != nil {
			t.Error(err)
			return
		}
		if !strings.Contains(r.Header.Get("Content-Type"), "protobuf") || !bytes.Contains(data, []byte("service.name")) || !bytes.Contains(data, []byte("shop")) {
			t.Errorf("unexpected OTLP payload on %s", r.URL.Path)
		}
		marker := map[string]string{"/v1/logs": "Order priced", "/v1/traces": "ProcessMessage", "/v1/metrics": "events.handled"}[r.URL.Path]
		mu.Lock()
		signals[r.URL.Path] = signals[r.URL.Path] || marker != "" && bytes.Contains(data, []byte(marker))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()
	selected := ports(t)
	base := func(i int) string { return fmt.Sprintf("http://127.0.0.1:%d", selected[i]) }
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, binary)
	// The generated binary must also work outside its module directory.
	proc.Dir = t.TempDir()
	proc.Env = []string{"PUB_SUB_SYSTEM=channel", "MONGO_URL=",
		fmt.Sprintf("APP_SERVER_PORT=%d", selected[0]), fmt.Sprintf("WEBUI_PORT=%d", selected[1]), fmt.Sprintf("METRICS_PORT=%d", selected[2]),
		"TRACING_ENABLED=true", "OTEL_METRICS_ENABLED=true", "LOGGER=otel-and-console", "OTEL_EXPORTER_OTLP_ENDPOINT=" + collector.URL}
	var logs bytes.Buffer
	proc.Stdout = &logs
	proc.Stderr = &logs
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if proc.ProcessState == nil {
			cancel()
			_ = proc.Wait()
		}
		if t.Failed() {
			t.Log(logs.String())
		}
	}()

	client := &http.Client{Timeout: 2 * time.Second}
	request := func(url, payload string, want int) []byte {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			var res *http.Response
			var err error
			if payload == "" {
				res, err = client.Get(url)
			} else {
				res, err = client.Post(url, "application/json", strings.NewReader(payload))
			}
			if err == nil {
				body, readErr := io.ReadAll(res.Body)
				_ = res.Body.Close()
				if readErr != nil {
					t.Fatal(readErr)
				}
				if res.StatusCode == want {
					return body
				}
				if payload != "" || time.Now().After(deadline) {
					t.Fatalf("%s: status %d, want %d: %.300s", url, res.StatusCode, want, body)
				}
			} else if time.Now().After(deadline) {
				t.Fatal(err)
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	for _, route := range []string{"/readyz", "/healthz", "/info/status", "/info/version"} {
		request(base(0)+route, "", 200)
	}
	t.Setenv("APP_SERVER_PORT", fmt.Sprint(selected[0]))
	t.Setenv("WEBUI_PORT", fmt.Sprint(selected[1]))
	t.Setenv("METRICS_PORT", fmt.Sprint(selected[2]))
	runCLI(t, "contracts", "--live")
	runCLI(t, "doctor", "--skip-tests", "--live")
	html := request(base(0)+"/info/openapi.html", "", 200)
	if !bytes.Contains(html, []byte("API explorer")) || bytes.Contains(html, []byte("https://")) {
		t.Fatal("missing standalone API explorer")
	}
	if page := request(base(0)+"/info/asyncapi.html", "", 200); !bytes.Contains(page, []byte(`id="channels"`)) {
		t.Fatal("missing standalone event explorer")
	}
	events := request(base(0)+"/info/asyncapi.json", "", 200)
	if !bytes.Contains(events, []byte("orders.created")) || !bytes.Contains(events, []byte("tickets.in")) {
		t.Fatal("missing event channels")
	}
	doc := request(base(0)+"/info/openapi.json", "", 200)
	if !bytes.Contains(doc, []byte("/tickets/{id}")) || !bytes.Contains(doc, []byte("/orders")) {
		t.Fatal("generated routes missing from OpenAPI")
	}
	request(base(0)+"/orders", `{"sku":"clay","quantity":0,"unit_price_cents":1299}`, 400)
	accepted := request(base(0)+"/orders", `{"sku":"clay","quantity":3,"unit_price_cents":1299}`, 202)
	var result struct{ ID, Location string }
	if err := json.Unmarshal(accepted, &result); err != nil || result.ID == "" || result.Location != "/orders/"+result.ID {
		t.Fatalf("bad submission: %s %v", accepted, err)
	}
	receipt := request(base(0)+result.Location, "", 200)
	if !bytes.Contains(receipt, []byte(`"total_cents":3897`)) || !bytes.Contains(receipt, []byte(`"correlation_id":`)) {
		t.Fatalf("receipt: %s", receipt)
	}
	for _, data := range []string{`{"pieces":2147483648}`, `{"sequence":-1}`, `{"privateField":"sensitive"}`, `{"labels":[42]}`} {
		request(base(0)+"/legacy", data, 400)
	}
	request(base(0)+"/tickets", `{"wrong":1}`, 400)
	for _, invalid := range []string{`{"id":""}`, `{"id":"123456789"}`, `{"id":"one","count":-1}`, `{"id":"one","count":43}`, `{"id":"one","labels":["x","y","z"]}`} {
		request(base(0)+"/tickets", invalid, 400)
	}
	for _, field := range []string{
		`"pieces":-2147483649`, `"pieces":2147483648`, `"pieces":0.5`,
		`"sequence":-1`, `"sequence":4294967296`,
	} {
		request(base(0)+"/tickets", `{"id":"one",`+field+"}", 400)
	}
	request(base(0)+"/tickets", `{"id":"one","count":42,"pieces":-2147483648,"sequence":4294967295}`, 202)
	if body := request(base(0)+"/tickets/one", "", 200); !bytes.Contains(body, []byte(`"id":"one"`)) {
		t.Fatalf("path param: %s", body)
	}
	if body := request(base(1)+"/", "", 200); !bytes.Contains(body, []byte(`id="service">shop</strong>`)) ||
		!bytes.Contains(body, []byte(`href="/api/handlers"`)) || !bytes.Contains(body, []byte(`id="pause"`)) {
		t.Fatal("missing service name, handler data or live controls in dashboard")
	}
	if body := request(base(2)+"/metrics", "", 200); !bytes.Contains(body, []byte("# HELP")) {
		t.Fatal("no Prometheus metrics")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var data []struct {
			Name  string
			Stats struct {
				Processed int `json:"messages_processed"`
			}
		}
		if err := json.Unmarshal(request(base(1)+"/api/handlers", "", 200), &data); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, h := range data {
			if h.Stats.Processed == 1 {
				count++
			}
		}
		if count == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected all 4 handlers to process messages: %+v", data)
		}
		time.Sleep(25 * time.Millisecond)
	}
	finish := exerciseCatalog(t, client, base(0))
	finish()
	awaitNotifications(t, client, base(1), 10)
	if err := proc.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := proc.Wait(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, signal := range []string{"/v1/traces", "/v1/metrics", "/v1/logs"} {
		if !signals[signal] {
			t.Errorf("missing %s export", signal)
		}
	}
	if strings.Contains(logs.String(), "AWSSecretAccessKey") {
		t.Error("configuration was logged")
	}
	if _, err := os.Stat(filepath.Join(proc.Dir, ".env")); !os.IsNotExist(err) {
		t.Error("service unexpectedly required a local file")
	}
}

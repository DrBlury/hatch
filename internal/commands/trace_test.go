package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	traceTestID       = "req:1.x_y-Z"
	traceFirst        = `{"id":"9","at":"2026-03-26T14:00:00Z","kind":"published","topic":"orders.shop","handler":"","message_id":"m1","correlation_id":"req:1.x_y-Z","duration_ms":0.5}`
	traceLast         = `{"id":"12","at":"2026-03-26T14:00:01Z","kind":"failed","topic":"orders.shop","handler":"route@orders.shop","message_id":"m1","correlation_id":"req:1.x_y-Z","duration_ms":4.2,"payload":"private-value"}`
	traceTestReader   = "reader-000000000000000000000000000000000000"
	traceTestOperator = "writer-000000000000000000000000000000000000"
	traceTestAPI      = "app-000000000000000000000000000000000000"
)

func tracePage(events ...string) string {
	return `{"capacity":512,"items":[` + strings.Join(events, ",") + `],"dlq_topics":["private-value"]}`
}

func traceProject(t *testing.T, mode string, handler http.HandlerFunc) {
	t.Helper()
	t.Chdir(t.TempDir())
	runCLI(t, "init", "flow", "--template", "minimal", "--with-api", "--auth", "bearer", "--transport", "sqlite", "--operations", mode, "--skip-tidy")
	t.Chdir("flow")
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("WEBUI_PORT", strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	t.Setenv("WEBUI_ENABLED", "true")
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	t.Setenv("HATCH_API_TOKEN", traceTestAPI)
	t.Setenv(traceReader, traceTestReader)
	t.Setenv(traceOperator, traceTestOperator)
}

func traceSafe(t *testing.T, out string, err error) {
	t.Helper()
	for _, private := range []string{traceTestReader, traceTestOperator, traceTestAPI, "private-value", "Bearer ", "\x1b"} {
		if strings.Contains(out+fmt.Sprint(err), private) {
			t.Fatal("trace exposed an unexpected private value")
		}
	}
}

func TestTraceExportAndCredentials(t *testing.T) {
	var calls atomic.Int32
	traceProject(t, "replay", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/events" || len(q) != 2 || q.Get("limit") != "512" || r.ContentLength != 0 {
			t.Error("unexpected dashboard request")
		}
		id := q.Get("correlation_id")
		expected := traceTestReader
		if id == "fallback" {
			expected = traceTestOperator
		}
		if authorization := r.Header.Values("Authorization"); len(authorization) != 1 || authorization[0] != "Bearer "+expected {
			t.Error("incorrect operation credential")
		}
		if id == "denied" {
			http.Error(w, "private-value", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, strings.ReplaceAll(tracePage(traceLast, traceFirst), traceTestID, id))
	})
	t.Chdir("handlers")
	out, err := execute(t, "trace", traceTestID, "--json")
	traceSafe(t, out, err)
	var report traceSnapshot
	if err != nil || json.Unmarshal([]byte(out), &report) != nil || report.CapturedAt.IsZero() || len(report.Items) != 2 ||
		report.Items[0].ID != "9" || report.Items[1].ID != "12" || report.Items[1].Kind != "failed" {
		t.Fatal("invalid dashboard export")
	}
	cmd := runCLI(t, "trace", traceTestID)
	traceSafe(t, cmd, nil)
	if !strings.Contains(cmd, "PUBLISHED") || !strings.Contains(cmd, "route@orders.shop") || strings.Index(cmd, "FAILED") <= strings.Index(cmd, "PUBLISHED") {
		t.Error("terminal trace omitted or reordered a step")
	}
	before := calls.Load()
	out, err = execute(t, "trace", "denied", "--json")
	traceSafe(t, out, err)
	if err == nil || out != "" || calls.Load() != before+1 {
		t.Fatal("access denial must not retry with another credential")
	}
	for _, id := range []string{traceTestReader, traceTestOperator, traceTestAPI, "prefix-" + traceTestReader, strings.Repeat("x", 257), "a/b", "abc?key=value", "bad\nid"} {
		out, err := execute(t, "trace", id)
		traceSafe(t, out, err)
		if err == nil || calls.Load() != before+1 {
			t.Fatal("invalid query reached the dashboard")
		}
	}
	runCLI(t, "trace", strings.Repeat("a", 256))
	t.Setenv(traceReader, "bad")
	if _, err := execute(t, "trace", "fallback"); !errors.Is(err, errTraceSettings) {
		t.Fatal("ignored a malformed reader credential")
	}
	t.Setenv(traceReader, "")
	runCLI(t, "trace", "fallback")
}

func TestTraceReadOnlyAndDisabled(t *testing.T) {
	for _, mode := range []string{"read", "off"} {
		t.Run(mode, func(t *testing.T) {
			traceProject(t, mode, func(http.ResponseWriter, *http.Request) { t.Error("unexpected dashboard access") })
			t.Setenv(traceReader, "")
			if _, err := execute(t, "trace", traceTestID); err == nil {
				t.Fatal("used an inherited operator credential")
			}
			t.Setenv(traceReader, traceTestReader)
			t.Setenv("WEBUI_ENABLED", "false")
			if _, err := execute(t, "trace", traceTestID); !errors.Is(err, errTraceDisabled) {
				t.Fatal("ignored a disabled dashboard")
			}
		})
	}
}

func TestTraceReaderOnly(t *testing.T) {
	traceProject(t, "replay", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+traceTestReader {
			t.Error("did not use the reader credential")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, tracePage(traceFirst))
	})
	t.Setenv("HATCH_API_TOKEN", "")
	t.Setenv(traceOperator, "")
	if err := os.WriteFile(".env", []byte("WEBUI_ENABLED=true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	traceSafe(t, runCLI(t, "trace", traceTestID), nil)
	for _, invalid := range []string{"0", "65536", "127.0.0.1:8081", "8081/private-value"} {
		t.Setenv("WEBUI_PORT", invalid)
		out, err := execute(t, "trace", traceTestID)
		traceSafe(t, out, err)
		if !errors.Is(err, errTraceSettings) {
			t.Fatal("accepted invalid dashboard address")
		}
	}
}

func TestTraceFailureBoundaries(t *testing.T) {
	var unexpected atomic.Bool
	external := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { unexpected.Store(true) }))
	defer external.Close()
	t.Setenv("HTTP_PROXY", external.URL)
	traceProject(t, "read", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("correlation_id") {
		case "redirect":
			http.Redirect(w, r, external.URL+"/private-value", http.StatusTemporaryRedirect)
		case "oversized":
			w.(http.Flusher).Flush()
			_, _ = io.WriteString(w, strings.Repeat(" ", traceBytes)+tracePage())
		case "disabled":
			http.Error(w, "private-value", http.StatusNotFound)
		case "paused":
			http.Error(w, "private-value", http.StatusServiceUnavailable)
		case "html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "private-value")
		default:
			_, _ = io.WriteString(w, tracePage())
		}
	})
	t.Setenv("APP_BIND_HOST", "203.0.113.1")
	client, err := projectTrace(t.Context(), traceTestID)
	if err != nil || !strings.HasPrefix(client.address, "127.0.0.1:") || client.client.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("did not pin the request to loopback")
	}
	for _, id := range []string{"redirect", "oversized", "disabled", "paused", "html"} {
		out, err := execute(t, "trace", id, "--json")
		traceSafe(t, out, err)
		if err == nil || out != "" || unexpected.Load() {
			t.Fatalf("invalid result for %s", id)
		}
	}
	out, err := execute(t, "trace", traceTestID, "--json")
	if !errors.Is(err, errTraceEmpty) || !strings.Contains(out, `"items": []`) {
		t.Fatal("empty trace should return an empty snapshot and a nonzero exit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.read(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}

func TestInvalidTraceMetadata(t *testing.T) {
	c := &traceClient{id: traceTestID, private: []string{traceTestAPI, traceTestReader, traceTestOperator}}
	for _, raw := range []string{
		`{}`, `{"capacity":512,"items":null}`, tracePage() + " trailing",
		tracePage(traceFirst, traceFirst), tracePage(traceFirst, traceLast),
		strings.Replace(tracePage(traceLast, traceFirst), "512", "1", 1),
		tracePage(strings.Replace(traceFirst, traceTestID, "another", 1)),
		tracePage(strings.Replace(traceFirst, "2026-03-26", "bad", 1)),
		tracePage(strings.Replace(traceFirst, "published", "unknown", 1)),
		tracePage(strings.Replace(traceFirst, "0.5", "-1", 1)),
		tracePage(strings.Replace(traceFirst, `"9"`, `"09"`, 1)),
		tracePage(strings.Replace(traceFirst, "orders.shop", `orders\u001b[0m`, 1)),
		tracePage(strings.Replace(traceFirst, "orders.shop", strings.Repeat("x", 257), 1)),
		tracePage(strings.Replace(traceFirst, "orders.shop", traceTestAPI, 1)),
		tracePage(strings.Replace(traceFirst, "m1", "before-"+traceTestReader, 1)),
		tracePage(strings.Replace(traceLast, "route@", traceTestOperator, 1)),
	} {
		if events, err := c.decode([]byte(raw)); !errors.Is(err, errTraceResponse) || len(events) != 0 {
			t.Fatal("accepted invalid trace metadata")
		}
	}
}

func TestTraceFollow(t *testing.T) {
	var count atomic.Int32
	var reset atomic.Bool
	traceProject(t, "read", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		n := count.Add(1)
		body := tracePage(traceLast, traceFirst)
		switch {
		case reset.Load() && n > 1, !reset.Load() && n == 1:
			body = tracePage()
		case n <= 2:
			body = tracePage(traceFirst)
		}
		_, _ = io.WriteString(w, body)
	})
	out, err := execute(t, "trace", traceTestID, "--follow", "--timeout", "1350ms")
	traceSafe(t, out, err)
	if err != nil || strings.Count(out, "PUBLISHED") != 1 || strings.Count(out, "FAILED") != 1 {
		t.Fatal("lost or duplicated an event while following")
	}
	count.Store(0)
	reset.Store(true)
	out, err = execute(t, "trace", traceTestID, "--follow", "--timeout", "2s", "--json")
	if !errors.Is(err, errTraceReset) || out != "" {
		t.Fatal("silently mixed events across a restart")
	}
	for _, duration := range []string{"0s", "-1s", "6m"} {
		if _, err := execute(t, "trace", traceTestID, "--follow", "--timeout", duration); err == nil {
			t.Error("unbounded follow accepted")
		}
	}
}

func TestTraceFollowDeadline(t *testing.T) {
	var calls atomic.Int32
	traceProject(t, "read", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, tracePage(traceFirst))
			return
		}
		_, _ = io.WriteString(w, `{"capacity":512,"items":[`+traceLast)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	out, err := execute(t, "trace", traceTestID, "-f", "--timeout", "1150ms", "--json")
	traceSafe(t, out, err)
	var report traceSnapshot
	if err != nil || calls.Load() != 2 || json.Unmarshal([]byte(out), &report) != nil || len(report.Items) != 1 || report.Items[0].ID != "9" {
		t.Fatal("expected only the last complete snapshot when a poll crosses the follow deadline")
	}
}

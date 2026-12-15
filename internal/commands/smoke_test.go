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
	"time"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestWaitingRequest(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "local", "--profile", "local", "--skip-tidy")
	t.Chdir("local")
	token := testEnv(t, ".env")["HATCH_API_TOKEN"]
	var writes, reads atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong token")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /orders":
			writes.Add(1)
			w.Header().Set("Location", "/orders/demo")
			w.Header().Set("X-Request-ID", "submission-1")
			w.Header().Set("Hatch-Event", "published")
			w.WriteHeader(202)
			_, _ = io.WriteString(w, `{"id":"demo","location":"/orders/demo"}`)
		case "GET /orders/demo":
			if reads.Add(1) == 1 {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("X-Request-ID", "read-3")
			_, _ = fmt.Fprintf(w, `{"id":"demo","correlation_id":"submission-1","echo":"%s"}`, token)
		default:
			t.Error("unexpected route")
		}
	}))
	defer api.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(api.URL, "http://127.0.0.1:"))
	out := runCLI(t, "request", "POST", "/orders", "--wait", "-d", "{}", "-i")
	for _, want := range []string{"202", "Hatch-Event: published", "X-Request-ID: submission-1", "X-Request-ID: read-3", `"id": "demo"`} {
		if !strings.Contains(out, want) || strings.Contains(out, token) {
			t.Fatalf("missing %s or unsafe output", want)
		}
	}
	if _, err := execute(t, "request", "POST", "/orders", "--wait", "--timeout", "0s"); err == nil {
		t.Fatal("zero timeout accepted")
	}
	if _, err := execute(t, "request", "POST", "/other", "--wait"); err == nil {
		t.Fatal("unsupported wait accepted")
	}
	if writes.Load() != 1 || reads.Load() != 2 {
		t.Fatalf("writes %d, reads %d", writes.Load(), reads.Load())
	}
}

func TestWaitNeverFollowsRedirects(t *testing.T) {
	for _, tc := range []struct{ id, location string }{
		{"a", "https://example.invalid/a"}, {"a", "//example.invalid/a"}, {"a", "/other/a"}, {"a", "/orders/b"}, {"../a", "/orders/../a"}, {"a%2fb", "/orders/a%2fb"}, {"a?query", "/orders/a?query"}, {"a", "/orders/a#fragment"},
	} {
		r := localResponse{header: http.Header{"Location": {tc.location}}, body: []byte(fmt.Sprintf(`{"id":%q}`, tc.id))}
		if _, err := r.recordPath("/orders"); err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	api := httptest.NewServer(http.NotFoundHandler())
	defer api.Close()
	client := &localAPI{address: strings.TrimPrefix(api.URL, "http://"), client: *api.Client()}
	if _, err := client.receipt(ctx, "/orders/missing"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("poll cancellation: %v", err)
	}
}

func TestSmokeContractAndCorrelation(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "shop", "--profile", "local", "--skip-tidy")
	t.Chdir("shop")
	token := testEnv(t, ".env")["HATCH_API_TOKEN"]
	openAPI := runCLI(t, "api", "export")
	contract, err := os.ReadFile(scaffold.AsyncAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	var fresh, match atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/orders") != (r.Header.Get("Authorization") == "Bearer "+token) {
			t.Error("unexpected credentials")
		}
		switch r.URL.Path {
		case "/readyz":
			_, _ = io.WriteString(w, `{"status":"ready"}`)
		case "/info/openapi.json":
			_, _ = io.WriteString(w, openAPI)
		case "/info/asyncapi.json":
			if fresh.Load() {
				_, _ = w.Write(contract)
			} else {
				_, _ = io.WriteString(w, "{}")
			}
		case "/orders":
			writes.Add(1)
			w.Header().Set("X-Request-ID", "trace-7")
			w.Header().Set("Location", "/orders/demo")
			w.Header().Set("Hatch-Event", "published")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"demo"}`)
		case "/orders/demo":
			id := "different"
			if match.Load() {
				id = "trace-7"
			}
			_, _ = fmt.Fprintf(w, `{"id":"demo","state":"priced","sku":"clay","quantity":3,"total_cents":3897,"correlation_id":%q}`, id)
		default:
			t.Error("unexpected route")
		}
	}))
	defer api.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(api.URL, "http://127.0.0.1:"))
	for i := range 3 {
		fresh.Store(i > 0)
		match.Store(i == 2)
		out, err := execute(t, "smoke", "--json")
		var report smokeReport
		if json.Unmarshal([]byte(out), &report) != nil || strings.Contains(out, token) {
			t.Fatal("invalid or unsafe JSON")
		}
		if writes.Load() != int32(i) || report.OK != (i == 2) || (err != nil) == report.OK {
			t.Errorf("step %d, writes=%d, error=%v", i, writes.Load(), err)
		}
		if i == 2 && (report.RequestID != "trace-7" || report.Receipt != "/orders/demo" || report.TotalCents != 3897) {
			t.Error("missing receipt details")
		}
	}
}

func TestSmokeCatalogProtectsLaterEdits(t *testing.T) {
	var deleted atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST":
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			w.Header().Set("Location", "/products/mine")
			w.Header().Set("ETag", `"1"`)
			w.Header().Set("X-Request-ID", "test")
			w.Header().Set("Hatch-Event", "published")
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":"mine","revision":1,"data":%s}`, data)
		case "GET":
			w.Header().Set("ETag", `"2"`)
			_, _ = io.WriteString(w, `{"id":"mine","revision":2}`)
		case "DELETE":
			if deleted.Swap(true) || r.Header.Get("If-Match") != `"1"` {
				t.Error("unconditional or repeated deletion")
			}
			w.WriteHeader(http.StatusPreconditionFailed)
		}
	}))
	defer api.Close()
	r := smokeReport{Flow: "/products"}
	client := &localAPI{address: strings.TrimPrefix(api.URL, "http://"), client: *api.Client()}
	err := r.product(t.Context(), client)
	if err == nil || !deleted.Load() || !strings.Contains(err.Error(), "412") {
		t.Fatal("concurrent edit not reported")
	}
}

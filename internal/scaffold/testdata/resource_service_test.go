package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/team/shop/internal/serviceconfig"
	"example.com/team/shop/internal/usecase"
	"github.com/drblury/apiweaver/responder"
	"github.com/drblury/protoflow"
)

type recordingProducer struct {
	topic, correlation string
	failure            error
	sent               int
}

func (p *recordingProducer) Ready(context.Context) error     { return nil }
func (p *recordingProducer) WaitReady(context.Context) error { return nil }
func (p *recordingProducer) PublishJSON(ctx context.Context, topic string, _ any, _ protoflow.Metadata) error {
	p.topic = topic
	p.correlation = protoflow.CorrelationIDFromContext(ctx)
	p.sent++
	return p.failure
}

func TestResourceHTTP(t *testing.T) {
	t.Setenv("APP_SERVER_CORS_ORIGINS", "")
	t.Setenv("APP_SERVER_BASE_URL", "")
	body := `{"title":"` + strings.Repeat("x", 1<<20) + `"}`
	cfg := &serviceconfig.Config{ServerTimeout: 15 * time.Second, BodyLimit: len(body)}
	logic := usecase.NewAppLogic(nil)
	events := &recordingProducer{}
	logic.Producer = events
	server, err := buildHTTPServer(cfg, logic, Info{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}

	call := func(method, path, data, etag string, status int) http.Header {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(data))
		req.ContentLength = -1
		req.Header.Set("X-Request-ID", "untrusted")
		if data != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if status == http.StatusUnsupportedMediaType {
			req.Header.Set("Content-Type", "text/plain")
		}
		if etag != "" {
			req.Header.Set("If-Match", etag)
		}
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, req)
		id := w.Header().Get("X-Request-ID")
		if w.Code != status || id == "" || id == "untrusted" {
			t.Fatalf("%s %s expected %d with server request ID, got %d %q %.350s", method, path, status, w.Code, id, w.Body)
		}
		if status >= 400 {
			var problem responder.ProblemDetails
			if w.Header().Get("Content-Type") != "application/problem+json" || json.Unmarshal(w.Body.Bytes(), &problem) != nil ||
				problem.Status != status || problem.TraceID != id || problem.Detail == "" || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("unexpected problem: %.350s", w.Body)
			}
		}
		return w.Header()
	}

	call("POST", "/tickets", body+" ", "", 413)
	call("POST", "/intake", body+" ", "", 413)
	call("POST", "/tickets", "{}", "", 415)
	call("POST", "/intake", "{}", "", 415)
	call("POST", "/intake", "null", "", 400)
	call("POST", "/intake", "{} {}", "", 400)
	if events.sent != 0 {
		t.Fatal("invalid request triggered an event")
	}
	created := call("POST", "/tickets", body, "", 201)
	if events.sent != 1 || events.topic != "tickets.changed" || events.correlation != created.Get("X-Request-ID") {
		t.Fatal("missing record event correlation")
	}
	path := created.Get("Location")
	const replacement = `{"title":"updated"}`
	call("PUT", path, replacement, "invalid", 400)
	call("PUT", path, replacement, `"2"`, 412)
	call("GET", "/tickets/missing", "", "", 404)
	if events.sent != 1 {
		t.Fatal("failed writes triggered events")
	}

	events.failure = errors.New("private credentials")
	updated := call("PUT", path, replacement, `"1"`, 200)
	if updated.Get("Hatch-Event") != "failed" || updated.Get("ETag") != `"2"` {
		t.Fatal("notification failure changed mutation result")
	}
	call("POST", "/intake", replacement, "", 503)
	events.failure = nil
	accepted := call("POST", "/intake", replacement, "", 202)
	if events.topic != "intake.submitted" || events.correlation != accepted.Get("X-Request-ID") || accepted.Get("Hatch-Event") != "published" {
		t.Fatal("missing endpoint event correlation")
	}
}

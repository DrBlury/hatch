package commands

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A successful GET on the expected URL is not sufficient. In particular,
// do not print someone else's receipt before verifying both identifiers.
func TestWaitingRequestRejectsUnrelatedResults(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "local", "--profile", "local", "--skip-tidy")
	t.Chdir("local")
	token := testEnv(t, ".env")["HATCH_API_TOKEN"]
	var writes, reads atomic.Int32
	var result atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong credential")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /orders":
			writes.Add(1)
			w.Header().Set("Location", "/orders/abc")
			w.Header().Set("X-Request-ID", "trace.7:order")
			w.Header().Set("Hatch-Event", "published")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"abc","location":"/orders/abc"}`)
		case "GET /orders/abc":
			reads.Add(1)
			if body := result.Load().(string); body != "" {
				w.Header().Set("X-Request-ID", "another-read")
				_, _ = io.WriteString(w, body)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			t.Error("unexpected route")
		}
	}))
	defer server.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	send := func() (string, error) {
		return execute(t, "request", "POST", "/orders", "--wait", "-d", "{}", "--timeout", "500ms")
	}
	rejected := []string{
		`{"id":"xyz","correlation_id":"trace.7:order","sku":"unrelated-body"}`,
		`{"id":"abc","correlation_id":"another-read","sku":"unrelated-body"}`,
		`{"id":"abc","sku":"unrelated-body"}`,
		`unrelated-body`,
	}
	for _, raw := range rejected {
		result.Store(raw)
		out, err := send()
		if err == nil || !strings.Contains(err.Error(), "receipt") || strings.Contains(out, "unrelated-body") {
			t.Errorf("wrong receipt was accepted or displayed")
		}
	}
	if writes.Load() != int32(len(rejected)) || reads.Load() != int32(len(rejected)) {
		t.Fatal("unexpected retries")
	}

	result.Store("")
	_, err := send()
	const suggested = "hatch receipt /orders/abc --request-id trace.7:order"
	if err == nil || !strings.Contains(err.Error(), suggested) {
		t.Fatalf("no safe recovery command: %v", err)
	}
	result.Store(`{"id":"abc","correlation_id":"trace.7:order","state":"priced"}`)
	for _, arg := range []string{"abc", "/orders/abc"} {
		out := runCLI(t, "receipt", arg, "--request-id", "trace.7:order", "-i")
		if !strings.Contains(out, `"state": "priced"`) || !strings.Contains(out, "X-Request-ID: another-read") {
			t.Fatal("could not resume the receipt read")
		}
	}
	if out, err := execute(t, "receipt", "abc", "--request-id", "different"); err == nil || strings.Contains(out, "priced") {
		t.Fatal("resumed with a mismatched request ID")
	}
	before := reads.Load()
	for _, value := range []string{"", "..", "/examples/abc", "/orders/../abc", "/orders/abc?query", "abc#frag", "%2fother", "https://example.invalid/orders/abc", strings.Repeat("X", 129)} {
		if _, err := execute(t, "receipt", value); err == nil {
			t.Errorf("accepted receipt %q", value)
		}
	}
	for _, opts := range [][]string{{"--request-id", ""}, {"--request-id", "bad/id"}, {"--timeout", "0s"}} {
		if _, err := execute(t, append([]string{"receipt", "abc"}, opts...)...); err == nil {
			t.Errorf("accepted %v", opts)
		}
	}
	if writes.Load() != int32(len(rejected)+1) || reads.Load() != before {
		t.Fatal("receipt lookup repeated a submission or made an invalid request")
	}
}

func TestReceiptWithLegacyExamples(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "jobs", "--template", "api", "--skip-tidy")
	t.Chdir("jobs")
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /examples":
			w.Header().Set("Location", "/examples/job_1")
			w.WriteHeader(201)
			_, _ = io.WriteString(w, `{"id":"job_1"}`)
		case "GET /examples/job_1":
			reads.Add(1)
			_, _ = io.WriteString(w, `{"id":"job_1","state":"processed"}`)
		default:
			t.Error("unexpected route")
		}
	}))
	defer server.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	runCLI(t, "request", "POST", "/examples", "--wait", "-d", "{}")
	runCLI(t, "receipt", "job_1")
	if _, err := execute(t, "receipt", "/examples/job_1", "--request-id", "submission-1"); err == nil {
		t.Fatal("expected a matching correlation ID")
	}
	if reads.Load() != 3 {
		t.Fatal("wrong number of attempts")
	}
}

func TestRecoveryCommandsUseValidatedIdentifiers(t *testing.T) {
	a := localAPI{token: "private-token"}
	for _, tc := range []struct {
		id                 string
		requestIDs, events []string
	}{
		{"abc", []string{"trace-1", "trace-2"}, []string{"published"}},
		{"abc", []string{"trace-1"}, []string{"published", "failed"}},
		{"abc", []string{"trace-1"}, []string{"failed"}},
		{"abc", []string{"trace-1"}, nil},
		{"abc", nil, []string{"published"}},
		{"abc", []string{"bad id"}, []string{"published"}},
		{"abc", []string{a.token}, []string{"published"}},
		{a.token, []string{"trace-1"}, []string{"published"}},
	} {
		header := make(http.Header)
		for _, v := range tc.requestIDs {
			header.Add("X-Request-ID", v)
		}
		for _, v := range tc.events {
			header.Add("Hatch-Event", v)
		}
		header.Set("Location", "/orders/"+tc.id)
		reply := localResponse{header: header, body: []byte(`{"id":"` + tc.id + `"}`)}
		if ref, err := a.submission(reply, "/orders", true); err == nil || ref.path != "" || strings.Contains(err.Error(), a.token) {
			t.Fatal("unsafe or ambiguous retry suggestion")
		}
	}
}

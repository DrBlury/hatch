package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
)

const (
	commandRoute = "/warehouses/east.1/commands"
	commandData  = `{"action":"receive","receipt_id":"IN-51","items":[{"sku":"HUB-4","quantity":20}]}`
	operationURL = "/operations/op_1"
	pendingBody  = `{"id":"op_1","scope":"east.1","sequence":1,"state":"pending","correlation_id":"origin:1"}`
)

func TestOperationRequestWaitAndResume(t *testing.T) {
	dir := t.TempDir()
	p, err := scaffold.Preset("minimal")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module, p.Scenario = "stock", "example.org/stock", "inventory"
	p.WithAPIWeaver, p.WithInfraEndpoints, p.Runtime.Auth = true, true, "bearer"
	p.SelectDatabase("sqlite")
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if err := files.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	token := testEnv(t, ".env")["HATCH_API_TOKEN"]
	var writes, reads, unexpected atomic.Int32
	var pending atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || token == "" {
			t.Error("missing local bearer credential")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST " + commandRoute:
			n := writes.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != commandData || r.Header.Get("Content-Type") != "application/json" {
				t.Error("command payload changed")
			}
			if r.Header.Get("Idempotency-Key") == "redirect" {
				http.Redirect(w, r, "/unexpected", http.StatusFound)
				return
			}
			if keys := r.Header.Values("Idempotency-Key"); len(keys) != 1 || keys[0] != "demo-1" {
				t.Error("missing or repeated key")
			}
			w.Header().Set("Location", operationURL)
			w.Header().Set("Hatch-Event", "queued")
			w.Header().Set("Hatch-Submission-ID", "origin:1")
			if n == 1 {
				w.Header().Set("X-Request-ID", "origin:1")
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, pendingBody)
			} else {
				w.Header().Set("X-Request-ID", fmt.Sprintf("replay-%d", n))
				w.Header().Set("Idempotency-Replayed", "true")
				_, _ = io.WriteString(w, strings.Replace(pendingBody, "pending", "applied", 1))
			}
		case "GET " + operationURL:
			n := reads.Add(1)
			if r.Header.Get("Idempotency-Key") != "" {
				t.Error("key reached a receipt read")
			}
			w.Header().Set("X-Request-ID", fmt.Sprintf("read-%d", n))
			if n == 1 || pending.Load() {
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, pendingBody)
				return
			}
			_, _ = io.WriteString(w, strings.Replace(pendingBody, `"pending"`, `"applied","echo":"`+token+`"`, 1))
		default:
			unexpected.Add(1)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	send := []string{"request", "POST", commandRoute, "--key", "demo-1", "--wait", "-i", "-d", commandData}
	for _, marker := range []string{"202 Accepted", "Idempotency-Replayed: true"} {
		out := runCLI(t, send...)
		for _, want := range []string{marker, "Hatch-Submission-ID: origin:1", "Hatch-Event: queued", "X-Request-ID: read-", `"state": "applied"`} {
			if !strings.Contains(out, want) || strings.Contains(out, token) {
				t.Fatalf("unsafe output or missing %q", want)
			}
		}
	}
	if writes.Load() != 2 || reads.Load() != 3 {
		t.Fatal("unexpected POST or receipt retries")
	}
	pending.Store(true)
	out, err := execute(t, append(send, "--timeout", "100ms")...)
	const resume = "hatch receipt /operations/op_1 --request-id origin:1"
	if err == nil || !strings.Contains(err.Error(), resume) || strings.Contains(out, token) {
		t.Fatalf("missing safe recovery command: %v", err)
	}
	pending.Store(false)
	for _, arg := range []string{"op_1", operationURL} {
		out = runCLI(t, "receipt", arg, "--request-id", "origin:1")
		if !strings.Contains(out, `"state": "applied"`) || strings.Contains(out, token) {
			t.Fatal("resume failed or revealed a credential")
		}
	}
	if out, err := execute(t, "receipt", operationURL, "--request-id", "replay-2"); err == nil || strings.Contains(out, "applied") {
		t.Fatal("replay HTTP ID was accepted as the original submission ID")
	}
	before := reads.Load()
	for _, args := range [][]string{
		{"request", "POST", commandRoute, "-d", commandData},
		{"request", "POST", commandRoute, "--key", "key"},
		{"request", "POST", commandRoute, "--key", "", "-d", commandData},
		{"request", "POST", "/other", "--key", "key", "-d", commandData},
		{"request", "GET", operationURL, "--key", "key"},
		{"request", "POST", operationURL, "--wait"},
		{"receipt", "/orders/op_1"}, {"receipt", "/operations/../other"},
	} {
		if _, err := execute(t, args...); err == nil {
			t.Errorf("accepted invalid %s arguments", args[0])
		}
	}
	if _, err := execute(t, "request", "POST", commandRoute, "--key", "redirect", "-d", commandData); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("unexpected redirect handling: %v", err)
	}
	if writes.Load() != 4 || reads.Load() != before || unexpected.Load() != 0 {
		t.Fatal("unexpected submission, redirect or invalid request escaped")
	}
}

type commandTransport func(*http.Request) (*http.Response, error)

func (fn commandTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestOperationTransport(t *testing.T) {
	const key = "test:1.A-_"
	var calls int
	api := localAPI{address: "127.0.0.1:8080", commandBase: "/warehouses"}
	api.client.Transport = commandTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "POST" || req.GetBody != nil || !req.Close || req.Body == nil || req.Body == http.NoBody ||
			req.Header.Get("Idempotency-Key") != key {
			t.Error("keyed write is missing metadata or could be replayed")
		}
		_ = req.Body.Close()
		return nil, io.ErrUnexpectedEOF
	})
	for _, invalid := range []string{"", ".hidden", "a b", "a/b", "a\n", "a%2f", "über", strings.Repeat("x", 129)} {
		if _, err := api.callWithKey(t.Context(), "POST", commandRoute, strings.NewReader("{}"), "", invalid); err == nil {
			t.Error("invalid key reached the transport")
		}
	}
	for _, route := range []string{
		"/accounts/east/commands", "/warehouses/a%2Fb/commands", "/warehouses/../commands",
		commandRoute + "?x=1", commandRoute + "/", "/warehouses/" + strings.Repeat("x", 65) + "/commands",
	} {
		if _, err := api.callWithKey(t.Context(), "POST", route, strings.NewReader("{}"), "", key); err == nil {
			t.Errorf("accepted %s", route)
		}
	}
	if calls != 0 {
		t.Fatal("sent invalid commands")
	}
	for scenario, base := range map[string]string{"inventory": "/warehouses", "reconciliation": "/accounts", "rollout": "/deployments"} {
		p := scaffold.Project{Scenario: scenario}
		p.WithAPIWeaver = true
		api.commandBase = p.ScenarioPath()
		path, err := p.ReceiptPath("op_1")
		if err != nil || path != operationURL || api.commandBase != base {
			t.Fatalf("wrong collection for %s", scenario)
		}
		if _, err := api.callWithKey(t.Context(), "POST", base+"/A-1._2/commands", strings.NewReader("{}"), "", key); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("unexpected transport failure: %v", err)
		}
	}
	if calls != 3 {
		t.Fatalf("expected one attempt per command, got %d", calls)
	}
}

func TestOperationReceiptIdentity(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
	}{
		{202, strings.Replace(pendingBody, "op_1", "other", 1)},
		{202, strings.Replace(pendingBody, "origin:1", "other", 1)},
		{202, strings.Replace(pendingBody, "pending", "applied", 1)},
		{200, pendingBody},
		{200, strings.Replace(pendingBody, "pending", "unknown", 1)},
		{404, "{}"}, {503, "{}"},
	} {
		var count atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			count.Add(1)
			w.WriteHeader(tc.code)
			_, _ = io.WriteString(w, tc.body)
		}))
		api := localAPI{address: strings.TrimPrefix(server.URL, "http://"), client: *server.Client()}
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		reply, err := api.readReceipt(ctx, receiptRef{path: operationURL, requestID: "origin:1"})
		cancel()
		server.Close()
		if err == nil || count.Load() != 1 || len(reply.body) != 0 {
			t.Errorf("invalid receipt accepted or retried: %d %s", tc.code, tc.body)
		}
	}
}

func TestOperationAcknowledgement(t *testing.T) {
	api := localAPI{token: "private-token"}
	valid := func() localResponse {
		header := make(http.Header)
		header.Set("X-Request-ID", "origin:1")
		header.Set("Hatch-Submission-ID", "origin:1")
		header.Set("Hatch-Event", "queued")
		header.Set("Location", operationURL)
		return localResponse{code: 202, header: header, body: []byte(pendingBody), scope: "east.1"}
	}
	reject := func(r localResponse) {
		t.Helper()
		if ref, err := api.operation(r); err == nil || ref.path != "" || strings.Contains(err.Error(), api.token) {
			t.Errorf("unsafe operation acknowledgement, status %d", r.code)
		}
	}
	for _, field := range []string{"Location", "Hatch-Event", "X-Request-ID", "Hatch-Submission-ID"} {
		r := valid()
		r.header.Del(field)
		reject(r)
		r = valid()
		r.header.Add(field, r.header.Get(field))
		reject(r)
	}
	for field, value := range map[string]string{
		"Location": "https://example.invalid/operations/op_1", "Hatch-Event": "published",
		"X-Request-ID": "different", "Hatch-Submission-ID": api.token, "Idempotency-Replayed": "true",
	} {
		r := valid()
		r.header.Set(field, value)
		reject(r)
	}
	for from, to := range map[string]string{
		"op_1": "other", "east.1": "other", "origin:1": "other", "pending": "applied", `"sequence":1`: `"sequence":0`,
	} {
		r := valid()
		r.body = []byte(strings.Replace(pendingBody, from, to, 1))
		reject(r)
	}
	r := valid()
	r.code = 201
	reject(r)
	r.code = 200
	reject(r)
	r.header.Set("Idempotency-Replayed", "true")
	reject(r)
	r.header.Set("X-Request-ID", "new-write")
	ref, err := api.operation(r)
	if err != nil || ref.requestID != "origin:1" || ref.path != operationURL {
		t.Fatalf("pending replay failed: %v", err)
	}
	r.header.Add("Idempotency-Replayed", "true")
	reject(r)
}

func TestOperationResumePinsFirstPendingResult(t *testing.T) {
	for _, change := range []string{"", "origin:1", "east.1", `"sequence":1`} {
		var count atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if count.Add(1) == 1 {
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, pendingBody)
				return
			}
			body := strings.Replace(pendingBody, "pending", "rejected", 1)
			if change != "" {
				body = strings.Replace(body, change, change+"2", 1)
			}
			_, _ = io.WriteString(w, body)
		}))
		api := localAPI{address: strings.TrimPrefix(server.URL, "http://"), client: *server.Client()}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		reply, err := api.readReceipt(ctx, receiptRef{path: operationURL})
		cancel()
		server.Close()
		if count.Load() != 2 || (change == "") != (err == nil) || (change == "") != strings.Contains(string(reply.body), "rejected") {
			t.Errorf("unexpected resume after %q changed: %v", change, err)
		}
	}
}

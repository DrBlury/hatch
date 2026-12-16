package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/protoflow/transport"
)

const queueTopic = "stock.reserve"
const queueID = "9007199254740993"

func reviewedDelivery() queues.Entry {
	at := time.Date(2026, 1, 1, 12, 0, 45, 123456000, time.UTC)
	row := transport.DeadLetter{ID: 9007199254740993, MessageID: "stock+web/1?=A%4", CorrelationID: traceTestID, RetryCount: 2, FailedAt: at}
	return queues.Entry{ID: strconv.FormatInt(row.ID, 10), MessageID: row.MessageID, CorrelationID: row.CorrelationID, RetryCount: row.RetryCount, FailedAt: at, Revision: row.Revision(queueTopic)}
}

func writeQueuePage(w http.ResponseWriter, e queues.Entry) {
	// Deliberately include fields the metadata projection must drop.
	b, _ := json.Marshal(e)
	_, _ = fmt.Fprintf(w, `{"topic":"stock.reserve","total":1,"items":[%s,"error":"private-value","body":"private-value"}],"secret":"private-value"}`, b[:len(b)-1])
}

func TestDLQReadReviewAndConfirmedReplay(t *testing.T) {
	var posts, reads atomic.Int32
	entry := reviewedDelivery()
	traceProject(t, "replay", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.ContentLength != 0 {
			t.Error("expected a bodyless request")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			posts.Add(1)
			if r.Header.Get("Authorization") != "Bearer "+traceTestOperator || r.URL.Path != "/api/dlq/"+queueID+"/replay" || q.Get("topic") != queueTopic || q.Get("revision") != entry.Revision || len(q) != 2 {
				t.Error("incorrect replay identity or wrong credential")
			}
			_, _ = fmt.Fprintf(w, `{"id":%q,"state":"replayed","topic":"stock.reserve","token":"private-value"}`, queueID)
			return
		}
		reads.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+traceTestReader {
			t.Error("reads must use reader credentials")
		}
		switch r.URL.Path {
		case "/api/dlq/summary":
			_, _ = io.WriteString(w, `{"items":[{"topic":"audit.orders","count":0},{"topic":"stock.reserve","count":1}],"total":1,"payload":"private-value"}`)
		case "/api/dlq":
			if q.Get("topic") != queueTopic || q.Get("offset") != "0" || q.Get("limit") == "" {
				t.Error("missing page scope")
			}
			if len(q) == 4 && q.Get("id") != queueID && q.Get("message_id") != entry.MessageID && q.Get("correlation_id") != traceTestID {
				t.Error("invalid exact lookup")
			}
			if q.Get("limit") == "1" && q.Get("id") != queueID {
				t.Error("preview must use exact row lookup")
			}
			writeQueuePage(w, entry)
		case "/api/events":
			if q.Get("correlation_id") != traceTestID {
				t.Error("wrong request")
			}
			_, _ = io.WriteString(w, tracePage(traceLast, traceFirst))
		default:
			t.Error("unexpected dashboard path")
		}
	})
	t.Chdir("handlers")
	out := runCLI(t, "dlq", "--json")
	traceSafe(t, out, nil)
	var summary queues.Summary
	if json.Unmarshal([]byte(out), &summary) != nil || summary.Total != 1 || len(summary.Items) != 2 || summary.Items[1].Topic != queueTopic {
		t.Fatal("invalid queue summary")
	}
	for _, filter := range [][]string{{}, {"--id", queueID}, {"--message-id", entry.MessageID}, {"--correlation-id", entry.CorrelationID}} {
		out = runCLI(t, append([]string{"dlq", "list", queueTopic, "--json", "--limit", "17"}, filter...)...)
		traceSafe(t, out, nil)
		var page queues.Page
		if json.Unmarshal([]byte(out), &page) != nil || page.Limit != 17 || page.Total != 1 || len(page.Items) != 1 || page.Items[0] != entry || page.CapturedAt.IsZero() || len(page.Filter) != len(filter)/2 {
			t.Fatal("list must preserve exact string IDs and revision")
		}
	}
	args := []string{"dlq", "replay", queueTopic, queueID}
	out = runCLI(t, args...)
	traceSafe(t, out, nil)
	if !strings.Contains(out, "--confirm "+entry.Revision) || !strings.Contains(out, "PREVIEW") {
		t.Error("missing reviewed command")
	}
	out = runCLI(t, append(args, "--json")...)
	traceSafe(t, out, nil)
	var result struct {
		State, Topic string
		Entry        queues.Entry
	}
	if json.Unmarshal([]byte(out), &result) != nil || result.State != "preview" || result.Entry != entry || result.Topic != queueTopic {
		t.Fatal("invalid replay preview")
	}
	c, err := projectDashboard(t.Context(), "", "dlq")
	if err != nil {
		t.Fatal(err)
	}
	items, err := c.Timeline(t.Context(), entry.CorrelationID)
	if err != nil || len(items) != 2 || items[0].ID != "9" || items[1].Kind != "failed" || c.id != "" {
		t.Error("queue trace must not change the active client")
	}
	if c.CanTrace("a/b") || c.SafeLookup(traceTestReader) || c.SafeLookup("x\x1b") || !c.SafeLookup(entry.MessageID) {
		t.Error("invalid terminal filter policy")
	}
	if _, err := c.Timeline(t.Context(), traceTestReader); err == nil {
		t.Fatal("looked up a credential")
	}
	before := reads.Load()
	out, err = execute(t, append(args, "--confirm", strings.Repeat("0", 64))...)
	traceSafe(t, out, err)
	if !errors.Is(err, queues.ErrChanged) || posts.Load() != 0 || reads.Load() != before+1 {
		t.Fatal("a stale revision reached the operator endpoint")
	}
	out = runCLI(t, append(args, "--json", "--confirm", entry.Revision)...)
	traceSafe(t, out, nil)
	if json.Unmarshal([]byte(out), &result) != nil || result.State != "replayed" || result.Entry != entry || result.Topic != queueTopic || posts.Load() != 1 || reads.Load() != before+2 {
		t.Fatal("confirmation must revalidate and submit exactly once")
	}
}

func TestDLQBadInputMakesNoRequest(t *testing.T) {
	traceProject(t, "replay", func(http.ResponseWriter, *http.Request) { t.Error("invalid input reached the dashboard") })
	for _, args := range [][]string{
		{"--id", ""}, {"--id", "0"}, {"--id", "012"}, {"--id", "9223372036854775808"},
		{"--message-id", ""}, {"--message-id", strings.Repeat("x", 257)}, {"--id", "19", "--message-id", "Y"},
		{"--correlation-id", "white space"}, {"--correlation-id", traceTestAPI}, {"--message-id", traceTestOperator}, {"--correlation-id", "a" + traceTestReader},
		{"-i", "--json"}, {"list", "bad&topic"}, {"list", queueTopic, "--offset", "1000001"}, {"list", queueTopic, "--limit", "0"}, {"list", queueTopic, "--limit", "101"},
		{"list", queueTopic, "--message-id", ""}, {"list", queueTopic, "--correlation-id", " \n"}, {"list", queueTopic, "--message-id", strings.Repeat("x", 257)},
		{"list", queueTopic, "--message-id", "aa", "--id", "1"}, {"list", queueTopic, "--correlation-id", traceTestAPI}, {"list", queueTopic, "--message-id", "prefix" + traceTestOperator},
		{"replay", queueTopic, queueID, "--confirm="}, {"replay", queueTopic, queueID, "--confirm", strings.Repeat("a", 63)}, {"replay", queueTopic, queueID, "--confirm", strings.Repeat("z", 64)},
		{"replay", queueTopic, "1/../9"}, {"replay", queueTopic, "01"}, {"replay", queueTopic, "0"}, {"replay", queueTopic, "9223372036854775808"},
	} {
		out, err := execute(t, append([]string{"dlq"}, args...)...)
		traceSafe(t, out, err)
		if err == nil {
			t.Errorf("accepted invalid %s command", args[0])
		}
	}
}

func TestDLQSearchAcrossTopics(t *testing.T) {
	entry := reviewedDelivery()
	values := map[string]string{"id": queueID, "message_id": entry.MessageID, "correlation_id": traceTestID}
	var reads atomic.Int32
	traceProject(t, "replay", func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		query := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/dlq/summary" || len(query) != 1 || r.Header.Get("Authorization") != "Bearer "+traceTestReader {
			t.Error("expected one grouped read with a reader credential")
		}
		w.Header().Set("Content-Type", "application/json")
		for name, value := range query {
			if len(value) != 1 || values[name] != value[0] {
				t.Error("wrong identifier")
				return
			}
			_, _ = fmt.Fprintf(w, `{"filter":{%q:%q},"total":1,"items":[{"topic":"audit.orders","count":0},{"topic":"stock.reserve","count":1,"body":"private-value"}],"secret":"private-value"}`, name, value[0])
		}
	})
	for key, value := range values {
		out := runCLI(t, "dlq", "--"+strings.ReplaceAll(key, "_", "-"), value, "--json")
		traceSafe(t, out, nil)
		var summary queues.Summary
		if err := json.Unmarshal([]byte(out), &summary); err != nil || len(summary.Filter) != 1 || summary.Filter[key] != value || len(summary.Items) != 2 || summary.Total != 1 || summary.Items[1].Count != 1 {
			t.Fatal("invalid grouped response")
		}
	}
	out := runCLI(t, "dlq", "--correlation-id", traceTestID)
	if !strings.Contains(out, "1 match") || !strings.Contains(out, "--correlation-id <value>") || !strings.Contains(out, queueTopic) || !strings.Contains(out, traceTestID) || reads.Load() != 4 {
		t.Fatal("missing filter or redundant calls")
	}
}

func TestDLQNeverPromotesReader(t *testing.T) {
	for _, mode := range []string{"off", "read", "replay"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			entry := reviewedDelivery()
			traceProject(t, mode, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+traceTestReader {
					t.Error("unexpected escalation")
				}
				w.Header().Set("Content-Type", "application/json")
				writeQueuePage(w, entry)
			})
			if mode == "replay" {
				t.Setenv(traceOperator, "")
			}
			args := []string{"dlq", "replay", queueTopic, queueID}
			out, err := execute(t, append(args, "--confirm", entry.Revision)...)
			traceSafe(t, out, err)
			want := queues.ErrReadOnly
			if mode == "off" {
				want = errQueueUnavailable
			}
			if !errors.Is(err, want) || calls.Load() != 0 {
				t.Fatal("read-only confirmation should fail locally")
			}
			if mode != "off" {
				out = runCLI(t, args...)
				if strings.Contains(out, "--confirm") || !strings.Contains(out, "Read only") || calls.Load() != 1 {
					t.Error("reader could not inspect without write access")
				}
			}
		})
	}
}

func TestDLQReplayHandlesDenialsAndLostResponses(t *testing.T) {
	entry := reviewedDelivery()
	var calls atomic.Int32
	var code atomic.Int32
	traceProject(t, "replay", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/api/dlq/"+queueID+"/replay" {
			t.Error("unexpected fallback")
		}
		status := int(code.Load())
		if status == 0 {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		w.Header().Set("Location", "/do-not-follow")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"state":"replayed","topic":"stock.reserve","id":"23","raw_error":"private-value"}`)
	})
	c, err := projectDashboard(t.Context(), "", "dlq")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		status int
		want   error
	}{{403, errQueueDenied}, {404, queues.ErrMissing}, {412, queues.ErrChanged}, {409, nil}, {400, nil}, {501, nil}, {307, queues.ErrUnconfirmed}, {200, queues.ErrUnconfirmed}, {500, queues.ErrUnconfirmed}, {0, queues.ErrUnconfirmed}} {
		code.Store(int32(test.status))
		before := calls.Load()
		err := c.Replay(t.Context(), queueTopic, entry)
		traceSafe(t, "", err)
		if err == nil || test.want != nil && !errors.Is(err, test.want) || calls.Load() != before+1 {
			t.Errorf("status %d unexpected replay result %v", test.status, err)
		}
	}
	before := calls.Load()
	entry.RetryCount++
	if !errors.Is(c.Replay(t.Context(), queueTopic, entry), queues.ErrUnreviewable) || calls.Load() != before {
		t.Fatal("altered row reached operator endpoint")
	}
}

func TestDLQRejectsWrongPagesAndUnreviewableRows(t *testing.T) {
	var body atomic.Value
	traceProject(t, "replay", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body.Load().(string))
	})
	c, err := projectDashboard(t.Context(), "", "dlq")
	if err != nil {
		t.Fatal(err)
	}
	for _, reply := range []string{
		"null", `{"items":[{"topic":"stock","count":1}],"total":0}`,
		`{"items":[{"topic":"stock","count":1},{"topic":"stock","count":0}],"total":1}`,
		`{"items":[{"topic":"a","count":9223372036854775807},{"topic":"b","count":1}],"total":0}`,
		`{"items":[{"topic":"a","count":-1}],"total":-1}`,
		`{"items":[{"topic":"bad\u001b","count":0}],"total":0}`,
		`{"items":[{"topic":"` + traceTestReader + `","count":0}],"total":0}`,
		`{"items":[],"total":1,"total":0}`,
	} {
		body.Store(reply)
		if _, err := c.Summary(t.Context(), queues.Lookup{}); !errors.Is(err, errQueueResponse) {
			t.Error("accepted a malformed summary")
		}
	}
	for _, reply := range []string{
		`{"items":[],"total":0}`,
		`{"items":[],"total":0,"filter":{"id":"3"}}`,
		`{"items":[],"total":0,"filter":{"id":"2","message_id":"x"}}`,
		`{"items":[],"total":0,"filter":{"id":2}}`,
		`{"items":[],"total":0,"filter":{"id":"2","id":"2"}}`,
	} {
		body.Store(reply)
		if _, err := c.Summary(t.Context(), queues.Lookup{Key: "id", Value: "2"}); !errors.Is(err, errQueueResponse) {
			t.Fatal("accepted a response without the exact confirmed filter")
		}
	}
	body.Store(`{"items":[],"total":0,"filter":{"id":"2"}}`)
	if _, err := c.Summary(t.Context(), queues.Lookup{}); !errors.Is(err, errQueueResponse) {
		t.Fatal("unexpected filtered result on a plain summary")
	}
	e := reviewedDelivery()
	b, _ := json.Marshal(e)
	valid := fmt.Sprintf(`{"topic":"stock.reserve","total":1,"items":[%s]}`, b)
	q := queues.Query{Topic: queueTopic, Key: "correlation_id", Value: traceTestID, Limit: 20}
	for _, reply := range []string{
		strings.ReplaceAll(valid, "stock.reserve", "other"), strings.ReplaceAll(valid, traceTestID, "different"),
		strings.ReplaceAll(valid, queueID, "012"), strings.ReplaceAll(valid, queueID, "-1"), strings.ReplaceAll(valid, e.Revision, strings.Repeat("a", 64)),
		strings.ReplaceAll(valid, `"total":1`, `"total":-1`), strings.ReplaceAll(valid, `"total":1`, `"total":2`),
		strings.ReplaceAll(valid, `"retry_count":2`, `"retry_count":-1`), strings.ReplaceAll(valid, `"retry_count":2,`, ""),
		fmt.Sprintf(`{"topic":"stock.reserve","total":2,"items":[%s,%s]}`, b, b),
		strings.ReplaceAll(valid, e.MessageID, "unsafe\\u001b"), strings.ReplaceAll(valid, e.MessageID, traceTestOperator),
	} {
		body.Store(reply)
		if _, err := c.List(t.Context(), q); !errors.Is(err, errQueueResponse) {
			t.Error("accepted a malformed or unrelated delivery page")
		}
	}
	body.Store(strings.ReplaceAll(valid, e.Revision, ""))
	if page, err := c.List(t.Context(), q); err != nil || len(page.Items) != 1 || page.Items[0].Reviewed(queueTopic) {
		t.Fatal("legacy metadata should be inspectable only")
	}
	q.Key, q.Value, q.Limit = "id", queueID, 1
	if _, err := readDelivery(t.Context(), c, q); !errors.Is(err, queues.ErrUnreviewable) {
		t.Fatal("accepted a legacy preview for replay")
	}
	body.Store(`{"topic":"stock.reserve","total":0,"items":[]}`)
	if _, err := readDelivery(t.Context(), c, q); !errors.Is(err, queues.ErrMissing) {
		t.Fatal("missing row not recognized")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Replay(ctx, queueTopic, e); !errors.Is(err, queues.ErrUnconfirmed) {
		t.Fatal("canceled write incorrectly confirmed")
	}
}

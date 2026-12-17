package commands

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drblury/protoflow/transport/postgres"
)

func TestInterruptionReview(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "escrow", "--target", "kubernetes", "--template", "minimal", "--with-workflows", "--with-api", "--operations", "replay", "--set", "max-interruptions=3", "--skip-tidy")
	t.Chdir("escrow")
	const topic = "orders.paid.pfsub.billing"
	now := time.Now().UTC()
	digest := strings.Repeat("a", 64)
	d := postgres.Interruption{ID: 9007199254740993, Topic: topic, MessageID: "paid", CorrelationID: traceTestID, State: "held", CreatedAt: now.Add(-time.Hour), LastInterruptedAt: now, RecentInterruptions: []time.Time{now, now.Add(-time.Minute)}, Interruptions: 2, Consecutive: 2, Revision: digest}
	var reads, writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			n := reads.Add(1)
			if r.Header.Get("Authorization") != "Bearer "+traceTestReader || r.URL.Path != "/api/interruptions" || r.URL.Query().Get("topic") != topic {
				t.Error("wrong reader scope")
			}
			value := d
			if n == 3 {
				value.MessageID = traceTestAPI
			}
			if n == 4 {
				value.RecentInterruptions = nil
			}
			b, _ := json.Marshal(value)
			_, _ = fmt.Fprintf(w, `{"items":[%s,"payload":"private-value"}],"total":1,"held":1}`, b[:len(b)-1])
			return
		}
		n := writes.Add(1)
		if r.URL.Path != "/api/interruptions/"+queueID+"/release" || r.Method != "POST" || r.URL.Query().Get("revision") != digest || r.URL.Query().Get("topic") != topic ||
			r.Header.Get("X-Protoflow-Reason") != "fault-fixed" || r.Header.Get("Authorization") != "Bearer "+traceTestOperator {
			t.Error("wrong decision scope")
		}
		if n == 2 {
			w.WriteHeader(412)
			return
		}
		if n > 2 {
			panic(http.ErrAbortHandler)
		}
		_, _ = fmt.Fprintf(w, `{"id":%q,"state":"released","topic":%q}`, queueID, topic)
	}))
	t.Cleanup(server.Close)
	t.Setenv("WEBUI_PORT", strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	t.Setenv("WEBUI_ENABLED", "true")
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	t.Setenv("HATCH_API_TOKEN", traceTestAPI)
	t.Setenv(traceReader, traceTestReader)
	t.Setenv(traceOperator, traceTestOperator)
	for _, args := range [][]string{{"interruptions", topic}, {"interruptions", topic, "--json"}} {
		out := runCLI(t, args...)
		traceSafe(t, out, nil)
		if len(args) == 2 && (!strings.Contains(out, "age ") || !strings.Contains(out, now.Add(-time.Minute).Format(time.RFC3339Nano)) || !strings.Contains(out, "Last loss")) {
			t.Fatalf("delivery age or recent losses missing: %s", out)
		}
		if !strings.Contains(out, digest) || !strings.Contains(out, queueID) {
			t.Fatal(out)
		}
	}
	for range 2 {
		out, err := execute(t, "interruptions", topic, "--json")
		traceSafe(t, out, err)
		if err == nil {
			t.Fatal("accepted unsafe metadata")
		}
	}
	action := []string{"interruptions", "release", topic, queueID, "--confirm", digest}
	for _, bad := range [][]string{action, append(action, "--reason", "random reason"), {"interruptions", "hold", topic, queueID}} {
		if _, err := execute(t, bad...); err == nil {
			t.Fatal("unreviewed action")
		}
	}
	if writes.Load() != 0 {
		t.Fatal("unexpected confirmation")
	}
	action = append(action, "--reason", "fault-fixed")
	if out := runCLI(t, action...); !strings.Contains(out, "released") {
		t.Fatal(out)
	}
	for _, expected := range []string{"changed", "unconfirmed"} {
		out, err := execute(t, action...)
		traceSafe(t, out, err)
		if err == nil || !strings.Contains(err.Error(), expected) {
			t.Fatal(err)
		}
	}
	if writes.Load() != 3 {
		t.Fatal("retried an uncertain outcome")
	}
}

func TestInterruptedDeliveryDefaults(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"--target", "shared", "--set", "max-interruptions=1"},
		{"--target", "kubernetes", "--operations", "replay", "--set", "max-interruptions=-1"},
		{"--target", "kubernetes", "--operations", "replay", "--set", "max-interruptions=1000001"},
		{"--target", "local", "--with-workflows"},
	} {
		if _, err := execute(t, append([]string{"init", "testcase", "--skip-tidy"}, args...)...); err == nil {
			t.Fatalf("unsafe defaults: %v", args)
		}
	}
}

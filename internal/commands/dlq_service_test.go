package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/scaffold"
)

// Exercise the actual generated app and its pinned Protoflow server. Fail
// only the stock branch. Reposting the input would duplicate the audit.
func TestDLQGeneratedParcelRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a generated SQLite service")
	}
	t.Setenv("GOWORK", "off")
	t.Chdir(t.TempDir())
	runCLI(t, "init", "dispatch", "--from", "example:parcel-desk", "--set", "retries=1,sql-max-deliver=2,retry-initial=20ms,retry-max=40ms", "--skip-tidy")
	t.Chdir("dispatch")
	src := filepath.Join("handlers", "stock.go")
	body, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	const marker = `evt.Logger.Info("Processed Stock"`
	if strings.Count(string(body), marker) != 1 {
		t.Fatal("generated handler changed")
	}
	code := strings.Replace(string(body), `"encoding/json"`, "\"encoding/json\"\n\t\"os\"", 1)
	code = strings.Replace(code, marker, `if _,err:=os.Stat("stock.ready");err!=nil{
  f,e:=os.OpenFile("stock.calls",os.O_APPEND|os.O_WRONLY|os.O_CREATE,0600)
  if e!=nil{return nil,e}
  if _,e=f.WriteString("x");e!=nil{_ = f.Close();return nil,e}
  if e=f.Close();e!=nil{return nil,e}
  return nil,err
 }
 `+marker, 1)
	if err := os.WriteFile(src, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Minute)
	defer stop()
	if err := gomodule.Tidy(ctx, "."); err != nil {
		t.Fatal(err)
	}
	local := testEnv(t, ".env")
	for _, key := range []string{"HATCH_API_TOKEN", traceReader, traceOperator} {
		if len(local[key]) < 32 {
			t.Fatal("missing generated credential")
		}
		t.Setenv(key, local[key])
	}
	selected := ports(t)
	proc := exec.CommandContext(ctx, buildGeneratedService(t))
	proc.Env = []string{scenarioRaceOptions, "APP_BIND_HOST=127.0.0.1"}
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	t.Setenv("WEBUI_ENABLED", "true")
	for i, key := range []string{"APP_SERVER_PORT", "WEBUI_PORT", "METRICS_PORT"} {
		port := strconv.Itoa(selected[i])
		t.Setenv(key, port)
		proc.Env = append(proc.Env, key+"="+port)
	}
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		_ = proc.Wait()
		if proc.ProcessState.ExitCode() == 66 {
			t.Error("service reported a race")
		}
	}()
	api := &localAPI{address: scaffold.LoopbackAddress("127.0.0.1", selected[0]), token: local["HATCH_API_TOKEN"], client: http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}}
	awaitReadiness(t, api, http.StatusOK)
	reply, err := api.expect(ctx, "POST", "/parcels/web", `{"sku":"private-drill","quantity":3}`, "", http.StatusAccepted)
	if err != nil {
		t.Fatal(err)
	}
	id, err := api.writeID(reply)
	if err != nil {
		t.Fatal(err)
	}
	inspect := func(args ...string) string {
		raw := runCLI(t, args...)
		for _, k := range []string{"private-drill", "stock.ready", local[traceReader], local[traceOperator], api.token} {
			if strings.Contains(raw, k) {
				t.Fatal("command exposed payload, raw error or credential")
			}
		}
		return raw
	}
	page := func() queues.Page {
		raw := inspect("dlq", "list", queueTopic, "--correlation-id", id, "--json")
		var p queues.Page
		if json.Unmarshal([]byte(raw), &p) != nil {
			t.Fatal("invalid queue export")
		}
		return p
	}
	until := func(done func() bool) {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if done() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("timed out waiting for the stock delivery")
	}
	until(func() bool { return page().Total == 1 })
	row := page().Items[0]
	checkSearch := func(flag, value string, expect int64) {
		t.Helper()
		raw := inspect("dlq", flag, value, "--json")
		var summary queues.Summary
		if err := json.Unmarshal([]byte(raw), &summary); err != nil || len(summary.Filter) != 1 || summary.Total != expect || len(summary.Items) < 4 {
			t.Fatal("grouped search returned an invalid summary")
		}
		sawTopic := false
		for _, q := range summary.Items {
			if q.Topic == queueTopic {
				sawTopic = true
				if q.Count != expect {
					t.Fatal("wrong number of stock hits")
				}
			} else if q.Count != 0 {
				t.Fatal("a completed branch appeared in the search")
			}
		}
		if !sawTopic {
			t.Fatal("missing subscribed stock queue")
		}
	}
	checkSearch("--correlation-id", id, 1)
	checkSearch("--message-id", row.MessageID, 1)
	checkSearch("--id", row.ID, 1)
	checkSearch("--correlation-id", id+"-unrelated", 0)
	// Two handler calls inside each of two native deliveries. Only native
	// redeliveries increase the row counter.
	calls, err := os.ReadFile("stock.calls")
	if err != nil || string(calls) != "xxxx" || row.RetryCount != 1 {
		t.Fatal("expected 4 handler calls, 2 deliveries and one native retry")
	}
	if !row.Reviewed(queueTopic) || row.CorrelationID != id {
		t.Fatal("missing review identity")
	}
	preview := inspect("dlq", "replay", queueTopic, row.ID, "--json")
	if !strings.Contains(preview, row.Revision) || !strings.Contains(preview, "preview") || page().Total != 1 {
		t.Fatal("preview was not read-only")
	}
	if err := os.WriteFile("stock.ready", nil, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"dlq", "replay", queueTopic, row.ID, "--confirm", row.Revision, "--json"}
	if !strings.Contains(inspect(args...), "replayed") || page().Total != 0 {
		t.Fatal("failed to restore a single row")
	}
	if _, err := execute(t, args...); !errors.Is(err, queues.ErrMissing) {
		t.Fatal("repeat must fail")
	}
	checkSearch("--correlation-id", id, 0)
	var events traceSnapshot
	until(func() bool {
		raw := inspect("trace", id, "--json")
		if json.Unmarshal([]byte(raw), &events) != nil {
			t.Fatal("invalid trace")
		}
		return len(events.Items) >= 9
	})
	want := map[string]int{
		"published:orders.web": 1, "processed:orders.web": 1, "published:audit.orders": 1, "processed:audit.orders": 1,
		"published:stock.reserve": 1, "failed:stock.reserve": 2, "replayed:stock.reserve": 1, "processed:stock.reserve": 1,
	}
	for _, item := range events.Items {
		key := item.Kind + ":" + item.Topic
		if want[key] < 1 || item.CorrelationID != id || item.Topic == queueTopic && item.MessageID != row.MessageID {
			t.Fatal("unexpected, repeated or unrelated event")
		}
		want[key]--
		if want[key] == 0 {
			delete(want, key)
		}
	}
	if len(want) != 0 {
		t.Error("incomplete replay")
	}
}

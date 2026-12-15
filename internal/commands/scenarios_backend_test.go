package commands

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Keep JetStream down until PostgreSQL has accepted the entire fixture.
// Both a live reconnect and a cold start must recover the original receipts.
func TestScenarioBackend(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_COMPOSE")
	if testing.Short() || selected != "all" && !slices.Contains(strings.Split(selected, ","), "nats-jetstream") {
		t.Skip("set HATCH_TEST_COMPOSE=all or nats-jetstream")
	}
	t.Setenv("GOWORK", "off")
	t.Chdir(t.TempDir())
	p := ports(t)
	bindings := fmt.Sprintf("api=%d,dashboard=%d,metrics=%d", p[0], p[1], p[2])
	if _, err := execute(t, "init", "stock", "--scenario", "inventory", "--profile", "backend", "--port", bindings); err != nil {
		t.Fatalf("generate inventory backend: %v", err)
	}
	t.Chdir("stock")
	compose := startInventoryBackend(t)
	dir, project, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	api, err := projectAPI(t.Context(), dir, project)
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := exerciseFiles(t.Context(), dir, project)
	if err != nil || len(steps) != 16 {
		t.Fatalf("expected 16 inventory commands, got %d: %v", len(steps), err)
	}
	awaitReadiness(t, api, http.StatusOK)
	for _, scope := range []string{"reconnect", "restart"} {
		t.Logf("queueing %s fixture while JetStream is offline", scope)
		compose("stop", "--timeout", "5", "broker")
		awaitReadiness(t, api, http.StatusServiceUnavailable)
		public := *api
		public.token = ""
		if _, err := public.expect(t.Context(), "GET", "/healthz", "", "", http.StatusOK); err != nil {
			t.Fatal(err)
		}
		path := "/warehouses/" + scope
		refs := queueInventory(t, api, path, steps)
		if scope == "restart" {
			// Remove process memory from the recovery path while all commands
			// are still pending. Compose keeps the PostgreSQL data volume.
			compose("stop", "--timeout", "10", "service", "database")
			compose("start", "database", "broker", "service")
		} else {
			compose("start", "broker")
		}
		awaitReadiness(t, api, http.StatusOK)
		checkInventoryRecovery(t, api, scope, refs)
		if err := api.exerciseReplay(t.Context(), path, refs[0], steps[0]); err != nil {
			t.Fatalf("replay after %s: %v", scope, err)
		}
	}
	t.Run("last-unit", func(t *testing.T) { reserveLastUnit(t, api) })
}

func startInventoryBackend(t *testing.T) func(...string) {
	t.Helper()
	// Use only the generated ports and credentials, even when running from
	// another service's shell. Do not copy secrets into command arguments.
	for key := range testEnv(t, ".env") {
		if _, set := os.LookupEnv(key); set {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	id := "hatch-inventory-" + strings.ToLower(rand.Text())
	docker := func(ctx context.Context, args ...string) error {
		opts := []string{"compose", "-p", id, "-f", "docker-compose.yml", "--env-file", ".env"}
		cmd := exec.CommandContext(ctx, "docker", append(opts, args...)...)
		// Compose assigns ephemeral host ports to dependencies. Inside the
		// network the service still uses their standard ports.
		cmd.Env = append(os.Environ(), "HATCH_NATS_PORT=0", "HATCH_DB_PORT=0", "HATCH_KV_PORT=0")
		return cmd.Run() // keep Compose logs and interpolated values private
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := docker(ctx, "down", "--volumes", "--rmi", "local", "--timeout", "10"); err != nil {
			t.Errorf("clean up %s: %v", id, err)
		}
	})
	// Bound the entire Compose session independently of teardown. On a
	// stalled build the cleanup above still has time to remove the project.
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Minute)
	t.Cleanup(cancel)
	run := func(args ...string) {
		t.Helper()
		if err := docker(ctx, args...); err != nil {
			t.Fatalf("docker compose %s: %v", strings.Join(args, " "), err)
		}
	}
	run("up", "--build", "-d", "--wait", "--wait-timeout", "120")
	return run
}

func queueInventory(t *testing.T, api *localAPI, path string, steps []exerciseStep) []receiptRef {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	refs := make([]receiptRef, len(steps))
	for i, step := range steps {
		reply, err := api.callWithKey(ctx, "POST", path+"/commands", bytes.NewReader(step.Command), "", exerciseKey(i))
		if err != nil || reply.code != http.StatusAccepted {
			t.Fatalf("submit command %d: HTTP %d, %v", i+1, reply.code, err)
		}
		ref, err := api.operation(reply)
		if err != nil || ref.sequence != uint64(i+1) {
			t.Fatalf("unexpected acknowledgement for command %d: %v", i+1, err)
		}
		refs[i] = ref
	}
	if err := api.exerciseReplay(ctx, path, refs[0], steps[0]); err != nil {
		t.Fatalf("pending replay: %v", err)
	}
	conflict, err := api.callWithKey(ctx, "POST", path+"/commands", strings.NewReader(holdUnit(1)), "", exerciseKey(0))
	if err != nil || conflict.code != http.StatusConflict {
		t.Fatalf("conflicting retry: HTTP %d, %v", conflict.code, err)
	}
	pending, err := api.expect(ctx, "GET", refs[0].path, "", "", http.StatusAccepted)
	var op operationRecord
	if err != nil || pending.header.Get("Retry-After") == "" || json.Unmarshal(pending.body, &op) != nil ||
		op.State != "pending" || op.Correlation != refs[0].requestID {
		t.Fatalf("missing pending receipt or retry advice: %v", err)
	}
	snapshot, err := api.expect(ctx, "GET", path, "", "", http.StatusOK)
	var counts struct{ Accepted, Processed int }
	if err != nil || json.Unmarshal(snapshot.body, &counts) != nil || counts.Accepted != len(steps) || counts.Processed != 0 {
		t.Fatalf("expected %d queued and zero processed commands: %v", len(steps), err)
	}
	return refs
}

func checkInventoryRecovery(t *testing.T, api *localAPI, scope string, refs []receiptRef) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if _, err := api.readReceipt(ctx, refs[len(refs)-1]); err != nil {
		t.Fatalf("last command after %s: %v", scope, err)
	}
	out, err := execute(t, "exercise", "--check", scope, "--timeout", "30s", "--json")
	var checked exerciseReport
	if err != nil || json.Unmarshal([]byte(out), &checked) != nil || !checked.OK || !checked.ReadOnly ||
		checked.Applied != 12 || checked.Rejected != 4 || len(checked.Steps) != len(refs) {
		t.Fatalf("inventory verification after %s failed: %v", scope, err)
	}
	for i, step := range checked.Steps {
		ref := refs[i]
		if step.Sequence != ref.sequence || "/operations/"+step.ID != ref.path || step.Correlation != ref.requestID {
			t.Fatalf("command %d lost its original identity or position after %s", i+1, scope)
		}
	}
}

func holdUnit(order int) string {
	return fmt.Sprintf(`{"action":"hold","reservation_id":"SO-%d","items":[{"sku":"KIT","quantity":1}]}`, order)
}

func reserveLastUnit(t *testing.T, api *localAPI) {
	t.Helper()
	const path = "/warehouses/last-unit"
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	seed := exerciseStep{
		Command: json.RawMessage(`{"action":"receive","receipt_id":"IN-1","items":[{"sku":"KIT","quantity":1}]}`),
		State:   "applied",
		Outcome: "received",
	}
	if _, err := api.exerciseWrite(ctx, path, 0, seed); err != nil {
		t.Fatal(err)
	}
	// Either client may win. The first hold in the journal must be the
	// only one to succeed, regardless of which HTTP response arrived first.
	var submissions [2]struct {
		reply localResponse
		err   error
	}
	start := make(chan struct{})
	var writers sync.WaitGroup
	for i := range submissions {
		writers.Go(func() {
			<-start
			submissions[i].reply, submissions[i].err = api.callWithKey(ctx, "POST", path+"/commands",
				strings.NewReader(holdUnit(i+1)), "", exerciseKey(i+1))
		})
	}
	close(start)
	writers.Wait()
	var decisions [2]string
	for _, s := range submissions {
		if s.err != nil || s.reply.code != http.StatusAccepted {
			t.Fatalf("concurrent hold: HTTP %d, %v", s.reply.code, s.err)
		}
		ref, err := api.operation(s.reply)
		if err != nil || ref.sequence < 2 || ref.sequence > 3 {
			t.Fatalf("unexpected hold acknowledgement: %v", err)
		}
		saved, err := api.readReceipt(ctx, ref)
		var op operationRecord
		if err != nil || json.Unmarshal(saved.body, &op) != nil {
			t.Fatalf("missing hold receipt: %v", err)
		}
		decisions[ref.sequence-2] = op.State
	}
	if decisions != [2]string{"applied", "rejected"} {
		t.Fatal("only the first queued hold should succeed")
	}
	snapshot, err := api.expect(ctx, "GET", path, "", "", http.StatusOK)
	var warehouse struct {
		Data struct {
			Stock map[string]struct{ Available, Held, Committed int }
		}
	}
	if err != nil || json.Unmarshal(snapshot.body, &warehouse) != nil {
		t.Fatalf("missing warehouse snapshot: %v", err)
	}
	if stock := warehouse.Data.Stock["KIT"]; stock.Available != 0 || stock.Held != 1 || stock.Committed != 0 {
		t.Fatal("expected exactly one held unit and no remaining stock")
	}
}

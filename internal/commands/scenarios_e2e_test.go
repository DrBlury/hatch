package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/gomodule"
)

// GOFLAGS=-race also instruments the child binaries. Stop at the first
// report even though the service logs stay private.
const scenarioRaceOptions = "GORACE=halt_on_error=1 atexit_sleep_ms=0"

// Build the actual CLI once and drive every generated service over HTTP.
// The second process must recover the first process's decisions from SQLite.
func TestScenarioEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the Hatch CLI and three standalone SQLite services")
	}
	t.Setenv("GOWORK", "off")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	build := func(t *testing.T, dir, pkg string) string {
		t.Helper()
		binary := filepath.Join(t.TempDir(), "app.exe")
		cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", binary, pkg)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("building %s: %v\n%s", pkg, err, output)
		}
		return binary
	}
	hatch := build(t, ".", "../../cmd/hatch")
	for _, tc := range []struct {
		name, collection  string
		applied, rejected int
	}{
		{"inventory", "warehouses", 12, 4},
		{"reconciliation", "accounts", 11, 4},
		{"rollout", "deployments", 9, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var port, token string
			run := func(success bool, args ...string) []byte {
				t.Helper()
				callCtx, stop := context.WithTimeout(ctx, 60*time.Second)
				defer stop()
				cmd := exec.CommandContext(callCtx, hatch, args...)
				cmd.Dir = dir
				// Use only the generated .env. The developer's credentials, database,
				// broker and proxy settings must not reach the local test service.
				cmd.Env = []string{"HATCH_NO_MOTION=1", scenarioRaceOptions}
				if port != "" {
					cmd.Env = append(cmd.Env, "APP_SERVER_PORT="+port)
				}
				var diag bytes.Buffer
				cmd.Stderr = &diag
				raw, err := cmd.Output()
				if token == "" {
					// Provisioning has no known token to redact yet.
					diag.Reset()
				}
				if token != "" && (bytes.Contains(raw, []byte(token)) || strings.Contains(diag.String(), token)) {
					t.Fatal("local API credential appeared in CLI output")
				}
				if callCtx.Err() != nil || success != (err == nil) {
					t.Fatalf("hatch %s: unexpected result %v, %s", args[0], err, diag.String())
				}
				return raw
			}
			created := run(true, "init", "sample", "--scenario", tc.name, "--profile", "local", "--skip-tidy")
			dir = filepath.Join(dir, "sample")
			env := testEnv(t, filepath.Join(dir, ".env"))
			token = env["HATCH_API_TOKEN"]
			if token == "" || bytes.Contains(created, []byte(token)) {
				t.Fatal("local profile did not provision a private credential")
			}
			// Use the same bounded retry policy as hatch init, keeping Go's
			// dependency resolution environment separate from the app's.
			if err := gomodule.Tidy(ctx, dir); err != nil {
				t.Fatal(err)
			}
			binary := build(t, dir, ".")
			port, stop := startScenarioService(t, ctx, dir, binary)
			const scope = "demo.01"
			if tc.name == "inventory" {
				// A missing SKU list passes the structural schema but violates
				// the hold rule. Step 5 must fail before steps 1–4 can commit.
				restore := replaceExerciseCommand(t, dir, 4, `{"action":"hold","reservation_id":"WAIT"}`)
				var broken exerciseReport
				if err := json.Unmarshal(run(false, "exercise", "--scope", scope, "--json"), &broken); err != nil || broken.OK || len(broken.Steps) != 0 {
					t.Fatal("invalid command left a partial exercise")
				}
				restore()
			}
			path := "/" + tc.collection + "/" + scope
			var initial exerciseReport
			if err := json.Unmarshal(run(true, "exercise", "--scope", scope, "--json"), &initial); err != nil {
				t.Fatal(err)
			}
			if !initial.OK || initial.ReadOnly || initial.Scenario != tc.name || initial.Scope != scope || initial.Path != path ||
				initial.Applied != tc.applied || initial.Rejected != tc.rejected || len(initial.Steps) != tc.applied+tc.rejected ||
				!initial.ReplayChecked || !initial.ConflictChecked {
				t.Fatal("incorrect decisions, replay or conflict checks")
			}
			before := run(true, "request", path)
			var snapshot struct{ Data json.RawMessage }
			want, err := os.ReadFile(filepath.Join(dir, "expected.json"))
			if err != nil || json.Unmarshal(before, &snapshot) != nil || !sameDocument(snapshot.Data, want) {
				t.Fatal("stored projection differs from expected.json")
			}
			stop()
			if file, err := os.Stat(filepath.Join(dir, env["DATABASE_URL"])); err != nil || file.Size() == 0 {
				t.Fatal("missing SQLite journal")
			}

			// A GET-only proxy catches accidental submissions even when the
			// idempotency ledger would otherwise hide them from snapshot checks.
			restarted, _ := startScenarioService(t, ctx, dir, binary)
			proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "127.0.0.1:" + restarted})
			proxy.Transport = &http.Transport{DisableKeepAlives: true}
			var sawSnapshot, sawHistory atomic.Bool
			var receiptReads atomic.Int32
			observer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Error("read-only check attempted a write")
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				if strings.HasPrefix(r.URL.Path, "/operations/") {
					receiptReads.Add(1)
				}
				switch r.URL.Path {
				case path:
					sawSnapshot.Store(true)
				case path + "/history":
					sawHistory.Store(true)
				}
				proxy.ServeHTTP(w, r)
			}))
			defer observer.Close()
			port = strconv.Itoa(observer.Listener.Addr().(*net.TCPAddr).Port)
			var checked exerciseReport
			if err := json.Unmarshal(run(true, "exercise", "--check", scope, "--json"), &checked); err != nil {
				t.Fatal(err)
			}
			if int(receiptReads.Load()) != len(initial.Steps) || !sawSnapshot.Load() || !sawHistory.Load() || !checked.OK || !checked.ReadOnly || checked.ReplayChecked || checked.ConflictChecked ||
				checked.Applied != initial.Applied || checked.Rejected != initial.Rejected || !slices.Equal(checked.Steps, initial.Steps) {
				t.Fatal("read-only check did not recover the original receipts")
			}
			if tc.name == "inventory" {
				// This new command would also be rejected without changing stock.
				// Checking decisions alone must not relabel an existing receipt.
				restore := replaceExerciseCommand(t, dir, 2, `{"action":"confirm","reservation_id":"UNRELATED"}`)
				var stale exerciseReport
				if err := json.Unmarshal(run(false, "exercise", "--check", scope, "--json"), &stale); err != nil || stale.OK {
					t.Fatal("changed fixture passed history verification")
				}
				restore()
			}
			var duplicate exerciseReport
			if err := json.Unmarshal(run(false, "exercise", "--scope", scope, "--json"), &duplicate); err != nil ||
				duplicate.OK || duplicate.ReadOnly || len(duplicate.Steps) != 0 {
				t.Fatal("an existing scope should be rejected before the first write")
			}
			var missing exerciseReport
			if err := json.Unmarshal(run(false, "exercise", "--check", "missing", "--json"), &missing); err != nil ||
				missing.OK || !missing.ReadOnly || len(missing.Steps) != 0 {
				t.Fatal("missing scope should fail without submitting commands")
			}
			if after := run(true, "request", path); !sameDocument(before, after) {
				t.Fatal("scope changed during restart or verification")
			}
		})
	}
}

func startScenarioService(t *testing.T, parent context.Context, dir, binary string) (string, func()) {
	t.Helper()
	return startGeneratedService(t, parent, dir, binary, nil)
}

func startGeneratedService(t *testing.T, parent context.Context, dir, binary string, output io.Writer) (string, func()) {
	t.Helper()
	selected := ports(t)
	port := strconv.Itoa(selected[0])
	ctx, cancel := context.WithCancel(parent)
	proc := exec.CommandContext(ctx, binary)
	proc.Dir = dir
	proc.Stdout = output
	proc.Env = []string{scenarioRaceOptions, "APP_BIND_HOST=127.0.0.1", "METRICS_BIND_HOST=127.0.0.1", "APP_SERVER_PORT=" + port,
		fmt.Sprintf("WEBUI_PORT=%d", selected[1]), fmt.Sprintf("METRICS_PORT=%d", selected[2])}
	if err := proc.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	// CommandContext terminates the direct binary on every OS, including
	// Windows. Always reap it before deleting the executable or database.
	stop := sync.OnceFunc(func() {
		cancel()
		_ = proc.Wait()
		if proc.ProcessState.ExitCode() == 66 {
			t.Error("generated service exited with a race detector failure")
		}
	})
	t.Cleanup(stop)
	api := &localAPI{address: "127.0.0.1:" + port, client: http.Client{
		Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
	}}
	awaitReadiness(t, api, http.StatusOK)
	return port, stop
}

func replaceExerciseCommand(t *testing.T, dir string, index int, command string) func() {
	t.Helper()
	path := filepath.Join(dir, "exercise.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var steps []exerciseStep
	if err = json.Unmarshal(raw, &steps); err != nil {
		t.Fatal(err)
	}
	steps[index].Command = json.RawMessage(command)
	changed, err := json.Marshal(steps)
	if err != nil {
		t.Fatal(err)
	}
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(changed)
	return func() { write(raw) }
}

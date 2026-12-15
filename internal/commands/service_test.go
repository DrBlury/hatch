package commands

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Exercise the actual generated module. Template string comparisons alone
// cannot catch API drift, dependency resolution failures, or startup panics.
func TestGeneratedService(t *testing.T) {
	if testing.Short() {
		t.Skip("requires the Go toolchain and generated module dependencies")
	}
	t.Chdir(t.TempDir())
	t.Setenv("GOWORK", "off")
	for _, tc := range []struct {
		name   string
		extras bool
	}{
		{"orders", false},
		{"simulation", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags := []string{"init", tc.name, "--template", "minimal", "--with-database", "--with-otel"}
			if tc.extras {
				flags = append(flags, "--with-examples", "--with-simulator", "--with-api", "--with-probes")
			}
			runCLI(t, flags...)
			t.Chdir(tc.name)
			cfg, err := effectiveConfig(".env", false)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Protoflow.PubSubSystem != "channel" || cfg.Protoflow.WebUIEnabled || cfg.Protoflow.MetricsEnabled {
				t.Fatal("generated .env does not match the selected transport and monitoring options")
			}
			if !tc.extras {
				// A project without consumers must still pass its own tests.
				runCLI(t, "doctor")
				buildGeneratedService(t)
				for _, kind := range []string{"json", "proto", "cloudevents", "raw"} {
					runCLI(t, "add", "Order"+kind, "--type", kind, "--consume", "orders."+kind, "--publish", "out."+kind)
					runCLI(t, "add", "Sink"+kind, "--type", kind, "--consume", "out."+kind)
				}
				runner := filepath.Join(t.TempDir(), "try.exe")
				cmd := exec.Command("go", "build", "-mod=readonly", "-o", runner, "./cmd/try")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("build try: %v %s", err, out)
				}
				for _, kind := range []string{"json", "proto", "cloudevents", "raw"} {
					args := []string{"orders." + kind}
					if kind == "cloudevents" {
						args = append([]string{"-cloudevent"}, args...)
					}
					try := exec.CommandContext(t.Context(), runner, args...)
					try.Stdin = strings.NewReader(`{"id":"test"}`)
					if out, err := try.CombinedOutput(); err != nil || !strings.Contains(string(out), "out."+kind) {
						t.Fatalf("try %s: %v %s", kind, err, out)
					}
				}
			}
			runCLI(t, "doctor")
			binary := buildGeneratedService(t)
			if tc.extras && runtime.GOOS != "windows" {
				testEventDelivery(t, binary)
			}
		})
	}
}

func buildGeneratedService(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "service.exe")
	cmd := exec.Command("go", "build", "-mod=readonly", "-o", binary, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building generated service: %v\n%s", err, out)
	}
	return binary
}

func testEventDelivery(t *testing.T, binary string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	// Keep the test independent of the developer's transport and database.
	cmd.Env = []string{"PUB_SUB_SYSTEM=channel", "APP_SERVER_PORT=0", "WEBUI_ENABLED=false", "METRICS_ENABLED=false"}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	delivered := false
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintln(&logs, line)
		if !delivered && strings.Contains(line, "Simulator event processed successfully") {
			delivered = true
			if err := cmd.Process.Signal(os.Interrupt); err != nil {
				t.Error(err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		cancel()
		t.Error(err)
	}
	if err := cmd.Wait(); err != nil || !delivered {
		t.Fatalf("expected event delivery and clean shutdown: %v\n%s", err, logs.String())
	}
}

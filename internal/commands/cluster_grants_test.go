package commands

import (
	"strings"
	"testing"
)

func TestDatabaseGrants(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "payments", "--target", "kubernetes", "--operations", "read", "--skip-tidy")
	t.Chdir("payments")
	for _, bad := range []string{"", "public", "PUBLIC", "pg_signal_backend", "postgres", "9example", "a,b", "abc\"; --", "example\nadmin", strings.Repeat("a", 64)} {
		if _, err := execute(t, "cluster", "grants", "--role", bad); err == nil {
			t.Errorf("accepted role %q", bad)
		}
	}
	if _, err := execute(t, "cluster", "grants", "--role", "app", "--scaler-role", "app"); err == nil {
		t.Fatal("same app and scaler")
	}
	const app = "payments_app"
	grants := runCLI(t, "cluster", "grants", "--role", app, "--scaler-role", "queue_reader")
	for _, valid := range []string{"BEGIN;", `GRANT SELECT, INSERT ON TABLE protoflow.dead_letter_queue TO "payments_app";`, `GRANT SELECT (topic, status, available_at) ON TABLE protoflow.messages TO "queue_reader";`, "SELECT (state) ON TABLE protoflow.workflows", "COMMIT;"} {
		if !strings.Contains(grants, valid) {
			t.Fatal(valid, grants)
		}
	}
	for _, bad := range []string{"ALL TABLES", "ALL PRIVILEGES", "GRANT CREATE", "GRANT DELETE ON TABLE protoflow.dead_letter_queue", "operations_sessions", "PASSWORD", "GRANT OPTION"} {
		if strings.Contains(grants, bad) {
			t.Fatal(bad)
		}
	}
	if strings.Count(grants, `"queue_reader"`) != 2 {
		t.Fatal("extra scaler privileges")
	}
	if !strings.Contains(runCLI(t, "cluster", "grants", "--role", app, "--oidc"), "UPDATE (expires_at) ON TABLE protoflow.operations_sessions") {
		t.Fatal("session grants")
	}
	t.Chdir("..")
	runCLI(t, "init", "shared-db", "--target", "shared", "--operations", "off", "--skip-tidy")
	t.Chdir("shared-db")
	if !strings.Contains(runCLI(t, "cluster", "grants", "--role", "shared_app"), "SELECT (id) ON TABLE protoflow.operations_audit") {
		t.Fatal("retention count")
	}
	for _, extra := range [][]string{{"--oidc"}, {"--scaler-role", "queue_reader"}} {
		if _, err := execute(t, append([]string{"cluster", "grants", "--role", app}, extra...)...); err == nil {
			t.Fatal("unexpected Kubernetes role for shared target")
		}
	}
}

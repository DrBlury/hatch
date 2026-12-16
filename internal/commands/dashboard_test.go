package commands

import (
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestDashboardRoles(t *testing.T) {
	t.Chdir(t.TempDir())
	const reader = "PROTOFLOW_OPERATIONS_READ_TOKEN"
	const writer = "PROTOFLOW_OPERATIONS_TOKEN"
	for _, args := range [][]string{{"--operations", "admin"}, {"--operations", ""}, {"--operations", "replay", "--database", "sqlite"}, {"--operations", "read", "--with-webui=false"}, {"--operations", "replay", "--transport", "sqlite", "--set", "poison-queue=oops"}} {
		if _, err := execute(t, append([]string{"init", "invalid", "--skip-tidy"}, args...)...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	runCLI(t, "init", "defaults", "--profile", "backend", "--skip-tidy")
	runCLI(t, "init", "counter", "--profile", "full", "--operations", "off", "--skip-tidy")
	runCLI(t, "init", "disabled", "--profile", "local", "--with-webui=false", "--skip-tidy")
	runCLI(t, "init", "plain", "--template", "pipeline", "--skip-tidy")
	runCLI(t, "init", "flow", "--template", "minimal", "--operations", "read", "--skip-tidy")
	for _, name := range []string{"defaults", "counter", "disabled", "plain", "flow"} {
		p, err := scaffold.LoadProject(name + "/hatch.yaml")
		if err != nil {
			t.Fatal(err)
		}
		v := testEnv(t, name+"/.env")
		expected := name == "defaults" || name == "flow"
		if (v[reader] != "") != expected || v[writer] != "" || expected && !p.WebUIEnabled {
			t.Fatalf("incorrect role for %s", name)
		}
		t.Setenv(writer, strings.Repeat("x", 40))
		c, err := serviceconfig.FromValues(v, p.Defaults())
		if err != nil {
			t.Fatal(err)
		}
		if c.Protoflow.OperationsToken != "" || c.Protoflow.OperationsReadToken != v[reader] {
			t.Error("an inherited key granted access")
		}
	}
	if err := os.Unsetenv(writer); err != nil {
		t.Fatal(err)
	}
	for _, transport := range []string{"sqlite", "postgres"} {
		t.Run(transport, func(t *testing.T) {
			runCLI(t, "init", transport, "--profile", "local", "--transport", transport, "--operations", "replay", "--skip-tidy")
			t.Chdir(transport)
			v := testEnv(t, ".env")
			if v["POISON_QUEUE"] != "" || len(v[reader]) != 64 || len(v[writer]) != 64 || v[writer] == v[reader] {
				t.Fatal("incorrect replay defaults")
			}
			p, err := scaffold.LoadProject("hatch.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if err = serviceconfig.ValidateFile(v, p.Defaults()); err != nil {
				t.Fatal(err)
			}
			for key, value := range map[string]string{reader: v["HATCH_API_TOKEN"], writer: v[reader], "PUB_SUB_SYSTEM": "channel", "POISON_QUEUE": "gone"} {
				bad := maps.Clone(v)
				bad[key] = value
				err = serviceconfig.ValidateFile(bad, p.Defaults())
				if err == nil || strings.Contains(err.Error(), v[reader]) || strings.Contains(err.Error(), v["HATCH_API_TOKEN"]) {
					t.Errorf("validation for %s", key)
				}
			}
			for _, value := range []string{"", "too-short", strings.Repeat("z", 257), strings.Repeat("z", 38) + " "} {
				bad := maps.Clone(v)
				bad[reader] = value
				if serviceconfig.ValidateFile(bad, p.Defaults()) == nil {
					t.Fatal("accepted unusable token")
				}
			}
			for _, mode := range [][]string{nil, {"--dry-run"}} {
				args := append([]string{"setup", "--set", "poison-queue=unreachable"}, mode...)
				if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), "native SQL dead letters") {
					t.Fatalf("setup should explain the replay conflict for %q, got %v", mode, err)
				}
				if !maps.Equal(testEnv(t, ".env"), v) {
					t.Fatal("rejected setup changed a local value")
				}
			}
			out := runCLI(t, "secrets", "rotate", writer) + runCLI(t, "config", "--json")
			after := testEnv(t, ".env")
			if after[reader] != v[reader] || after[writer] == v[writer] || strings.Contains(out, v[reader]) || strings.Contains(out, v[writer]) || strings.Contains(out, after[writer]) {
				t.Fatal("unsafe key rotation or output")
			}
		})
	}
}

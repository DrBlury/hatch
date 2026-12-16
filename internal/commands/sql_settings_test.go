package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

const sqlMaxKey = "PROTOFLOW_SQL_MAX_DELIVER"

func TestSQLDeliverySettings(t *testing.T) {
	for _, test := range []struct{ transport, automatic string }{{"sqlite", "1"}, {"postgres", "4"}} {
		t.Run(test.transport, func(t *testing.T) {
			t.Chdir(t.TempDir())
			runCLI(t, "init", "inbox", "--transport", test.transport, "--operations", "replay", "--skip-tidy")
			t.Chdir("inbox")
			contents := func(path string) string {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			for _, name := range []string{".env", ".env.example"} {
				if testEnv(t, name)[sqlMaxKey] != test.automatic {
					t.Fatal("transport default changed")
				}
			}
			before := contents(".env")
			if strings.Contains(contents(scaffold.Manifest), sqlMaxKey) {
				t.Fatal("env leaked into recipe")
			}
			if !strings.Contains(contents("internal/serviceconfig/config.go"), sqlMaxKey) {
				t.Error("service missing delivery control")
			}
			if !strings.Contains(contents("README.md"), "hatch dlq") {
				t.Error("missing recovery guidance")
			}
			for _, bad := range []string{"-1", "0", "17", "many", "1.5"} {
				if _, err := execute(t, "setup", "--set", "sql-max-deliver="+bad); err == nil || !strings.Contains(err.Error(), "sql-max-deliver") {
					t.Errorf("accepted invalid delivery count %s", bad)
				}
			}
			dry := runCLI(t, "setup", "--set", "sql-max-deliver=2,retries=1", "--dry-run")
			if !strings.Contains(dry, sqlMaxKey) || contents(".env") != before {
				t.Fatal("dry run wrote or omitted setting")
			}
			text := runCLI(t, "setup", "--set", "sql-max-deliver=2,retries=1")
			if !strings.Contains(text, "2 SQL × 2 handler = 4 calls") {
				t.Fatal("missing call estimate")
			}
			dir, p, err := currentProject()
			if err != nil {
				t.Fatal(err)
			}
			local, _, err := setupProject(dir, p)
			if err != nil || local.Setting("sql-max-deliver") != "2" {
				t.Fatal("local editors missed setting")
			}
			cfg, err := serviceconfig.Load(".env", p.Defaults(), false)
			if err != nil || cfg.Protoflow.SQLMaxDeliver != 2 || cfg.Protoflow.RetryMaxRetries != 1 {
				t.Fatal("settings not forwarded to runtime")
			}
			t.Setenv(sqlMaxKey, "16")
			var report struct{ Settings map[string]string }
			if json.Unmarshal([]byte(runCLI(t, "config", "--json")), &report) != nil || report.Settings["sql-max-deliver"] != "16" {
				t.Fatal("ignored environment override")
			}
			t.Setenv(sqlMaxKey, "17")
			if _, err := execute(t, "config"); err == nil || !strings.Contains(err.Error(), sqlMaxKey) {
				t.Fatal("accepted out-of-range process setting")
			}
		})
	}
}

func TestSQLDeliveryRecipeAndLegacyCheckout(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := execute(t, "init", "not-sql", "--transport", "channel", "--set", "sql-max-deliver=3", "--skip-tidy"); err == nil {
		t.Fatal("accepted SQL setting without SQL transport")
	}
	runCLI(t, "init", "pick", "--from", "example:parcel-desk", "--set", "sql-max-deliver=2,retries=0", "--skip-tidy")
	runCLI(t, "init", "again", "--from", filepath.Join("pick", scaffold.Manifest), "--skip-tidy")
	if testEnv(t, filepath.Join("again", ".env"))[sqlMaxKey] != "2" {
		t.Fatal("recipe lost SQL setting")
	}
	runCLI(t, "init", "prior", "--from", "example:parcel-desk", "--skip-tidy")
	t.Chdir("prior")
	// Emulate a checkout from before the generated config exposed a knob.
	for _, name := range []string{".env", ".env.example"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.Replace(string(data), sqlMaxKey+"=1\n", "", 1)
		if err := os.WriteFile(name, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runCLI(t, "setup", "--set", "level=debug")
	if _, ok := testEnv(t, ".env")[sqlMaxKey]; ok {
		t.Fatal("silently upgraded settings")
	}
	if strings.Contains(runCLI(t, "config", "--json"), "sql-max-deliver") {
		t.Error("advertised unsupported control")
	}
	if _, err := execute(t, "setup", "--set", "sql-max-deliver=2"); err == nil || !strings.Contains(err.Error(), "older service") {
		t.Error("ignored a setting that the older checkout cannot read")
	}
	dir, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	actual, _, err := setupProject(dir, p)
	if err != nil || actual.Setting("sql-max-deliver") != "" {
		t.Error("interactive setup exposed unavailable field")
	}
	if err := os.Remove(".env"); err != nil {
		t.Fatal(err)
	}
	actual, fresh, err := setupProject(dir, p)
	if err != nil || !fresh || actual.Setting("sql-max-deliver") != "" {
		t.Error("older clone exposed a new control")
	}
	runCLI(t, "setup")
}

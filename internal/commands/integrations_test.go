package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestIntegrationFlags(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var items map[string][]scaffold.Integration
	if err := json.Unmarshal([]byte(runCLI(t, "integrations", "--json")), &items); err != nil {
		t.Fatal(err)
	}
	if len(items["databases"]) != len(scaffold.Databases) || len(items["tools"]) != len(scaffold.DeveloperTools) || len(items["kv"]) != len(scaffold.KeyValues) {
		t.Fatalf("catalog: %v", items)
	}
	t.Setenv("HATCH_MAILPIT_PORT", "8205")
	out := runCLI(t, "init", "bench", "--template", "orders", "--database", "postgres", "--kv", "redis", "--with-kv-api", "--tools", "adminer,mailpit", "--tools", "grafana,redis-commander", "--skip-tidy")
	for _, want := range []string{"hatch stack deps", "hatch dev", "http://localhost:8205", "http://localhost:9091"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %s", want, out)
		}
	}
	t.Chdir("bench")
	runCLI(t, "doctor", "--skip-tests")
	if output := runCLI(t, "stack", "deps", "--dry-run"); !strings.Contains(output, "up -d --wait database kv adminer mailpit grafana redis-commander prometheus") {
		t.Fatal(output)
	}
	for _, cmd := range []string{"status", "logs", "down", "up"} {
		if output := runCLI(t, "stack", cmd, "--dry-run"); !strings.Contains(output, "docker compose -f docker-compose.yml") {
			t.Fatal(output)
		}
	}
	if _, err := execute(t, "stack", "unknown", "--dry-run"); err == nil {
		t.Fatal("accepted invalid operation")
	}
	if out = runCLI(t, "inspect"); !strings.Contains(out, "/kv/{key}") || !strings.Contains(out, "postgres") {
		t.Fatal(out)
	}
	runCLI(t, "api", "add-resource", "Item", "--properties", "title:string")
	if _, err := os.Stat("internal/resource/sql.go"); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "doctor", "--skip-tests")
	t.Chdir(dir)
	runCLI(t, "init", "copy", "--from", filepath.Join("bench", scaffold.Manifest), "--database", "memory", "--kv", "bbolt", "--tools=", "--skip-tidy")
	t.Chdir("copy")
	p, err := scaffold.LoadProject(scaffold.Manifest)
	if err != nil || p.DB() != "memory" || p.WithDatabase || len(p.Tools) != 0 || p.KV != "bbolt" || !p.WithKVAPI {
		t.Fatalf("flag overrides: %+v %v", p, err)
	}
	if output := runCLI(t, "stack", "deps", "--dry-run"); !strings.Contains(output, "No external dependencies") {
		t.Fatal(output)
	}
	runCLI(t, "doctor", "--skip-tests")
}

func TestIncompatibleOptions(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"--database", "unknown"}, {"--database", "postgres", "--with-database"}, {"--kv", "other"},
		{"--template", "cache", "--kv", "none"}, {"--template", "cache", "--with-kv-api=false"},
		{"--with-kv-api", "--with-api=false"}, {"--tools", "mailpit,mailpit"},
		{"--tools", "adminer", "--database", "sqlite"}, {"--tools", "redis-commander", "--kv", "memcached"},
		{"--tools", "grafana", "--with-metrics=false"}, {"--tools", "jaeger", "--with-otel=false"},
	} {
		if _, err := execute(t, append([]string{"init", "invalid", "--skip-tidy"}, args...)...); err == nil {
			t.Errorf("accepted %v", args)
		}
		if _, err := os.Stat("invalid"); !os.IsNotExist(err) {
			t.Fatalf("wrote an invalid project for %v", args)
		}
	}
}

func TestShellSuggestions(t *testing.T) {
	out := runCLI(t, "__complete", "init", "--tools", "adminer,re")
	if !strings.Contains(out, "adminer,redis-commander") {
		t.Fatal(out)
	}
	out = runCLI(t, "__complete", "init", "--database", "p")
	if !strings.Contains(out, "postgres") {
		t.Fatal(out)
	}
}

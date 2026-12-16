package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/scaffold"
)

func TestBuiltInRecipesArePublishedExamples(t *testing.T) {
	base, err := filepath.Abs("../../examples")
	if err != nil {
		t.Fatal(err)
	}
	all, err := filepath.Glob(filepath.Join(base, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	var catalog []examples.Recipe
	if err := json.Unmarshal([]byte(runCLI(t, "examples", "--json")), &catalog); err != nil || len(catalog) != len(all) || len(all) < 11 {
		t.Fatal("incomplete catalog", err)
	}
	seen := map[string]bool{}
	for _, r := range catalog {
		if seen[r.ID] || r.Title == "" || r.Summary == "" || r.Stack == "" || r.YAML != "" {
			t.Fatal("invalid recipe entry", r)
		}
		seen[r.ID] = true
		source := filepath.Join(base, r.ID+".yaml")
		raw, err := os.ReadFile(source)
		if err != nil || !bytes.Equal(raw, []byte(runCLI(t, "examples", r.ID))) {
			t.Fatal("different YAML for", r.ID, err)
		}
		ref := "example:" + r.ID
		if runCLI(t, "contracts", "--from", source, "--json") != runCLI(t, "contracts", "--from", ref, "--json") {
			t.Fatal("recipe did not round-trip", r.ID)
		}
		recipe, err := scaffold.LoadProject(source)
		if err != nil {
			t.Fatal(err)
		}
		var resolved scaffold.Project
		if err = json.Unmarshal([]byte(runCLI(t, "examples", r.ID, "--json")), &resolved); err != nil || resolved.ProjectName != recipe.ProjectName || resolved.Transport != recipe.Transport {
			t.Fatal("wrong recipe", r.ID, err)
		}
	}
	runCLI(t, "init", "local", "--from", "example:parcel-scans", "--skip-tidy")
	for _, args := range [][]string{{"events", "--json"}, {"api", "routes", "--json"}, {"api", "export"}} {
		got := runCLI(t, append(args, "--from", "example:parcel-scans")...)
		if want := runCLI(t, append(args, "--from", filepath.Join(base, "parcel-scans.yaml"))...); got != want || len(got) == 0 {
			t.Fatal("different contract", args)
		}
	}
	published := filepath.Join(base, "parcel-scans.yaml")
	runCLI(t, "bundle", "sample.zip", "--from", "example:parcel-scans")
	runCLI(t, "bundle", "copy.zip", "--from", published)
	if !bytes.Equal(readBundleFile(t, "sample.zip"), readBundleFile(t, "copy.zip")) {
		t.Fatal("different bundles")
	}
	for _, id := range []string{"", "parcel-scans.yaml", "../parcel-scans", "missing.zip", "unknown"} {
		for _, args := range [][]string{{"examples", id}, {"contracts", "--from", "example:" + id}, {"init", "bad", "--from", "example:" + id, "--skip-tidy"}} {
			if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), "hatch examples") {
				t.Errorf("accepted unknown recipe %v: %v", args, err)
			}
		}
	}
	if _, err := execute(t, "contracts", "--from", "example:parcel-scans", "--sha256", strings.Repeat("0", 64)); err == nil {
		t.Fatal("ignored ZIP pin")
	}
}

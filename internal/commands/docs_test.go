package commands

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

// Adding a catalog entry or a CLI surface should also tell the reader
// when to choose it and where its guarantee stops.
func TestFeatureReference(t *testing.T) {
	raw, err := os.ReadFile("../../docs/FEATURES.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, cmd := range Root("test").Commands() {
		if !cmd.Hidden && !strings.Contains(text, "`hatch "+cmd.Name()+"`") && !strings.Contains(text, "`hatch "+cmd.Name()+" ") {
			t.Errorf("describe hatch %s in the command reference", cmd.Name())
		}
	}
	table := func(header string, ids []string) {
		t.Helper()
		_, body, ok := strings.Cut(text, "| "+header+" |")
		if !ok {
			t.Fatalf("missing decision table %s", header)
		}
		body, _, _ = strings.Cut(body, "\n\n")
		for _, id := range ids {
			if !strings.Contains(body, "`"+id+"`") {
				t.Errorf("describe %s in the %s table", id, header)
			}
		}
	}
	table("`--template`", scaffold.StarterNames())
	table("`--profile` or `--target`", append(scaffold.IDs(scaffold.Profiles), scaffold.IDs(scaffold.Targets)...))
	table("`--transport`", serviceconfig.Transports)
	table("`--database`", scaffold.IDs(scaffold.Databases))
	table("`--kv`", scaffold.IDs(scaffold.KeyValues))
	table("Tool", scaffold.IDs(scaffold.DeveloperTools))
	table("`hatch add --type`", scaffold.HandlerKinds)
	table("Can the first job wait?", scaffold.IDs(scaffold.ScalingModes))
	var recipes []string
	for _, recipe := range examples.List() {
		recipes = append(recipes, recipe.ID)
	}
	for _, scenario := range scaffold.Scenarios {
		recipes = append(recipes, scenario.Name)
	}
	table("ID", recipes)
}

func TestGuideFilesAndLinks(t *testing.T) {
	base := filepath.Join("..", "..")
	paths, err := filepath.Glob(filepath.Join(base, "docs", "*.md"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no reference guides", err)
	}
	for _, doc := range []string{"README.md", "CONTRIBUTING.md", "tests/kubernetes/README.md", "examples/settlement/README.md"} {
		paths = append(paths, filepath.Join(base, filepath.FromSlash(doc)))
	}
	links := regexp.MustCompile(`\]\(([^)\s]+)\)`)
	for _, name := range paths {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Error(err)
			continue
		}
		fences := false
		for i, line := range strings.Split(string(body), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fences = !fences
				continue
			}
			if fences {
				continue
			}
			for _, m := range links.FindAllStringSubmatch(line, -1) {
				u, err := url.Parse(m[1])
				if err != nil {
					t.Errorf("%s:%d malformed link %q", name, i+1, m[1])
					continue
				}
				if u.IsAbs() || u.Path == "" {
					continue
				}
				if _, err := os.Stat(filepath.Join(filepath.Dir(name), filepath.FromSlash(u.Path))); err != nil {
					t.Errorf("%s:%d missing link %s", name, i+1, m[1])
				}
			}
		}
		if fences {
			t.Errorf("%s has an unmatched code fence", name)
		}
	}
}

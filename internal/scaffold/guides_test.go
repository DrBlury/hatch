package scaffold

import (
	"bytes"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

const (
	protoflowModule = "github.com/drblury/protoflow"
	apiweaverModule = "github.com/drblury/apiweaver"
)

func directVersions(t *testing.T, data []byte) map[string]string {
	t.Helper()
	parsed, err := modfile.Parse("go.mod", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	versions := make(map[string]string)
	for _, r := range parsed.Require {
		if !r.Indirect {
			versions[r.Mod.Path] = r.Mod.Version
		}
	}
	return versions
}

func hatchProtoflowVersion(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	version := directVersions(t, raw)[protoflowModule]
	if version == "" {
		t.Fatal("Hatch needs an explicit Protoflow version")
	}
	return version
}

// The CLI and generated worker must agree on transport defaults. HTTP is
// optional: keeping APIWeaver out of worker-only modules is intentional.
func checkLibraryVersions(t *testing.T, p Project, files Files, version string) {
	t.Helper()
	pins := directVersions(t, files["go.mod"])
	if pins[protoflowModule] != version {
		t.Fatalf("Hatch pins Protoflow %s, template pins %s", version, pins[protoflowModule])
	}
	if (pins[apiweaverModule] != "") != p.WithAPIWeaver {
		t.Error("APIWeaver dependency disagrees with HTTP configuration")
	}
}

// Templates use inline links to generated files or package directories.
// A valid link for the orders starter may be absent from a worker build.
var guideLinks = regexp.MustCompile(`\]\(([^)]+)\)`)

func checkGeneratedGuides(t *testing.T, files Files) {
	t.Helper()
	docs := []string{"README.md", "CONTRIBUTING.md"}
	if _, ok := files[deployGuide]; ok {
		docs = append(docs, deployGuide)
	}
	for _, doc := range docs {
		raw := files[doc]
		if len(raw) == 0 || bytes.Count(raw, []byte("```"))%2 != 0 || bytes.Contains(raw, []byte("{{.")) {
			t.Errorf("empty or incomplete generated guide %s", doc)
		}
		for _, match := range guideLinks.FindAllSubmatch(raw, -1) {
			link, err := url.Parse(string(match[1]))
			if err != nil {
				t.Errorf("%s: malformed link %q", doc, match[1])
				continue
			}
			if link.IsAbs() || link.Path == "" {
				continue
			}
			target := path.Join(path.Dir(doc), link.Path)
			if _, ok := files[target]; ok {
				continue
			}
			directory := false
			for name := range files {
				if strings.HasPrefix(name, target+"/") {
					directory = true
					break
				}
			}
			if !directory {
				t.Errorf("%s: link points to a missing path %s", doc, target)
			}
		}
	}
}

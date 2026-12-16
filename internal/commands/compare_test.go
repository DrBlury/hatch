package commands

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/bundle"
)

func TestCompareBundlesGateAndPins(t *testing.T) {
	raw, err := examples.Read("parcel-scans")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	tighter := bytes.Replace(raw, []byte("labels:array:max=8"), []byte("labels:array:max=2"), 1)
	if err = os.WriteFile("next.yaml", tighter, 0600); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "bundle", "base.zip", "--from", "example:parcel-scans")
	runCLI(t, "bundle", "next.zip", "--from", "next.yaml")
	hash := func(name string) string { return fmt.Sprintf("%x", sha256.Sum256(readBundleFile(t, name))) }
	base, next := hash("base.zip"), hash("next.zip")
	cmd := []string{"bundle", "compare", "base.zip", "next.zip"}
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	text := runCLI(t, cmd...)
	if !strings.Contains(text, "Maximum items changed from 8 to 2") || !strings.Contains(text, "ParcelScan.labels") || !strings.Contains(text, "scans.pickup") || !strings.Contains(text, "scans.drop") {
		t.Fatal(text)
	}
	out, err := execute(t, "bundle", "compare", "base.zip", "next.zip", "--json", "--check", "--base-sha256", strings.ToUpper(base), "--candidate-sha256", next)
	var r bundle.Comparison
	if err == nil || !strings.Contains(err.Error(), "needs review") || json.Unmarshal([]byte(out), &r) != nil {
		t.Fatal(out, err)
	}
	if r.Counts.Risk != 3 || !r.NeedsReview || r.Identical || r.Baseline.SHA256 != base || r.Candidate.SHA256 != next || strings.Contains(out, ".zip") || strings.Contains(out, "CX-1050") {
		t.Fatal(out)
	}
	if again := runCLI(t, "bundle", "compare", "base.zip", "next.zip", "--json"); again != out {
		t.Fatal("check mode changed the report")
	}
	for _, extra := range [][]string{{"--base-sha256", next}, {"--candidate-sha256", base}, {"--base-sha256", ""}, {"--candidate-sha256="}, {"--base-sha256", "a"}, {"--candidate-sha256", "abc"}} {
		if output, err := execute(t, append(append([]string{"--no-color"}, cmd...), extra...)...); err == nil || output != "" {
			t.Fatalf("invalid pin printed report: %s %v", output, err)
		}
	}
	page, err := execute(t, "bundle", "compare", "base.zip", "next.zip", "--html", "--check")
	want, renderErr := r.HTML()
	if err == nil || renderErr != nil || page != want || !strings.Contains(page, "scans.pickup") {
		t.Fatal("missing offline report before failed check", err, renderErr)
	}
	if both, err := execute(t, "bundle", "compare", "base.zip", "next.zip", "--html", "--json"); err == nil || both != "" {
		t.Fatal("mixed output formats", err)
	}
	same := runCLI(t, "bundle", "compare", "base.zip", "base.zip", "--check", "--json")
	if !strings.Contains(same, `"identical": true`) || !strings.Contains(same, `"changes": []`) {
		t.Fatal(same)
	}
	if _, err := execute(t, "bundle", "compare", "next.zip", "next.yaml"); err == nil {
		t.Fatal("accepted a non-bundle")
	}
	after, err := os.ReadDir(dir)
	if err != nil || len(before) != len(after) || base != hash("base.zip") || next != hash("next.zip") {
		t.Fatal("unexpected file changes")
	}
}

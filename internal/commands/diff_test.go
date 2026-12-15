package commands

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"golang.org/x/mod/modfile"
)

func diffService(t *testing.T) scaffold.Files {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir()) // Comparison must also work without Go installed.
	p, err := scaffold.Preset("api")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "shop", "example.org/shop"
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteNew("."); err != nil {
		t.Fatal(err)
	}
	return plan
}

func diffWrite(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func readDiff(t *testing.T) diffReport {
	t.Helper()
	output := runCLI(t, "diff", "--json")
	if strings.Contains(output, "private-value") {
		t.Fatal("local content in diff")
	}
	var report diffReport
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatal(err)
	}
	if report.Changed == nil || report.Missing == nil || report.Skipped == nil || report.Dependencies == nil {
		t.Fatalf("expected arrays in JSON: %s", output)
	}
	return report
}

func TestDiffFreshAndTidy(t *testing.T) {
	plan := diffService(t)
	for _, name := range []string{".env", "go.sum", "credentials.pem"} {
		diffWrite(t, name, "private-value")
	}
	diffWrite(t, "README.md", strings.ReplaceAll(string(plan["README.md"]), "\n", "\r\n"))
	local := string(plan["go.mod"]) + "\nrequire example.org/custom v1.0.0 // indirect\nreplace example.org/custom => ../private-value\n"
	diffWrite(t, "go.mod", strings.ReplaceAll(local, "\n", "\r\n"))
	t.Chdir("internal/app")
	report := readDiff(t)
	if len(report.Changed)+len(report.Missing)+len(report.Skipped)+len(report.Dependencies) != 0 {
		t.Fatalf("unexpected changes: %+v", report)
	}
	if out := runCLI(t, "diff"); !strings.Contains(out, "match") {
		t.Fatalf("unexpected output: %s", out)
	}
}

func TestDiffPreviewIsPristineAndReadOnly(t *testing.T) {
	plan := diffService(t)
	const api = "api/api.yml"
	diffWrite(t, api, "private-value")
	diffWrite(t, "credentials.pem", "private-value")
	for _, name := range []string{"go.mod", "handlers/registry.go"} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	report := readDiff(t)
	if !slices.Equal(report.Changed, []string{api}) || !slices.Equal(report.Missing, []string{"go.mod", "handlers/registry.go"}) ||
		len(report.Dependencies) != 2 || len(report.Skipped) != 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
	for _, name := range []string{api, "go.mod", "handlers/registry.go"} {
		if fresh := runCLI(t, "diff", "--file", name); fresh == "" || fresh != string(plan[name]) {
			t.Errorf("preview did not match generated %s", name)
		}
	}
	for _, name := range []string{".env", "hatch.yaml", "go.sum", "credentials.pem", "../outside", "api/../.env", "/etc/passwd", ""} {
		if out, err := execute(t, "diff", "--file", name); err == nil || out != "" {
			t.Errorf("unexpected preview for %q", name)
		}
	}
	if _, err := execute(t, "diff", "--json", "--file", api); err == nil {
		t.Error("accepted incompatible output formats")
	}
	if got, err := os.ReadFile(api); err != nil || string(got) != "private-value" {
		t.Error("overwrote a customized file")
	}
	if _, err := os.Stat("go.mod"); !os.IsNotExist(err) {
		t.Error("recreated go.mod")
	}
}

func TestDiffPinsAndReplacements(t *testing.T) {
	plan := diffService(t)
	local, err := modfile.Parse("go.mod", plan["go.mod"], nil)
	if err != nil {
		t.Fatal(err)
	}
	const (
		api  = "github.com/drblury/apiweaver"
		flow = "github.com/drblury/protoflow"
	)
	if err := local.AddRequire(api, "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := local.AddReplace(flow, "", "../private-value", ""); err != nil {
		t.Fatal(err)
	}
	raw, err := local.Format()
	if err != nil {
		t.Fatal(err)
	}
	diffWrite(t, "go.mod", string(raw))
	report := readDiff(t)
	if !slices.Equal(report.Changed, []string{"go.mod"}) || len(report.Dependencies) != 2 {
		t.Fatalf("missing dependency details: %+v", report)
	}
	a, b := report.Dependencies[0], report.Dependencies[1]
	if a.Module != api || a.Current != "v0.1.0" || a.Generated == "" || a.Generated == a.Current || a.Replaced ||
		b.Module != flow || b.Current != b.Generated || !b.Replaced {
		t.Fatalf("incorrect dependency details: %+v", report.Dependencies)
	}
	if out := runCLI(t, "diff"); strings.Contains(out, "private-value") || !strings.Contains(out, a.Generated) || !strings.Contains(out, "replacement") {
		t.Error("unexpected pin comparison")
	}
	if out := runCLI(t, "diff", "--file", "go.mod"); out != string(plan["go.mod"]) {
		t.Error("printed local go.mod")
	}
	diffWrite(t, "go.mod", "private-value is not a valid module")
	if r := readDiff(t); !slices.Equal(r.Skipped, []string{"go.mod"}) {
		t.Fatalf("invalid go.mod should be skipped: %+v", r)
	}
}

func TestDiffStaysInCurrentModule(t *testing.T) {
	diffService(t)
	t.Chdir("internal/app")
	diffWrite(t, "go.mod", "module example.org/nested\n")
	if out, err := execute(t, "diff"); err == nil || out != "" {
		t.Error("crossed a nested module boundary")
	}
	diffWrite(t, scaffold.Manifest, "template: private-value")
	if out, err := execute(t, "diff", "--file", "go.mod"); err == nil || out != "" || strings.Contains(err.Error(), "private-value") {
		t.Error("did not reject the invalid recipe safely")
	}
}

func TestDiffSkipsLinksAndNonRegularFiles(t *testing.T) {
	plan := diffService(t)
	diffWrite(t, ".env", "private-value")
	if err := os.Truncate("handlers/registry.go", 16<<20+1); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove("README.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".env", "README.md"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Rename("api", "old-api"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), "api"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove("go.mod"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("go.mod", 0700); err != nil {
		t.Fatal(err)
	}
	report := readDiff(t)
	for _, name := range []string{"README.md", "go.mod", "api/api.yml", "handlers/registry.go"} {
		if !slices.Contains(report.Skipped, name) {
			t.Errorf("should have skipped %s", name)
		}
	}
	if len(report.Missing)+len(report.Changed) != 0 {
		t.Fatalf("followed a link: %+v", report)
	}
	if out := runCLI(t, "diff", "--file", "README.md"); out != string(plan["README.md"]) {
		t.Error("expected pristine output for linked path")
	}
	if err := os.Rename(scaffold.Manifest, "copy.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("copy.yaml", scaffold.Manifest); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "diff"); err == nil || out != "" {
		t.Error("followed a manifest symlink")
	}
}

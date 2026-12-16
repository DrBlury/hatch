package commands

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestParcelBundleFork(t *testing.T) {
	recipe, err := filepath.Abs("../../examples/parcel-scans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir()) // independent of protoc, Go, Git or gh
	runCLI(t, "bundle", "shared.zip", "--from", recipe)
	pin := fmt.Sprintf("%x", sha256.Sum256(readBundleFile(t, "shared.zip")))
	runCLI(t, "contracts", "--from", "shared.zip", "--sha256", pin)
	args := []string{"init", "fork", "--module", "example.org/delivery", "--from", "shared.zip", "--sha256", pin}
	plan := runCLI(t, append(args, "--github", "acme/delivery", "--dry-run")...)
	for _, file := range []string{scaffold.ParcelProtoFile, scaffold.ParcelGoFile} {
		if !strings.Contains(plan, file) || !scaffold.SourcePath(file) {
			t.Fatal("missing contract", file)
		}
	}
	runCLI(t, append(args, "--skip-tidy")...)
	t.Chdir("fork")
	runCLI(t, "contracts")
	if diff := readDiff(t); len(diff.Changed)+len(diff.Missing)+len(diff.Skipped) > 0 {
		t.Fatal("generated parcel files drifted", diff)
	}
	// Never silently ship the built-in contract when a local copy differs.
	for _, file := range []string{scaffold.ParcelProtoFile, scaffold.ParcelGoFile, "handlers/sort.go", "handlers/track.go"} {
		before := readBundleFile(t, file)
		changed := append([]byte("// Team-only comment\n"), before...)
		if strings.HasPrefix(file, "handlers/") {
			alias := bytes.ReplaceAll(bytes.ReplaceAll(before, []byte(`pb "`), []byte(`events "`)), []byte("pb.ParcelScan"), []byte("events.ParcelScan"))
			if err := os.WriteFile(file, alias, 0600); err != nil {
				t.Fatal(err)
			}
			runCLI(t, "contracts")
			changed = bytes.ReplaceAll(alias, []byte("events.ParcelScan"), []byte("events.NewScan"))
		}
		if err := os.WriteFile(file, changed, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := execute(t, "bundle", "bad.zip"); err == nil {
			t.Fatal("exported stale schema for", file)
		}
		if _, err := os.Stat("bad.zip"); !os.IsNotExist(err) {
			t.Fatal("created a partial bundle")
		}
		if err := os.WriteFile(file, before, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"handlers/sort.go", scaffold.AsyncAPIFile} {
		src := string(readBundleFile(t, file))
		if !strings.Contains(src, "example.org/delivery/contracts/shipping/v1") || strings.Contains(src, "parcel-scans/contracts/shipping/v1") {
			t.Fatalf("wrong module in %s", file)
		}
	}
}

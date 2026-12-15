package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestHandlerNames(t *testing.T) {
	for _, name := range []string{"OrderCreated", "Order123", "processPayment", "Job_Done"} {
		if err := scaffold.ValidateIdentifier(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "with spaces", "1job", "bad'name", `bad\name`, "../test", "func", ";", "x\n", "x.", "bad-name", "a*b", "a:b", "a?b", "a<b", "a>b", "a|b"} {
		if err := scaffold.ValidateIdentifier(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestProjectDetection(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, file := range []string{".env", "go.mod"} {
		if err := os.WriteFile(file, []byte("module other"), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := findProjectRoot(); err == nil {
			t.Errorf("treated unrelated %s as project", file)
		}
	}
	if _, err := execute(t, "add", "Example", "--consume", "topic"); err == nil {
		t.Fatal("edited unrelated module")
	}
	runCLI(t, "init", "shop", "--template", "minimal", "--skip-tidy")
	t.Chdir(filepath.Join("shop", "internal", "app"))
	found, err := findProjectRoot()
	if err != nil || filepath.Base(found) != "shop" {
		t.Fatalf("project root %s %v", found, err)
	}
	for _, args := range [][]string{{"add", "Bad", "--type", "unknown", "--consume", "a"}, {"add", "bad/name", "--consume", "b"}, {"add", "Bad", "--interactive=false"}} {
		if _, err = execute(t, args...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if out := runCLI(t, "add", "First", "--type", "json", "--consume", "in", "--dry-run"); !strings.Contains(out, "handlers/first.go") {
		t.Fatal(out)
	}
	runCLI(t, "add", "First", "--type", "json", "--consume", "in")
	if _, err = execute(t, "add", "First", "--type", "json", "--consume", "in"); err == nil {
		t.Fatal("accepted duplicate")
	}
	if _, err = execute(t, "api", "add-endpoint", "Ticket"); err == nil {
		t.Fatal("added endpoint to non-API project")
	}
}

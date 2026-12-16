package scaffold

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEditRollbackAndDryRun(t *testing.T) {
	f := render(t, "minimal")
	root := t.TempDir()
	if err := f.WriteNew(root); err != nil {
		t.Fatal(err)
	}
	if err := f.WriteNew(root); err == nil {
		t.Fatal("overwrote a project")
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(root, ".env"))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("insecure .env: %v %v", info, err)
		}
	}
	add := Handler{Name: "Charge", Type: "json", Consume: "charge.events"}.Add
	names, err := Edit(root, []string{"handlers"}, true, add)
	if err != nil || len(names) != 5 {
		t.Fatalf("preview %v: %v", names, err)
	}
	if !bytes.Equal(read(registry), f[registry]) || !bytes.Equal(read(AsyncAPIFile), f[AsyncAPIFile]) || !bytes.Equal(read(readme), f[readme]) {
		t.Fatal("dry run wrote the registry, event contract or guide")
	}
	// A collision on the last write must roll back earlier replacements.
	conflict := filepath.Join(root, "z.txt")
	if err = os.WriteFile(conflict, []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = Edit(root, []string{"handlers"}, false, func(plan Files) error {
		if err := add(plan); err != nil {
			return err
		}
		return plan.create("z.txt", []byte("yours"))
	})
	if err == nil {
		t.Fatal("overwrote a file outside the edit snapshot")
	}
	if !bytes.Equal(read(registry), f[registry]) || !bytes.Equal(read(Manifest), f[Manifest]) || !bytes.Equal(read(AsyncAPIFile), f[AsyncAPIFile]) ||
		!bytes.Equal(read(readme), f[readme]) || string(read("z.txt")) != "mine" {
		t.Fatal("failed commit was not rolled back")
	}
	if _, err = os.Stat(filepath.Join(root, "handlers", "charge.go")); !os.IsNotExist(err) {
		t.Fatal("partial handler survived rollback")
	}
	if _, err = Edit(root, []string{"handlers"}, false, add); err != nil {
		t.Fatal(err)
	}
	if _, err = Edit(root, []string{"handlers"}, false, add); err == nil {
		t.Fatal("duplicate handler")
	}
}

func TestRejectLinkedSources(t *testing.T) {
	root := t.TempDir()
	if err := render(t, "minimal").WriteNew(root); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "user.go")
	if err := os.WriteFile(target, []byte("package user"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "handlers", "foreign.go")); err != nil {
		t.Skip(err)
	}
	if _, err := Edit(root, []string{"handlers"}, false, Handler{Name: "Read", Type: "raw", Consume: "topic"}.Add); err == nil {
		t.Fatal("followed a symlink")
	}
}

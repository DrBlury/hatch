package dev

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A project-local go.work enables development across repositories, and a
// parent workspace cannot silently change what a generated project builds.
func TestWorkspaceSelectionAndWatch(t *testing.T) {
	t.Setenv("GOWORK", "")
	base := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("shop/go.mod", "module example.com/shop\ngo 1.26\n")
	write("go.work", "go 1.26\nuse ./shop\n")
	project := filepath.Join(base, "shop")
	if Workspace(project) != "off" {
		t.Fatal("picked up a parent workspace")
	}
	write("apiweaver/go.mod", "module github.com/drblury/apiweaver\ngo 1.26\n")
	write("proto flow/go.mod", "module github.com/drblury/protoflow\ngo 1.26\n")
	write("other/go.mod", "module other\ngo 1.26\n")
	write("shop/go.work", "go 1.26\nuse (\n .\n ../apiweaver\n ../other\n)\nreplace github.com/drblury/protoflow => \"../proto flow\"\n")
	if Workspace(project) != filepath.Join(project, "go.work") || len(linkedModules(project)) != 2 {
		t.Fatal("missed local modules")
	}
	sign := func() string {
		t.Helper()
		s, err := snapshot(project)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	initial := sign()
	write("other/main.go", "unrelated")
	write("apiweaver/.env", "ignored")
	write("proto flow/sample_test.go", "ignored")
	if sign() != initial {
		t.Fatal("watched an unrelated edit")
	}
	for _, name := range []string{"apiweaver/info/page.html", "proto flow/service.go"} {
		write(name, "change")
		if sign() == initial {
			t.Error("missed change to " + name)
		}
		initial = sign()
	}
	t.Setenv("GOWORK", "off")
	if Workspace(project) != "off" || len(linkedModules(project)) != 0 {
		t.Fatal("cannot opt out of workspace")
	}
	initial = sign()
	write("proto flow/service.go", "new content")
	if initial != sign() {
		t.Fatal("watched ignored dependency")
	}
}

func TestRebuildLocalModule(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a multi-module Go application")
	}
	t.Setenv("GOWORK", "")
	t.Setenv("GOPROXY", "off")
	base := t.TempDir()
	service := filepath.Join(base, "billing")
	linked := filepath.Join(base, "apiweaver")
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(service, "go.mod", "module billing\ngo 1.26.0\n")
	write(service, "go.work", "go 1.26.0\nuse (\n .\n ../apiweaver\n)\n")
	write(linked, "go.mod", "module github.com/drblury/apiweaver\ngo 1.26.0\n")
	write(linked, "v.go", `package apiweaver
 const Version="before"`)
	write(service, "main.go", `package main
 import ("fmt"; "github.com/drblury/apiweaver")
 func main(){fmt.Println(apiweaver.Version)}`)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	output := make(chan Event, 32)
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, Options{Dir: service, Watch: true}, func(e Event) {
			select {
			case output <- e:
			case <-ctx.Done():
			}
		})
		close(output)
	}()
	defer func() {
		cancel()
		if err := <-result; err != nil {
			t.Error(err)
		}
	}()
	wait := func(text string) {
		t.Helper()
		for e := range output {
			if e.State == "" && strings.TrimSpace(e.Line) == text {
				return
			}
			if e.IsError {
				t.Fatalf("workspace build: %s", e.Line)
			}
		}
		t.Fatalf("did not see %s", text)
	}
	wait("before")
	write(linked, "v.go", `package apiweaver
 const Version="after an edit"`)
	wait("after an edit")
}

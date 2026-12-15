package dev

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// Workspace honors a go.work in this project, never another repository's
// enclosing workspace. GOWORK=off always selects the standalone module.
func Workspace(dir string) string {
	if os.Getenv("GOWORK") == "off" {
		return "off"
	}
	name, err := filepath.Abs(filepath.Join(dir, "go.work"))
	if err != nil {
		return "off"
	}
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return "off"
	}
	return name
}

// SetGoEnv keeps dev, try and doctor on the same modules. Read Environ
// after Dir is set so Go sees the same PWD even under a symlinked parent.
func SetGoEnv(cmd *exec.Cmd) {
	cmd.Env = append(cmd.Environ(), "GOWORK="+Workspace(cmd.Dir))
}

// linkedModules restricts automatic source watching to explicit local
// APIWeaver and Protoflow modules. Other workspace members can be rebuilt
// on demand. Leave missing or malformed module diagnostics to go build.
func linkedModules(dir string) []string {
	file := Workspace(dir)
	if file == "off" {
		return nil
	}
	source, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	work, err := modfile.ParseWork(file, source, nil)
	if err != nil {
		return nil
	}
	base := filepath.Dir(file)
	var roots []string
	add := func(path string) {
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		root, err := filepath.EvalSymlinks(path)
		if err != nil || root == base || slices.Contains(roots, root) {
			return
		}
		name := filepath.Join(root, "go.mod")
		info, err := os.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return
		}
		switch strings.ToLower(modfile.ModulePath(data)) {
		case "github.com/drblury/apiweaver", "github.com/drblury/protoflow":
			roots = append(roots, root)
		}
	}
	for _, use := range work.Use {
		add(use.Path)
	}
	for _, replacement := range work.Replace {
		if replacement.New.Version == "" {
			add(replacement.New.Path)
		}
	}
	return roots
}

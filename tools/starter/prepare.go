//go:build !js || !wasm

// Command starter resolves the dependency sets used by the web guide.
// Only the page builder runs this program. User input never reaches it.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/studio"
	"golang.org/x/mod/modfile"
)

func resolve(ctx context.Context, api bool, storage string) (studio.SourceModule, error) {
	var result studio.SourceModule
	p, err := scaffold.Preset("minimal")
	if err != nil {
		return result, err
	}
	p.ProjectName, p.Module = "starter", "example.org/starter"
	p.WithAPIWeaver, p.WithInfraEndpoints, p.WebUIEnabled = api, api, true
	p.KV = "none"
	p.Runtime.Operations = "read"
	p.Runtime.Auth = "none"
	p.SelectDatabase("memory")
	p.Handlers = []scaffold.Handler{{Name: "Handle", Type: "json", Consume: "items.received"}}
	if api {
		p.Runtime.Auth = "bearer"
		if storage == "sqlite" {
			p.SelectDatabase("sqlite")
		}
		p.Resources = []scaffold.Resource{{Name: "Entry", Path: "/items", Properties: "title:string:required", Publish: "items.received"}}
	}
	if storage == "postgres" {
		if err := p.ApplyTarget("kubernetes"); err != nil {
			return result, err
		}
	}
	files, err := p.Render()
	if err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp("", "hatch-modules-")
	if err != nil {
		return result, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err = files.WriteNew(dir); err != nil {
		return result, err
	}
	if err = gomodule.Tidy(ctx, dir); err != nil {
		return result, err
	}
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return result, err
	}
	checked, err := modfile.Parse("go.mod", mod, nil)
	if err != nil || checked.Module == nil || checked.Module.Mod.Path != p.Module || len(checked.Replace) > 0 {
		return result, fmt.Errorf("unexpected module resolution for the browser generator")
	}
	sum, err := os.ReadFile(filepath.Join(dir, "go.sum"))
	if err != nil {
		return result, err
	}
	prefix := "module " + p.Module + "\n"
	result.Template = strings.TrimPrefix(string(files["go.mod"]), prefix)
	result.Requirements = strings.TrimPrefix(string(mod), prefix)
	result.Sums = string(sum)
	if !strings.HasPrefix(string(files["go.mod"]), prefix) || !strings.HasPrefix(string(mod), prefix) || len(sum) == 0 {
		return result, fmt.Errorf("expected go.mod and go.sum for the browser generator")
	}
	return result, nil
}

func modules(ctx context.Context) error {
	var sets []studio.SourceModule
	for _, profile := range []struct {
		api     bool
		storage string
	}{{false, "memory"}, {true, "memory"}, {true, "sqlite"}, {false, "postgres"}, {true, "postgres"}} {
		current, err := resolve(ctx, profile.api, profile.storage)
		if err != nil {
			return err
		}
		sets = append(sets, current)
	}
	return json.NewEncoder(os.Stdout).Encode(sets)
}

func main() {
	if err := modules(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

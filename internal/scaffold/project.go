package scaffold

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/drblury/hatch/internal/serviceconfig"
)

//go:embed all:templates
var templates embed.FS

func (p Project) Defaults() serviceconfig.Defaults {
	return serviceconfig.Defaults{Name: p.ProjectName, Transport: p.Transport, API: p.WithAPIWeaver, Database: p.WithDatabase,
		Metrics: p.MetricsEnabled, Dashboard: p.WebUIEnabled, Telemetry: p.WithOTEL, Simulator: p.WithSimulator}
}

// Render is deliberately free of filesystem writes and network calls. Replaying a
// manifest takes the same code paths as adding a handler or endpoint at the CLI.
func (p Project) Render() (Files, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	out := Files{"internal/serviceconfig/config.go": serviceconfig.Source}
	const prefix = "templates/project/"
	err := fs.WalkDir(templates, "templates/project", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := strings.TrimSuffix(strings.TrimPrefix(file, prefix), ".tmpl")
		if !p.include(name) {
			return nil
		}
		src, err := templates.ReadFile(file)
		if err != nil {
			return err
		}
		return out.render(name, src, p)
	})
	if err != nil {
		return nil, err
	}
	out[".env"] = out[".env.example"]
	for _, h := range p.Handlers {
		if err = h.Add(out); err != nil {
			return nil, fmt.Errorf("handler %q: %w", h.Name, err)
		}
	}
	for _, s := range p.Schemas {
		if err = s.Add(out); err != nil {
			return nil, fmt.Errorf("schema %q: %w", s.Name, err)
		}
	}
	for _, r := range p.Resources {
		if err = r.generate(out, p); err != nil {
			return nil, fmt.Errorf("resource %q: %w", r.Name, err)
		}
	}
	for _, e := range p.Endpoints {
		if err = e.Add(out); err != nil {
			return nil, fmt.Errorf("endpoint %q: %w", e.Name, err)
		}
	}
	if p.WithAPIWeaver {
		if err = Reindex(out); err != nil {
			return nil, err
		}
	}
	out[Manifest], err = p.Encode()
	return out, err
}

func (p Project) include(name string) bool {
	switch {
	case name == "api/schemas/requests/OrderRequest.yml":
		return p.Orders()
	case name == "api/schemas/requests/ExampleRequest.yml":
		return p.Submissions() && !p.Orders()
	case strings.HasPrefix(name, "api/resources/examples/"):
		return p.Submissions()
	case strings.HasPrefix(name, "internal/database/"):
		return p.WithDatabase
	case strings.HasPrefix(name, "pkg/logging/"):
		return p.WithOTEL
	case strings.HasPrefix(name, apiHandlers+"/explorer."), strings.HasPrefix(name, "api/resources/info/"), strings.HasPrefix(name, "api/resources/probes/"), strings.HasPrefix(name, "api/schemas/types/"):
		return p.WithInfraEndpoints
	case strings.HasPrefix(name, "api/"), strings.HasPrefix(name, "internal/server/"), name == "internal/app/http_server.go":
		return p.WithAPIWeaver
	case strings.HasPrefix(name, "internal/simulator/"), name == "handlers/simulator_handler.go":
		return p.WithSimulator
	case name == "handlers/example.go":
		return p.Examples()
	case name == "handlers/worker.go":
		return p.Worker()
	case strings.HasPrefix(name, "handlers/orders"), strings.HasPrefix(name, "internal/usecase/orders"):
		return p.Orders()

	default:
		return true
	}
}

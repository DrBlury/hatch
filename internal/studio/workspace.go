//go:build !js || !wasm

package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

func (s *Server) savedLinks(dir string, p scaffold.Project) *localLinks {
	if s.space.Local == nil {
		return nil
	}
	current, fresh, err := s.space.Local(dir, p)
	if err != nil {
		return nil
	}
	return serviceLinks(current, fresh)
}

func (s *Server) build(ctx context.Context, d draft, out *preview) (func() error, error) {
	rendered, err := d.render(ctx, out)
	if err != nil {
		return nil, err
	}
	p, files := rendered.project, rendered.files
	if _, err = os.Lstat(filepath.Join(s.space.Root, p.ProjectName)); !errors.Is(err, os.ErrNotExist) {
		out.Invalid = "name"
		return nil, errors.New("that directory already exists or is inaccessible. Choose another service name")
	}
	return func() error {
		if err := s.space.Install(ctx, s.space.Root, p.ProjectName, files, d.Offline); err != nil {
			// Go tool diagnostics can contain internal proxy addresses. Keep them out
			// of the page, including any query strings that might carry credentials.
			if strings.Contains(err.Error(), "go mod tidy") {
				return errors.New("could not resolve Go dependencies. Check your connection or choose offline generation and run go mod tidy in the new folder later")
			}
			return errors.New("could not create this project. Check directory access and choose a new name if it is in use")
		}
		out.Links = s.savedLinks(filepath.Join(s.space.Root, p.ProjectName), p)
		return nil
	}, nil
}

func (s *Server) configure(d settings, out *preview) (func() error, error) {
	p, revision, err := s.local()
	if err != nil {
		return nil, errors.New("local project unavailable. Start hatch studio inside a generated service")
	}
	if d.Revision != revision {
		return nil, errors.New("files changed since you opened Studio. Reload local settings before continuing")
	}
	opts := scaffold.SetupOptions{Ports: d.Ports, Settings: d.Settings, AutoPorts: d.Auto, DryRun: true}
	result, err := p.Configure(s.space.ProjectDir, opts)
	if err != nil {
		// Syntax errors in user-controlled files stay local. Do not copy raw values
		// or unknown variable names into responses.
		if !strings.Contains(err.Error(), ".env") && !strings.Contains(err.Error(), "hatch.yaml") {
			return nil, fmt.Errorf("check local settings: %w", err)
		}
		return nil, errors.New("check this checkout with hatch setup --dry-run before saving")
	}
	out.Name, out.Dependencies, out.Secrets = p.ProjectName, p.Dependencies(), p.Secrets()
	out.DependencyLabels = p.DependencyLabels()
	out.Changes, out.Fresh, out.Permissions = result.Changed, result.Created, result.Permissions
	return func() error {
		if _, now, e := s.local(); e != nil || now != revision {
			return errors.New("files changed, reload the project before saving")
		}
		opts.DryRun = false
		opts.ReviewedChanges = append([]string{}, result.Changed...)
		saved, e := p.Configure(s.space.ProjectDir, opts)
		if e != nil {
			return errors.New("could not apply this plan. Reload local settings and review the available ports again")
		}
		out.Changes = saved.Changed
		if s.space.Local != nil {
			current, fresh, err := s.space.Local(s.space.ProjectDir, p)
			if err == nil && !fresh {
				out.Links = serviceLinks(current, false)
				for _, v := range fields(current) {
					if v.Port {
						out.Fields = append(out.Fields, v)
					}
				}
			}
		}
		return nil
	}, nil
}

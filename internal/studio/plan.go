package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/bundle"
	"github.com/drblury/hatch/internal/scaffold"
)

type request struct {
	Create *draft    `json:"create,omitempty"`
	Setup  *settings `json:"setup,omitempty"`
	Review string    `json:"review,omitempty"`
}
type settings struct {
	Revision string   `json:"revision"`
	Ports    []string `json:"ports"`
	Settings []string `json:"settings"`
	Auto     bool     `json:"auto"`
}
type draft struct {
	Name      string              `json:"name"`
	Module    string              `json:"module"`
	Starter   string              `json:"starter"`
	Transport string              `json:"transport"`
	Database  string              `json:"database"`
	KV        string              `json:"kv"`
	Tools     []string            `json:"tools"`
	Features  scaffold.Features   `json:"features"`
	Runtime   scaffold.Runtime    `json:"runtime"`
	Routes    []scaffold.Handler  `json:"routes"`
	Resources []scaffold.Resource `json:"resources"`
	Schemas   []scaffold.Schema   `json:"schemas,omitempty"`
	Endpoints []scaffold.Endpoint `json:"endpoints,omitempty"`
	Inputs    []input             `json:"inputs"`
	Offline   bool                `json:"offline"`
}
type input struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Properties string `json:"properties"`
	Publish    string `json:"publish"`
}
type field struct {
	ID      string   `json:"id"`
	Key     string   `json:"key"`
	Value   string   `json:"value"`
	Choices []string `json:"choices,omitempty"`
	Port    bool     `json:"port,omitempty"`
}
type preview struct {
	Routes       []scaffold.HTTPRoute `json:"routes,omitempty"`
	Topics       []bundle.Topic       `json:"topics,omitempty"`
	Name         string               `json:"name"`
	Fields       []field              `json:"fields"`
	Files        []string             `json:"files,omitempty"`
	Recipe       string               `json:"recipe,omitempty"`
	Secrets      []scaffold.Secret    `json:"secrets,omitempty"`
	Dependencies []string             `json:"dependencies,omitempty"`
	Changes      []string             `json:"changes,omitempty"`
	Fresh        bool                 `json:"fresh,omitempty"`
	Permissions  bool                 `json:"permissions,omitempty"`
	Sample       string               `json:"sample,omitempty"`
	Request      string               `json:"request,omitempty"`
	Issue        string               `json:"issue,omitempty"`
	Invalid      string               `json:"invalid,omitempty"`
	Review       string               `json:"review,omitempty"`
	Saved        bool                 `json:"saved,omitempty"`
	CGO          bool                 `json:"cgo,omitempty"`
}

func fields(p scaffold.Project) []field {
	result := []field{}
	for _, b := range p.Bindings() {
		result = append(result, field{ID: b.ID, Key: b.Key, Value: strconv.Itoa(p.Port(b.ID)), Port: true})
	}
	for _, o := range p.Options() {
		result = append(result, field{ID: o.ID, Key: o.Key, Value: p.Setting(o.ID), Choices: p.SettingChoices(o.ID)})
	}
	return result
}

func base(id string) (scaffold.Project, error) {
	if slices.Contains(scaffold.ScenarioNames(), id) {
		return scaffold.ScenarioProject(id, "local")
	}
	return scaffold.Preset(id)
}

func presets() map[string]map[string]draft {
	result := map[string]map[string]draft{}
	for _, name := range append(scaffold.StarterNames(), scaffold.ScenarioNames()...) {
		result[name] = map[string]draft{}
		for _, profile := range append([]string{"starter"}, scaffold.IDs(scaffold.Profiles)...) {
			p, err := base(name)
			if err != nil {
				continue
			}
			if profile != "starter" {
				if err = p.ApplyProfile(profile); err != nil {
					continue
				}
			}
			p.Resolve()
			p.Runtime.Operations = p.Operations()
			if p.Runtime.Auth == "" {
				p.Runtime.Auth = "none"
			}
			result[name][profile] = draft{Starter: name, Transport: p.Transport, Database: p.DB(), KV: p.KVName(),
				Tools: p.Tools, Features: p.Features, Runtime: p.Runtime, Routes: p.Handlers, Resources: p.Resources}
		}
	}
	return result
}

func (d draft) project() (scaffold.Project, error) {
	p, err := base(d.Starter)
	if err != nil {
		return p, err
	}
	p.ProjectName, p.Module = d.Name, d.Module
	if p.Module == "" {
		p.Module = d.Name
	}
	p.Features, p.Transport, p.KV, p.Tools, p.Runtime = d.Features, d.Transport, d.KV, d.Tools, d.Runtime
	p.SelectDatabase(d.Database)
	p.Resolve()
	if len(d.Routes) > 32 || len(d.Resources) > 16 || len(d.Inputs) > 16 {
		return p, errors.New("use up to 32 handlers, 16 collections and 16 HTTP inputs per Studio plan")
	}
	if len(d.Schemas) > 32 || len(d.Endpoints) > 32 {
		return p, errors.New("use up to 32 shared schemas and 32 custom endpoints per Studio plan")
	}
	// The editor includes all template routes, even a deliberately emptied
	// catalog. The preset supplies initial values, never hidden extra rows.
	p.Handlers, p.Resources = slices.Clone(d.Routes), slices.Clone(d.Resources)
	for _, h := range d.Routes {
		if h.ProtoType != "" && h.ProtoType != scaffold.ParcelType {
			return p, errors.New("use hatch add --proto-type in the terminal for an external message type")
		}
		if len(h.Inputs()) > 64 || len(h.Outputs()) > 64 {
			return p, errors.New("use up to 64 sources and 64 destinations per Studio handler")
		}
	}
	p.Schemas = append(p.Schemas, d.Schemas...)
	p.Endpoints = append(p.Endpoints, d.Endpoints...)
	for _, v := range d.Inputs {
		if strings.TrimSpace(v.Properties) == "" || v.Publish == "" || v.Path == "" {
			return p, errors.New("each POST input needs a path, fields and a destination topic")
		}
		schema, endpoint := v.definitions()
		p.Schemas = append(p.Schemas, schema)
		p.Endpoints = append(p.Endpoints, endpoint)
	}
	return p, nil
}

func (v input) definitions() (scaffold.Schema, scaffold.Endpoint) {
	s := scaffold.Schema{Name: v.Name + "Request", Type: "requests", Properties: v.Properties}
	return s, scaffold.Endpoint{Name: v.Name, Method: "post", Path: v.Path, RequestBody: true, Request: s.Name, Publish: v.Publish}
}

// A render is private to one request. Only the preview fields may reach JSON.
type render struct {
	project scaffold.Project
	files   scaffold.Files
	api     []byte
}

func (d draft) render(ctx context.Context, out *preview) (*render, error) {
	p, err := d.project()
	out.Name = p.ProjectName
	// The draft holds overrides. Keep the underlying defaults available when
	// users revisit Settings and clear a port or switch the replay policy.
	defaults := p
	defaults.Runtime.Ports, defaults.Runtime.Settings = nil, nil
	out.Fields = fields(defaults)
	if err != nil {
		return nil, err
	}
	if err = p.Validate(); err != nil {
		switch {
		case scaffold.ValidateName(p.ProjectName) != nil:
			out.Invalid = "name"
		case scaffold.ValidateModule(p.Module) != nil:
			out.Invalid = "module"
		}
		return nil, err
	}
	files, err := p.Render()
	if err != nil {
		return nil, err
	}
	out.Topics, err = bundle.Topics(p, files[scaffold.AsyncAPIFile])
	if err != nil {
		return nil, err
	}
	rendered := &render{project: p, files: files}
	if p.WithAPIWeaver {
		spec, err := files.OpenAPI(ctx)
		if err != nil {
			return nil, err
		}
		out.Routes = scaffold.HTTPRoutes(spec)
		if err := scaffold.CheckLinks(out.Routes, files[scaffold.AsyncAPIFile]); err != nil {
			return nil, err
		}
		rendered.api, err = spec.MarshalJSON()
		if err != nil {
			return nil, err
		}
	}
	out.CGO = p.CGO()
	out.Sample, out.Request = p.SampleMessage(), p.SampleRequest()
	out.Secrets = p.Secrets()
	out.Dependencies = p.Dependencies()
	out.Recipe = string(files[scaffold.Manifest])
	out.Files = files.Names()
	if !d.Offline {
		out.Files = append(out.Files, "go.sum")
		slices.Sort(out.Files)
	}
	return rendered, nil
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
	out.Changes, out.Fresh, out.Permissions = result.Changed, result.Created, result.Permissions
	return func() error {
		if _, now, e := s.local(); e != nil || now != revision {
			return errors.New("files changed, reload the project before saving")
		}
		opts.DryRun = false
		saved, e := p.Configure(s.space.ProjectDir, opts)
		if e != nil {
			return errors.New("could not apply this plan. Reopen local settings and run hatch setup --dry-run")
		}
		out.Changes = saved.Changed
		return nil
	}, nil
}

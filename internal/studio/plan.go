package studio

import (
	"context"
	"errors"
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
	Target    string              `json:"target,omitempty"`
	Scaling   string              `json:"scaling,omitempty"`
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
	Name       string           `json:"name"`
	Path       string           `json:"path"`
	Properties string           `json:"properties"`
	Fields     []scaffold.Field `json:"fields,omitempty"`
	Publish    string           `json:"publish"`
}
type field struct {
	ID      string   `json:"id"`
	Key     string   `json:"key"`
	Value   string   `json:"value"`
	Choices []string `json:"choices,omitempty"`
	Port    bool     `json:"port,omitempty"`
}
type preview struct {
	Routes           []scaffold.HTTPRoute    `json:"routes,omitempty"`
	Topics           []bundle.Topic          `json:"topics,omitempty"`
	Name             string                  `json:"name"`
	Fields           []field                 `json:"fields"`
	Files            []string                `json:"files,omitempty"`
	Recipe           string                  `json:"recipe,omitempty"`
	Secrets          []scaffold.Secret       `json:"secrets,omitempty"`
	Dependencies     []string                `json:"dependencies,omitempty"`
	DependencyLabels []string                `json:"dependency_labels,omitempty"`
	First            scaffold.RequestExample `json:"first"`
	Changes          []string                `json:"changes,omitempty"`
	Fresh            bool                    `json:"fresh,omitempty"`
	Permissions      bool                    `json:"permissions,omitempty"`
	Sample           string                  `json:"sample,omitempty"`
	Request          string                  `json:"request,omitempty"`
	Body             string                  `json:"body,omitempty"`
	Issue            string                  `json:"issue,omitempty"`
	Invalid          string                  `json:"invalid,omitempty"`
	Review           string                  `json:"review,omitempty"`
	Saved            bool                    `json:"saved,omitempty"`
	Links            *localLinks             `json:"links,omitempty"`
	CGO              bool                    `json:"cgo,omitempty"`
}

// Connect only to loopback. Auto-allocated ports are known after installation
// or local setup, never at preview time. A successful write stays successful
// even if the user moved the checkout before we could read its local ports.
type localLinks struct {
	Explorer  string `json:"explorer,omitempty"`
	Dashboard string `json:"dashboard,omitempty"`
	Events    string `json:"events,omitempty"`
}

func serviceLinks(p scaffold.Project, fresh bool) *localLinks {
	if fresh || (!p.WithInfraEndpoints && !p.WebUIEnabled) {
		return nil
	}
	base := func(id string) string {
		return "http://" + scaffold.LoopbackAddress(p.Setting("bind"), p.Port(id))
	}
	links := &localLinks{}
	if p.WithInfraEndpoints {
		links.Explorer = base("api") + "/info/openapi.html"
		links.Events = base("api") + "/info/asyncapi.html"
	}
	if p.WebUIEnabled {
		links.Dashboard = base("dashboard") + "/"
		if p.Operations() != "off" {
			links.Dashboard += "#stream"
		}
	}
	return links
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
	p.Target, p.Scaling = d.Target, d.Scaling
	p.ProjectName, p.Module = d.Name, d.Module
	if p.Module == "" {
		p.Module = scaffold.DefaultModule(d.Name)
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
		if (strings.TrimSpace(v.Properties) == "" && len(v.Fields) == 0) || v.Publish == "" || v.Path == "" {
			return p, errors.New("each POST input needs a path, fields and a destination topic")
		}
		schema, endpoint := v.definitions()
		p.Schemas = append(p.Schemas, schema)
		p.Endpoints = append(p.Endpoints, endpoint)
	}
	return p, nil
}

func (v input) definitions() (scaffold.Schema, scaffold.Endpoint) {
	s := scaffold.Schema{Name: v.Name + "Request", Type: "requests", Properties: v.Properties, Fields: v.Fields}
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
	out.First = p.FirstRequest()
	out.Body = out.First.Body
	out.DependencyLabels = p.DependencyLabels()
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

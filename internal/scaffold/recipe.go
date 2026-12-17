package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/serviceconfig"
	"golang.org/x/mod/module"
	"gopkg.in/yaml.v3"
)

const Manifest = "hatch.yaml"

// Project records the inputs to generation. No .env values or credentials belong here.
type Project struct {
	Target  string `yaml:"target,omitempty" json:"target,omitempty"`
	Scaling string `yaml:"scaling,omitempty" json:"scaling,omitempty"`
	// This flag applies only to configuration of an existing checkout.
	// Regenerating a recipe always uses the current set of controls.
	legacySQL bool

	Version     int      `yaml:"version" json:"version"`
	ProjectName string   `yaml:"name" json:"name"`
	Module      string   `yaml:"module" json:"module"`
	Template    string   `yaml:"template" json:"template"`
	Scenario    string   `yaml:"scenario,omitempty" json:"scenario,omitempty"`
	Transport   string   `yaml:"transport" json:"transport"`
	Database    string   `yaml:"database,omitempty" json:"database,omitempty"`
	KV          string   `yaml:"kv,omitempty" json:"kv,omitempty"`
	Tools       []string `yaml:"tools,omitempty" json:"tools,omitempty"`
	Runtime     Runtime  `yaml:"runtime,omitempty" json:"runtime,omitzero"`
	Features    `yaml:"features" json:"features"`
	Handlers    []Handler  `yaml:"handlers,omitempty" json:"handlers,omitempty"`
	Schemas     []Schema   `yaml:"schemas,omitempty" json:"schemas,omitempty"`
	Resources   []Resource `yaml:"resources,omitempty" json:"resources,omitempty"`
	Endpoints   []Endpoint `yaml:"endpoints,omitempty" json:"endpoints,omitempty"`
}

type Features struct {
	WithWorkflows      bool `yaml:"workflows,omitempty" json:"workflows,omitempty"`
	WithKVAPI          bool `yaml:"kv_api,omitempty" json:"kv_api,omitempty"`
	WithExamples       bool `yaml:"examples" json:"examples"`
	WithSimulator      bool `yaml:"simulator" json:"simulator"`
	WithAPIWeaver      bool `yaml:"api" json:"api"`
	WithInfraEndpoints bool `yaml:"probes" json:"probes"`
	WithDatabase       bool `yaml:"database" json:"database"`
	WithOTEL           bool `yaml:"otel" json:"otel"`
	MetricsEnabled     bool `yaml:"metrics" json:"metrics"`
	WebUIEnabled       bool `yaml:"dashboard" json:"dashboard"`
}

type Starter struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Flow        string   `json:"flow"`
	Features    Features `json:"features"`
}

var Starters = []Starter{
	{"worker", "Take jobs from a queue", "jobs.in → worker", Features{MetricsEnabled: true, WebUIEnabled: true, WithDatabase: true, WithOTEL: true}},
	{"minimal", "Start with an empty registry", "Add your first handler with hatch add", Features{}},
	{"pipeline", "Simulate messages and confirm delivery", "simulator.input → simulator → simulator.output → audit", Features{WithSimulator: true, MetricsEnabled: true, WebUIEnabled: true}},
	{"api", "Submit and look up asynchronous jobs", "POST /examples → example.input → example.output → GET /examples/{id}", Features{WithAPIWeaver: true, WithInfraEndpoints: true, WithExamples: true, MetricsEnabled: true, WebUIEnabled: true}},
	{"orders", "Price orders and track their receipts", "POST /orders → orders.created → orders.priced → GET /orders/{id}", Features{WithAPIWeaver: true, WithInfraEndpoints: true, WithDatabase: true, WithOTEL: true, MetricsEnabled: true, WebUIEnabled: true}},
	{"catalog", "Manage products and consume change events", "POST /products → products.changed → inventory   ·   GET /products/{id}", Features{WithAPIWeaver: true, WithInfraEndpoints: true, WithDatabase: true, MetricsEnabled: true, WebUIEnabled: true}},
	{"cache", "Serve expiring key-value data", "PUT /kv/{key} → store with TTL → GET or DELETE /kv/{key}", Features{WithAPIWeaver: true, WithInfraEndpoints: true, WithKVAPI: true, MetricsEnabled: true, WebUIEnabled: true}},
}

func StarterNames() []string {
	names := make([]string, len(Starters))
	for i, s := range Starters {
		names[i] = s.Name
	}
	return names
}

func catalogInventory() Handler {
	return Handler{Name: "Inventory", Type: "json", Consume: "products.changed"}
}

func catalogProduct() Resource {
	return Resource{Name: "Product", Path: "/products", Properties: "sku:string:required,title:string:required,price_cents:integer:required,available:boolean", Publish: "products.changed"}
}

// CatalogProducts reports whether the built-in product write example applies.
// A catalog recipe may remove the collection or replace it with a different schema.
func (p Project) CatalogProducts() bool {
	return p.WithAPIWeaver && p.Template == "catalog" && slices.ContainsFunc(p.Resources, func(r Resource) bool { return reflect.DeepEqual(r, catalogProduct()) })
}

func Preset(name string) (Project, error) {
	for _, s := range Starters {
		if name == s.Name {
			p := Project{Version: 1, Template: name, Transport: "channel", Features: s.Features}
			if name == "cache" {
				p.KV = "memory"
			}
			if name == "catalog" {
				p.Resources = []Resource{catalogProduct()}
				p.Handlers = []Handler{catalogInventory()}
			}
			return p, nil
		}
	}
	return Project{}, fmt.Errorf("unknown template %q (choose %s)", name, strings.Join(StarterNames(), ", "))
}

func (p Project) Orders() bool      { return p.Template == "orders" }
func (p Project) Examples() bool    { return p.WithExamples }
func (p Project) Submissions() bool { return p.WithAPIWeaver && (p.Orders() || p.Examples()) }
func (p Project) Worker() bool      { return p.Template == "worker" }
func (p Project) Broker() bool {
	if p.Distributed() {
		return false
	}
	return slices.Contains([]string{"nats", "nats-jetstream", "kafka", "rabbitmq", "postgres", "aws"}, p.Transport)
}

// The generated OpenAPI root stays stable as handlers and routes are
// added. The README can describe the particular handlers in the recipe.
func (p Project) APIDescription() string {
	if p.Template == "minimal" && p.Scenario == "" {
		return "HTTP API for " + p.ProjectName
	}
	return p.Description()
}

func (p Project) Description() string {
	if p.Template == "catalog" {
		if !p.CatalogProducts() {
			return "A custom catalog service"
		}
		if !slices.Contains(p.Handlers, catalogInventory()) {
			return "Manage products and publish change events"
		}
	}
	if p.Scenario != "" {
		return p.ScenarioInfo().Description
	}
	if p.Template == "minimal" {
		switch {
		case p.ParcelContract():
			return "Process parcel scans with a typed Protobuf handler"
		case len(p.Handlers) > 0:
			return "Process messages with custom handlers"
		case len(p.Endpoints)+len(p.Resources) > 0:
			return "Serve custom HTTP routes"
		}
	}
	for _, s := range Starters {
		if s.Name == p.Template {
			return s.Description
		}
	}
	return ""
}

var projectName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)

func ValidateName(name string) error {
	if !projectName.MatchString(name) || !filepath.IsLocal(name) || module.CheckFilePath(name) != nil {
		return errors.New("use 1–63 letters, digits, hyphens or underscores for the project name, starting with a letter or digit")
	}
	return nil
}
func ValidateModule(name string) error {
	if DefaultModule(name) != name || slices.Contains(strings.Split(name, "/"), "vendor") {
		return errors.New("this path conflicts with a Go package or reserved name. Use an import path like example.org/team/my-service")
	}
	if err := module.CheckImportPath(name); err != nil {
		return fmt.Errorf("invalid Go module: %w", err)
	}
	if first, _, _ := strings.Cut(name, "/"); strings.Contains(first, ".") {
		return module.CheckPath(name)
	}
	return nil
}

func (p Project) Validate() error {
	if p.Version != 1 {
		return fmt.Errorf("unsupported hatch.yaml version %d (expected 1)", p.Version)
	}
	if err := ValidateName(p.ProjectName); err != nil {
		return err
	}
	if err := ValidateModule(p.Module); err != nil {
		return err
	}
	if _, err := Preset(p.Template); err != nil {
		return err
	}
	if err := p.validateTarget(); err != nil {
		return err
	}
	if err := p.validateScenario(); err != nil {
		return err
	}
	if !slices.Contains(serviceconfig.Transports, p.Transport) {
		return fmt.Errorf("invalid transport %q (choose %s)", p.Transport, strings.Join(serviceconfig.Transports, ", "))
	}
	if !p.WithAPIWeaver && (p.WithInfraEndpoints || p.Orders() || p.Template == "api" || p.Template == "catalog" || len(p.Resources)+len(p.Endpoints)+len(p.Schemas) > 0) {
		return errors.New("enable --with-api for probes, API resources and the api or orders template")
	}
	if p.Template == "api" && !p.WithExamples {
		return errors.New("the api template needs examples, use minimal --with-api for an empty API")
	}
	if p.Template == "pipeline" && !p.WithSimulator {
		return errors.New("the pipeline template needs the simulator")
	}
	if err := p.validateContracts(); err != nil {
		return err
	}
	if err := p.validateIntegrations(); err != nil {
		return err
	}
	return p.validateRuntime()
}

// DecodeProject starts with the preset so short, hand-written recipes work too.
func DecodeProject(data []byte) (Project, error) {
	var key struct {
		Target   string   `yaml:"target"`
		Template string   `yaml:"template"`
		Features Features `yaml:"features"`
	}
	if err := yaml.Unmarshal(data, &key); err != nil {
		return Project{}, err
	}
	p, err := Preset(key.Template)
	if err != nil {
		return p, err
	}
	if key.Target != "" {
		// Know whether a short recipe adds an API before selecting its
		// authentication and probe defaults. Explicit fields are decoded next.
		p.WithAPIWeaver = p.WithAPIWeaver || key.Features.WithAPIWeaver || key.Features.WithKVAPI
		if err = p.ApplyTarget(key.Target); err != nil {
			return p, err
		}
		// Existing manifests omit auto_ports when a user pinned the ports.
		p.Runtime.AutoPorts = false
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err = d.Decode(&p); err != nil {
		return p, err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return p, errors.New("expected a single YAML project")
	}
	if p.Target == "k8s" {
		p.Target = "kubernetes"
	}
	if p.Module == "" {
		p.Module = DefaultModule(p.ProjectName)
	}
	p.Resolve()
	return p, nil
}
func LoadProject(path string) (Project, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Project{}, err
	}
	return DecodeProject(data)
}
func (p Project) Encode() ([]byte, error) {
	// Keep an explicit opt-out from being replaced by the target's read access.
	if p.Distributed() && p.Runtime.Operations == "" {
		p.Runtime.Operations = "off"
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	// Omission restores the preset on decode. A catalog with no product or
	// inventory consumer must keep the explicit empty lists across handoffs.
	var value any = p
	if p.Template == "catalog" && (len(p.Handlers) == 0 || len(p.Resources) == 0) {
		var node yaml.Node
		if err := node.Encode(p); err != nil {
			return nil, err
		}
		empty := func(key string) {
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, &yaml.Node{Kind: yaml.SequenceNode})
		}
		if len(p.Handlers) == 0 {
			empty("handlers")
		}
		if len(p.Resources) == 0 {
			empty("resources")
		}
		value = &node
	}
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	if p.HasContracts() && b.Len() > 256<<10 {
		return nil, errors.New("choose fewer operations to keep the service recipe within 256 KiB")
	}
	return b.Bytes(), enc.Close()
}

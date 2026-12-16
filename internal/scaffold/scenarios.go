package scaffold

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Scenario describes a complete application that can be replayed like any
// other recipe. Paths and files always come from this catalog.
type Scenario struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Collection  string `json:"collection"`
	Description string `json:"description"`
}

var Scenarios = []Scenario{
	{"inventory", "Warehouse reservations", "warehouses", "Reserve multiple SKUs atomically and protect stock from late cancellations and duplicate deliveries"},
	{"reconciliation", "Invoice reconciliation", "accounts", "Match early receipts to invoices and reconcile partial payments, duplicates and reversals"},
	{"rollout", "Canary releases", "deployments", "Approve a staged deployment and roll it back when ordered telemetry exceeds the error budget"},
}

func ScenarioNames() []string {
	names := make([]string, len(Scenarios))
	for i, s := range Scenarios {
		names[i] = s.Name
	}
	return names
}

func (p Project) ScenarioInfo() Scenario {
	for _, s := range Scenarios {
		if s.Name == p.Scenario {
			return s
		}
	}
	return Scenario{}
}

func (p Project) ScenarioPath() string {
	if c := p.ScenarioInfo().Collection; c != "" {
		return "/" + c
	}
	return ""
}

func (p Project) ScenarioTopic() string {
	if p.Scenario == "" {
		return ""
	}
	return p.Scenario + ".commands"
}

func (p Project) validateScenario() error {
	if p.Scenario == "" {
		return nil
	}
	if !slices.Contains(ScenarioNames(), p.Scenario) {
		return fmt.Errorf("unknown scenario %q (choose %s)", p.Scenario, strings.Join(ScenarioNames(), ", "))
	}
	if p.Template != "minimal" || p.WithExamples || !p.WithAPIWeaver || !p.WithInfraEndpoints {
		return fmt.Errorf("%s requires the minimal template with API and probes, without example handlers", p.Scenario)
	}
	if p.DB() != "sqlite" && p.DB() != "postgres" {
		return fmt.Errorf("%s needs SQLite or PostgreSQL for the command journal, choose --profile local or --profile backend", p.Scenario)
	}
	return p.validateScenarioExtensions()
}

func (p Project) reservedTopicError(source string) error {
	return fmt.Errorf("%s is reserved for the %s command journal, choose another topic for %s", p.ScenarioTopic(), p.Scenario, source)
}

func (p Project) validateScenarioExtensions() error {
	topic := p.ScenarioTopic()
	for _, h := range p.Handlers {
		if slices.Contains(h.Inputs(), topic) || slices.Contains(h.Outputs(), topic) {
			return p.reservedTopicError("handler " + h.Name)
		}
	}
	for _, r := range p.Resources {
		if r.Publish == topic {
			return p.reservedTopicError("resource " + r.Name)
		}
		// Resource collections are static. GET covers the collection and item,
		// including the generated /operations/{id} lookup.
		for _, path := range []string{r.Route(), r.Route() + "/{id}"} {
			if err := p.checkScenarioRoute("GET", path); err != nil {
				return err
			}
		}
	}
	for _, e := range p.Endpoints {
		if e.Publish == topic {
			return p.reservedTopicError("endpoint " + e.Name)
		}
		if err := ValidateIdentifier(e.Name); err != nil {
			return err
		}
		e = e.defaults()
		if err := p.checkScenarioRoute(strings.ToUpper(e.Method), e.Path); err != nil {
			return err
		}
	}
	return nil
}

func (p Project) checkScenarioRoute(method, path string) error {
	scope := p.ScenarioPath() + "/{scope}"
	for _, route := range []struct{ method, path string }{
		{"GET", scope},
		{"GET", scope + "/history"},
		{"GET", "/operations/{id}"},
		{"POST", scope + "/commands"},
		{"POST", scope + "/commands/validate"},
	} {
		// Different methods on one OpenAPI path item work together. HEAD
		// already reaches GET via the router's standard fallback.
		if path == route.path {
			headFallback := method == "HEAD" && route.method == "GET"
			if method != route.method && !headFallback {
				continue
			}
		} else if !overlapsScenarioPath(path, route.path) {
			continue
		}
		return fmt.Errorf("%s %s conflicts with %s %s reserved for the %s scenario", method, path, route.method, route.path, p.Scenario)
	}
	return nil
}

// OpenAPI selects a path before checking the method. A more specific path
// can hide a scenario route even if it would otherwise return 405. A path
// with more parameters than the built-in one cannot preempt that lookup.
func overlapsScenarioPath(path, reserved string) bool {
	parts, fixed := strings.Split(path, "/"), strings.Split(reserved, "/")
	if len(parts) != len(fixed) || strings.Count(path, "{") > strings.Count(reserved, "{") {
		return false
	}
	for i, part := range parts {
		if part != fixed[i] && !strings.HasPrefix(part, "{") && !strings.HasPrefix(fixed[i], "{") {
			return false
		}
	}
	return true
}

// ScenarioProject keeps application choices separate from infrastructure.
func ScenarioProject(name, profile string) (Project, error) {
	if profile == "" {
		profile = "local"
	}
	p, err := Preset("minimal")
	if err != nil {
		return Project{}, err
	}
	p.Scenario = name
	if err = p.ApplyProfile(profile); err != nil {
		return Project{}, err
	}
	if name == "" {
		return Project{}, fmt.Errorf("choose a scenario: %s", strings.Join(ScenarioNames(), ", "))
	}
	return p, p.validateScenario()
}

func (p Project) scenarioFiles(out Files) error {
	for _, file := range []struct{ source, dest string }{
		{"CASE.md", "CASE.md"}, {"expected.json", "expected.json"}, {"exercise.json", "exercise.json"},
		{"schema.json", "api/schemas/requests/Command.yml"},
		{"domain.go", "internal/domain/domain.go"}, {"domain_test.go", "internal/domain/domain_test.go"},
	} {
		body, err := templates.ReadFile("templates/scenarios/" + p.Scenario + "/" + file.source + ".tmpl")
		if err != nil {
			return err
		}
		if err = out.create(file.dest, body); err != nil {
			return err
		}
	}
	return nil
}

func (p Project) scenarioEvent(out Files) (object, error) {
	var command object
	if err := json.Unmarshal(out["api/schemas/requests/Command.yml"], &command); err != nil {
		return nil, err
	}
	sample := command["example"]
	delete(command, "example")
	schema := payload(object{
		"id":       object{"type": "string"},
		"scope":    object{"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$"},
		"sequence": object{"type": "integer", "minimum": 1},
		"command":  command,
	}, "id", "scope", "sequence", "command")
	msg := jsonMessage(schema, object{"id": "demo", "scope": "sample", "sequence": 1, "command": sample})
	msg["x-hatch-operation-id"] = "submitCommand"
	return msg, nil
}

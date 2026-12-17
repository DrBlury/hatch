package scaffold

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// Keep existing recipe scalars intact. Commas cannot occur in a valid topic,
// so the same syntax works in flags, editable recipes and the terminal form.
func handlerTopics(raw string) []string {
	if raw == "" {
		return nil
	}
	values := strings.Split(raw, ",")
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	return values
}

func (h Handler) Inputs() []string  { return handlerTopics(h.Consume) }
func (h Handler) Outputs() []string { return handlerTopics(h.Publish) }
func (h Handler) Routed() bool {
	return strings.Contains(h.Consume, ",") || strings.Contains(h.Publish, ",")
}

// EditSources reads go.mod for the route API pin or the local Protobuf import.
// Existing single-topic handlers continue to use the original Protoflow API.
func (h Handler) EditSources() []string {
	if h.ProtoType == ParcelType {
		return []string{"handlers", "go.mod", ParcelProtoFile, ParcelGoFile}
	}
	if h.Recipient != "" {
		return []string{"handlers", "go.mod", "internal/delivery/http.go", "internal/delivery/routes.go"}
	}
	if h.DeliverHTTP {
		return []string{"handlers", "go.mod", "internal/delivery/http.go"}
	}
	if h.Routed() {
		return []string{"handlers", "go.mod"}
	}
	return []string{"handlers"}
}

func (f Files) deliveryModule() (string, error) {
	mod := modfile.ModulePath(f["go.mod"])
	if len(f["internal/delivery/http.go"]) == 0 || mod == "" || ValidateModule(mod) != nil {
		return "", fmt.Errorf("HTTPS delivery needs a shared or Kubernetes service generated with internal/delivery and a valid go.mod")
	}
	return mod, nil
}

// Existing pre-v1 projects may already support routing. Keep recognizing those
// commits, but give older projects a released version they can install.
const (
	routeVersion = "v0.5.2-0.20261215231551-e11bf3e9a311"
	routeUpgrade = "v1.0.0"
)

func checkRouteVersion(raw []byte) error {
	const module = "github.com/drblury/protoflow"
	f, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		return err
	}
	var version string
	for _, dep := range f.Require {
		if dep.Mod.Path == module {
			version = dep.Mod.Version
		}
	}
	for _, r := range f.Replace {
		if r.Old.Path != module || (r.Old.Version != "" && r.Old.Version != version) {
			continue
		}
		// Local paths and forks may already implement routing.
		if r.New.Path == module && semver.Compare(r.New.Version, routeVersion) < 0 {
			return fmt.Errorf("multi-topic handlers need Protoflow routing support, update the replace directive in go.mod to %s or newer", routeUpgrade)
		}
		return nil
	}
	if semver.Compare(version, routeVersion) < 0 {
		return fmt.Errorf("multi-topic handlers need Protoflow routing support, run go get %s@%s and go mod tidy before retrying", module, routeUpgrade)
	}
	return nil
}

func (h Handler) validateTopics() error {
	if h.Consume == "" {
		return fmt.Errorf("specify at least one --consume topic")
	}
	if err := h.validateSubscription(); err != nil {
		return err
	}
	seen := map[string]string{}
	for _, list := range []struct {
		flag  string
		names []string
	}{{"consume", h.Inputs()}, {"publish", h.Outputs()}} {
		for i, value := range list.names {
			if !topic.MatchString(value) {
				return fmt.Errorf("invalid --%s topic %d, use letters, numbers, underscores, hyphens and dots with commas between topics", list.flag, i+1)
			}
			if strings.HasPrefix(value, "pf.clock.") {
				return fmt.Errorf("topic %q is reserved for workflow timers", value)
			}
			if strings.Contains(value+".", subscriptionMarker) {
				return fmt.Errorf("topic %q uses reserved .pfsub. segment, use --subscription instead", value)
			}
			if previous := seen[value]; previous == list.flag {
				return fmt.Errorf("duplicate --%s topic %q", list.flag, value)
			} else if previous != "" {
				return fmt.Errorf("consuming and publishing %q would create a loop", value)
			}
			seen[value] = list.flag
		}
	}
	return nil
}

func topicLiterals(topics []string) string {
	quoted := make([]string, len(topics))
	for i, name := range topics {
		quoted[i] = strconv.Quote(name)
	}
	return strings.Join(quoted, ", ")
}

// RouteLiteral emits static expressions that hatch events can verify from
// source without executing a project's Go code.
func (h Handler) RouteLiteral() string {
	literal := "protoflow.Routes{\nInputs: []string{" + topicLiterals(h.Inputs()) + "},\n"
	if h.Publish != "" {
		literal += "Outputs: []string{" + topicLiterals(h.Outputs()) + "},\n"
	}
	return literal + "}"
}

// A handler fans each input out to all outputs. Look for a path from any
// proposed output back to any proposed input. A diamond is a valid graph.
func (h Handler) checkRouting(registered []registeredHandler) error {
	graph := map[string][]string{}
	occupied := map[string]bool{}
	for _, current := range registered {
		if strings.EqualFold(current.name, h.Name) {
			return fmt.Errorf("handler name %s is already used in %s", h.Lower(), current.file)
		}
		outputs := handlerTopics(current.publish)
		for _, input := range handlerTopics(current.consume) {
			source, _, _ := strings.Cut(input, subscriptionMarker)
			graph[source] = append(graph[source], outputs...)
			occupied[input] = true
		}
	}
	inputs := map[string]bool{}
	for _, q := range h.DeliveryInputs() {
		name, _, _ := strings.Cut(q, subscriptionMarker)
		_, hasInputs := graph[name]
		switch {
		case h.Subscription != "" && occupied[name]:
			return fmt.Errorf("topic %s already has a plain consumer. For a new OpenAPI import, give the first consumer a name with hatch init --subscription. Drain existing work before changing a live topic", name)
		case h.Subscription != "" && occupied[q]:
			return fmt.Errorf("topic %s already has a consumer named %s. Choose a different --subscription for an independent copy", name, h.Subscription)
		case h.Subscription == "" && hasInputs:
			return fmt.Errorf("topic %s already has a consumer. Choose a different input or give every independent consumer its own --subscription", name)
		}
		inputs[name] = true
	}
	visited := map[string]bool{}
	pending := h.Outputs()
	for i := 0; i < len(pending); i++ {
		next := pending[i]
		if inputs[next] {
			return fmt.Errorf("publishing to %s would create a message loop back to %s", h.Publish, next)
		}
		if !visited[next] {
			visited[next] = true
			pending = append(pending, graph[next]...)
		}
	}
	return nil
}

func literalTopics(expr ast.Expr) (string, bool) {
	list, ok := expr.(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	var names []string
	for _, elem := range list.Elts {
		value := literalString(elem)
		if !topic.MatchString(value) {
			return "", false
		}
		names = append(names, value)
	}
	return strings.Join(names, ","), true
}

func routeRegistration(call *ast.CallExpr, file string, src *ast.File) (registeredHandler, bool) {
	if len(call.Args) != 3 {
		return registeredHandler{}, false
	}
	kind := registrationKind(call.Fun)
	switch kind {
	case "RegisterJSONRoutes", "RegisterProtoRoutes", "RegisterMessageRoutes", "RegisterCloudEventsRoutes":
	default:
		return registeredHandler{}, false
	}
	routes, ok := call.Args[1].(*ast.CompositeLit)
	if !ok || registrationKind(routes.Type) != "Routes" {
		return registeredHandler{}, false
	}
	cfg, ok := call.Args[2].(*ast.CompositeLit)
	if !ok {
		return registeredHandler{}, false
	}
	reg := registeredHandler{file: file, kind: kind, protoType: registeredProtoType(cfg.Type, src)}
	for _, elem := range routes.Elts {
		if pair, ok := elem.(*ast.KeyValueExpr); ok {
			names, literal := literalTopics(pair.Value)
			if !literal {
				return registeredHandler{}, false
			}
			switch registrationKind(pair.Key) {
			case "Inputs":
				reg.consume = names
			case "Outputs":
				reg.publish = names
			}
		}
	}
	for _, elem := range cfg.Elts {
		if pair, ok := elem.(*ast.KeyValueExpr); ok {
			switch registrationKind(pair.Key) {
			case "Name":
				reg.name = literalString(pair.Value)
			case "ConsumeQueue", "PublishQueue", "EventType":
				if literalString(pair.Value) != "" {
					return registeredHandler{}, false
				}
			}
		}
	}
	return reg, reg.consume != ""
}

package scaffold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/apicontract"
	"github.com/getkin/kin-openapi/openapi3"
)

// ReadOpenAPI assembles the checked-in definition, including local edits.
// No project code or shell commands are executed.
func ReadOpenAPI(ctx context.Context, dir string) (*openapi3.T, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	api, err := root.OpenRoot("api")
	if err != nil {
		return nil, err
	}
	defer func() { _ = api.Close() }()
	return apicontract.Load(ctx, func(name string) ([]byte, error) {
		info, err := api.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular file at api/%s", name)
		}
		return api.ReadFile(name)
	})
}

func (f Files) OpenAPI(ctx context.Context) (*openapi3.T, error) {
	return apicontract.Load(ctx, func(name string) ([]byte, error) {
		data, ok := f["api/"+name]
		if !ok {
			return nil, &fs.PathError{Op: "read", Path: "api/" + name, Err: fs.ErrNotExist}
		}
		return data, nil
	})
}

type HTTPRoute struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Summary     string `json:"summary,omitempty"`
	OperationID string `json:"operation_id"`
	Auth        string `json:"auth"`
	Publishes   string `json:"publishes,omitempty"`
}

func HTTPRoutes(spec *openapi3.T) []HTTPRoute {
	routes := []HTTPRoute{}
	for _, path := range slices.Sorted(maps.Keys(spec.Paths.Map())) {
		ops := spec.Paths.Value(path).Operations()
		for _, method := range slices.Sorted(maps.Keys(ops)) {
			op := ops[method]
			auth := spec.Security
			if op.Security != nil {
				auth = *op.Security
			}
			access := "public"
			if len(auth) > 0 && !slices.ContainsFunc(auth, func(rule openapi3.SecurityRequirement) bool { return len(rule) == 0 }) {
				access = "required"
				if len(auth) == 1 && len(auth[0]) == 1 {
					if _, ok := auth[0]["serviceToken"]; ok {
						access = "bearer"
					}
				}
			}
			topic, _ := op.Extensions["x-hatch-publish"].(string)
			routes = append(routes, HTTPRoute{Method: method, Path: path, Summary: op.Summary, OperationID: op.OperationID, Auth: access, Publishes: topic})
		}
	}
	return routes
}

// CheckLinks checks both directions. An event producer must exist for every
// published HTTP topic, and a linked operation must still point to that topic.
func CheckLinks(routes []HTTPRoute, events []byte) error {
	var doc struct {
		Channels map[string]struct {
			Messages map[string]struct {
				Operation  string   `json:"x-hatch-operation-id"`
				Operations []string `json:"x-hatch-operation-ids"`
			}
		}
	}
	if err := json.Unmarshal(events, &doc); err != nil {
		return err
	}
	expected := make(map[string]string)
	for _, topic := range slices.Sorted(maps.Keys(doc.Channels)) {
		for _, msg := range doc.Channels[topic].Messages {
			for _, id := range append(msg.Operations, msg.Operation) {
				if id == "" {
					continue
				}
				if prev, exists := expected[id]; exists && prev != topic {
					return fmt.Errorf("operation %q publishes to multiple topics", id)
				}
				expected[id] = topic
			}
		}
	}
	var issues []string
	for _, route := range routes {
		topic := expected[route.OperationID]
		if topic != route.Publishes {
			issues = append(issues, fmt.Sprintf("%s %s (%s) declares x-hatch-publish %q, expected %q", route.Method, route.Path, route.OperationID, route.Publishes, topic))
		}
		delete(expected, route.OperationID)
	}
	for _, id := range slices.Sorted(maps.Keys(expected)) {
		issues = append(issues, fmt.Sprintf("missing HTTP operation %q for topic %q", id, expected[id]))
	}
	if len(issues) > 0 {
		return errors.New("HTTP and event contracts disagree: " + strings.Join(issues, "; "))
	}
	return nil
}

// CheckHTTPRoutes keeps the operations generated from hatch.yaml addressable.
// Additional hand-written operations, descriptions and schemas are welcome.
func CheckHTTPRoutes(planned, actual []HTTPRoute) error {
	byRoute := make(map[string]HTTPRoute, len(actual))
	for _, r := range actual {
		byRoute[r.Method+" "+r.Path] = r
	}
	var scenario Project
	for _, r := range planned {
		name := r.Method + " " + r.Path
		current, ok := byRoute[name]
		if !ok {
			return fmt.Errorf("missing OpenAPI operation %s from %s", name, Manifest)
		}
		if current.OperationID != r.OperationID {
			return fmt.Errorf("%s has operationId %q, expected %q from %s", name, current.OperationID, r.OperationID, Manifest)
		}
		if current.Auth != r.Auth {
			return fmt.Errorf("%s has auth %q, expected %q from %s", name, current.Auth, r.Auth, Manifest)
		}
		delete(byRoute, name)
		if r.OperationID == "submitCommand" {
			p := Project{Scenario: strings.TrimSuffix(r.Publishes, ".commands")}
			if p.ScenarioPath() != "" && r.Path == p.ScenarioPath()+"/{scope}/commands" {
				scenario = p
			}
		}
	}
	if scenario.Scenario != "" {
		for _, name := range slices.Sorted(maps.Keys(byRoute)) {
			r := byRoute[name]
			if err := scenario.checkScenarioRoute(r.Method, r.Path); err != nil {
				return err
			}
		}
	}
	return nil
}

package scaffold

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const apiHandlers = "internal/server/handler/apihandler"
const resources = "api/resources/"
const schemas = "api/schemas/"

var APIFolders = []string{"api", apiHandlers}
var methods = []string{"get", "post", "put", "delete", "patch"}

type object = map[string]any

type Schema struct {
	Name       string `yaml:"name" json:"name"`
	Type       string `yaml:"type" json:"type"`
	Properties string `yaml:"properties,omitempty" json:"properties,omitempty"`
}

type Endpoint struct {
	Name        string `yaml:"name" json:"name"`
	Method      string `yaml:"method" json:"method"`
	Path        string `yaml:"path" json:"path"`
	OperationID string `yaml:"operation_id" json:"operation_id"`
	Tag         string `yaml:"tag,omitempty" json:"tag,omitempty"`
	Summary     string `yaml:"summary,omitempty" json:"summary,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	RequestBody bool   `yaml:"request_body,omitempty" json:"request_body,omitempty"`
	Request     string `yaml:"request,omitempty" json:"request,omitempty"`
	Response    string `yaml:"response,omitempty" json:"response,omitempty"`
	Publish     string `yaml:"publish,omitempty" json:"publish,omitempty"`
}

var exampleValues = object{"string": "example", "integer": 1, "number": 1.5, "boolean": true, "object": object{}, "array": []string{"example"}}

func (s Schema) Add(f Files) error {
	if s.Type == "" {
		s.Type = "types"
	}
	if err := s.generate(f); err != nil {
		return err
	}
	if err := Reindex(f); err != nil {
		return err
	}
	return f.record(func(p *Project) { p.Schemas = append(p.Schemas, s) })
}

func (s Schema) generate(f Files) error {
	if err := ValidateIdentifier(s.Name); err != nil {
		return err
	}
	if s.Type == "" {
		s.Type = "types"
	}
	if !slices.Contains([]string{"types", "requests", "errors", "responses"}, s.Type) {
		return fmt.Errorf("invalid schema type %q", s.Type)
	}
	properties := object{}
	sample := object{}
	var required []string
	if s.Properties != "" {
		for _, field := range strings.Split(s.Properties, ",") {
			parts := strings.Split(strings.TrimSpace(field), ":")
			if len(parts) < 2 || len(parts) > 3 || !identifier.MatchString(parts[0]) {
				return fmt.Errorf("invalid property %q, use name:type[:required]", field)
			}
			name, kind := parts[0], parts[1]
			if _, exists := properties[name]; exists {
				return fmt.Errorf("duplicate property %s", name)
			}
			example, ok := exampleValues[kind]
			if !ok {
				return fmt.Errorf("unsupported property type %q", kind)
			}
			sample[name] = example
			property := object{"type": kind}
			if kind == "array" {
				property["items"] = object{"type": "string"}
			}
			properties[name] = property
			if len(parts) == 3 {
				switch parts[2] {
				case "required", "true":
					required = append(required, name)
				case "optional", "false":
				default:
					return fmt.Errorf("invalid required flag in %q", field)
				}
			}
		}
	}
	schema := object{"title": s.Name, "type": "object", "properties": properties, "example": sample}
	if len(required) > 0 {
		schema["required"] = required
	}
	if len(properties) > 0 {
		schema["additionalProperties"] = false
	}
	data, err := yaml.Marshal(schema)
	if err != nil {
		return err
	}
	if err = f.create(schemas+s.Type+"/"+s.Name+".yml", data); err != nil {
		return err
	}
	return nil
}

var segment = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)

func pathParams(route string) ([]string, error) {
	var params []string
	if !strings.HasPrefix(route, "/") {
		return nil, fmt.Errorf("path must start with /")
	}
	for _, part := range strings.Split(route[1:], "/") {
		if segment.MatchString(part) {
			continue
		}
		if !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			return nil, fmt.Errorf("invalid path segment %q", part)
		}
		key := part[1 : len(part)-1]
		if !identifier.MatchString(key) || slices.Contains(params, key) {
			return nil, fmt.Errorf("invalid or duplicate parameter %q", key)
		}
		params = append(params, key)
	}
	return params, nil
}

func (e Endpoint) Add(f Files) error {
	if err := ValidateIdentifier(e.Name); err != nil {
		return err
	}
	e.Method = strings.ToLower(e.Method)
	if e.Method == "" {
		e.Method = "get"
	}
	if !slices.Contains(methods, e.Method) {
		return fmt.Errorf("unsupported HTTP method %q", e.Method)
	}
	if e.Path == "" {
		e.Path = strings.ToLower(e.Name)
	}
	if !strings.HasPrefix(e.Path, "/") {
		e.Path = "/" + e.Path
	}
	params, err := pathParams(e.Path)
	if err != nil {
		return err
	}
	if e.OperationID == "" {
		e.OperationID = e.Method + strings.ToUpper(e.Name[:1]) + e.Name[1:]
	}
	if err = ValidateIdentifier(e.OperationID); err != nil {
		return err
	}
	if e.Summary == "" {
		e.Summary = e.Name
	}
	if e.Tag == "" {
		e.Tag = "Application"
	}
	if e.Publish != "" && !topic.MatchString(e.Publish) {
		return fmt.Errorf("invalid publish topic")
	}
	if e.Publish != "" {
		if _, ok := f[Manifest]; !ok && f["internal/serviceconfig/config.go"] == nil {
			// Newly rendered projects have the shared configuration before the
			// manifest is assembled. Legacy projects lack AppLogic.Publish.
			return fmt.Errorf("publishing endpoints need a current Hatch service")
		}
	}
	e.RequestBody = e.RequestBody || e.Request != "" || e.Publish != ""
	if e.Method == "get" && e.RequestBody {
		return fmt.Errorf("GET cannot have a request body")
	}
	if e.RequestBody && e.Request == "" {
		e.Request = e.Response
	}
	if err = Reindex(f); err != nil {
		return err
	}
	var refs, types map[string]map[string]string
	if err = yaml.Unmarshal(f[resources+"_index.yml"], &refs); err != nil {
		return err
	}
	if err = yaml.Unmarshal(f[schemas+"_index.yml"], &types); err != nil {
		return err
	}
	for _, name := range []string{e.Request, e.Response} {
		if name != "" && types[name] == nil {
			return fmt.Errorf("unknown schema %q, run hatch api generate-schema first", name)
		}
	}
	file := resources + "custom/" + strings.ToLower(e.OperationID) + ".yml"
	item := object{"x-hatch-path": e.Path}
	if r := refs[e.Path]; r != nil {
		file = path.Join(resources, r["$ref"])
		if err = yaml.Unmarshal(f[file], &item); err != nil {
			return err
		}
		if _, ok := item[e.Method]; ok {
			return fmt.Errorf("%s %s already exists", e.Method, e.Path)
		}
	}
	prefix := strings.Repeat("../", strings.Count(strings.TrimPrefix(file, "api/"), "/")) + "schemas/_index.yml#/"
	content := func(name string) object {
		schema := object{"type": "object"}
		if name != "" {
			schema = object{"$ref": prefix + name}
		}
		return object{"application/json": object{"schema": schema}}
	}
	status := http.StatusOK
	if e.Method == "post" {
		status = http.StatusCreated
	}
	if e.Publish != "" {
		status = http.StatusAccepted
	}
	responses := object{strconv.Itoa(status): object{"description": e.Summary, "content": content(e.Response)},
		"400": object{"description": "Request validation failed"}}
	if e.Publish != "" {
		responses["503"] = object{"description": "Could not publish event"}
	}
	op := object{"operationId": e.OperationID, "summary": e.Summary, "tags": []string{e.Tag}, "responses": responses}
	if e.Description != "" {
		op["description"] = e.Description
	}
	if e.RequestBody {
		op["requestBody"] = object{"required": true, "content": content(e.Request)}
	}
	if len(params) > 0 {
		args := []object{}
		for _, key := range params {
			args = append(args, object{"name": key, "in": "path", "required": true, "schema": object{"type": "string"}})
		}
		op["parameters"] = args
	}
	item[e.Method] = op
	data, err := yaml.Marshal(item)
	if err != nil {
		return err
	}
	if refs[e.Path] == nil {
		err = f.create(file, data)
	} else {
		if data, err = withComments(f[file], data); err != nil {
			return err
		}
		err = f.set(file, data)
	}
	if err != nil {
		return err
	}
	if err = Reindex(f); err != nil {
		return err
	}

	var example any
	if e.Response != "" {
		var schema object
		if err = yaml.Unmarshal(f[path.Join(schemas, types[e.Response]["$ref"])], &schema); err != nil {
			return err
		}
		example = schema["example"]
	}
	sample, err := json.Marshal(example)
	if err != nil {
		return err
	}
	method := "Handle" + strings.ToUpper(e.OperationID[:1]) + e.OperationID[1:]
	data, err = templates.ReadFile("templates/endpoint.go.tmpl")
	if err != nil {
		return err
	}
	args := object{"Method": method, "Endpoint": e, "Status": status, "Params": params, "Example": string(sample), "Echo": e.RequestBody && (e.Response == "" || e.Request == e.Response)}
	if err = f.render(apiHandlers+"/"+goFile(e.OperationID, "endpoint"), data, args); err != nil {
		return err
	}
	if err = mount(f, func(mux, receiver string) string {
		return fmt.Sprintf("%s.HandleFunc(%q, %s.%s)", mux, strings.ToUpper(e.Method)+" "+e.Path, receiver, method)
	}); err != nil {
		return err
	}
	return f.record(func(p *Project) { p.Endpoints = append(p.Endpoints, e) })
}

func mount(f Files, call func(mux, receiver string) string) error {
	return f.insertBeforeReturn(apiHandlers+"/api.go", "Routes", func(fn *ast.FuncDecl) (string, error) {
		if fn.Recv == nil || len(fn.Recv.List[0].Names) == 0 {
			return "", fmt.Errorf("method Routes needs a named receiver")
		}
		ret := fn.Body.List[len(fn.Body.List)-1].(*ast.ReturnStmt)
		if len(ret.Results) != 1 {
			return "", fmt.Errorf("method Routes must return a ServeMux")
		}
		mux, ok := ret.Results[0].(*ast.Ident)
		if !ok {
			return "", fmt.Errorf("method Routes must return a named ServeMux")
		}
		return call(mux.Name, fn.Recv.List[0].Names[0].Name), nil
	})
}

// Preserve explicit path mappings. Guessing a path from a filename changes
// routes such as /info/openapi.json and loses path parameters.
func Reindex(f Files) error {
	if _, ok := f["api/api.yml"]; !ok {
		return fmt.Errorf("missing api/api.yml, generate a project with --with-api")
	}
	paths := map[string]map[string]string{}
	types := map[string]map[string]string{}
	old := map[string]map[string]string{}
	if err := yaml.Unmarshal(f[resources+"_index.yml"], &old); err != nil {
		return err
	}
	reverse := map[string]string{}
	for route, record := range old {
		target := path.Join(resources, record["$ref"])
		if _, ok := f[target]; !ok || !strings.HasPrefix(target, resources) {
			return fmt.Errorf("broken resource reference on %s", route)
		}
		if reverse[target] != "" {
			return fmt.Errorf("ambiguous path for %s", target)
		}
		reverse[target] = route
	}
	mux := http.NewServeMux()
	ids := map[string]bool{}
	for _, file := range f.Names() {
		if !strings.HasSuffix(file, ".yml") && !strings.HasSuffix(file, ".yaml") || path.Base(file) == "_index.yml" {
			continue
		}
		isSchema := strings.HasPrefix(file, schemas)
		if !isSchema && !strings.HasPrefix(file, resources) {
			continue
		}
		var doc object
		if err := yaml.Unmarshal(f[file], &doc); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if len(doc) == 0 {
			return fmt.Errorf("empty API file %s", file)
		}
		if isSchema {
			key := strings.TrimSuffix(path.Base(file), path.Ext(file))
			if types[key] != nil {
				return fmt.Errorf("duplicate schema %s", key)
			}
			types[key] = map[string]string{"$ref": "./" + strings.TrimPrefix(file, schemas)}
			continue
		}
		route, _ := doc["x-hatch-path"].(string)
		if route == "" {
			route = reverse[file]
		}
		if route == "" {
			return fmt.Errorf("add x-hatch-path to %s before indexing", file)
		}
		if paths[route] != nil {
			return fmt.Errorf("duplicate path %s", route)
		}
		if _, err := pathParams(route); err != nil {
			return err
		}
		paths[route] = map[string]string{"$ref": "./" + strings.TrimPrefix(file, resources)}
		for _, verb := range methods {
			op, exists := doc[verb]
			if !exists {
				continue
			}
			operation, _ := op.(object)
			id, _ := operation["operationId"].(string)
			if id == "" || ids[id] {
				return fmt.Errorf("missing or duplicate operationId %q in %s", id, file)
			}
			ids[id] = true
			if err := checkRoute(mux, strings.ToUpper(verb)+" "+route); err != nil {
				return err
			}
		}
	}
	for folder, index := range map[string]map[string]map[string]string{resources: paths, schemas: types} {
		data, err := yaml.Marshal(index)
		if err != nil {
			return err
		}
		f[folder+"_index.yml"] = data
	}
	return nil
}

// net/http uses panics to signal ambiguous ServeMux patterns.
func checkRoute(mux *http.ServeMux, pattern string) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("conflicting HTTP route %s", pattern)
		}
	}()
	mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
	return nil
}

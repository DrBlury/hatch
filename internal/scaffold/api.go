package scaffold

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

const apiHandlers = "internal/server/handler/apihandler"
const resources = "api/resources/"
const schemas = "api/schemas/"

var APIFolders = []string{"api", apiHandlers}
var HTTPMethods = []string{"get", "post", "put", "delete", "patch"}
var SchemaTypes = []string{"types", "requests", "errors", "responses"}

type object = map[string]any

type Schema struct {
	Name       string  `yaml:"name" json:"name"`
	Type       string  `yaml:"type" json:"type"`
	Properties string  `yaml:"properties,omitempty" json:"properties,omitempty"`
	Fields     []Field `yaml:"fields,omitempty" json:"fields,omitempty"`
}

type Endpoint struct {
	Contract    *RouteContract `yaml:"contract,omitempty" json:"contract,omitempty"`
	Name        string         `yaml:"name" json:"name"`
	Method      string         `yaml:"method" json:"method"`
	Path        string         `yaml:"path" json:"path"`
	OperationID string         `yaml:"operation_id" json:"operation_id"`
	Tag         string         `yaml:"tag,omitempty" json:"tag,omitempty"`
	Summary     string         `yaml:"summary,omitempty" json:"summary,omitempty"`
	Description string         `yaml:"description,omitempty" json:"description,omitempty"`
	RequestBody bool           `yaml:"request_body,omitempty" json:"request_body,omitempty"`
	Request     string         `yaml:"request,omitempty" json:"request,omitempty"`
	Response    string         `yaml:"response,omitempty" json:"response,omitempty"`
	Publish     string         `yaml:"publish,omitempty" json:"publish,omitempty"`
}

func (s Schema) Add(f Files) error {
	if s.Type == "" {
		s.Type = "types"
	}
	if _, err := s.generate(f); err != nil {
		return err
	}
	if err := Reindex(f); err != nil {
		return err
	}
	return f.record(func(p *Project) { p.Schemas = append(p.Schemas, s) })
}

func (s Schema) generate(f Files) (object, error) {
	if err := ValidateIdentifier(s.Name); err != nil {
		return nil, err
	}
	if s.Type == "" {
		s.Type = "types"
	}
	if !slices.Contains(SchemaTypes, s.Type) {
		return nil, fmt.Errorf("invalid schema type %q", s.Type)
	}
	properties := object{}
	sample := object{}
	var required []string
	if s.Properties != "" {
		for _, field := range strings.Split(s.Properties, ",") {
			parts := strings.Split(strings.TrimSpace(field), ":")
			if len(parts) < 2 || !identifier.MatchString(parts[0]) {
				return nil, fmt.Errorf("invalid property %q, use name:type[:required][:nonblank][:min=N][:max=N]", field)
			}
			name := parts[0]
			if _, exists := properties[name]; exists {
				return nil, fmt.Errorf("duplicate property %s", name)
			}
			property, example, needed, err := propertySpec(parts)
			if err != nil {
				return nil, fmt.Errorf("property %s: %w", name, err)
			}
			properties[name], sample[name] = property, example
			if needed {
				required = append(required, name)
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
	if s.Fields != nil {
		if s.Properties != "" {
			return nil, fmt.Errorf("use either fields or properties in a schema")
		}
		left := maxFields
		var fieldErr error
		schema, sample, fieldErr = fieldObject(s.Fields, 1, &left)
		if fieldErr != nil {
			return nil, fieldErr
		}
		schema["title"] = s.Name
		schema["example"] = sample
	}
	data, err := yaml.Marshal(schema)
	if err != nil {
		return nil, err
	}
	if err = f.create(schemas+s.Type+"/"+s.Name+".yml", data); err != nil {
		return nil, err
	}
	return sample, nil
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

// Both OpenAPI and AsyncAPI describe the same mounted route and request.
// Call after validating the endpoint name.
func (e Endpoint) defaults() Endpoint {
	e.Method = strings.ToLower(e.Method)
	if e.Method == "" {
		e.Method = "get"
	}
	if e.Path == "" {
		e.Path = strings.ToLower(e.Name)
	}
	if !strings.HasPrefix(e.Path, "/") {
		e.Path = "/" + e.Path
	}
	if e.OperationID == "" {
		e.OperationID = e.Method + strings.ToUpper(e.Name[:1]) + e.Name[1:]
	}
	if e.Contract != nil {
		return e
	}
	e.RequestBody = e.RequestBody || e.Request != "" || e.Publish != ""
	if e.RequestBody && e.Request == "" {
		e.Request = e.Response
	}
	return e
}

func (e Endpoint) successStatus() int {
	if e.Contract != nil {
		return e.Contract.Status
	}
	if e.Publish != "" {
		return http.StatusAccepted
	}
	if e.Method == "post" {
		return http.StatusCreated
	}
	return http.StatusOK
}

func (e Endpoint) Add(project Files) error {
	// Stage the route and indexes together so the response can be resolved
	// through its actual OpenAPI references before committing the change.
	f := maps.Clone(project)
	if err := ValidateIdentifier(e.Name); err != nil {
		return err
	}
	e = e.defaults()
	if !slices.Contains(HTTPMethods, e.Method) {
		return fmt.Errorf("unsupported HTTP method %q", e.Method)
	}
	params, err := pathParams(e.Path)
	if err != nil {
		return err
	}
	symbol := e.OperationID
	if e.Contract != nil {
		symbol = routeOperationName(e.OperationID)
	}
	if err = ValidateIdentifier(symbol); err != nil {
		return err
	}
	method := "Handle" + strings.ToUpper(symbol[:1]) + symbol[1:]
	// Avoid shadowing promoted methods on APIWeaver's embedded responder.
	switch method {
	case "HandleAPIError", "HandleInternalServerError", "HandleBadRequestError", "HandleUnauthorizedError", "HandleErrors":
		return fmt.Errorf("operation ID %q conflicts with APIWeaver's %s, choose a different --operation-id", e.OperationID, method)
	}
	if e.Summary == "" {
		e.Summary = e.Name
	}
	if e.Tag == "" {
		e.Tag = "Application"
	}
	if e.Publish != "" && !validPublishTopic(e.Publish) {
		return fmt.Errorf("invalid publish topic")
	}
	if e.Publish != "" {
		if _, ok := f[Manifest]; !ok && f["internal/serviceconfig/config.go"] == nil {
			// Newly rendered projects have the shared configuration before the
			// manifest is assembled. Legacy projects lack AppLogic.Publish.
			return fmt.Errorf("publishing endpoints need a current Hatch service")
		}
	}
	if e.Method == "get" && e.RequestBody {
		return fmt.Errorf("GET cannot have a request body")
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
	file := resources + "custom/" + strings.ToLower(symbol) + ".yml"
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
	status := e.successStatus()
	problem := func(description string) object {
		response := object{"description": description}
		if types["ProblemDetails"] != nil {
			response["content"] = object{"application/problem+json": object{"schema": object{"$ref": prefix + "ProblemDetails"}}}
		}
		return response
	}
	success := object{"description": e.Summary, "content": content(e.Response)}
	responses := object{strconv.Itoa(status): success,
		"400": problem("Request validation failed")}
	if e.RequestBody {
		responses["413"] = problem("Body exceeds the configured limit")
		responses["415"] = problem("Expected application/json")
	}
	if e.Publish != "" {
		success["headers"] = object{"Hatch-Event": object{"description": "Publication acknowledged by the service", "schema": object{"type": "string", "enum": []string{"published"}}}}
		responses["503"] = problem("Could not publish event")
	}
	op := object{"operationId": e.OperationID, "summary": e.Summary, "tags": []string{e.Tag}, "responses": responses}
	if e.Publish != "" {
		op["x-hatch-publish"] = e.Publish
	}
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
	if e.Contract != nil {
		if err = e.Contract.validate(e); err != nil {
			return err
		}
		op, err = e.routeOperation()
		if err != nil {
			return err
		}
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

	if e.Contract != nil {
		if err = e.renderRoute(f, method); err != nil {
			return err
		}
	} else if err = e.renderEndpoint(f, method, status, params, types); err != nil {
		return err
	}
	if err = mount(f, func(mux, receiver string) string {
		return fmt.Sprintf("%s.HandleFunc(%q, %s.%s)", mux, strings.ToUpper(e.Method)+" "+e.Path, receiver, method)
	}); err != nil {
		return err
	}
	if err = f.record(func(p *Project) { p.Endpoints = append(p.Endpoints, e) }); err != nil {
		return err
	}
	maps.Copy(project, f)
	return nil
}

func (e Endpoint) renderEndpoint(f Files, method string, status int, params []string, types map[string]map[string]string) error {
	var err error
	echo := e.RequestBody && (e.Response == "" || e.Request == e.Response)
	var sample []byte
	if e.Response != "" && !echo {
		source := path.Join(schemas, types[e.Response]["$ref"])
		sample, err = e.responseExample(f, status, source)
		if err != nil {
			return fmt.Errorf("response schema %q: add a valid top-level example to %s or choose another --response: %w",
				e.Response, source, err)
		}
	}
	data, err := templates.ReadFile("templates/endpoint.go.tmpl")
	if err != nil {
		return err
	}
	args := object{"Method": method, "Endpoint": e, "Status": status, "Params": params, "Example": string(sample), "Echo": echo}
	return f.render(apiHandlers+"/"+goFile(e.OperationID, "endpoint"), data, args)
}

func (e Endpoint) responseExample(f Files, status int, source string) ([]byte, error) {
	spec, err := f.OpenAPI(context.Background())
	if err != nil {
		return nil, err
	}
	op := spec.Paths.Value(e.Path).GetOperation(strings.ToUpper(e.Method))
	schema := op.Responses.Status(status).Value.Content["application/json"].Schema.Value
	// Preserve explicit nulls and large integer IDs. The resolved OpenAPI
	// model represents numbers as float64 and does not distinguish an absent
	// example from one explicitly set to null.
	var raw object
	if err := yaml.Unmarshal(f[source], &raw); err != nil {
		return nil, err
	}
	example, declared := raw["example"]
	if !declared {
		example = inferResponse(schema, make(map[*openapi3.Schema]bool))
	}
	data, err := json.Marshal(example)
	if err != nil {
		return nil, err
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if err := schema.VisitJSON(value, openapi3.VisitAsResponse()); err != nil {
		return nil, err
	}
	return data, nil
}

// Older resource schemas have no record example, but reference an input
// schema that does. Build required fields from resolved references and let
// response validation reject anything that needs a domain-specific example.
func inferResponse(schema *openapi3.Schema, active map[*openapi3.Schema]bool) any {
	switch {
	case schema.Example != nil:
		return schema.Example
	case schema.Nullable:
		return nil
	case schema.Default != nil:
		return schema.Default
	case len(schema.Enum) > 0:
		return schema.Enum[0]
	case active[schema]:
		return nil
	case schema.Type.Permits("object"):
		active[schema] = true
		defer delete(active, schema)
		record := object{}
		for _, name := range schema.Required {
			if field := schema.Properties[name]; field != nil && !field.Value.WriteOnly {
				record[name] = inferResponse(field.Value, active)
			}
		}
		return record
	case schema.Type.Is("array"):
		return []any{}
	case schema.Type.Is("integer") || schema.Type.Is("number"):
		if schema.Min != nil {
			return *schema.Min
		}
		if schema.Max != nil {
			return *schema.Max
		}
		return float64(1)
	case schema.Type.Is("string"):
		return "example"
	case schema.Type.Is("boolean"):
		return true
	}
	return nil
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
	transactional, err := transactionalAPI(f)
	if err != nil {
		return err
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
		changed := false
		for _, verb := range HTTPMethods {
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
			if transactional {
				updated, e := describeWrite(file, verb, operation)
				if e != nil {
					return e
				}
				changed = changed || updated
			}
			if err := checkRoute(mux, strings.ToUpper(verb)+" "+route); err != nil {
				return err
			}
		}
		if changed {
			encoded, e := yaml.Marshal(doc)
			if e != nil {
				return e
			}
			f[file] = encoded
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

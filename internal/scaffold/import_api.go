package scaffold

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/drblury/apiweaver/jsonutil"
	"gopkg.in/yaml.v3"
)

const MaxOpenAPIImport = 512 << 10

// APIImportRoute represents one selectable operation. Only Endpoint can be
// saved. Unsupported operations stay visible during selection so an import
// cannot silently discard part of a client contract.
type APIImportRoute struct {
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Endpoint *Endpoint `json:"endpoint,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Notes    []string  `json:"notes,omitempty"`
}

func (r APIImportRoute) Key() string { return strings.ToUpper(r.Method) + " " + r.Path }

var errOpenAPISource = errors.New("use a single JSON or YAML OpenAPI 3 document with distinct keys, no YAML aliases and at most 64 levels")

// Decode YAML without following aliases, guessing timestamps, collapsing
// duplicate keys, or changing an unquoted response code into a map key of
// type int. Never quote a parse error from a file that might contain secrets.
func yamlImport(n *yaml.Node, depth int) (any, error) {
	if depth > 64 || n.Anchor != "" || n.Alias != nil {
		return nil, errOpenAPISource
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := object{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Anchor != "" || k.Value == "<<" {
				return nil, errOpenAPISource
			}
			if _, exists := out[k.Value]; exists {
				return nil, errOpenAPISource
			}
			v, err := yamlImport(n.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			out[k.Value] = v
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, v := range n.Content {
			next, err := yamlImport(v, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = next
		}
		return out, nil
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!int", "!!float", "!!bool", "!!null":
			var v any
			if json.Unmarshal([]byte(n.Value), &v) == nil {
				return v, nil
			}
			if n.ShortTag() == "!!null" && n.Value == "" {
				return nil, nil
			}
		case "!!str", "!!timestamp":
		default:
			return nil, errOpenAPISource
		}
		return n.Value, nil
	}
	return nil, errOpenAPISource
}

func importObject(data []byte) (object, error) {
	if len(data) > MaxOpenAPIImport {
		return nil, errors.New("use an OpenAPI document up to 512 KiB")
	}
	if !utf8.Valid(data) {
		return nil, errOpenAPISource
	}
	source := bytes.TrimSpace(data)
	if len(source) == 0 {
		return nil, errOpenAPISource
	}
	if source[0] == '{' || source[0] == '[' {
		var root object
		if !jsonutil.ValidDocument(source) || json.Unmarshal(source, &root) != nil || root == nil {
			return nil, errOpenAPISource
		}
		return root, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(source))
	var doc yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, errOpenAPISource
	}
	v, err := yamlImport(doc.Content[0], 1)
	root, ok := v.(object)
	if err != nil || !ok {
		return nil, errOpenAPISource
	}
	return root, nil
}

type apiSource struct {
	root  object
	nodes int
	notes []string
}

func (s *apiSource) note(msg string) {
	if !slices.Contains(s.notes, msg) {
		s.notes = append(s.notes, msg)
	}
}

// A pointer may only select an object in this document. Do not fetch a
// server URL, read another file, or reveal the target of an unmatched ref.
func (s *apiSource) resolve(raw any) (object, error) {
	for i := 0; i <= 24; i++ {
		doc, ok := raw.(object)
		if !ok {
			return nil, errors.New("expected an OpenAPI object")
		}
		ref, present := doc["$ref"]
		if !present {
			return doc, nil
		}
		key, ok := ref.(string)
		if !ok || !strings.HasPrefix(key, "#/") || len(key) > 512 {
			return nil, errors.New("use local references in one combined document, such as hatch api export")
		}
		for k := range doc {
			if k != "$ref" && k != "summary" && k != "description" {
				return nil, errors.New("a reference cannot carry additional rules")
			}
		}
		raw = s.root
		for _, part := range strings.Split(key[2:], "/") {
			name := strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			ok := false
			switch parent := raw.(type) {
			case object:
				raw, ok = parent[name]
			case []any:
				index, err := strconv.Atoi(name)
				if err == nil && strconv.Itoa(index) == name && index >= 0 && index < len(parent) {
					raw, ok = parent[index], true
				}
			}
			if !ok {
				return nil, errors.New("a local reference is missing")
			}
		}
	}
	return nil, errors.New("shorten the reference chain or remove cycles")
}

func (s *apiSource) shape(raw any, depth int) (RouteSchema, error) {
	var result RouteSchema
	s.nodes++
	if depth > maxRouteDepth || s.nodes > maxRouteNodes {
		return result, errors.New("reduce the schema to eight levels and 256 nodes per operation")
	}
	doc, err := s.resolve(raw)
	if err != nil {
		return result, err
	}
	safe := object{}
	for _, k := range slices.Sorted(maps.Keys(doc)) {
		v := doc[k]
		switch k {
		case "title", "description", "example", "examples", "externalDocs", "deprecated", "xml", "$comment":
		case "default":
			s.note("Source defaults are omitted. Supply optional values explicitly.")
		case "type", "format", "pattern", "nullable", "enum", "minLength", "maxLength", "minimum", "maximum", "minItems", "maxItems", "required", "additionalProperties":
			if v == nil {
				return result, errors.New("null is not a schema rule")
			}
			switch k {
			case "additionalProperties", "nullable":
				if _, ok := v.(bool); !ok {
					return result, errors.New("use true or false for boolean schema rules")
				}
			case "type", "format", "pattern":
				if kinds, ok := v.([]any); ok && k == "type" {
					version, _ := s.root["openapi"].(string)
					if !strings.HasPrefix(version, "3.1.") || len(kinds) != 2 || doc["nullable"] != nil || (kinds[0] == "null") == (kinds[1] == "null") {
						return result, errors.New("use one type, optionally paired with null in OpenAPI 3.1")
					}
					v = kinds[0]
					if v == "null" {
						v = kinds[1]
					}
					safe["nullable"] = true
				}
				if value, ok := v.(string); !ok || value == "" || len(value) > 128 {
					return result, errors.New("use short supported schema types, formats and patterns")
				}
			case "minLength", "maxLength", "minimum", "maximum", "minItems", "maxItems":
				if _, ok := v.(float64); !ok {
					return result, errors.New("use numeric schema bounds")
				}
			case "enum", "required":
				values, ok := v.([]any)
				if !ok || len(values) == 0 || len(values) > 64 {
					return result, errors.New("use a short list of public names or choices")
				}
				for _, item := range values {
					if value, ok := item.(string); !ok || len(value) > 80 {
						return result, errors.New("only short text choices and field names are supported")
					}
				}
			}
			safe[k] = v
		case "properties":
			props, ok := v.(object)
			if !ok || len(props) > 64 {
				return result, errors.New("use up to 64 fields per object")
			}
			if len(props) > 0 {
				result.Properties = map[string]RouteSchema{}
			}
			if _, explicit := doc["type"]; !explicit {
				safe["type"] = "object"
			}
			for _, name := range slices.Sorted(maps.Keys(props)) {
				if !safeRouteKey(name) {
					return result, errors.New("omit private or unsupported field names")
				}
				child, err := s.shape(props[name], depth+1)
				if err != nil {
					return result, fmt.Errorf("property %s: %w", name, err)
				}
				result.Properties[name] = child
			}
		case "items":
			item, err := s.shape(v, depth+1)
			if err != nil {
				return result, err
			}
			result.Items = &item
		case "readOnly", "writeOnly", "exclusiveMinimum", "exclusiveMaximum", "uniqueItems":
			if v != false {
				return result, errors.New("read-only, write-only, exclusive limits and unique items require manual migration")
			}
		default:
			if !strings.HasPrefix(k, "x-") {
				return result, errors.New("use a plain JSON schema without composition or custom rules")
			}
		}
	}
	data, err := json.Marshal(safe)
	if err != nil || json.Unmarshal(data, &result) != nil {
		return result, errors.New("use a single schema type with compatible validation rules")
	}
	return result, nil
}

func (s *apiSource) payload(raw any, request bool) (string, *RouteSchema, error) {
	if raw == nil && !request {
		return "", nil, nil
	}
	media, ok := raw.(object)
	if ok && !request && len(media) == 0 {
		return "", nil, nil
	}
	if !ok || len(media) != 1 {
		return "", nil, errors.New("choose one JSON media type")
	}
	for typ, v := range media {
		if typ != "application/json" && (request || typ != "application/problem+json") {
			return "", nil, errors.New("use application/json or an application/problem+json error response")
		}
		contents, ok := v.(object)
		if !ok || contents["schema"] == nil || contents["encoding"] != nil {
			return "", nil, errors.New("each JSON body needs a schema without custom encoding")
		}
		shape, err := s.shape(contents["schema"], 1)
		if err != nil {
			return "", nil, err
		}
		return typ, &shape, nil
	}
	return "", nil, errors.New("missing JSON content")
}

func flag(item object, key string) (bool, error) {
	raw, present := item[key]
	if !present {
		return false, nil
	}
	value, ok := raw.(bool)
	if !ok {
		return false, errors.New("required must be true or false")
	}
	return value, nil
}

func (s *apiSource) parameters(item, op object, c *RouteContract) error {
	// A method can override a parameter inherited from its path. Reject
	// duplicates at the same level, including mixed-case header names.
	indices := map[string]int{}
	var merged []object
	for _, holder := range []object{item, op} {
		raw, exists := holder["parameters"]
		if !exists {
			continue
		}
		values, ok := raw.([]any)
		if !ok || len(values) > maxRouteParameters {
			return errors.New("use up to 24 parameters")
		}
		local := map[string]bool{}
		for _, v := range values {
			param, err := s.resolve(v)
			if err != nil {
				return err
			}
			name, _ := param["name"].(string)
			in, _ := param["in"].(string)
			if in == "header" {
				name = http.CanonicalHeaderKey(name)
			}
			key := in + "." + name
			if local[key] {
				return errors.New("duplicate parameter")
			}
			local[key] = true
			if i, found := indices[key]; found {
				merged[i] = param
			} else {
				indices[key] = len(merged)
				merged = append(merged, param)
			}
		}
	}
	for _, raw := range merged {
		name, _ := raw["name"].(string)
		in, _ := raw["in"].(string)
		required, err := flag(raw, "required")
		if err != nil {
			return err
		}
		if raw["content"] != nil || raw["allowReserved"] != nil && raw["allowReserved"] != false || raw["allowEmptyValue"] != nil && raw["allowEmptyValue"] != false {
			return errors.New("use plain parameters without custom encoding")
		}
		style := "simple"
		if in == "query" {
			style = "form"
		}
		if value, ok := raw["style"]; ok && value != style {
			return errors.New("use simple path and header parameters and form query parameters")
		}
		schema, err := s.shape(raw["schema"], 1)
		if err != nil {
			return err
		}
		if val, ok := raw["explode"]; ok && val != true && val != false || ok && schema.Type == "array" && val != true {
			return errors.New("use repeated query parameters for lists")
		}
		if in == "header" && strings.EqualFold(name, "Idempotency-Key") {
			if !required || schema.Type != "string" || schema.Pattern != "" && schema.Pattern != `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$` {
				return errors.New("use Hatch’s required Idempotency-Key for writes")
			}
			schema.Pattern = ""
			if !reflect.DeepEqual(schema, RouteSchema{Type: "string"}) {
				return errors.New("custom Idempotency-Key constraints require manual migration")
			}
			c.RequiresKey = true
			s.note("Idempotency-Key requires shared or Kubernetes mode.")
			continue
		}
		c.Parameters = append(c.Parameters, RouteParameter{Name: name, In: in, Required: required, Schema: schema})
	}
	return nil
}

func (s *apiSource) responses(operation object, c *RouteContract) error {
	raw, err := s.resolve(operation["responses"])
	if err != nil {
		return errors.New("declare at least one successful response")
	}
	for _, code := range slices.Sorted(maps.Keys(raw)) {
		if strings.HasPrefix(code, "x-") {
			continue
		}
		if !routeStatus.MatchString(code) || len(c.Responses) >= maxRouteResponses {
			return errors.New("use up to 16 distinct 2xx, 4xx, 5xx or default responses")
		}
		item, err := s.resolve(raw[code])
		if err != nil {
			return err
		}
		if item["links"] != nil {
			return errors.New("response links require manual migration")
		}
		if value, specified := item["content"]; specified && value == nil {
			return errors.New("omit content for an empty response")
		}
		typ, schema, err := s.payload(item["content"], false)
		if err != nil {
			return fmt.Errorf("HTTP %s: %w", code, err)
		}
		res := RouteResponse{Status: code, Media: typ, Schema: schema}
		if v, present := item["headers"]; present {
			headers, ok := v.(object)
			if !ok || len(headers) > 16 {
				return errors.New("use a short set of response headers")
			}
			for _, key := range slices.Sorted(maps.Keys(headers)) {
				if slices.Contains([]string{"x-request-id", "hatch-submission-id", "idempotency-replayed", "hatch-event", "hatch-contract"}, strings.ToLower(key)) {
					s.note("Hatch sets its own request, delivery and replay headers.")
					continue
				}
				h, err := s.resolve(headers[key])
				if err != nil {
					return err
				}
				if h["content"] != nil || h["style"] != nil && h["style"] != "simple" {
					return errors.New("use simple response headers")
				}
				required, err := flag(h, "required")
				if err != nil {
					return err
				}
				value, err := s.shape(h["schema"], 1)
				if err != nil {
					return err
				}
				if res.Headers == nil {
					res.Headers = map[string]RouteBody{}
				}
				res.Headers[key] = RouteBody{Required: required, Schema: value}
			}
		}
		if c.Status == 0 && strings.HasPrefix(code, "2") {
			c.Status, _ = strconv.Atoi(code)
		}
		c.Responses = append(c.Responses, res)
	}
	return nil
}

func generatedOperationID(method, path string) string {
	var result strings.Builder
	result.WriteString(method)
	for _, part := range strings.FieldsFunc(path, func(r rune) bool {
		letter := 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
		digit := '0' <= r && r <= '9'
		return !letter && !digit
	}) {
		result.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return result.String()
}

var operationName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(?:[.-][A-Za-z0-9_]+)*$`)

// Keep the client's operationId exactly. Use a separate, safe Go symbol and
// file name for common dotted or hyphenated IDs such as inventory.find-lot.
func routeOperationName(id string) string {
	if len(id) > 100 || !operationName.MatchString(id) {
		return ""
	}
	if strings.ContainsAny(id, ".-") {
		return generatedOperationID("route", id)
	}
	return id
}

func routeImportPath(path string) error {
	if len(path) > 240 || strings.HasPrefix(path, "/info/") || slices.Contains([]string{"/healthz", "/readyz", "/info"}, path) {
		return errors.New("use an application path up to 240 characters outside Hatch’s info and probe routes")
	}
	if _, err := pathParams(path); err != nil {
		return errors.New("use whole path segments and named placeholders like {tenant}")
	}
	return nil
}

func (s *apiSource) endpoint(method, path string, item object) (*Endpoint, error) {
	if err := routeImportPath(path); err != nil {
		return nil, err
	}
	if !slices.Contains(HTTPMethods, method) {
		return nil, errors.New("use GET, POST, PUT, PATCH or DELETE")
	}
	operation, err := s.resolve(item[method])
	if err != nil {
		return nil, err
	}
	if operation["callbacks"] != nil {
		return nil, errors.New("callbacks require manual migration")
	}
	if s.root["servers"] != nil || item["servers"] != nil || operation["servers"] != nil {
		s.note("Use the new service address. Server URLs and their path prefixes are omitted.")
	}
	if s.root["webhooks"] != nil {
		s.note("Only paths are imported. OpenAPI webhooks need separate handlers.")
	}
	if operation["x-hatch-publish"] != nil {
		s.note("The original publication is not copied. Choose a destination explicitly to accept messages.")
	}
	if operation["security"] != nil || s.root["security"] != nil {
		s.note("Use Hatch bearer access. Original authorization rules need a separate review.")
	}
	id, valid := operation["operationId"].(string)
	if _, has := operation["operationId"]; has && (!valid || id == "") {
		return nil, errors.New("use a nonempty string for operationId")
	}
	if id == "" {
		id = generatedOperationID(method, path)
	}
	name := routeOperationName(id)
	if ValidateIdentifier(name) != nil || slices.Contains([]string{"APIError", "InternalServerError", "BadRequestError", "UnauthorizedError", "Errors"}, strings.ToUpper(name[:1])+name[1:]) {
		return nil, errors.New("use a short operationId starting with a letter, optionally separated by dots, underscores or hyphens, and avoid APIWeaver handler names")
	}
	c := &RouteContract{}
	if err = s.parameters(item, operation, c); err != nil {
		return nil, err
	}
	if body, present := operation["requestBody"]; present {
		doc, err := s.resolve(body)
		if err != nil {
			return nil, err
		}
		required, err := flag(doc, "required")
		if err != nil {
			return nil, err
		}
		_, schema, err := s.payload(doc["content"], true)
		if err != nil {
			return nil, err
		}
		c.Body = &RouteBody{Required: required, Schema: *schema}
	}
	if err = s.responses(operation, c); err != nil {
		return nil, err
	}
	e := &Endpoint{Name: name, Method: method, Path: path, OperationID: id, Contract: c}
	if err = c.validate(*e); err != nil {
		return nil, err
	}
	return e, nil
}

// ReadAPIRoutes returns a bounded inventory and one reason for each rejected
// operation. A caller must explicitly select a subset if any route is skipped.
func ReadAPIRoutes(data []byte) ([]APIImportRoute, error) {
	root, err := importObject(data)
	if err != nil {
		return nil, err
	}
	v, _ := root["openapi"].(string)
	if !strings.HasPrefix(v, "3.0.") && !strings.HasPrefix(v, "3.1.") {
		return nil, errors.New("use OpenAPI 3.0 or 3.1")
	}
	source := apiSource{root: root}
	paths, err := source.resolve(root["paths"])
	if err != nil {
		return nil, err
	}
	var routes []APIImportRoute
	expanded := 0
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if !strings.HasPrefix(path, "/") {
			continue
		}
		if len(routes) >= 100 {
			return nil, errors.New("choose a document with at most 100 operations")
		}
		item, err := source.resolve(paths[path])
		if err != nil {
			routes = append(routes, APIImportRoute{Method: "?", Path: safeImportPath(path), Reason: err.Error()})
			continue
		}
		for _, method := range []string{"get", "post", "put", "patch", "delete", "options", "head", "trace"} {
			if _, exists := item[method]; !exists {
				continue
			}
			if len(routes) >= 100 {
				return nil, errors.New("choose a document with at most 100 operations")
			}
			source.notes = nil
			source.nodes = 0
			option := APIImportRoute{Method: method, Path: safeImportPath(path)}
			endpoint, err := source.endpoint(method, path, item)
			if err != nil {
				option.Reason = err.Error()
			} else {
				payload, err := json.Marshal(endpoint)
				if err != nil {
					return nil, errors.New("could not encode an operation")
				}
				expanded += len(payload)
				if expanded > 2<<20 {
					return nil, errors.New("split the document to keep expanded operation rules under 2 MiB")
				}
				option.Endpoint = endpoint
				option.Notes = source.notes
			}
			routes = append(routes, option)
		}
	}
	if len(routes) == 0 {
		return nil, errors.New("no operations found under paths")
	}
	return routes, nil
}

func safeImportPath(path string) string {
	if _, err := pathParams(path); err != nil || len(path) > 240 {
		return "(invalid path)"
	}
	return path
}

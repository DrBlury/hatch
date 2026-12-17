package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/getkin/kin-openapi/openapi3"
)

const collectionSchema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

type object = map[string]any

// Generate requests from the checked routes. Never copy a server URL, an
// authorization value, scripts, cookies or arbitrary example headers.
func collection(p scaffold.Project, spec *openapi3.T, routes []scaffold.HTTPRoute) ([]byte, error) {
	vars := map[string]string{"base_url": "http://" + scaffold.LoopbackAddress(p.Setting("bind"), p.Port("api"))}
	items := make([]json.RawMessage, 0, len(routes))
	total := 0
	examples, err := p.RouteExamples()
	if err != nil {
		return nil, err
	}
	if err = scaffold.CheckOperationTargets(routes, examples...); err != nil {
		return nil, err
	}
	imported := map[string]scaffold.RequestExample{}
	for _, example := range examples {
		imported[example.Operation] = example
	}
	for _, r := range routes {
		suffix := ""
		journal := p.Scenario != "" && r.OperationID == "submitCommand"
		if p.Distributed() && !journal {
			// The admission scope is the service. Distinct operations cannot
			// share the journal example's single key, even on different paths.
			digest := sha256.Sum256([]byte(r.Method + " " + r.Path))
			suffix = "_" + hex.EncodeToString(digest[:8])
			if len(r.OperationID) <= 80 && fieldName.MatchString(r.OperationID) {
				suffix = "_" + r.OperationID
			}
		}
		item, err := postmanItem(spec.Paths.Value(r.Path), r, vars, suffix, imported[r.OperationID])
		if err != nil {
			return nil, err
		}
		total += len(item)
		if total > maxFile {
			return nil, errors.New("generated Postman collection exceeds 4 MiB")
		}
		items = append(items, item)
	}
	variables := make([]object, 0, len(vars))
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		variables = append(variables, object{"key": key, "value": vars[key], "type": "string"})
	}
	return json.MarshalIndent(object{
		"info": object{"name": p.ProjectName, "schema": collectionSchema},
		"item": items, "variable": variables,
	}, "", "  ")
}

var (
	pathField = regexp.MustCompile(`\{([A-Za-z0-9._-]+)\}`)
	fieldName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

func postmanItem(path *openapi3.PathItem, route scaffold.HTTPRoute, vars map[string]string, suffix string, example scaffold.RequestExample) ([]byte, error) {
	op := path.GetOperation(route.Method)
	// Never allow an authored path to interpolate a Postman environment key.
	if !strings.HasPrefix(route.Path, "/") || strings.ContainsAny(pathField.ReplaceAllString(route.Path, ""), "{}\r\n\\") {
		return nil, errors.New("unsupported path template for Postman")
	}
	var headers []object
	var address string
	if example.Operation != "" {
		// Use only the validated synthetic path, repeated query values and public
		// business headers. Never replay a credential or a pasted header example.
		address = example.Path
		for _, name := range slices.Sorted(maps.Keys(example.Headers)) {
			headers = append(headers, object{"key": name, "value": example.Headers[name]})
		}
		if op.Parameters.GetByInAndName("header", "Idempotency-Key") != nil {
			key := "idempotency_key" + suffix
			vars[key] = "sample-1" + suffix
			headers = append(headers, object{"key": "Idempotency-Key", "value": "{{" + key + "}}"})
		}
	} else {
		var query string
		headers, query = requiredFields(path, op, vars, suffix)
		address = pathField.ReplaceAllStringFunc(route.Path, func(value string) string {
			key := "path_" + value[1:len(value)-1]
			vars[key] = "sample"
			return "{{" + key + "}}"
		}) + query
	}
	req := object{"method": route.Method, "url": "{{base_url}}" + address, "auth": object{"type": "noauth"}}
	if route.Auth == "bearer" {
		req["auth"] = object{"type": "bearer", "bearer": []object{{"key": "token", "value": "{{HATCH_API_TOKEN}}", "type": "string"}}}
	}
	if body := op.RequestBody; body != nil && body.Value != nil {
		if media := body.Value.Content["application/json"]; media != nil {
			raw := []byte(example.Body)
			if len(raw) == 0 {
				var err error
				raw, err = jsonExample(media)
				if err != nil {
					return nil, err
				}
			}
			headers = append(headers, object{"key": "Content-Type", "value": "application/json"})
			req["body"] = object{"mode": "raw", "raw": string(raw), "options": object{"raw": object{"language": "json"}}}
		}
	}
	if len(headers) > 0 {
		req["header"] = headers
	}
	return json.Marshal(object{"name": route.Method + " " + route.Path, "request": req})
}

func requiredFields(path *openapi3.PathItem, op *openapi3.Operation, vars map[string]string, suffix string) ([]object, string) {
	params := map[string]*openapi3.Parameter{}
	for _, ref := range slices.Concat(path.Parameters, op.Parameters) {
		if ref != nil && ref.Value != nil {
			p := ref.Value
			params[p.In+"."+p.Name] = p
		}
	}
	var headers []object
	var query []string
	for _, key := range slices.Sorted(maps.Keys(params)) {
		p := params[key]
		if !p.Required || !fieldName.MatchString(p.Name) {
			continue
		}
		switch p.In {
		case "header":
			name := "header_" + p.Name
			value := ""
			if strings.EqualFold(p.Name, "Idempotency-Key") {
				name, value = "idempotency_key"+suffix, "sample-1"+suffix
			}
			vars[name] = value
			headers = append(headers, object{"key": p.Name, "value": "{{" + name + "}}"})
		case "query":
			name := "query_" + p.Name
			vars[name] = ""
			query = append(query, p.Name+"={{"+name+"}}")
		}
	}
	if len(query) > 0 {
		return headers, "?" + strings.Join(query, "&")
	}
	return headers, ""
}

func jsonExample(media *openapi3.MediaType) ([]byte, error) {
	sample := media.Example
	if ref := media.Schema; sample == nil && ref != nil && ref.Value != nil {
		sample = ref.Value.Example
		if sample == nil {
			// A top-level example is optional. Inline schemas like the KV API
			// often document only individual property examples.
			// Several fields can refer to the same large example. Bound
			// expansion before marshaling the aggregate JSON object.
			props := map[string]json.RawMessage{}
			total := 0
			for name, prop := range ref.Value.Properties {
				if prop == nil || prop.Value == nil || prop.Value.Example == nil {
					continue
				}
				raw, err := json.Marshal(prop.Value.Example)
				if err != nil {
					return nil, err
				}
				total += len(name) + len(raw)
				if total > maxFile {
					return nil, errors.New("expanded request example exceeds 4 MiB")
				}
				props[name] = raw
			}
			sample = props
		}
	}
	if sample == nil {
		sample = object{}
	}
	raw, err := json.Marshal(sample)
	if bytes.Contains(raw, []byte("{{")) {
		// Literal braces in example values must stay literal when imported.
		raw = bytes.ReplaceAll(raw, []byte("{{"), []byte(`\u007b\u007b`))
	}
	return raw, err
}

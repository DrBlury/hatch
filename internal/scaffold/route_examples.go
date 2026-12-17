package scaffold

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OperationRequest creates a fresh synthetic client request with the right
// parameter locations. Never substitute values taken from a source document.
func (p Project) OperationRequest(id string) (RequestExample, error) {
	return p.OperationWithParams(id, nil, nil)
}

// OperationWithParams accepts only declared parameters. Unknown keys never
// become arbitrary headers, URL controls or destination credentials.
func (p Project) OperationWithParams(id string, set, omit []string) (RequestExample, error) {
	for _, e := range p.Endpoints {
		if e.Contract == nil || e.OperationID != id {
			continue
		}
		if err := e.Contract.validate(e); err != nil {
			return RequestExample{}, err
		}
		values, err := e.Contract.requestOverrides(set, omit)
		if err != nil {
			return RequestExample{}, err
		}
		return e.routeRequest(values)
	}
	return RequestExample{}, errors.New("choose an imported operation ID from hatch api routes")
}

func publicParamKey(key string) string {
	loc, name, ok := strings.Cut(key, ".")
	if ok && loc == "header" {
		return loc + "." + http.CanonicalHeaderKey(name)
	}
	return key
}

func (c RouteContract) requestOverrides(set, omit []string) (map[string][]string, error) {
	values := map[string][]string{}
	declared := map[string]RouteParameter{}
	for _, p := range c.Parameters {
		declared[publicParamKey(p.In+"."+p.Name)] = p
	}
	for _, raw := range set {
		key, value, ok := strings.Cut(raw, "=")
		key = publicParamKey(key)
		p, exists := declared[key]
		if !ok || !exists {
			return nil, errors.New("use a declared --param path.NAME=VALUE, query.NAME=VALUE or header.NAME=VALUE")
		}
		if len(values[key]) > 0 && p.Schema.Type != "array" {
			return nil, errors.New("only list-valued query parameters may repeat")
		}
		if value == "" || len(value) > 8192 || !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, errors.New("use a nonempty parameter up to 8192 bytes without control characters")
		}
		if p.In == "header" && (value != strings.TrimSpace(value) || strings.IndexFunc(value, func(r rune) bool { return r > 126 }) >= 0) {
			return nil, errors.New("use printable business headers without outer whitespace")
		}
		values[key] = append(values[key], value)
	}
	for _, raw := range omit {
		key := publicParamKey(raw)
		if _, exists := values[key]; exists {
			return nil, errors.New("choose --param or --omit once per input")
		}
		if key == "body" {
			if c.Body == nil || c.Body.Required {
				return nil, errors.New("only an optional JSON body may be omitted")
			}
		} else if p, exists := declared[key]; !exists || p.Required {
			return nil, errors.New("omit only an optional query.NAME, header.NAME or body")
		}
		values[key] = nil
	}
	return values, nil
}

func (e Endpoint) routeExample() (RequestExample, error) { return e.routeRequest(nil) }

func (e Endpoint) routeRequest(values map[string][]string) (RequestExample, error) {
	r := RequestExample{Operation: e.OperationID, Method: strings.ToUpper(e.Method), Path: e.Path, Status: e.Contract.Status, Publishes: e.Publish != ""}
	q := url.Values{}
	for _, p := range e.Contract.Parameters {
		sample, err := p.Schema.example()
		if err != nil {
			return r, err
		}
		if custom, ok := values[publicParamKey(p.In+"."+p.Name)]; ok {
			if len(custom) == 0 {
				continue
			}
			if p.Schema.Type == "array" {
				for _, v := range custom {
					q.Add(p.Name, v)
				}
				continue
			}
			sample = custom[0]
		}
		v := fmt.Sprint(sample)
		switch p.In {
		case "path":
			if v == "" || v == "." || v == ".." || strings.ContainsAny(v, "/\\") {
				return r, errors.New("a path parameter needs a nonempty value without slashes or dot segments")
			}
			r.Path = strings.ReplaceAll(r.Path, "{"+p.Name+"}", url.PathEscape(v))
		case "query":
			if items, ok := sample.([]any); ok {
				if p.Required && len(items) == 0 {
					return r, errors.New("a required query list needs room for at least one item")
				}
				for _, item := range items {
					if fmt.Sprint(item) == "" {
						return r, errors.New("a query list needs room for nonempty values")
					}
					q.Add(p.Name, fmt.Sprint(item))
				}
			} else if v != "" {
				q.Set(p.Name, v)
			} else if p.Required {
				return r, errors.New("a required query parameter needs room for a value")
			}
		case "header":
			if v == "" {
				if p.Required {
					return r, errors.New("a required header needs room for a value")
				}
				continue
			}
			if r.Headers == nil {
				r.Headers = map[string]string{}
			}
			r.Headers[http.CanonicalHeaderKey(p.Name)] = v
		}
	}
	if len(q) > 0 {
		r.Path += "?" + q.Encode()
	}
	if len(r.Path) > 8192 {
		return r, errors.New("reduce parameter lengths to keep the URL under 8192 bytes")
	}
	if _, omitted := values["body"]; e.Contract.Body != nil && !omitted {
		value, err := e.Contract.Body.Schema.example()
		if err != nil {
			return r, err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return r, err
		}
		r.Body = string(data)
	}
	return r, nil
}

// CheckOperationTargets prevents a parameterized example from invoking a
// different, more specific handler (e.g. /orders/{id} and /orders/rebuild).
// Use the same routing rules as the service, including hand-written paths.
func CheckOperationTargets(routes []HTTPRoute, examples ...RequestExample) error {
	if len(examples) == 0 {
		return nil
	}
	mux := http.NewServeMux()
	ids := map[string]string{}
	for _, route := range routes {
		pattern := route.Method + " " + route.Path
		if err := checkRoute(mux, pattern); err != nil {
			return err
		}
		ids[pattern] = route.OperationID
	}
	for _, example := range examples {
		req, err := http.NewRequest(example.Method, example.Path, nil)
		if err != nil {
			return errors.New("invalid imported request URL")
		}
		_, pattern := mux.Handler(req)
		if pattern == "" || ids[pattern] != example.Operation {
			return fmt.Errorf("the chosen path values do not reach operation %s. Check for a more specific route or choose different parameters", example.Operation)
		}
	}
	return nil
}

// RouteExamples feeds generated contract tests. Method and path are checked
// again against the generated API before any example can reach a console.
func (p Project) RouteExamples() ([]RequestExample, error) {
	var samples []RequestExample
	for _, e := range p.Endpoints {
		if e.Contract == nil {
			continue
		}
		sample, err := e.routeExample()
		if err != nil {
			return nil, err
		}
		samples = append(samples, sample)
	}
	return samples, nil
}

package scaffold

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// RouteContract is the public subset of an imported OpenAPI operation. It is
// independent of the source file. In particular it cannot carry credentials,
// servers, examples, defaults, extension data or executable expressions.
type RouteContract struct {
	Parameters  []RouteParameter `yaml:"parameters,omitempty" json:"parameters,omitempty"`
	Body        *RouteBody       `yaml:"body,omitempty" json:"body,omitempty"`
	Responses   []RouteResponse  `yaml:"responses" json:"responses"`
	Status      int              `yaml:"status" json:"status"`
	RequiresKey bool             `yaml:"requires_key,omitempty" json:"requires_key,omitempty"`
}

type RouteParameter struct {
	Name     string      `yaml:"name" json:"name"`
	In       string      `yaml:"in" json:"in"`
	Required bool        `yaml:"required,omitempty" json:"required,omitempty"`
	Schema   RouteSchema `yaml:"schema" json:"schema"`
}

type RouteBody struct {
	Required bool        `yaml:"required,omitempty" json:"required,omitempty"`
	Schema   RouteSchema `yaml:"schema" json:"schema"`
}

type RouteResponse struct {
	Status  string               `yaml:"status" json:"status"`
	Media   string               `yaml:"media,omitempty" json:"media,omitempty"`
	Schema  *RouteSchema         `yaml:"schema,omitempty" json:"schema,omitempty"`
	Headers map[string]RouteBody `yaml:"headers,omitempty" json:"headers,omitempty"`
}

// The common JSON subset of OpenAPI 3.0 and 3.1. Preserve the source's
// additionalProperties policy even for objects that declare named fields.
type RouteSchema struct {
	Type                 string                 `yaml:"type" json:"type"`
	Format               string                 `yaml:"format,omitempty" json:"format,omitempty"`
	Pattern              string                 `yaml:"pattern,omitempty" json:"pattern,omitempty"`
	Nullable             bool                   `yaml:"nullable,omitempty" json:"nullable,omitempty"`
	Enum                 []string               `yaml:"enum,omitempty" json:"enum,omitempty"`
	MinLength            *int64                 `yaml:"minLength,omitempty" json:"minLength,omitempty"`
	MaxLength            *int64                 `yaml:"maxLength,omitempty" json:"maxLength,omitempty"`
	Minimum              *float64               `yaml:"minimum,omitempty" json:"minimum,omitempty"`
	Maximum              *float64               `yaml:"maximum,omitempty" json:"maximum,omitempty"`
	MinItems             *int64                 `yaml:"minItems,omitempty" json:"minItems,omitempty"`
	MaxItems             *int64                 `yaml:"maxItems,omitempty" json:"maxItems,omitempty"`
	Items                *RouteSchema           `yaml:"items,omitempty" json:"items,omitempty"`
	Required             []string               `yaml:"required,omitempty" json:"required,omitempty"`
	Properties           map[string]RouteSchema `yaml:"properties,omitempty" json:"properties,omitempty"`
	AdditionalProperties *bool                  `yaml:"additionalProperties,omitempty" json:"additionalProperties,omitempty"`
}

const (
	maxRouteParameters = 24
	maxRouteResponses  = 16
	maxRouteDepth      = 8
	maxRouteNodes      = 256
	maxRouteBytes      = 56 << 10
)

var (
	routeKey     = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9._-]{0,79}$`)
	routeHeader  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,62}$`)
	routePrivate = regexp.MustCompile(`(?i)password|passwd|secret|credential|(?:api|access|private)[_-]?key|token|authorization|cookie|signature|^x-auth|^bearer(?: |$)|^(?:basic|digest) |^(?:gh[pousr]_|github_pat_|sk-(?:live|test)-|xox[baprs]-)|^eyJ[a-z0-9_-]+\.`)
	routeStatus  = regexp.MustCompile(`^(?:[245][0-9]{2}|default)$`)
)

func safeRouteKey(s string) bool {
	return routeKey.MatchString(s) && !routePrivate.MatchString(s) && !slices.Contains([]string{"constructor", "prototype", "__proto__"}, s)
}

// Whitelist business headers. Framing, credentials, proxy controls, CORS,
// identity and the service's own status headers always belong to middleware.
func businessHeader(name string, response bool) bool {
	if !routeHeader.MatchString(name) || !safeRouteKey(name) {
		return false
	}
	key := strings.ToLower(name)
	if response && slices.Contains([]string{"etag", "location", "retry-after"}, key) {
		return true
	}
	if !response && slices.Contains([]string{"if-match", "if-none-match", "accept-language", "prefer"}, key) {
		return true
	}
	for _, prefix := range []string{"x-forwarded", "x-original", "x-real-ip", "x-http-method", "x-request-id", "x-hatch", "x-protoflow", "x-proxy", "x-redirect", "x-rewrite", "x-client-cert", "x-csrf", "x-xsrf"} {
		if strings.HasPrefix(key, prefix) {
			return false
		}
	}
	return strings.HasPrefix(key, "x-") && len(key) > 2
}

func (s RouteSchema) scalar() bool {
	return s.Type == "boolean" || s.Type == "integer" || s.Type == "number" || s.Type == "string"
}

func (s RouteSchema) example() (any, error) {
	remaining := maxRouteNodes
	return s.sample(1, &remaining)
}

// The same bounds apply to a hand-edited recipe, the CLI and the server.
// Bound the expanded synthetic example before multiplying array lengths.
func (s RouteSchema) sample(depth int, remaining *int) (any, error) {
	if depth > maxRouteDepth || *remaining < 1 {
		return nil, errors.New("use a smaller schema tree with at most eight levels and 256 nodes per operation")
	}
	*remaining--
	if s.Type != "string" && (s.Pattern != "" || s.MinLength != nil || s.MaxLength != nil || s.Enum != nil) ||
		s.Type != "integer" && s.Type != "number" && (s.Minimum != nil || s.Maximum != nil) ||
		s.Type != "array" && (s.MinItems != nil || s.MaxItems != nil || s.Items != nil) ||
		s.Type != "object" && (s.Properties != nil || s.Required != nil || s.AdditionalProperties != nil) {
		return nil, errors.New("schema keywords must match the declared type")
	}
	switch s.Type {
	case "array":
		if s.Format != "" || s.Items == nil {
			return nil, errors.New("a list needs a supported item schema")
		}
		n, err := routeSize(s.MinItems, s.MaxItems, 64, 1)
		if err != nil {
			return nil, err
		}
		item, err := s.Items.sample(depth+1, remaining)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(item)
		if err != nil || n*(len(data)+1) > maxRouteBytes {
			return nil, errors.New("reduce array bounds to keep the generated example under 56 KiB")
		}
		result := make([]any, n)
		for i := range result {
			result[i] = item
		}
		return result, nil
	case "object":
		if s.Format != "" || len(s.Properties) > 64 || len(s.Required) > len(s.Properties) {
			return nil, errors.New("an object supports up to 64 named properties")
		}
		used := map[string]bool{}
		for _, name := range s.Required {
			if _, ok := s.Properties[name]; !ok || used[name] {
				return nil, errors.New("required fields must be distinct and declared in properties")
			}
			used[name] = true
		}
		sample := object{}
		bytes := 2
		for _, key := range slices.Sorted(maps.Keys(s.Properties)) {
			prop := s.Properties[key]
			if !safeRouteKey(key) {
				return nil, errors.New("use public field names without credentials or special characters")
			}
			v, err := prop.sample(depth+1, remaining)
			if err != nil {
				return nil, fmt.Errorf("property %s: %w", key, err)
			}
			b, err := json.Marshal(v)
			bytes += len(b) + len(key) + 4
			if err != nil || bytes > maxRouteBytes {
				return nil, errors.New("reduce the generated object example to 56 KiB")
			}
			sample[key] = v
		}
		return sample, nil
	case "integer", "number":
		if s.Type == "integer" && !slices.Contains([]string{"", "int32", "int64"}, s.Format) ||
			s.Type == "number" && !slices.Contains([]string{"", "float", "double"}, s.Format) {
			return nil, errors.New("unsupported number format")
		}
		n := 1.0
		for _, v := range []*float64{s.Minimum, s.Maximum} {
			if v != nil && (math.IsInf(*v, 0) || math.IsNaN(*v) || math.Abs(*v) > 1<<53-1 || s.Type == "integer" && math.Trunc(*v) != *v || s.Format == "int32" && (*v < math.MinInt32 || *v > math.MaxInt32)) {
				return nil, errors.New("use finite bounds in the exact JSON range and declared number format")
			}
		}
		if s.Minimum != nil {
			n = max(n, *s.Minimum)
		}
		if s.Maximum != nil {
			n = min(n, *s.Maximum)
		}
		if s.Minimum != nil && *s.Minimum > n {
			return nil, errors.New("minimum exceeds maximum")
		}
		if s.Type == "integer" {
			return int64(n), nil
		}
		return n, nil
	case "boolean":
		if s.Format != "" {
			return nil, errors.New("unsupported boolean format")
		}
		return true, nil
	case "string":
		n, err := routeSize(s.MinLength, s.MaxLength, 1024, 7)
		if err != nil {
			return nil, err
		}
		if s.Pattern != "" && (s.Pattern != nonBlankPattern || n == 0) {
			return nil, errors.New("only the Hatch nonblank pattern is supported")
		}
		fits := func(v string) bool {
			return (s.MinLength == nil || int64(len(v)) >= *s.MinLength) && (s.MaxLength == nil || int64(len(v)) <= *s.MaxLength)
		}
		if s.Enum != nil {
			if len(s.Enum) == 0 || len(s.Enum) > 32 || s.Format != "" {
				return nil, errors.New("use 1 to 32 short public text choices without a format")
			}
			seen := map[string]bool{}
			for _, v := range s.Enum {
				if seen[v] || !fieldChoice.MatchString(v) || !fits(v) || routePrivate.MatchString(v) {
					return nil, errors.New("text choices must be distinct short public values within the declared limits")
				}
				seen[v] = true
			}
			return s.Enum[0], nil
		}
		if s.Format != "" {
			v := map[string]string{"date": "2026-01-01", "date-time": "2026-01-01T00:00:00Z", "uuid": "123e4567-e89b-42d3-a456-426614174000", "email": "example@example.org", "uri": "urn:example", "uri-reference": "example"}[s.Format]
			if v == "" || !fits(v) {
				return nil, errors.New("unsupported text format or incompatible length bounds")
			}
			return v, nil
		}
		return (strings.Repeat("x", max(0, n-7)) + "example")[:n], nil
	default:
		return nil, errors.New("choose one supported JSON type")
	}
}

func routeSize(minimum, maximum *int64, limit, typical int64) (int, error) {
	lo, hi := int64(0), int64(math.MaxInt32)
	if minimum != nil {
		lo = *minimum
	}
	if maximum != nil {
		hi = *maximum
	}
	if lo < 0 || lo > limit || hi < lo || hi > math.MaxInt32 {
		return 0, fmt.Errorf("use a minimum between 0 and %d and a compatible maximum up to 2147483647", limit)
	}
	return int(max(lo, min(typical, hi))), nil
}

func (c RouteContract) validate(e Endpoint) error {
	if e.Request != "" || e.RequestBody || e.Response != "" {
		return errors.New("imported routes use the body and replies in their contract")
	}
	if len(c.Parameters) > maxRouteParameters || len(c.Responses) == 0 || len(c.Responses) > maxRouteResponses {
		return errors.New("use up to 24 parameters and 1 to 16 responses")
	}
	if e.Method == "get" && (c.Body != nil || c.RequiresKey) {
		return errors.New("GET cannot declare a body or write key")
	}
	params, err := pathParams(e.Path)
	if err != nil {
		return err
	}
	remaining := maxRouteNodes
	seen := map[string]bool{}
	check := func(s RouteSchema) error {
		_, err := s.sample(1, &remaining)
		return err
	}
	for _, p := range c.Parameters {
		name := p.Name
		if !safeRouteKey(name) {
			return errors.New("use public parameter names without credentials")
		}
		switch p.In {
		case "path":
			if !p.Required || !slices.Contains(params, name) {
				return errors.New("path parameters must match a required placeholder")
			}
		case "query":
		case "header":
			if !businessHeader(name, false) {
				return errors.New("use a business X- header, If-Match, If-None-Match, Prefer or Accept-Language")
			}
			name = http.CanonicalHeaderKey(name)
		default:
			return errors.New("use path, query or header parameters")
		}
		key := p.In + "." + name
		if seen[key] {
			return fmt.Errorf("duplicate parameter %s", key)
		}
		seen[key] = true
		repeated := p.In == "query" && p.Schema.Type == "array" && p.Schema.Items != nil && p.Schema.Items.scalar() && !p.Schema.Items.Nullable
		if p.Schema.Nullable || !p.Schema.scalar() && !repeated {
			return errors.New("use scalar parameters or repeated query values")
		}
		if err = check(p.Schema); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	for _, name := range params {
		if !seen["path."+name] {
			return fmt.Errorf("declare the required path parameter %s", name)
		}
	}
	if c.Body != nil {
		if err = check(c.Body.Schema); err != nil {
			return fmt.Errorf("request: %w", err)
		}
	}
	if c.Status < 200 || c.Status >= 300 {
		return errors.New("choose a declared 2xx response")
	}
	seen = map[string]bool{}
	for _, r := range c.Responses {
		if !routeStatus.MatchString(r.Status) || seen[r.Status] {
			return errors.New("use distinct 2xx, 4xx, 5xx or default responses")
		}
		seen[r.Status] = true
		if r.Schema != nil {
			if r.Status == "204" || r.Status == "205" || !slices.Contains([]string{"application/json", "application/problem+json"}, r.Media) {
				return errors.New("use a JSON reply or an empty status")
			}
			if err = check(*r.Schema); err != nil {
				return fmt.Errorf("response %s: %w", r.Status, err)
			}
		} else if r.Media != "" {
			return errors.New("a response media type needs a schema")
		}
		if len(r.Headers) > 12 {
			return errors.New("use up to twelve headers per response")
		}
		names := map[string]bool{}
		for name, h := range r.Headers {
			key := http.CanonicalHeaderKey(name)
			if !businessHeader(name, true) || names[key] || !h.Schema.scalar() || h.Schema.Nullable {
				return errors.New("use distinct public response headers with scalar schemas")
			}
			names[key] = true
			if err = check(h.Schema); err != nil {
				return fmt.Errorf("response header %s: %w", name, err)
			}
		}
	}
	if !seen[strconv.Itoa(c.Status)] {
		return errors.New("the selected success status is missing from responses")
	}
	if _, err := e.routeExample(); err != nil {
		return err
	}
	if e.Publish != "" && !c.CanAccept(e.Method) {
		return errors.New("queue delivery needs a JSON POST, PUT or PATCH with a required object and an empty or matching HTTP 202 response")
	}
	return nil
}

// Only let the user opt into a real enqueue when the original API can
// acknowledge that fact truthfully without inventing fields or remote work.
func (c RouteContract) CanAccept(method string) bool {
	if !slices.Contains([]string{"post", "put", "patch"}, method) || c.Status != 202 || c.Body == nil || !c.Body.Required || c.Body.Schema.Type != "object" || c.Body.Schema.Nullable {
		return false
	}
	for _, r := range c.Responses {
		if r.Status == "202" {
			return len(r.Headers) == 0 && (r.Schema == nil || r.Media == "application/json" && reflect.DeepEqual(*r.Schema, c.Body.Schema))
		}
	}
	return false
}

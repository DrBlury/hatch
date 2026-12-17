package scaffold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

func ValidRouteTopic(s string) bool { return len(s) <= 128 && topic.MatchString(s) }

func (p Project) HasContracts() bool {
	return slices.ContainsFunc(p.Endpoints, func(e Endpoint) bool { return e.Contract != nil })
}

func (p Project) validateContracts() error {
	if !p.HasContracts() {
		return nil
	}
	if !p.WithAPIWeaver || !p.Bearer() {
		return errors.New("imported API routes need --with-api and --auth bearer. Review caller and tenant authorization before deployment")
	}
	count := 0
	for _, e := range p.Endpoints {
		if e.Contract == nil {
			continue
		}
		count++
		if count > 32 {
			return errors.New("choose up to 32 imported operations")
		}
		if e.Publish != "" && !ValidRouteTopic(e.Publish) {
			return errors.New("use a queue topic of up to 128 letters, digits, dots, underscores or hyphens")
		}
		if e.Publish != "" && p.Transport == "channel" && !slices.Contains(p.ConsumerTopics(), e.Publish) {
			return fmt.Errorf("a local queue needs a handler for %s. Add a JSON consumer or choose a shared transport", e.Publish)
		}
		if e.Contract.RequiresKey && !p.Distributed() {
			return errors.New("this API requires Idempotency-Key. Choose a shared or Kubernetes target to retain retry protection")
		}
		if err := routeImportPath(e.Path); err != nil {
			return err
		}
		if !slices.Contains(HTTPMethods, e.Method) || ValidateIdentifier(e.Name) != nil || ValidateIdentifier(routeOperationName(e.OperationID)) != nil {
			return errors.New("give each imported operation a valid method, name and operation ID")
		}
		if err := e.Contract.validate(e); err != nil {
			return fmt.Errorf("%s %s: %w", strings.ToUpper(e.Method), e.Path, err)
		}
		if e.Contract.Body != nil {
			req, err := e.routeExample()
			if err != nil {
				return err
			}
			limit, _ := strconv.Atoi(p.Setting("body-limit"))
			if limit > 0 && len(req.Body) > limit {
				return fmt.Errorf("%s needs at least %d bytes for its generated request. Raise the body-limit or reduce the schema", e.OperationID, len(req.Body))
			}
		}
	}
	return nil
}

func (p Project) checkRouteExamples(f Files) error {
	if !p.HasContracts() {
		return nil
	}
	spec, err := f.OpenAPI(context.Background())
	if err != nil {
		return err
	}
	examples, err := p.RouteExamples()
	if err != nil {
		return err
	}
	return CheckOperationTargets(HTTPRoutes(spec), examples...)
}

func (e Endpoint) HTTPVerb() string { return strings.ToUpper(e.Method) }

func (e Endpoint) RoutePattern() string { return strings.ToUpper(e.Method) + " " + e.Path }

func (e Endpoint) RequestHeaders() []string {
	var names []string
	if e.Contract != nil {
		for _, param := range e.Contract.Parameters {
			if param.In != "header" {
				continue
			}
			name := http.CanonicalHeaderKey(param.Name)
			if name != "If-Match" && name != "If-None-Match" {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func (p Project) ContractHeaders() []string {
	var names []string
	for _, e := range p.Endpoints {
		names = append(names, e.RequestHeaders()...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (p Project) ContractResponseHeaders() []string {
	var names []string
	for _, e := range p.Endpoints {
		if e.Contract == nil {
			continue
		}
		for _, resp := range e.Contract.Responses {
			for name := range resp.Headers {
				header := http.CanonicalHeaderKey(name)
				if header != "Etag" && header != "Location" {
					names = append(names, header)
				}
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (p Project) ExtraResponseHeaders() []string {
	names := p.ContractResponseHeaders()
	if p.Distributed() || p.Scenario != "" {
		return slices.DeleteFunc(names, func(s string) bool { return s == "Retry-After" })
	}
	return names
}

// Contract operations keep request parameters and every supported response
// inline. They have no dependency on the document used at import time.
func (e Endpoint) routeOperation() (object, error) {
	c := e.Contract
	responses := object{}
	op := object{"operationId": e.OperationID, "summary": e.Summary, "tags": []string{e.Tag}, "responses": responses, "x-hatch-status": c.Status}
	if len(c.Parameters) > 0 {
		params := make([]object, 0, len(c.Parameters))
		for _, param := range c.Parameters {
			sample, err := param.Schema.example()
			if err != nil {
				return nil, err
			}
			params = append(params, object{"name": param.Name, "in": param.In, "required": param.Required, "schema": param.Schema, "example": sample})
		}
		op["parameters"] = params
	}
	if c.Body != nil {
		sample, err := c.Body.Schema.example()
		if err != nil {
			return nil, err
		}
		op["requestBody"] = object{"required": c.Body.Required, "content": object{"application/json": object{"schema": c.Body.Schema, "example": sample}}}
	}
	if e.Publish != "" {
		op["x-hatch-publish"] = e.Publish
		op["x-hatch-contract"] = "queue"
		op["description"] = "Queues an envelope with path, query, headers and body. A 202 acknowledges acceptance only."
	} else {
		op["x-hatch-contract"] = "preview"
		op["description"] = "Preview for local clients. Matching inputs and synthetic values fill the selected response. Replace the projection before serving real business requests."
	}
	for _, r := range c.Responses {
		doc := object{"description": "HTTP " + r.Status}
		if r.Schema != nil {
			media := object{"schema": r.Schema}
			if r.Status == strconv.Itoa(c.Status) {
				sample, err := r.Schema.example()
				if err != nil {
					return nil, err
				}
				media["example"] = sample
			}
			doc["content"] = object{r.Media: media}
		}
		headers := object{}
		for name, field := range r.Headers {
			sample, err := field.Schema.example()
			if err != nil {
				return nil, err
			}
			headers[name] = object{"required": field.Required, "schema": field.Schema, "example": sample}
		}
		if strings.HasPrefix(r.Status, "2") {
			key, value := "Hatch-Contract", "preview"
			if e.Publish != "" {
				key, value = "Hatch-Event", "published"
			}
			headers[key] = object{"schema": object{"type": "string", "enum": []string{value}}}
		}
		if len(headers) > 0 {
			doc["headers"] = headers
		}
		responses[r.Status] = doc
	}
	for code, description := range map[string]string{"400": "Request validation failed", "401": "Bearer credential required", "500": "Reply did not match the contract"} {
		if responses[code] == nil {
			responses[code] = object{"description": description}
		}
	}
	if c.Body != nil {
		if responses["413"] == nil {
			responses["413"] = object{"description": "Request exceeds the configured limit"}
		}
		if responses["415"] == nil {
			responses["415"] = object{"description": "Expected application/json"}
		}
	}
	if e.Publish != "" {
		if responses["503"] == nil {
			responses["503"] = object{"description": "Event service unavailable"}
		}
	} else if responses["501"] == nil {
		responses["501"] = object{"description": "Replace the local preview with business logic before deployment"}
	}
	return op, nil
}

func (e Endpoint) renderRoute(f Files, method string) error {
	data, err := templates.ReadFile("templates/imported.go.tmpl")
	if err != nil {
		return err
	}
	var example string
	headers := map[string]string{}
	for _, r := range e.Contract.Responses {
		if r.Status != strconv.Itoa(e.Contract.Status) {
			continue
		}
		if r.Schema != nil {
			sample, err := r.Schema.example()
			if err != nil {
				return err
			}
			raw, err := json.Marshal(sample)
			if err != nil {
				return err
			}
			example = string(raw)
		}
		for name, h := range r.Headers {
			if !h.Required {
				continue
			}
			value, err := h.Schema.example()
			if err != nil {
				return err
			}
			headers[http.CanonicalHeaderKey(name)] = fmt.Sprint(value)
		}
	}
	args := object{"Method": method, "HTTPMethod": strings.ToUpper(e.Method), "Endpoint": e, "Example": example, "Headers": headers}
	return f.render(apiHandlers+"/"+goFile("route_"+routeOperationName(e.OperationID), "endpoint"), data, args)
}

func routeEventBody(c *RouteContract) (eventBody, error) {
	schemas, inputs := object{}, object{}
	for _, loc := range []string{"path", "query", "headers"} {
		props, values := object{}, object{}
		var required []string
		for _, param := range c.Parameters {
			if param.In != strings.TrimSuffix(loc, "s") {
				continue
			}
			key := param.Name
			if param.In == "header" {
				key = http.CanonicalHeaderKey(key)
			}
			sample, err := param.Schema.example()
			if err != nil {
				return eventBody{}, err
			}
			props[key], values[key] = param.Schema, sample
			if param.Required {
				required = append(required, key)
			}
		}
		schemas[loc] = object{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			schemas[loc].(object)["required"] = required
		}
		inputs[loc] = values
	}
	sample, err := c.Body.Schema.example()
	if err != nil {
		return eventBody{}, err
	}
	schemas["body"], inputs["body"] = c.Body.Schema, sample
	return eventBody{schema: payload(schemas, "path", "query", "headers", "body"), example: inputs}, nil
}

// AddRouteHandlers adds one JSON consumer per new topic. Existing subscribers
// keep ownership. Generated names must not collide with previous additions.
func (p *Project) AddRouteHandlers(routes []Endpoint) {
	id := 1
	for _, e := range routes {
		if e.Publish == "" || slices.Contains(p.ConsumerTopics(), e.Publish) {
			continue
		}
		h := Handler{Type: "json", Consume: e.Publish}
		for {
			h.Name = fmt.Sprintf("Receive%d", id)
			id++
			if !slices.ContainsFunc(p.Handlers, func(previous Handler) bool { return previous.Lower() == h.Lower() }) {
				break
			}
		}
		p.Handlers = append(p.Handlers, h)
	}
}

// AddAPIRoutes stages an entire selection. If anything collides or a
// required server setting has local edits, none of the routes are saved.
func AddAPIRoutes(routes []Endpoint) Change {
	return func(original Files) error {
		prior, err := DecodeProject(original[Manifest])
		if err != nil {
			return errors.New("open a Hatch service with a current hatch.yaml")
		}
		before, err := prior.Render()
		if err != nil {
			return err
		}
		p := prior
		p.Endpoints = append(slices.Clone(prior.Endpoints), routes...)
		if p.Transport == "channel" {
			p.Handlers = slices.Clone(prior.Handlers)
			p.AddRouteHandlers(routes)
		}
		after, err := p.Render()
		if err != nil {
			return err
		}
		f := maps.Clone(original)
		delete(f, Manifest) // record the complete selection after staging every operation
		for _, h := range p.Handlers[len(prior.Handlers):] {
			if err = h.Add(f); err != nil {
				return err
			}
		}
		for _, e := range routes {
			if e.Contract == nil {
				return errors.New("expected an imported operation")
			}
			if err = e.Add(f); err != nil {
				return err
			}
		}
		for _, file := range []string{apiHandlers + "/contract.go", apiHandlers + "/contract_test.go", "internal/server/config.go", "internal/server/idempotency.go", "internal/server/contract_test.go"} {
			if sameGeneratedText(before[file], after[file]) {
				continue
			}
			if !sameGeneratedText(f[file], before[file]) {
				return fmt.Errorf("%s differs from the generated source. Review a new service with hatch init --openapi before merging the change", file)
			}
			f[file] = after[file]
		}
		f[Manifest] = original[Manifest]
		if err = f.record(func(current *Project) { current.Endpoints, current.Handlers = p.Endpoints, p.Handlers }); err != nil {
			return err
		}
		spec, err := f.OpenAPI(context.Background())
		if err != nil {
			return err
		}
		want, err := after.OpenAPI(context.Background())
		if err != nil {
			return err
		}
		if err = CheckHTTPRoutes(HTTPRoutes(want), HTTPRoutes(spec)); err != nil {
			return err
		}
		examples, err := p.RouteExamples()
		if err != nil {
			return err
		}
		if err = CheckOperationTargets(HTTPRoutes(spec), examples...); err != nil {
			return err
		}
		if err = CheckPayloads(want, spec); err != nil {
			return err
		}
		if err = CheckLinks(HTTPRoutes(spec), f[AsyncAPIFile]); err != nil {
			return err
		}
		maps.Copy(original, f)
		return nil
	}
}

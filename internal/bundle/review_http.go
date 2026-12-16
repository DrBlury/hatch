package bundle

import (
	"fmt"
	"slices"
	"strings"
)

var verbs = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace", "connect"}

var pathFields = append(slices.Clone(verbs), "parameters")

// Compare paths and components once, without following references or expanding
// a cyclic schema for every operation that uses it.
func (c *comparison) http(a, b object) {
	if different(a, b, "security") {
		c.note(risk, "http", "security.changed", "Default authentication", "Check client credentials and newly exposed routes.")
	}
	if different(a, b, "info") {
		c.note(info, "http", "metadata.changed", "OpenAPI", "Service description or version changed.")
	}
	c.other("http", "OpenAPI", a, b, "paths", "components", "security", "info")
	paths, next := asObject(a["paths"]), asObject(b["paths"])
	for _, path := range changed(paths, next) {
		before, after := asObject(paths[path]), asObject(next[path])
		for _, method := range verbs {
			if !different(before, after, method) {
				continue
			}
			target := strings.ToUpper(method) + " " + label(path)
			left, right := asObject(before[method]), asObject(after[method])
			switch {
			case right == nil:
				c.note(risk, "http", "route.removed", target, "Existing clients can no longer use this operation.")
			case left == nil:
				c.note(added, "http", "route.added", target, "New HTTP operation.")
			default:
				c.operation(target, left, right)
			}
		}
		// Common path parameters and path-level references can affect every verb.
		c.parameters(label(path), before, after)
		c.other("http", path, before, after, pathFields...)
	}
	oldComponents, newComponents := asObject(a["components"]), asObject(b["components"])
	if different(oldComponents, newComponents, "securitySchemes") {
		c.note(risk, "http", "security.schemes", "Authentication schemes", "The credential definitions changed. Check clients and access policy.")
	}
	c.other("http", "Shared OpenAPI components", oldComponents, newComponents, "schemas", "securitySchemes")
	defs, nextDefs := asObject(oldComponents["schemas"]), asObject(newComponents["schemas"])
	for _, name := range changed(defs, nextDefs) {
		_, was := defs[name]
		_, now := nextDefs[name]
		switch {
		case !now:
			c.note(risk, "schema", "schema.removed", name, "Clients may still reference this model.")
		case !was:
			c.note(added, "schema", "schema.added", name, "New shared schema.")
		default:
			c.schema("schema", label(name), defs[name], nextDefs[name], 0)
		}
	}
}

func (c *comparison) operation(target string, a, b object) {
	if different(a, b, "operationId") {
		c.note(review, "http", "operation.id", target, "Operation ID changed. Check generated clients and event links.")
	}
	if different(a, b, "security") {
		c.note(risk, "http", "security.operation", target, "The operation’s credential requirements changed.")
	}
	if different(a, b, "x-hatch-publish") {
		prev, next := label(asText(a["x-hatch-publish"])), label(asText(b["x-hatch-publish"]))
		switch {
		case prev == "":
			c.note(review, "http", "publish.added", target, "This call now publishes to "+next+".")
		case next == "":
			c.note(risk, "http", "publish.removed", target, "This call no longer publishes to "+prev+".")
		default:
			c.note(risk, "http", "publish.changed", target, fmt.Sprintf("Publication moved from %s to %s.", prev, next))
		}
	}
	if different(a, b, "requestBody") {
		x, y := asObject(a["requestBody"]), asObject(b["requestBody"])
		if x["required"] != true && y["required"] == true {
			c.note(risk, "http", "body.required", target, "Requests now require a body.")
		} else if x == nil || y == nil || different(x, y, "required") {
			c.note(review, "http", "body.changed", target, "The request body or its presence rule changed.")
		}
		c.content(target+" · request", x, y)
		c.other("http", target+" · request", x, y, "content", "required")
	}
	oldResponses, nextResponses := asObject(a["responses"]), asObject(b["responses"])
	for _, key := range changed(oldResponses, nextResponses) {
		where := target + " · " + label(key)
		x, y := asObject(oldResponses[key]), asObject(nextResponses[key])
		switch {
		case y == nil:
			c.note(risk, "http", "response.removed", where, "A documented response disappeared.")
		case x == nil:
			c.note(review, "http", "response.added", where, "Check how callers handle this new response.")
		default:
			c.content(where, x, y)
			c.other("http", where, x, y, "content")
		}
	}
	c.parameters(target, a, b)
	c.other("http", target, a, b, "operationId", "security", "x-hatch-publish", "requestBody", "responses", "parameters")
}

func (c *comparison) content(target string, a, b object) {
	x, y := asObject(a["content"]), asObject(b["content"])
	for _, mime := range changed(x, y) {
		name := target + " · " + label(mime)
		before, after := asObject(x[mime]), asObject(y[mime])
		switch {
		case after == nil:
			c.note(risk, "http", "media.removed", name, "A documented media type disappeared.")
		case before == nil:
			c.note(review, "http", "media.added", name, "Check how the client handles this new media type.")
		default:
			if different(before, after, "schema") {
				c.schema("schema", name, before["schema"], after["schema"], 0)
			}
			c.other("http", name, before, after, "schema")
		}
	}
}

// Parameters are identified by their (in, name) pair, not by their position.
// A path-level declaration can be overridden by one operation. Report the
// declaration once and leave dereferencing and effective policy to tooling.
func parameterIndex(v any) (object, bool) {
	out := object{}
	if v == nil {
		return out, true
	}
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	for _, row := range list {
		m := asObject(row)
		location, name := asText(m["in"]), asText(m["name"])
		if location == "" || name == "" || m["$ref"] != nil {
			return nil, false
		}
		id := location + " " + name
		if _, exists := out[id]; exists {
			return nil, false
		}
		out[id] = m
	}
	return out, true
}

func (c *comparison) parameters(target string, a, b object) {
	if !different(a, b, "parameters") {
		return
	}
	x, ok := parameterIndex(a["parameters"])
	y, valid := parameterIndex(b["parameters"])
	if !ok || !valid {
		c.note(review, "http", "parameters.changed", target, "Parameter references or declarations changed. Check the original definitions.")
		return
	}
	for _, id := range changed(x, y) {
		where := target + " · " + label(id)
		prev, next := asObject(x[id]), asObject(y[id])
		switch {
		case next == nil:
			c.note(review, "http", "parameter.removed", where, "Parameter removed. Check callers that depend on it.")
		case next["required"] == true && prev["required"] != true:
			c.note(risk, "http", "parameter.required", where, "The parameter is now required. Older clients may omit it.")
		case prev == nil:
			c.note(added, "http", "parameter.added", where, "New optional parameter.")
		case different(prev, next, "required"):
			c.note(review, "http", "parameter.optional", where, "The presence rule changed. Check defaults and callers.")
		}
		if next == nil || prev == nil {
			continue
		}
		if different(prev, next, "schema") {
			c.schema("schema", where, prev["schema"], next["schema"], 0)
		}
		c.content(where, prev, next)
		c.other("http", where, prev, next, "schema", "content", "required")
	}
}

// stringDelta reports removed and new values in lexical order. Callers must
// handle order-only changes separately when order carries meaning.
func stringDelta(a, b []string) (removed, inserted []string) {
	first, second := map[string]bool{}, map[string]bool{}
	for _, v := range a {
		first[v] = true
	}
	for _, v := range b {
		second[v] = true
	}
	for v := range first {
		if !second[v] {
			removed = append(removed, v)
		}
	}
	for v := range second {
		if !first[v] {
			inserted = append(inserted, v)
		}
	}
	slices.Sort(removed)
	slices.Sort(inserted)
	return removed, inserted
}

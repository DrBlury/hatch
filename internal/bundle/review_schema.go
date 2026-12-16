package bundle

import (
	"encoding/json"
	"fmt"
	"strings"
)

var bounds = map[string]string{
	"minimum": "Minimum", "maximum": "Maximum",
	"minLength": "Minimum length", "maxLength": "Maximum length",
	"minItems": "Minimum items", "maxItems": "Maximum items",
	"minProperties": "Minimum properties", "maxProperties": "Maximum properties",
}

func (c *comparison) bound(area, target, key string, a, b any) {
	name := bounds[key]
	old, was := a.(json.Number)
	next, now := b.(json.Number)
	if was && now && len(old) <= 32 && len(next) <= 32 {
		x, xerr := old.Float64()
		y, yerr := next.Float64()
		if xerr == nil && yerr == nil {
			grade := review
			if x < y && strings.HasPrefix(key, "min") || x > y && strings.HasPrefix(key, "max") {
				grade = risk
			}
			c.note(grade, area, "limit."+key, target, fmt.Sprintf("%s changed from %s to %s.", name, old, next))
			return
		}
	}
	if !was && now && len(next) <= 32 {
		c.note(risk, area, "limit."+key, target, fmt.Sprintf("%s is now %s.", name, next))
	} else {
		c.note(review, area, "limit."+key, target, name+" changed or was removed.")
	}
}

func (c *comparison) schema(area, target string, old, next any, depth int) {
	a, b := asObject(old), asObject(next)
	if depth >= 10 || a == nil || b == nil {
		c.note(review, area, "schema.changed", target, "Schema shape changed. Inspect the nested definition.")
		return
	}
	target = label(target)
	var docs, rest bool
	for _, key := range changed(a, b) {
		switch key {
		case "properties":
			x, y := asObject(a[key]), asObject(b[key])
			if len(x) == 0 && len(y) == 0 {
				rest = true
			}
			for _, prop := range changed(x, y) {
				name := target + "." + label(prop)
				_, was := x[prop]
				_, now := y[prop]
				switch {
				case !now:
					c.note(risk, area, "field.removed", name, "An existing field was removed.")
				case !was:
					c.note(review, area, "field.added", name, "A field was added. Check strict decoders and required fields.")
				default:
					c.schema(area, name, x[prop], y[prop], depth+1)
				}
			}
		case "items":
			c.schema(area, target+"[]", a[key], b[key], depth+1)
		case "required":
			removed, inserted := stringDelta(keys(a[key]), keys(b[key]))
			for _, name := range inserted {
				c.note(risk, area, "field.required", target+"."+label(name), "This field is now required. Older senders may omit it.")
			}
			for _, name := range removed {
				c.note(review, area, "field.optional", target+"."+label(name), "This field is no longer required. Check consumers that assume it is present.")
			}
			if len(removed)+len(inserted) == 0 {
				rest = true
			}
		case "type", "format", "enum", "pattern", "nullable", "additionalProperties", "uniqueItems", "exclusiveMinimum", "exclusiveMaximum":
			c.note(risk, area, "shape."+key, target, "The "+key+" rule changed. Check accepted values in both directions.")
		case "maximum", "minimum", "minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties":
			c.bound(area, target, key, a[key], b[key])
		case "$ref":
			c.note(review, area, "schema.reference", target, "The schema reference changed. Inspect the referenced definition.")
		case "title", "description", "example", "examples", "externalDocs":
			docs = true
		default:
			rest = true
		}
	}
	if rest {
		c.note(review, area, "schema.details", target, "Other schema rules changed. Check the original definition.")
	} else if docs {
		c.note(info, area, "documentation.changed", target, "Schema description or examples changed.")
	}
}

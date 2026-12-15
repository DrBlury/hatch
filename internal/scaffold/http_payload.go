package scaffold

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
)

// CheckPayloads compares the request inputs used to generate event schemas
// with the OpenAPI definition in the service. Compare the HTTP side of both
// documents because adapters can add fields or wrap records before publishing.
func CheckPayloads(planned, actual *openapi3.T) error {
	if planned == nil || planned.Paths == nil || actual == nil || actual.Paths == nil {
		return fmt.Errorf("missing OpenAPI paths for payload comparison")
	}
	for _, route := range HTTPRoutes(planned) {
		if route.Publishes == "" {
			continue
		}
		want := planned.Paths.Value(route.Path).GetOperation(route.Method).RequestBody
		if want == nil {
			// A resource DELETE publishes the stored record, with no request body.
			continue
		}
		item := actual.Paths.Value(route.Path)
		if item == nil || item.GetOperation(route.Method) == nil {
			return fmt.Errorf("missing publishing operation %s %s", route.Method, route.Path)
		}
		got := item.GetOperation(route.Method).RequestBody
		if field := payloadDifference(want, got); field != "" {
			return fmt.Errorf("%s %s (%s) publishes to %s but its request payload differs from %s at %s, align the linked request schema and recipe",
				route.Method, route.Path, route.OperationID, route.Publishes, Manifest, field)
		}
	}
	return nil
}

func payloadDifference(want, got *openapi3.RequestBodyRef) string {
	if got == nil || got.Value == nil || want.Value == nil {
		return "requestBody"
	}
	if want.Value.Required != got.Value.Required {
		return "requestBody.required"
	}
	const media = "application/json"
	left, right := want.Value.Content[media], got.Value.Content[media]
	if left == nil || right == nil || left.Schema == nil || right.Schema == nil {
		return "requestBody.content." + media
	}
	return make(schemaPairs).difference(left.Schema, right.Schema, "schema")
}

// Compare resolved values, so moving a definition or replacing a $ref with an
// equivalent inline schema is harmless. Track pairs because one definition
// can be reused for several properties or refer to itself.
type schemaPairs map[[2]*openapi3.Schema]bool

func (seen schemaPairs) difference(left, right *openapi3.SchemaRef, path string) string {
	if left == nil && right == nil {
		return ""
	}
	if left == nil || right == nil || left.Value == nil || right.Value == nil {
		return path
	}
	a, b := left.Value, right.Value
	pair := [2]*openapi3.Schema{a, b}
	if seen[pair] {
		return ""
	}
	seen[pair] = true
	want, got := payloadRules(a), payloadRules(b)
	for _, key := range slices.Sorted(maps.Keys(want)) {
		if !reflect.DeepEqual(want[key], got[key]) {
			return path + "." + key
		}
	}
	if !sameMembers(a.Enum, b.Enum, reflect.DeepEqual) {
		return path + ".enum"
	}
	for _, key := range slices.Sorted(maps.Keys(a.Properties)) {
		if diff := seen.difference(a.Properties[key], b.Properties[key], path+".properties."+key); diff != "" {
			return diff
		}
	}
	for _, key := range slices.Sorted(maps.Keys(b.Properties)) {
		if _, ok := a.Properties[key]; !ok {
			return path + ".properties." + key
		}
	}
	if diff := seen.difference(a.Items, b.Items, path+".items"); diff != "" {
		return diff
	}
	if diff := seen.difference(a.AdditionalProperties.Schema, b.AdditionalProperties.Schema, path+".additionalProperties"); diff != "" {
		return diff
	}
	if diff := seen.difference(a.Not, b.Not, path+".not"); diff != "" {
		return diff
	}
	for _, group := range []struct {
		key         string
		left, right openapi3.SchemaRefs
	}{{"allOf", a.AllOf, b.AllOf}, {"oneOf", a.OneOf, b.OneOf}, {"anyOf", a.AnyOf, b.AnyOf}} {
		// An unsuccessful candidate must not mark a pair as matched for the
		// next alternative. Keep the enclosing pairs to break recursive refs.
		if !sameMembers(group.left, group.right, func(x, y *openapi3.SchemaRef) bool {
			return maps.Clone(seen).difference(x, y, path) == ""
		}) {
			return path + "." + group.key
		}
	}
	return ""
}

// Keep validation and data semantics. Titles, help, examples, XML rendering
// and documentation extensions can change independently of JSON messages.
func payloadRules(s *openapi3.Schema) map[string]any {
	var discriminator string
	var mapping openapi3.StringMap
	if d := s.Discriminator; d != nil {
		discriminator, mapping = d.PropertyName, d.Mapping
	}
	return map[string]any{
		"type": slices.Sorted(slices.Values(s.Type.Slice())), "format": s.Format, "nullable": s.Nullable,
		"required": slices.Sorted(slices.Values(s.Required)), "default": s.Default,
		"readOnly": s.ReadOnly, "writeOnly": s.WriteOnly, "allowEmptyValue": s.AllowEmptyValue,
		"minimum": s.Min, "maximum": s.Max, "multipleOf": s.MultipleOf,
		"exclusiveMinimum": s.ExclusiveMin, "exclusiveMaximum": s.ExclusiveMax,
		"minLength": s.MinLength, "maxLength": s.MaxLength, "pattern": s.Pattern,
		"minItems": s.MinItems, "maxItems": s.MaxItems, "uniqueItems": s.UniqueItems,
		"minProperties": s.MinProps, "maxProperties": s.MaxProps,
		"additionalProperties":       s.AdditionalProperties.Has == nil || *s.AdditionalProperties.Has,
		"discriminator.propertyName": discriminator, "discriminator.mapping": mapping,
	}
}

func sameMembers[T any](a, b []T, equal func(T, T) bool) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, x := range a {
		found := false
		for i, y := range b {
			if !used[i] && equal(x, y) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

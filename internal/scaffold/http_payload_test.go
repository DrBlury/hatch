package scaffold

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func payloadSpec(t *testing.T, files Files) *openapi3.T {
	t.Helper()
	doc, err := files.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestCheckPayloadsLinkedRequest(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Schemas = []Schema{
		{Name: "Input", Type: "requests", Properties: "job_id:string:required,amount:integer:required"},
		{Name: "Filter", Type: "requests", Properties: "amount:integer"},
	}
	p.Endpoints = []Endpoint{
		{Name: "Submit", Path: "/v1/jobs/{id}/start", Method: "post", OperationID: "enqueueJob", Request: "Input", Publish: "jobs.in"},
		{Name: "Search", Method: "post", Request: "Filter"},
	}
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	want := payloadSpec(t, plan)
	changeAmount := func(name string) *openapi3.T {
		edit := maps.Clone(plan)
		file := schemas + "requests/" + name + ".yml"
		edit[file] = bytes.ReplaceAll(edit[file], []byte("amount: 1"), []byte("amount: one"))
		edit[file] = bytes.ReplaceAll(edit[file], []byte("type: integer"), []byte("type: string"))
		return payloadSpec(t, edit)
	}
	// Both specs validate and the HTTP operation still names the same topic.
	// The message body, however, no longer matches the recipe.
	got := changeAmount("Input")
	if err := CheckLinks(HTTPRoutes(got), plan[AsyncAPIFile]); err != nil {
		t.Fatal(err)
	}
	err = CheckPayloads(want, got)
	for _, field := range []string{"POST /v1/jobs/{id}/start", "enqueueJob", "jobs.in", "properties.amount.type"} {
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Fatalf("expected a precise payload diagnostic for %q, got %v", field, err)
		}
	}
	if err := CheckPayloads(want, changeAmount("Filter")); err != nil {
		t.Fatalf("unrelated search request should be independently editable: %v", err)
	}
}

func TestCheckPayloadsResources(t *testing.T) {
	plan := render(t, "catalog")
	want := payloadSpec(t, plan)
	got := payloadSpec(t, plan)
	const media = "application/json"
	post := got.Paths.Value("/products").Post.RequestBody.Value
	ref := post.Content[media].Schema
	// Move to an inline definition and customize documentation only.
	post.Content[media].Schema = &openapi3.SchemaRef{Value: ref.Value}
	ref.Value.Title = "A better title"
	ref.Value.Example = nil
	ref.Value.Properties["sku"].Value.Description = "Warehouse stock code"
	slices.Reverse(ref.Value.Required)
	before := slices.Clone(ref.Value.Required)
	if err := CheckPayloads(want, got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, ref.Value.Required) {
		t.Fatal("comparison mutated the exported schema")
	}
	// Changing just the PUT request must be caught independently of POST.
	put := got.Paths.Value("/products/{id}").Put
	put.RequestBody = &openapi3.RequestBodyRef{Value: openapi3.NewRequestBody().WithRequired(true).WithJSONSchema(openapi3.NewStringSchema())}
	if err := CheckPayloads(want, got); err == nil || !strings.Contains(err.Error(), "PUT /products/{id}") {
		t.Fatalf("missed changed resource input: %v", err)
	}
	for _, change := range []func(*openapi3.Operation){
		func(op *openapi3.Operation) { op.RequestBody = nil },
		func(op *openapi3.Operation) { op.RequestBody.Value.Required = false },
		func(op *openapi3.Operation) { delete(op.RequestBody.Value.Content, media) },
		func(op *openapi3.Operation) { op.RequestBody.Value.Content[media].Schema = nil },
	} {
		got = payloadSpec(t, plan)
		change(got.Paths.Value("/products").Post)
		if err := CheckPayloads(want, got); err == nil || !strings.Contains(err.Error(), "POST /products") {
			t.Fatalf("missing or optional request accepted: %v", err)
		}
	}
}

func TestPayloadConstraintsAndCycles(t *testing.T) {
	// Repeated refs, a self-reference and unordered alternatives exercise the
	// comparison independently of the schema loader's internal reference names.
	tree := func() *openapi3.SchemaRef {
		root := &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
		number := &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema().WithMin(1)}
		label := &openapi3.SchemaRef{Value: openapi3.NewStringSchema().WithPattern("^[a-z]+$")}
		root.Value.Properties = openapi3.Schemas{
			"child": root, "count": number,
			"labels": {Value: &openapi3.Schema{Items: label}},
		}
		root.Value.AdditionalProperties.Schema = label
		root.Value.OneOf = openapi3.SchemaRefs{number, label}
		root.Value.Enum = []any{"one", "two"}
		return root
	}
	left, right := tree(), tree()
	slices.Reverse(right.Value.OneOf)
	slices.Reverse(right.Value.Enum)
	left.Ref, right.Ref = "#/components/schemas/Node", "#/components/schemas/Tree"
	if diff := make(schemaPairs).difference(left, right, "schema"); diff != "" {
		t.Fatalf("equivalent recursive schemas differ at %s", diff)
	}
	for name, change := range map[string]func(*openapi3.Schema){
		"minimum":              func(s *openapi3.Schema) { s.Properties["count"].Value.WithMin(2) },
		"enum":                 func(s *openapi3.Schema) { s.Enum[1] = "three" },
		"required":             func(s *openapi3.Schema) { s.Required = []string{"count"} },
		"items":                func(s *openapi3.Schema) { s.Properties["labels"].Value.Items = s.Properties["count"] },
		"extra property":       func(s *openapi3.Schema) { s.Properties["extra"] = s.Properties["count"] },
		"additionalProperties": func(s *openapi3.Schema) { s.AdditionalProperties.Schema = s.Properties["count"] },
		"alternatives":         func(s *openapi3.Schema) { s.OneOf[0] = s.OneOf[1] },
		"recursive constraint": func(s *openapi3.Schema) { s.Properties["child"] = tree(); s.Properties["child"].Value.Nullable = true },
	} {
		t.Run(name, func(t *testing.T) {
			changed := tree()
			change(changed.Value)
			if diff := make(schemaPairs).difference(left, changed, "schema"); diff == "" {
				t.Fatal("accepted changed payload")
			}
		})
	}
}

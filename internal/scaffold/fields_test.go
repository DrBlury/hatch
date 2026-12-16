package scaffold

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func shippingFields() []Field {
	return []Field{
		{Name: "service", Type: "string", Required: true, Choices: []string{"ground", "priority", "overnight"}},
		{Name: "destination", Type: "object", Required: true, Fields: []Field{
			{Name: "postalCode", Type: "string", Min: "4", Max: "5", Required: true},
		}},
		{Name: "items", Type: "objects", Min: "2", Max: "5", Required: true, Fields: []Field{
			{Name: "sku", Type: "string", Nonblank: true, Required: true},
			{Name: "quantity", Type: "integer", Min: "1", Max: "200", Required: true},
			{Name: "fragile", Type: "boolean"},
		}},
	}
}

func TestStructuredHTTPAndMessage(t *testing.T) {
	for _, records := range []bool{false, true} {
		p := project(t, "minimal")
		p.WithAPIWeaver = true
		if records {
			p.WithDatabase = true
			p.Database = "memory"
			p.Resources = []Resource{{Name: "Shipment", Path: "/shipments", Publish: "shipping.created", Fields: shippingFields()}}
		} else {
			p.Schemas = []Schema{{Name: "Shipment", Type: "requests", Fields: shippingFields()}}
			p.Endpoints = []Endpoint{{Name: "Ship", Path: "/shipments", Method: "post", Request: "Shipment", Publish: "shipping.created"}}
		}
		recipe, err := p.Encode()
		if err != nil {
			t.Fatal(err)
		}
		q, err := DecodeProject(recipe)
		if err != nil {
			t.Fatal(err)
		}
		if records && !reflect.DeepEqual(q.Resources, p.Resources) || !records && !reflect.DeepEqual(q.Schemas, p.Schemas) {
			t.Fatal("the recipe changed the request")
		}
		files, err := q.Render()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := files.OpenAPI(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		schema := doc.Paths.Value("/shipments").Post.RequestBody.Value.Content["application/json"].Schema.Value
		request := q.FirstRequest()
		if request.Method != "POST" || request.Path != "/shipments" {
			t.Fatal(request)
		}
		var body map[string]any
		if err = json.Unmarshal([]byte(request.Body), &body); err != nil {
			t.Fatal(err)
		}
		if err = schema.VisitJSON(body); err != nil {
			t.Fatal(err)
		}
		if body["service"] != "ground" || len(body["items"].([]any)) != 2 || body["destination"].(map[string]any)["postalCode"] != "examp" {
			t.Fatal("incorrect synthetic values")
		}
		for _, token := range []string{`"enum"`, `"overnight"`, `"minItems": 2`, `"minLength": 4`, `"maximum": 200`} {
			if !strings.Contains(string(files[AsyncAPIFile]), token) {
				t.Errorf("missing from AsyncAPI: %s", token)
			}
		}
		for _, change := range []func(object){
			func(b object) { b["service"] = "unavailable" },
			func(b object) { b["destination"].(object)["postalCode"] = "200" },
			func(b object) { b["destination"].(object)["extra"] = 1 },
			func(b object) { delete(b["items"].([]any)[1].(object), "quantity") },
			func(b object) { b["items"].([]any)[0].(object)["sku"] = " " },
			func(b object) { b["items"] = []any{} },
		} {
			var altered object
			if err = json.Unmarshal([]byte(request.Body), &altered); err != nil {
				t.Fatal(err)
			}
			change(altered)
			if schema.VisitJSON(altered) == nil {
				t.Fatalf("invalid input accepted: %#v", altered)
			}
		}
	}
}

func TestRejectInvalidStructuredRequests(t *testing.T) {
	one := Field{Name: "one", Type: "string", Required: true}
	child := Field{Name: "field", Type: "objects", Min: "64", Fields: []Field{one}}
	deep := one
	for range 5 {
		deep = Field{Name: "child", Type: "object", Fields: []Field{deep}}
	}
	for _, fields := range [][]Field{
		{}, {one, one}, {{Name: "constructor", Type: "string"}}, {deep},
		{{Name: "child", Type: "object", Fields: []Field{one, one}}},
		{{Name: "too", Type: "objects", Min: "64", Fields: []Field{child}}},
		{{Name: "items", Type: "objects"}},
		{{Name: "items", Type: "array", Fields: []Field{one}}},
		{{Name: "code", Type: "integer", Choices: []string{"ground"}}},
		{{Name: "code", Type: "string", Choices: []string{"a", "a"}}},
		{{Name: "code", Type: "string", Min: "4", Choices: []string{"a"}}},
		{{Name: "code", Type: "string", Choices: []string{"line\nbreak"}}},
		{{Name: "code", Type: "objects", Min: "65", Fields: []Field{one}}},
		{{Name: "x", Type: "string", Max: "0001"}},
	} {
		s := Schema{Name: "Input", Fields: fields}
		if _, err := s.generate(Files{}); err == nil {
			t.Errorf("invalid fields accepted: %#v", fields)
		}
	}
	s := Schema{Name: "Input", Properties: "x:string", Fields: shippingFields()}
	if _, err := s.generate(Files{}); err == nil {
		t.Error("allowed a conflicting properties list")
	}
}

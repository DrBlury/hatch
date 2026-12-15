package scaffold

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// Inspect the JSON the generated handler actually returns, not just the
// example attached to its OpenAPI operation.
func endpointSample(t *testing.T, f Files, e Endpoint, status int) any {
	t.Helper()
	e = e.defaults()
	name := apiHandlers + "/" + goFile(e.OperationID, "endpoint")
	src, err := parser.ParseFile(token.NewFileSet(), name, f[name], 0)
	if err != nil {
		t.Fatal(err)
	}
	var data string
	for node := range ast.Preorder(src) {
		if call, ok := node.(*ast.CallExpr); ok && len(call.Args) == 1 {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "RawMessage" {
				data = literalString(call.Args[0])
			}
		}
	}
	var got any
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("%s has no valid response JSON: %v\n%s", name, err, f[name])
	}
	op := payloadSpec(t, f).Paths.Value(e.Path).GetOperation(strings.ToUpper(e.Method))
	schema := op.Responses.Status(status).Value.Content["application/json"].Schema.Value
	if err := schema.VisitJSON(got, openapi3.VisitAsResponse()); err != nil {
		t.Fatalf("%s violates its response schema: %v", name, err)
	}
	if schema.Example != nil && !reflect.DeepEqual(got, schema.Example) {
		t.Fatalf("%s returns %v, want the declared example %v", name, got, schema.Example)
	}
	return got
}

func TestResponseExamples(t *testing.T) {
	for _, tc := range []struct{ starter, schema string }{
		{"api", "ExampleRequest"}, {"orders", "OrderRequest"}, {"api", "Version"},
		{"api", "ProbeStatus"}, {"api", "ProblemDetails"}, {"catalog", "Product"},
	} {
		t.Run(tc.schema, func(t *testing.T) {
			f := render(t, tc.starter)
			e := Endpoint{Name: "Preview", Response: tc.schema}
			if err := e.Add(f); err != nil {
				t.Fatal(err)
			}
			endpointSample(t, f, e, 200)
		})
	}
}

func TestResponseExamplesWithResources(t *testing.T) {
	p := project(t, "api")
	p.Resources = []Resource{{Name: "Ticket", Properties: "title:string:required,amount:integer,labels:array,closed:boolean,extra:object"}}
	p.Schemas = []Schema{
		{Name: "Query", Type: "requests", Properties: "id:string:required"},
		{Name: "Result", Type: "responses", Properties: "ready:boolean:required"},
	}
	p.Endpoints = []Endpoint{
		{Name: "Preview", Response: "TicketInput"},
		{Name: "Resolve", Request: "Query", Method: "post", Response: "Ticket"},
		{Name: "Status", Request: "TicketInput", Method: "post", Publish: "support.in", Response: "Result"},
		{Name: "Echo", Request: "TicketInput", Method: "put", Response: "TicketInput"},
	}
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	input := endpointSample(t, f, p.Endpoints[0], 200)
	record := endpointSample(t, f, p.Endpoints[1], 201).(object)
	if !reflect.DeepEqual(record["data"], input) || record["id"] == "" || record["revision"] != float64(1) {
		t.Fatalf("record %v does not wrap input %v", record, input)
	}
	endpointSample(t, f, p.Endpoints[2], 202)
	if !bytes.Contains(f[apiHandlers+"/putecho.go"], []byte("h.RespondWithJSON(w, r, 200, input)")) {
		t.Error("an endpoint with matching request and response should echo the validated input")
	}
	// Older Hatch versions created resources without a record example.
	file := schemas + "responses/Ticket.yml"
	legacy, _, ok := bytes.Cut(f[file], []byte("\nexample:"))
	if !ok {
		t.Fatal("new resources should declare a response example")
	}
	f[file] = legacy
	e := Endpoint{Name: "FindTicket", Response: "Ticket"}
	if err := e.Add(f); err != nil {
		t.Fatal(err)
	}
	if got := endpointSample(t, f, e, 200).(object); !reflect.DeepEqual(got["data"], input) || !bytes.Equal(f[file], legacy) {
		t.Fatalf("expected a valid record using the original input, got %v", got)
	}
}

func TestResponseExamplesFromEditedSchemas(t *testing.T) {
	src := render(t, "api")
	for _, tc := range []struct {
		schema string
		want   any
	}{
		{"type: boolean\nexample: false", false},
		{"type: string\nexample: ''", ""},
		{"type: integer\nexample: 0", float64(0)},
		{"type: string\nnullable: true\nexample: null", nil},
		{"type: object\nrequired: [state, rank]\nproperties:\n  state: {type: string, enum: [new, sent]}\n  rank: {type: integer, minimum: 4}", object{"state": "new", "rank": float64(4)}},
	} {
		f := maps.Clone(src)
		f[schemas+"responses/Preview.yml"] = []byte(tc.schema)
		delete(f, Manifest) // A hand-written schema on a pre-manifest service.
		e := Endpoint{Name: "Inspect", Response: "Preview"}
		if err := e.Add(f); err != nil {
			t.Fatal(err)
		}
		if got := endpointSample(t, f, e, 200); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s returned %v, want %v", tc.schema, got, tc.want)
		}
	}
}

func TestResponseRejectsInvalidExamplesBeforeWriting(t *testing.T) {
	src := render(t, "api")
	for _, raw := range []string{
		"type: string\npattern: '^NODE-[0-9]{4}$'",
		"type: integer\nminimum: 10\nexample: 1",
		"type: string\nexample: null",
		"type: object\nproperties:\n  secret: {type: string, writeOnly: true}\nexample: {secret: hidden}",
	} {
		f := maps.Clone(src)
		file := schemas + "responses/Preview.yml"
		f[file] = []byte(raw)
		before := maps.Clone(f)
		err := (Endpoint{Name: "Inspect", Response: "Preview"}).Add(f)
		if err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "example") {
			t.Fatalf("expected actionable example guidance for %s, got %v", raw, err)
		}
		if !maps.EqualFunc(before, f, bytes.Equal) {
			t.Fatal("failed example generation changed the service")
		}
	}
}

func TestResponsePreservesIntegerIDs(t *testing.T) {
	f := render(t, "api")
	delete(f, Manifest)
	f[schemas+"responses/Preview.yml"] = []byte("type: object\nproperties:\n  id: {type: integer, format: int64}\nexample: {id: 9007199254740993}")
	e := Endpoint{Name: "Inspect", Response: "Preview"}
	if err := e.Add(f); err != nil {
		t.Fatal(err)
	}
	if src := f[apiHandlers+"/getinspect.go"]; !bytes.Contains(src, []byte("9007199254740993")) {
		t.Fatalf("lost precision in the declared response example: %s", src)
	}
}

package scaffold

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestResourcesRoundTrip(t *testing.T) {
	f := render(t, "api")
	schema := Schema{Name: "Ticket", Type: "requests", Properties: "id:string:required,amount:integer:true,paid:boolean:false,labels:array,note:object"}
	if err := schema.Add(f); err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Required   []string
		Properties map[string]any
	}
	if err := yaml.Unmarshal(f["api/schemas/requests/Ticket.yml"], &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Properties) != 5 || len(spec.Required) != 2 {
		t.Fatalf("schema: %+v", spec)
	}
	for _, verb := range []string{"GET", "post", "put", "delete", "patch"} {
		op := Endpoint{Name: "Ticket", Path: "/teams/{teamId}/tickets/{id}", Method: verb, Summary: "Summary: keep # punctuation", Description: "Line 1\nLine 2", Response: "Ticket"}
		if err := op.Add(f); err != nil {
			t.Fatal(err)
		}
	}
	src := string(f[apiHandlers+"/api.go"])
	if !strings.Contains(src, `mux.HandleFunc("PATCH /teams/{teamId}/tickets/{id}", h.HandlePatchTicket)`) {
		t.Fatal("route not mounted")
	}
	for _, file := range []string{resources + "_index.yml", schemas + "_index.yml"} {
		before := f[file]
		delete(f, file)
		if err := Reindex(f); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, f[file]) {
			t.Errorf("%s changed after regeneration", file)
		}
	}
	for _, key := range []string{"/info/openapi.json", "/teams/{teamId}/tickets/{id}", "/examples", "/examples/{id}", "/readyz"} {
		if !bytes.Contains(f[resources+"_index.yml"], []byte(key)) {
			t.Errorf("path %s lost", key)
		}
	}
}

func TestRejectInvalidEndpoint(t *testing.T) {
	src := render(t, "api")
	for _, op := range []Endpoint{
		{Name: "../../escape"}, {Name: "Test", Method: "trace"}, {Name: "Test", Method: "get", RequestBody: true},
		{Name: "Test", OperationID: "bad name"}, {Name: "Test", Path: "/info/status"}, {Name: "Test", OperationID: "getStatus"},
		{Name: "Test", Response: "Unknown"}, {Name: "Test", Request: "Unknown", Method: "post"}, {Name: "Test", Path: "/examples/{another}"},
		{Name: "Test", Path: "/bad/{id}/{id}"}, {Name: "Test", Path: "/../../foo"}, {Name: "Test", Path: "/foo?bar=2"}, {Name: "Test", Path: "/bad//a"},
	} {
		if err := op.Add(maps.Clone(src)); err == nil {
			t.Errorf("accepted %+v", op)
		}
	}
	for _, schema := range []Schema{
		{Name: "X", Type: "../"}, {Name: "../../escape"}, {Name: "Version"}, {Name: "Ticket", Properties: "number"}, {Name: "X", Properties: "a:int"}, {Name: "X", Properties: "a:string,a:string"}, {Name: "X", Properties: "a:integer:yes"},
	} {
		if err := schema.Add(maps.Clone(src)); err == nil {
			t.Errorf("accepted %+v", schema)
		}
	}
}

func TestReindexRefusesBrokenInputs(t *testing.T) {
	f := render(t, "api")
	f[resources+"misc.yml"] = []byte("get: {operationId: other}")
	if err := Reindex(f); err == nil {
		t.Fatal("unmapped paths must be explicit")
	}
	f[resources+"misc.yml"] = []byte("x-hatch-path: /custom\nget: {operationId: other}")
	if err := Reindex(f); err != nil {
		t.Fatal(err)
	}
	delete(f, resources+"misc.yml")
	if err := Reindex(f); err == nil {
		t.Fatal("silently dropped an existing route")
	}
}

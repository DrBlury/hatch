package scaffold

import (
	"strings"
	"testing"
)

func TestSamplesUseApplicationInput(t *testing.T) {
	p, err := Preset("minimal")
	if err != nil {
		t.Fatal(err)
	}
	p.WithAPIWeaver, p.WithInfraEndpoints = true, true
	p.Schemas = []Schema{{Name: "RepairRequest", Type: "requests", Properties: "machine:string:required:max=3,hours:integer:min=5,urgent:boolean,parts:array:max=0"}}
	p.Endpoints = []Endpoint{
		{Name: "DeleteRepair", Method: "delete", Path: "/repairs"},
		{Name: "Repair", Method: "get", Path: "/repairs/{id}"},
		{Name: "Intake", Method: "post", Path: "/repairs", Request: "RepairRequest", Publish: "repairs.in"},
	}
	p.Handlers = []Handler{{Name: "Schedule", Consume: "repairs.in,repairs.urgent", Type: "json"}}
	const body = `'{"hours":5,"machine":"exa","parts":[],"urgent":true}'`
	if r := p.FirstRequest(); r.Method != "POST" || r.Path != "/repairs" || "'"+r.Body+"'" != body {
		t.Fatalf("request preview: %+v", r)
	}
	if got := p.SampleMessage(); got != "hatch try repairs.in --data "+body {
		t.Fatal(got)
	}
	if got := p.SampleRequest(); got != "hatch request POST /repairs -i --data "+body {
		t.Fatal(got)
	}
	p.Resources = []Resource{{Name: "Repair", Path: "/orders", Properties: "title:string:required"}}
	if got := p.SampleRequest(); got != `hatch request POST /orders -i --data '{"title":"example"}'` {
		t.Fatal(got)
	}
	p.Resources = nil
	p.Endpoints[2].Path = "/unsafe$(dir)"
	if got := p.SampleRequest(); got != "hatch request /readyz" {
		t.Fatal(got)
	}
	p.Endpoints[2] = Endpoint{Name: "History", Method: "GET", Path: "/history"}
	if got := p.SampleRequest(); got != "hatch request /history" {
		t.Fatal(got)
	}
	p.Endpoints[2] = Endpoint{Name: "Intake", Method: "POST", Path: "/repairs", Request: "RepairRequest"}
	// Large, valid bodies should not silently turn a POST into a health check.
	p.Schemas[0].Properties = "a:string:min=1024,b:string:min=1024,c:string:min=1024,d:string:min=1024,e:string:min=1024,f:string:min=1024,g:string:min=1024,h:string:min=1024"
	if got := p.SampleRequest(); got != "hatch request POST /repairs -i --sample" || len(p.FirstRequest().Body) <= 8192 {
		t.Fatal(got)
	}
	p.Schemas[0].Properties = strings.Repeat("x", 8192) + ":string"
	if got := p.SampleRequest(); got != "hatch request /readyz" {
		t.Fatal("long example should stay out of commands")
	}
}

package scaffold

import (
	"strings"
	"testing"
)

func TestYourOwnRequestComesBeforeOptionalTools(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver, p.WithInfraEndpoints, p.WithKVAPI = true, true, true
	p.KV = "redis"
	p.Transport = "rabbitmq"
	p.SelectDatabase("postgres")
	p.Resources = []Resource{{Name: "Entry", Path: "/estimate-plans", Properties: "service:string:required,extras:array:required", Publish: "plans.changed"}}
	p.Handlers = []Handler{{Name: "Watch", Consume: "plans.changed", Type: "json"}}
	if first := p.FirstRequest(); first.Method != "POST" || first.Path != "/estimate-plans" || first.Status != 201 || !first.Publishes || first.WaitsForReceipt || !strings.Contains(first.Body, `"extras"`) {
		t.Fatalf("first record request was %+v", first)
	}
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	readme := string(files["README.md"])
	if !strings.Contains(readme, "RabbitMQ, PostgreSQL and Redis") || !strings.Contains(readme, "hatch request POST /estimate-plans -i ") || strings.Index(readme, "hatch request PUT /kv") < strings.Index(readme, "hatch request POST /estimate-plans") {
		t.Fatal("project guide should name the local services, lead with its collection and still explain the key-value API")
	}
	if !strings.Contains(string(files["taskfile.yml"]), "--wait broker database kv") {
		t.Fatal("Compose uses service identifiers")
	}
	p.Resources = nil
	p.Endpoints = []Endpoint{{Name: "Receive", Method: "post", Path: "/intake", Publish: "plans.changed"}}
	if first := p.FirstRequest(); first.Path != "/intake" || !first.Publishes || first.Status != 202 || first.WaitsForReceipt {
		t.Fatal(first)
	}
	p.WithExamples = true
	if first := p.FirstRequest(); first.Path != "/intake" || !first.Publishes || first.Status != 202 || first.WaitsForReceipt {
		t.Fatal(first)
	}
	p.Endpoints = nil
	if first := p.FirstRequest(); first.Path != "/examples" || !first.WaitsForReceipt {
		t.Fatal(first)
	}
	p.WithExamples = false
	if first := p.FirstRequest(); first.Path != "/kv/greeting" || first.Method != "PUT" || first.Status != 204 || first.Publishes {
		t.Fatal(first)
	}
	for id, path := range map[string]string{"cache": "/kv/greeting", "orders": "/orders", "api": "/examples", "catalog": "/products"} {
		t.Run(id, func(t *testing.T) {
			p := project(t, id)
			p.KV, p.WithKVAPI = "redis", true
			p.Endpoints = []Endpoint{{Name: "Other", Method: "post", Path: "/custom"}}
			if first := p.FirstRequest(); first.Path != path {
				t.Fatalf("explicit starter: %+v", first)
			}
		})
	}
}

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
	if first := p.FirstRequest(); first.Status != 200 || first.Publishes {
		t.Fatal(first)
	}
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

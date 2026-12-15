package scaffold

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

type testEventDocument struct {
	AsyncAPI string
	Channels map[string]struct {
		Address  string
		Messages map[string]struct {
			Name, ContentType string
			Payload           object
			Examples          []struct{ Payload object }
			ProtoType         string `json:"x-hatch-proto-type"`
			OperationID       string `json:"x-hatch-operation-id"`
		}
	}
	Operations map[string]struct {
		Action   string
		Channel  map[string]string
		Messages []map[string]string
		Handler  string   `json:"x-hatch-handler"`
		Kind     string   `json:"x-hatch-kind"`
		Sources  []string `json:"x-hatch-sources"`
	}
}

func eventsOf(t *testing.T, p Project) testEventDocument {
	t.Helper()
	data, err := p.AsyncAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc testEventDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.AsyncAPI != "3.0.0" || doc.Channels == nil || doc.Operations == nil {
		t.Fatalf("invalid contract: %s", data)
	}
	for id, op := range doc.Operations {
		action, topic, ok := strings.Cut(id, ".")
		ref := "#/channels/" + topic
		channel := doc.Channels[topic]
		if !ok || action != op.Action || channel.Address != topic || op.Channel["$ref"] != ref {
			t.Errorf("invalid channel reference in %q: %+v", id, op)
		}
		if len(op.Messages) == 0 || len(op.Messages) != len(channel.Messages) {
			t.Errorf("missing messages in %q", id)
		}
		for _, message := range op.Messages {
			key, ok := strings.CutPrefix(message["$ref"], ref+"/messages/")
			if !ok || channel.Messages[key].Name == "" {
				t.Errorf("unresolved message reference in %q: %v", id, message)
			}
		}
	}
	return doc
}

func TestStarterEvents(t *testing.T) {
	for _, tt := range []struct {
		name            string
		sends, receives []string
	}{
		{"minimal", nil, nil},
		{"worker", nil, []string{"jobs.in"}},
		{"pipeline", []string{"simulator.input", "simulator.output"}, []string{"simulator.input", "simulator.output"}},
		{"api", []string{"example.input", "example.output"}, []string{"example.input", "example.output"}},
		{"orders", []string{"orders.created", "orders.priced"}, []string{"orders.created", "orders.priced"}},
		{"catalog", []string{"products.changed"}, []string{"products.changed"}},
		{"cache", []string{"cache.stored"}, []string{"cache.put"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := eventsOf(t, project(t, tt.name))
			if len(doc.Operations) != len(tt.sends)+len(tt.receives) {
				t.Fatalf("unexpected operation count: %+v", doc.Operations)
			}
			for _, name := range tt.sends {
				if len(doc.Operations["send."+name].Sources) == 0 {
					t.Errorf("missing sender for %s", name)
				}
			}
			for _, name := range tt.receives {
				if op := doc.Operations["receive."+name]; op.Handler == "" || op.Kind != "json" {
					t.Errorf("missing consumer for %s", name)
				}
			}
			for name, ch := range doc.Channels {
				for _, msg := range ch.Messages {
					if msg.ContentType != "application/json" || msg.Payload["type"] != "object" || len(msg.Examples) != 1 {
						t.Errorf("%s missing schema or example: %+v", name, msg)
					}
				}
			}
		})
	}
}

func TestEventsMatchPublishedPayloads(t *testing.T) {
	p := project(t, "orders")
	p.WithExamples = true
	doc := eventsOf(t, p)
	if _, ok := doc.Operations["send.example.input"]; ok {
		t.Fatal("orders does not mount POST /examples")
	}
	order := doc.Channels["orders.created"].Messages["submit"].Examples[0].Payload
	priced := doc.Channels["orders.priced"].Messages["handler.price"].Examples[0].Payload
	if order["id"] == nil || priced["id"] != order["id"] || priced["total_cents"] != float64(3897) || priced["state"] != "priced" {
		t.Fatalf("bad receipt example: %v → %v", order, priced)
	}
	for topic, handler := range map[string]string{"orders.priced": "price", "example.output": "example"} {
		schema := doc.Channels[topic].Messages["handler."+handler].Payload
		properties := schema["properties"].(object)
		correlation, _ := properties["correlation_id"].(object)
		if correlation["type"] != "string" || slices.Contains(schema["required"].([]any), "correlation_id") {
			t.Errorf("%s must accept an optional correlation_id: %v", topic, schema)
		}
	}
	catalog := eventsOf(t, project(t, "catalog"))
	sources := catalog.Operations["send.products.changed"].Sources
	if !slices.Equal(sources, []string{"DELETE /products/{id}", "POST /products", "PUT /products/{id}"}) {
		t.Fatalf("incorrect mutations: %v", sources)
	}
	message := catalog.Channels["products.changed"].Messages["resource.Product"]
	example := message.Examples[0].Payload
	record := example["record"].(object)
	if example["action"] != "created" || record["revision"] != float64(1) || record["data"].(object)["available"] != true {
		t.Fatalf("incorrect record: %v", example)
	}
}

func TestHandlerEventsAndSharedTopics(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Handlers = []Handler{
		{Name: "Forward", Type: "cloudevents", Consume: "sales.in", Publish: "sales.out"},
		{Name: "Encode", Type: "proto", Consume: "encode.in", Publish: "encode.out", ProtoType: "example.com/catalog/pb.Entry"},
		{Name: "Archive", Type: "raw", Consume: "archive.in"},
		{Name: "Audit", Type: "json", Consume: "audit.in", Publish: "archive.in"},
	}
	p.Schemas = []Schema{{Name: "Report", Properties: "author:string:required,tags:array"}}
	p.Endpoints = []Endpoint{{Name: "Reports", Method: "Post", Response: "Report", Publish: "archive.in"}}
	doc := eventsOf(t, p)
	archive := doc.Channels["archive.in"]
	if len(archive.Messages) != 2 || doc.Operations["receive.archive.in"].Kind != "raw" {
		t.Fatalf("shared topic lost a producer or consumer: %+v", archive)
	}
	http := archive.Messages["http.postReports"]
	if http.OperationID != "postReports" || http.Examples[0].Payload["author"] != "example" || http.Payload["additionalProperties"] != false {
		t.Fatalf("did not use default HTTP route and request schema: %+v", http)
	}
	for _, name := range []string{"sales.in", "sales.out"} {
		msg := doc.Channels[name].Messages["handler.forward"]
		if msg.ContentType != "application/cloudevents+json" || msg.Payload["type"] != "object" {
			t.Fatalf("CloudEvent %s: %+v", name, msg)
		}
	}
	for _, name := range []string{"encode.in", "encode.out"} {
		msg := doc.Channels[name].Messages["handler.encode"]
		if msg.ProtoType != p.Handlers[1].ProtoType || msg.Payload != nil || msg.ContentType != "application/json" {
			t.Fatalf("protobuf %s: %+v", name, msg)
		}
	}
}

func TestEventDocumentStableAndIndependentOfRuntime(t *testing.T) {
	p := project(t, "orders")
	before, err := p.AsyncAPI()
	if err != nil {
		t.Fatal(err)
	}
	p.Runtime.Secrets = []string{"CUSTOM_SIGNING_KEY"}
	p.Runtime.Auth = "bearer"
	p.Module = "example.com/confidential/shop"
	t.Setenv("CUSTOM_SIGNING_KEY", "never-export-this")
	after, err := p.AsyncAPI()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || bytes.Contains(after, []byte("never-export-this")) {
		t.Fatal("runtime or module settings leaked into the public event contract")
	}
	p.Handlers = []Handler{{Name: "Unsafe", Type: "raw", Consume: "bad/topic"}}
	if _, err := p.AsyncAPI(); err == nil {
		t.Fatal("export bypassed topic validation")
	}
}

func TestCheckEventsFindsPublisherDrift(t *testing.T) {
	p := project(t, "catalog")
	p.WithSimulator = true
	p.Endpoints = []Endpoint{{Name: "Import", Method: "post", Publish: "import.in"}}
	p.Handlers = append(p.Handlers, Handler{Name: "Forward", Type: "cloudevents", Consume: "source.in", Publish: "source.out"})
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	for file, address := range map[string]string{
		apiHandlers + "/product_resource.go": "products.changed",
		apiHandlers + "/postimport.go":       "import.in",
		"internal/simulator/simulator.go":    "simulator.input",
		"handlers/forward.go":                "source.out",
	} {
		t.Run(file, func(t *testing.T) {
			dir := t.TempDir()
			edited := maps.Clone(plan)
			edited[file] = bytes.ReplaceAll(edited[file], []byte(address), []byte("unexpected"))
			if err := edited.WriteNew(dir); err != nil {
				t.Fatal(err)
			}
			if err := CheckEvents(dir, plan); err == nil || !strings.Contains(err.Error(), address) {
				t.Fatalf("missed changed topic %s in %s: %v", address, file, err)
			}
		})
	}
	dir := t.TempDir()
	const api = apiHandlers + "/api.go"
	edited := maps.Clone(plan)
	edited[api] = bytes.ReplaceAll(edited[api], []byte("POST /import"), []byte("POST /other"))
	if err := edited.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	if err := CheckEvents(dir, plan); err == nil || !strings.Contains(err.Error(), "import.in") {
		t.Fatalf("missed moved publisher route: %v", err)
	}
}

func TestAPIWeaverInfoRegistration(t *testing.T) {
	const api = apiHandlers + "/api.go"
	plan := render(t, "api")
	for _, tt := range []struct {
		call  string
		valid bool
	}{
		{"h.Register(mux)", true}, {"h.InfoHandler.Register(mux)", true},
		{"other.Register(mux)", false}, {"// h.Register(mux)", false},
	} {
		actual := maps.Clone(plan)
		actual[api] = bytes.ReplaceAll(actual[api], []byte("h.Register(mux)"), []byte(tt.call))
		dir := t.TempDir()
		if err := actual.WriteNew(dir); err != nil {
			t.Fatal(err)
		}
		if err := CheckWiring(dir, plan); (err == nil) != tt.valid {
			t.Errorf("registration %q: %v", tt.call, err)
		}
	}
	withoutDocs := maps.Clone(plan)
	delete(withoutDocs, eventEmbed)
	delete(withoutDocs, AsyncAPIFile)
	dir := t.TempDir()
	if err := withoutDocs.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	if err := CheckEvents(dir, plan); err == nil || err == ErrNoEventContract {
		t.Fatalf("treated a broken import as a legacy project: %v", err)
	}
}

func TestEndpointAvoidsAPIWeaverMethodCollisions(t *testing.T) {
	plan := render(t, "api")
	for _, id := range []string{"errors", "APIError", "internalServerError", "BadRequestError", "UnauthorizedError"} {
		e := Endpoint{Name: "Custom", OperationID: id}
		if err := e.Add(maps.Clone(plan)); err == nil || !strings.Contains(err.Error(), "--operation-id") {
			t.Errorf("accepted conflicting operation %s: %v", id, err)
		}
	}
	// This produces HandleRegister and leaves h.Register unshadowed.
	if err := (Endpoint{Name: "Enroll", OperationID: "register"}).Add(plan); err != nil {
		t.Fatal(err)
	}
}

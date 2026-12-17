package scaffold

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// PublishedRequests lists explicit HTTP inputs for a custom service.
// Ignore templated paths here. A newcomer cannot infer the required IDs.
func (p Project) PublishedRequests() []Endpoint {
	var rows []Endpoint
	for _, e := range p.Endpoints {
		if e.Contract != nil || e.Publish == "" || ValidateIdentifier(e.Name) != nil {
			continue
		}
		e = e.defaults()
		args, err := pathParams(e.Path)
		if e.Method == "post" && err == nil && len(args) == 0 {
			rows = append(rows, e)
		}
	}
	return rows
}

// FirstDelivery explains how to reach this running process. hatch try uses a
// separate in-memory service and will never populate another dashboard.
func (p Project) FirstDelivery() string {
	if p.WithSimulator {
		return "The simulator publishes messages while this service runs. Watch the handler counters in Overview."
	}
	if p.Scenario != "" {
		return "In your service folder, run hatch exercise to submit the local business scenario. Choose one of its requests here."
	}
	publishes := p.Submissions()
	for _, e := range p.Endpoints {
		publishes = publishes || e.Publish != ""
	}
	for _, r := range p.Resources {
		publishes = publishes || r.Publish != ""
	}
	if publishes && p.WithInfraEndpoints {
		return "In your service folder, run hatch config and open the API explorer. Send a request to an endpoint that publishes a message, then select that request in Live flow."
	}
	if publishes {
		return "Send a request to an application route that publishes an event. Run hatch api routes in your service folder to find a route."
	}
	if p.Transport == "channel" {
		return "This channel only receives messages from inside the service. Add a publisher or choose a shared transport to receive external messages. hatch try runs in a separate process."
	}
	return "Send a message from a publisher on the same transport to a topic in Overview. hatch try runs in a separate process."
}

// Keep pasted commands short enough for terminal input buffers. The console
// and hatch request --sample can use the full bounded body directly.
const inlineExampleLimit = 2048

// SampleMessage and SampleRequest are used in both terminal output and the
// project README. Show commands that work with the selected feature set.
func (p Project) SampleMessage() string {
	switch {
	case p.Scenario != "":
		return "hatch try " + p.ScenarioTopic() + " --example"
	case p.Orders():
		return `hatch try orders.created --data '{"id":"demo","sku":"clay","quantity":3,"unit_price_cents":1299}'`
	case p.Template == "cache":
		return `hatch try cache.put --data '{"key":"greeting","value":"hello","ttl_seconds":60}'`
	case p.Worker():
		return `hatch try jobs.in --data '{"id":"one","message":"hello"}'`
	case p.Examples():
		return `hatch try example.input --data '{"id":"one","name":"hello"}'`
	case p.WithSimulator:
		return `hatch try simulator.input --data '{"id":"one","sequence":1}'`
	}
	for _, h := range p.Handlers {
		if h.ProtoType == ParcelType && h.Consume != "" {
			return fmt.Sprintf(`hatch try %s --data '{"trackingId":"CX-1050","depot":"CGN","pieces":2}'`, h.Inputs()[0])
		}
		if h.ProtoType != "" || h.Consume == "" {
			continue
		}
		if h.Type == "json" {
			for _, e := range p.Endpoints {
				if e.Publish == h.Inputs()[0] {
					if data := p.sampleBody(e); data != "" {
						if len(data) > inlineExampleLimit {
							return ""
						}
						return fmt.Sprintf("hatch try %s --data '%s'", h.Inputs()[0], data)
					}
				}
			}
		}
		flags := ""
		if h.Type == "cloudevents" {
			flags = " --cloudevent"
		}
		return fmt.Sprintf(`hatch try %s%s --data '{"id":"one"}'`, h.Inputs()[0], flags)
	}
	return ""
}

// RequestExample is an application request with synthetic values. The console
// sends these fields directly. Only the CLI hints need shell formatting.
type RequestExample struct {
	Operation       string            `json:"operation,omitempty"`
	Headers         map[string]string `json:"-"`
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	Status          int               `json:"status"`
	Publishes       bool              `json:"publishes"`
	Body            string            `json:"-"`
	WaitsForReceipt bool              `json:"-"`
	flags           string
}

func (p Project) SampleRequest() string {
	if p.Scenario != "" {
		return "hatch exercise"
	}
	r := p.FirstRequest()
	if r.Method == "" {
		return ""
	}
	if r.Operation != "" {
		command := "hatch request --operation " + r.Operation + " -i"
		if p.Distributed() && r.Method != "GET" {
			command += " --key demo-1"
		}
		return command
	}
	if r.Method == "GET" {
		return "hatch request " + r.Path
	}
	cmd := fmt.Sprintf("hatch request %s %s", r.Method, r.Path)
	if r.WaitsForReceipt {
		cmd += " --wait"
	}
	kvWrite := p.WithKVAPI && r.Method == "PUT" && r.Path == "/kv/greeting"
	if p.Distributed() && !kvWrite {
		cmd += " --key demo-1"
	}
	cmd += r.flags
	if len(r.Body) > inlineExampleLimit {
		return cmd + " --sample"
	}
	if r.Body != "" {
		cmd += " --data '" + r.Body + "'"
	}
	return cmd
}

func (p Project) FirstRequest() RequestExample {
	if p.Scenario != "" || !p.WithAPIWeaver {
		return RequestExample{}
	}
	// An explicitly selected template keeps its own introductory operation.
	// Optional example handlers and Redis must not replace a caller's POST.
	submit := func(path, body string) RequestExample {
		return RequestExample{Method: "POST", Path: path, Body: body, flags: " -i", WaitsForReceipt: true, Status: http.StatusAccepted, Publishes: true}
	}
	example := func() RequestExample { return submit("/examples", `{"name":"hello"}`) }
	greeting := RequestExample{Method: "PUT", Path: "/kv/greeting", flags: " --include", Body: `{"value":"hello","ttl_seconds":60}`, Status: http.StatusNoContent}
	switch {
	case p.Orders():
		return submit("/orders", `{"sku":"clay","quantity":3,"unit_price_cents":1299}`)
	case p.Template == "api" && p.Examples():
		return example()
	case p.Template == "cache" && p.WithKVAPI:
		return greeting
	case p.CatalogProducts():
		return RequestExample{Method: "POST", Path: "/products", Body: `{"sku":"clay","title":"Sculpting clay","price_cents":1299}`, Status: http.StatusCreated, Publishes: true}
	}
	for _, r := range p.Resources {
		if params, err := pathParams(r.Route()); err == nil && len(params) == 0 {
			if data := exampleBody(Schema{Name: r.Name + "Input", Properties: r.Properties, Fields: r.Fields, Type: "requests"}); data != "" {
				return RequestExample{Method: "POST", Path: r.Route(), flags: " -i", Body: data, Status: http.StatusCreated, Publishes: r.Publish != ""}
			}
			return RequestExample{Method: "GET", Path: r.Route(), Status: http.StatusOK}
		}
	}
	// Imported operations supply synthetic parameters for the complete
	// contract. Prefer a local read over a write and skip disabled previews.
	for _, method := range []string{"get", "post"} {
		for _, e := range p.Endpoints {
			if e.Contract == nil || e.Method != method || p.Distributed() && e.Publish == "" {
				continue
			}
			if ValidateIdentifier(routeOperationName(e.OperationID)) != nil || e.Contract.validate(e) != nil {
				continue
			}
			if r, err := e.routeExample(); err == nil {
				return r
			}
		}
	}
	// Never guess a path parameter or suggest a destructive operation.
	for _, method := range []string{"post", "get"} {
		for _, raw := range p.Endpoints {
			if raw.Contract != nil {
				continue
			}
			if ValidateIdentifier(raw.Name) != nil {
				continue
			}
			e := raw.defaults()
			if e.Method != method {
				continue
			}
			if args, err := pathParams(e.Path); err != nil || len(args) > 0 {
				continue
			}
			if method == "get" {
				return RequestExample{Method: "GET", Path: e.Path, Status: http.StatusOK}
			}
			r := RequestExample{Method: "POST", Path: e.Path, flags: " -i", Status: e.successStatus(), Publishes: e.Publish != ""}
			if e.RequestBody {
				r.Body = p.sampleBody(e)
				if r.Body == "" {
					continue
				}
			}
			return r
		}
	}
	if p.Examples() {
		return example()
	}
	if p.WithKVAPI {
		return greeting
	}
	if p.WithInfraEndpoints {
		return RequestExample{Method: "GET", Path: "/readyz", Status: http.StatusOK}
	}
	return RequestExample{}
}

// Use the schema generator's own bounded example. Never take sample values
// from a pasted customer payload or substitute an untrusted free-form string.
func exampleBody(s Schema) string {
	// Bound compact input before expansion. Structured fields have a separate
	// budget for the complete tree and the generated JSON example.
	if len(s.Properties) > 8192 {
		return ""
	}
	example, err := s.generate(Files{})
	if err != nil {
		return ""
	}
	raw, err := json.Marshal(example)
	if err != nil || len(raw) > 64<<10 || strings.ContainsAny(string(raw), "'\n\r") {
		return ""
	}
	return string(raw)
}

func (p Project) sampleBody(e Endpoint) string {
	if e.Contract != nil {
		if !e.Contract.CanAccept(e.Method) {
			return ""
		}
		payload, err := routeEventBody(e.Contract)
		if err != nil {
			return ""
		}
		raw, err := json.Marshal(payload.example)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	if e.Request == "" {
		return `{"id":"one"}`
	}
	for _, s := range p.Schemas {
		if s.Name == e.Request {
			return exampleBody(s)
		}
	}
	for _, r := range p.Resources {
		if r.Name+"Input" == e.Request {
			return exampleBody(Schema{Name: e.Request, Type: "requests", Properties: r.Properties, Fields: r.Fields})
		}
	}
	return ""
}

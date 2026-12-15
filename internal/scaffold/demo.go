package scaffold

import "fmt"

// SampleMessage and SampleRequest are used in both terminal output and the
// project README. Show commands that work with the selected feature set.
func (p Project) SampleMessage() string {
	switch {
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
		if h.ProtoType != "" {
			continue
		}
		flags := ""
		if h.Type == "cloudevents" {
			flags = " --cloudevent"
		}
		return fmt.Sprintf(`hatch try %s%s --data '{"id":"one"}'`, h.Consume, flags)
	}
	return ""
}

func (p Project) SampleRequest() string {
	switch {
	case !p.WithAPIWeaver:
		return ""
	case p.Orders():
		return `curl -i http://localhost:8080/orders -H 'Content-Type: application/json' -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'`
	case p.Examples():
		return `curl -i http://localhost:8080/examples -H 'Content-Type: application/json' -d '{"name":"hello"}'`
	case p.WithKVAPI:
		return `curl -i -X PUT http://localhost:8080/kv/greeting -H 'Content-Type: application/json' -d '{"value":"hello","ttl_seconds":60}'`
	case len(p.Resources) > 0:
		if p.Template == "catalog" && p.Resources[0].Name == "Product" {
			return `curl -i http://localhost:8080/products -H 'Content-Type: application/json' -d '{"sku":"clay","title":"Sculpting clay","price_cents":1299}'`
		}
		return "curl -i http://localhost:8080" + p.Resources[0].Route()
	case p.WithInfraEndpoints:
		return "curl -i http://localhost:8080/readyz"
	default:
		return ""
	}
}

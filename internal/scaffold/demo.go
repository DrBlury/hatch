package scaffold

import "fmt"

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
		flags := ""
		if h.Type == "cloudevents" {
			flags = " --cloudevent"
		}
		return fmt.Sprintf(`hatch try %s%s --data '{"id":"one"}'`, h.Inputs()[0], flags)
	}
	return ""
}

func (p Project) SampleRequest() string {
	switch {
	case p.Scenario != "":
		return "hatch exercise"
	case !p.WithAPIWeaver:
		return ""
	case p.Orders():
		return `hatch request POST /orders --wait -i --data '{"sku":"clay","quantity":3,"unit_price_cents":1299}'`
	case p.Examples():
		return `hatch request POST /examples --wait -i --data '{"name":"hello"}'`
	case p.WithKVAPI:
		return `hatch request PUT /kv/greeting --include --data '{"value":"hello","ttl_seconds":60}'`
	case len(p.Resources) > 0:
		if p.CatalogProducts() {
			return `hatch request POST /products --data '{"sku":"clay","title":"Sculpting clay","price_cents":1299}'`
		}
		return "hatch request " + p.Resources[0].Route()
	case p.WithInfraEndpoints:
		return "hatch request /readyz"
	default:
		return ""
	}
}

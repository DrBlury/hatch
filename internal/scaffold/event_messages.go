package scaffold

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

type eventBody struct {
	schema  object
	example object
}

// Only copy self-contained schemas from this generation plan. OpenAPI files
// containing relative references cannot be embedded verbatim in AsyncAPI.
func (p Project) eventSchemas(out Files) (map[string]eventBody, error) {
	bodies := map[string]eventBody{}
	specs := append([]Schema(nil), p.Schemas...)
	if p.Orders() {
		specs = append(specs, Schema{Name: "OrderRequest", Type: "requests"})
	} else if p.Submissions() {
		specs = append(specs, Schema{Name: "ExampleRequest", Type: "requests"})
	}
	for _, r := range p.Resources {
		specs = append(specs, Schema{Name: r.Name + "Input", Type: "requests"})
	}
	for _, s := range specs {
		if s.Type == "" {
			s.Type = "types"
		}
		var schema object
		file := schemas + s.Type + "/" + s.Name + ".yml"
		if err := yaml.Unmarshal(out[file], &schema); err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		example, _ := schema["example"].(object)
		delete(schema, "example")
		bodies[s.Name] = eventBody{schema, example}
	}
	for _, r := range p.Resources {
		input := bodies[r.Name+"Input"]
		bodies[r.Name] = eventBody{
			schema: payload(object{
				"id": object{"type": "string"}, "revision": object{"type": "integer", "minimum": 1},
				"data": input.schema,
			}, "id", "revision", "data"),
			example: object{"id": "record-42", "revision": 1, "data": input.example},
		}
	}
	return bodies, nil
}

func payload(properties object, required ...string) object {
	return object{"type": "object", "properties": properties, "required": required}
}

func jsonMessage(schema, example object) object {
	if schema == nil {
		schema = object{"type": "object"}
	}
	msg := object{"x-hatch-kind": "json", "contentType": "application/json", "payload": schema}
	if example != nil {
		msg["examples"] = []object{{"payload": example}}
	}
	return msg
}

func changeMessage(record eventBody) object {
	action := object{"type": "string", "enum": []string{"created", "updated", "deleted"}}
	return jsonMessage(
		payload(object{"action": action, "record": record.schema}, "action", "record"),
		object{"action": "created", "record": record.example},
	)
}

const structMessage = "google.golang.org/protobuf/types/known/structpb.Struct"

func (p Project) handlerMessage(h Handler, address string) object {
	switch h.Type {
	case "json":
		return jsonMessage(nil, nil)
	case "raw":
		return object{"x-hatch-kind": h.Type, "contentType": "application/octet-stream"}
	case "proto":
		// Protoflow uses protojson.Unmarshal and protojson.Marshal on the wire.
		binding := h.parcelBinding(p.Module)
		typ := binding.ProtoPackage() + "." + binding.Message()
		msg := object{"x-hatch-kind": h.Type, "contentType": "application/json",
			"x-hatch-encoding": "protojson", "x-hatch-proto-type": typ}
		if h.ProtoType == ParcelType {
			msg["x-hatch-proto-message"] = "shipping.v1.ParcelScan"
			msg["examples"] = []object{{"payload": object{"trackingId": "CX-1050", "depot": "CGN", "pieces": 2, "sequence": 0, "labels": []string{"fragile"}}}}
		}
		if typ == structMessage {
			msg["payload"] = object{"type": "object"}
			msg["examples"] = []object{{"payload": object{"id": "demo", "message": "hello"}}}
		}
		return msg
	case "cloudevents":
		return object{"x-hatch-kind": h.Type, "contentType": "application/cloudevents+json",
			"payload": payload(object{
				"specversion": object{"type": "string"}, "type": object{"type": "string", "enum": []string{address}},
				"id": object{"type": "string"}, "source": object{"type": "string"},
			}, "specversion", "type", "id", "source")}
	default:
		return starterMessage(address)
	}
}

// These examples describe the message after each adapter has transformed it.
// In particular, POST /orders injects the ID before publishing.
func starterMessage(address string) object {
	text := object{"type": "string"}
	nonempty := object{"type": "string", "minLength": 1}
	positive := object{"type": "integer", "minimum": 1}
	switch address {
	case "jobs.in":
		return jsonMessage(payload(object{"id": nonempty, "message": nonempty}, "id", "message"),
			object{"id": "job-42", "message": "Build the weekly report"})
	case "cache.put":
		ttl := object{"type": "integer", "minimum": 0, "maximum": 2592000}
		return jsonMessage(payload(object{"key": nonempty, "value": text, "ttl_seconds": ttl}, "key", "value"),
			object{"key": "greeting", "value": "hello", "ttl_seconds": 300})
	case "cache.stored":
		return jsonMessage(payload(object{"key": nonempty}, "key"), object{"key": "greeting"})
	case "orders.created":
		return jsonMessage(payload(object{
			"id": object{"type": "string", "minLength": 1, "maxLength": 128}, "sku": object{"type": "string", "minLength": 1, "maxLength": 80},
			"quantity":         object{"type": "integer", "minimum": 1, "maximum": 10000},
			"unit_price_cents": object{"type": "integer", "minimum": 1, "maximum": 100000000},
		}, "id", "sku", "quantity", "unit_price_cents"),
			object{"id": "order-42", "sku": "clay", "quantity": 3, "unit_price_cents": 1299})
	case "orders.priced":
		return jsonMessage(payload(object{
			"id": object{"type": "string", "minLength": 1, "maxLength": 128}, "sku": object{"type": "string", "minLength": 1, "maxLength": 80},
			"quantity": object{"type": "integer", "minimum": 1, "maximum": 10000}, "total_cents": object{"type": "integer", "minimum": 1, "maximum": 1000000000000},
			"correlation_id": text,
			"state":          object{"type": "string", "enum": []string{"priced"}},
		}, "id", "sku", "quantity", "total_cents", "state"),
			object{"id": "order-42", "sku": "clay", "quantity": 3, "total_cents": 3897, "state": "priced"})
	case "example.input":
		schema := payload(object{"id": nonempty, "name": text, "message": text}, "id")
		schema["anyOf"] = []object{payload(object{"name": nonempty}, "name"), payload(object{"message": nonempty}, "message")}
		return jsonMessage(schema, object{"id": "example-42", "name": "Ada", "message": "Welcome"})
	case "example.output":
		return jsonMessage(payload(object{"id": nonempty, "name": nonempty, "correlation_id": text, "state": object{"type": "string", "enum": []string{"processed"}}},
			"id", "name", "state"), object{"id": "example-42", "name": "Ada", "state": "processed"})
	case "simulator.input":
		return jsonMessage(payload(object{"id": nonempty, "sequence": positive}, "id", "sequence"),
			object{"id": "simulation-42", "sequence": 1})
	case "simulator.output":
		return jsonMessage(payload(object{"id": nonempty, "sequence": positive, "processed": object{"type": "boolean", "enum": []bool{true}}},
			"id", "sequence", "processed"), object{"id": "simulation-42", "sequence": 1, "processed": true})
	default:
		return jsonMessage(nil, nil)
	}
}

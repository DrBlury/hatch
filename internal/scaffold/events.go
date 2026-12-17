package scaffold

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

const (
	eventDir     = "internal/eventcontract"
	eventEmbed   = eventDir + "/embed.go"
	AsyncAPIFile = eventDir + "/asyncapi.json"
)

// AsyncAPI replays the project in memory. This gives export, generation and
// drift checks the same registration and API validation as hatch init.
func (p Project) AsyncAPI() ([]byte, error) {
	plan, err := p.Render()
	if err != nil {
		return nil, err
	}
	return plan[AsyncAPIFile], nil
}

type eventTopic struct {
	messages map[string]object
	sources  []string
	consumer string
	forward  []string
	input    object
}

type eventTopics map[string]*eventTopic

func (topics eventTopics) channel(address string) *eventTopic {
	if topics[address] == nil {
		topics[address] = &eventTopic{messages: make(map[string]object)}
	}
	return topics[address]
}

func (topics eventTopics) send(address, key string, message object, sources ...string) {
	channel := topics.channel(address)
	channel.messages[key] = message
	channel.sources = append(channel.sources, sources...)
}

func (p Project) renderEvents(out Files) ([]byte, error) {
	topics := eventTopics{}
	registrations, err := out.registeredHandlers("")
	if err != nil {
		return nil, err
	}
	custom := map[string]Handler{}
	for _, h := range p.Handlers {
		custom[h.Lower()] = h
	}
	for _, h := range registrations {
		inputs, outputs := handlerTopics(h.consume), handlerTopics(h.publish)
		for _, address := range inputs {
			channel := topics.channel(address)
			channel.consumer = h.name
			channel.forward = outputs
			source, _, _ := strings.Cut(address, subscriptionMarker)
			channel.input = p.handlerMessage(custom[h.name], source)
		}
		for _, address := range outputs {
			msg := p.handlerMessage(custom[h.name], address)
			if len(inputs) > 1 || len(outputs) > 1 {
				msg["x-hatch-inputs"] = inputs
			}
			topics.send(address, "handler."+h.name, msg, "handler "+h.name)
		}
	}
	if p.WithSimulator {
		topics.send("simulator.input", "simulator", starterMessage("simulator.input"), "simulator")
	}
	if p.Orders() {
		msg := starterMessage("orders.created")
		msg["x-hatch-operation-id"] = "createOrder"
		topics.send("orders.created", "submit", msg, "POST /orders")
	} else if p.Submissions() {
		msg := starterMessage("example.input")
		msg["x-hatch-operation-id"] = "createExample"
		topics.send("example.input", "submit", msg, "POST /examples")
	}

	if p.Scenario != "" {
		msg, err := p.scenarioEvent(out)
		if err != nil {
			return nil, err
		}
		topics.send(p.ScenarioTopic(), "command", msg, "POST "+p.ScenarioPath()+"/{scope}/commands")
	}
	schemas, err := p.eventSchemas(out)
	if err != nil {
		return nil, err
	}
	for _, r := range p.Resources {
		if r.Publish == "" {
			continue
		}
		item := r.Route() + "/{id}"
		msg := changeMessage(schemas[r.Name])
		upper := strings.ToUpper(r.Name[:1]) + r.Name[1:]
		msg["x-hatch-operation-ids"] = []string{"create" + upper, "replace" + upper, "delete" + upper}
		topics.send(r.Publish, "resource."+r.Name, msg,
			"POST "+r.Route(), "PUT "+item, "DELETE "+item)
	}
	for _, e := range p.Endpoints {
		if e.Publish == "" {
			continue
		}
		e = e.defaults()
		body := schemas[e.Request]
		if e.Contract != nil {
			body, err = routeEventBody(e.Contract)
			if err != nil {
				return nil, err
			}
		}
		msg := jsonMessage(body.schema, body.example)
		msg["x-hatch-operation-id"] = e.OperationID
		topics.send(e.Publish, "http."+e.OperationID, msg, strings.ToUpper(e.Method)+" "+e.Path)
	}

	routes := p.SubscriptionQueues()
	for source, queues := range routes {
		parent := topics.channel(source)
		if len(parent.messages) == 0 {
			parent.messages["subscription"] = maps.Clone(topics[queues[0]].input)
		}
		for _, queue := range queues {
			for key, msg := range parent.messages {
				routed := maps.Clone(msg)
				// HTTP publishes once to the logical topic. The queue makes the copies.
				delete(routed, "x-hatch-operation-id")
				delete(routed, "x-hatch-operation-ids")
				routed["x-hatch-inputs"] = []string{source}
				topics[queue].messages[key] = routed
			}
		}
	}
	channels, operations := object{}, object{}
	for address, ch := range topics {
		// If we only consume this topic, document the reader's input. When a
		// publisher exists its output (often more specific) is authoritative.
		if len(ch.messages) == 0 {
			ch.messages["handler."+ch.consumer] = ch.input
		}
		ref := "#/channels/" + address
		var messages []object
		for _, key := range slices.Sorted(maps.Keys(ch.messages)) {
			ch.messages[key]["name"] = address + "." + key
			messages = append(messages, object{"$ref": ref + "/messages/" + key})
		}
		channels[address] = object{"address": address, "messages": ch.messages}
		operation := func(action, summary string) object {
			op := object{"action": action, "channel": object{"$ref": ref}, "messages": messages, "summary": summary}
			operations[action+"."+address] = op
			return op
		}
		if len(ch.sources) > 0 {
			slices.Sort(ch.sources)
			op := operation("send", "Publish to "+address+" from "+strings.Join(ch.sources, ", "))
			op["x-hatch-sources"] = ch.sources
		}
		if ch.consumer != "" {
			op := operation("receive", "Consume "+address+" in handler "+ch.consumer)
			op["x-hatch-handler"] = ch.consumer
			if len(ch.forward) == 1 {
				op["x-hatch-forward"] = ch.forward[0]
			} else if len(ch.forward) > 1 {
				op["x-hatch-forwards"] = ch.forward
			}
			op["x-hatch-kind"] = ch.input["x-hatch-kind"]
			if typ, ok := ch.input["x-hatch-proto-type"]; ok {
				op["x-hatch-proto-type"] = typ
			}
			if message, ok := ch.input["x-hatch-proto-message"]; ok {
				op["x-hatch-proto-message"] = message
				op["x-hatch-encoding"] = ch.input["x-hatch-encoding"]
			}
		}
	}
	doc := object{
		"asyncapi": "3.0.0",
		"info": object{"title": p.ProjectName + " events", "version": "1.0.0",
			"description": "Application messages and logical Protoflow topics generated from hatch.yaml. Actions are from this service’s perspective."},
		"x-hatch-transport": p.Transport,
		"channels":          channels,
		"operations":        operations,
	}
	if len(routes) > 0 {
		doc["x-hatch-subscriptions"] = routes
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

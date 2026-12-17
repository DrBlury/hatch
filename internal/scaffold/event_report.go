package scaffold

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// EventReport is the part of the generated document used by the CLI and TUI.
type EventReport struct {
	Subscriptions map[string][]string `json:"x-hatch-subscriptions"`
	Channels      map[string]struct {
		Messages map[string]struct {
			Examples []struct{ Payload json.RawMessage }
			Inputs   []string `json:"x-hatch-inputs"`
		}
	}
	Operations map[string]struct {
		Sources   []string `json:"x-hatch-sources"`
		Handler   string   `json:"x-hatch-handler"`
		Forward   string   `json:"x-hatch-forward"`
		Forwards  []string `json:"x-hatch-forwards"`
		Kind      string   `json:"x-hatch-kind"`
		ProtoType string   `json:"x-hatch-proto-type"`
	}
}

func (p Project) EventReport() (EventReport, error) {
	raw, err := p.AsyncAPI()
	if err != nil {
		return EventReport{}, err
	}
	var report EventReport
	err = json.Unmarshal(raw, &report)
	return report, err
}

func (doc EventReport) Topics() []string { return slices.Sorted(maps.Keys(doc.Channels)) }

// Destinations returns the configured publish order, including older
// contracts where a handler could only forward to a single topic.
func (doc EventReport) Destinations(name string) []string {
	if groups := doc.Subscriptions[name]; len(groups) > 0 {
		return slices.Clone(groups)
	}
	reader := doc.Operations["receive."+name]
	if reader.Forward != "" {
		return []string{reader.Forward}
	}
	return reader.Forwards
}

// Upstream identifies each source topic of a routed message. Several
// independent handlers can publish to the same destination.
func (doc EventReport) Upstream(name string) []string {
	var sources []string
	for _, msg := range doc.Channels[name].Messages {
		sources = append(sources, msg.Inputs...)
	}
	slices.Sort(sources)
	return slices.Compact(sources)
}

// Example returns a documented payload, without inventing fields for a
// handler that has no declared schema.
func (doc EventReport) Example(name string) (json.RawMessage, error) {
	channel, ok := doc.Channels[name]
	if !ok {
		return nil, fmt.Errorf("unknown topic %q, run hatch events to list topics", name)
	}
	if len(channel.Messages) != 1 {
		return nil, fmt.Errorf("topic %q has multiple message types, inspect hatch events --json", name)
	}
	for _, msg := range channel.Messages {
		if len(msg.Examples) == 1 {
			return msg.Examples[0].Payload, nil
		}
	}
	return nil, fmt.Errorf("topic %q has no generated JSON example", name)
}

// TryInput is an editable local test message. An empty Data field means that
// the developer must supply the payload, for example for a custom Go type.
type TryInput struct {
	Data  string
	Cloud bool
}

// A JSON object works for a generic Struct (ProtoJSON), JSON and raw
// subscribers. Preserve explicit payload selection for typed protobufs
// and CloudEvents, where an envelope or one exact schema is required.
func acceptsJSONObject(kind, message string) bool {
	return kind == "json" || kind == "raw" || kind == "proto" && message == structMessage
}

func (doc EventReport) TryInput(name string) (TryInput, error) {
	reader, ok := doc.Operations["receive."+name]
	if queues := doc.Subscriptions[name]; len(queues) > 0 {
		reader, ok = doc.Operations["receive."+queues[0]]
		for _, q := range queues[1:] {
			other, found := doc.Operations["receive."+q]
			if found && acceptsJSONObject(reader.Kind, reader.ProtoType) && acceptsJSONObject(other.Kind, other.ProtoType) {
				if reader.Kind != other.Kind {
					reader.Kind, reader.ProtoType = "json", ""
				}
				continue
			}
			if !found || other.Kind != reader.Kind || other.ProtoType != reader.ProtoType {
				return TryInput{}, fmt.Errorf("topic %q has subscriptions with different input types. Supply --data or try a single queue", name)
			}
		}
	}
	if !ok {
		return TryInput{}, fmt.Errorf("no registered consumer for %q, run hatch events to list topics", name)
	}
	input := TryInput{Cloud: reader.Kind == "cloudevents"}
	if len(doc.Channels[name].Messages) != 1 {
		return input, fmt.Errorf("topic %q has multiple message types, supply --data", name)
	}
	// CloudEvent inputs are the data member. The local runner adds the
	// envelope, including the event type and a fresh ID.
	if input.Cloud {
		input.Data = `{"id":"demo"}`
		return input, nil
	}
	if raw, err := doc.Example(name); err == nil {
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			return input, err
		}
		input.Data = b.String()
		return input, nil
	}
	switch reader.Kind {
	case "json":
		input.Data = `{"id":"demo"}`
	case "raw":
		// Raw relays preserve the bytes. A JSON object works for downstream
		// JSON and Struct consumers as well as a raw sink.
		if len(doc.Destinations(name)) > 0 {
			input.Data = `{"id":"demo"}`
		} else {
			input.Data = "hello"
		}
	case "proto":
		return input, fmt.Errorf("supply --data with ProtoJSON for %s", reader.ProtoType)
	default:
		return input, fmt.Errorf("no sample for %q, supply --data", name)
	}
	return input, nil
}

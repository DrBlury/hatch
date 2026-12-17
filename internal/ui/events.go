package ui

import (
	"fmt"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

// Keep the report in the wizard. Navigating, searching and animating should
// never replay a project on each frame.
func (m *wizard) loadEvents() error {
	if m.report.Channels != nil || m.options.Current == nil {
		return nil
	}
	report, err := m.options.Current.EventReport()
	if err != nil {
		return err
	}
	m.report = report
	return nil
}

func (m *wizard) eventFlow(topic string) string {
	sender := strings.Join(m.report.Operations["send."+topic].Sources, ", ")
	receiver, received := m.report.Operations["receive."+topic]
	if sender == "" {
		sender = "External producer"
	}
	end := "External consumer"
	if received {
		end = receiver.Handler + " (" + receiver.Kind + ")"
	}
	if next := m.report.Destinations(topic); len(next) > 0 {
		if len(m.report.Subscriptions[topic]) > 0 {
			end = "independent copies"
		}
		end += " → " + strings.Join(next, ", ")
	}
	return sender + " → " + topic + " → " + end
}

func (m *wizard) topicRows(consumersOnly bool) []item {
	var rows []item
	for _, topic := range m.report.Topics() {
		reader, receives := m.report.Operations["receive."+topic]
		groups := m.report.Subscriptions[topic]
		if !receives && len(groups) == 0 && consumersOnly {
			continue
		}
		row := item{id: topic, label: topic, detail: m.eventFlow(topic)}
		if len(groups) > 0 {
			row.note = fmt.Sprintf("%d independent copies", len(groups))
		} else if receives {
			row.note = reader.Handler + "  ·  " + reader.Kind
			if _, sends := m.report.Operations["send."+topic]; sends && !consumersOnly {
				row.note = "send + receive  ·  " + reader.Handler
			}
		} else {
			row.note = "send only"
		}
		rows = append(rows, row)
	}
	return rows
}

func (m *wizard) contractRows() []item {
	// The # prefix cannot collide with a valid topic name.
	var rows []item
	if m.current() == contracts {
		rows = m.topicRows(false)
	} else {
		if _, ok := m.report.Operations["receive."+m.topic]; ok || len(m.report.Subscriptions[m.topic]) > 0 {
			rows = append(rows, item{id: "#try", label: "Try locally", note: "Review the payload before running Go."})
		}
		for _, next := range m.report.Destinations(m.topic) {
			rows = append(rows, item{id: "#topic/" + next, label: "Follow event", note: next, detail: m.eventFlow(next)})
		}
		for _, source := range m.report.Upstream(m.topic) {
			rows = append(rows, item{id: "#topic/" + source, label: "View input", note: source, detail: m.eventFlow(source)})
		}
		if _, err := m.report.Example(m.topic); err == nil {
			rows = append(rows, item{id: "#example", label: "Print example", note: "Show the documented JSON payload.", detail: "hatch events --example " + m.topic})
		}
	}
	return append(rows,
		item{id: "#map", label: "Print event map", note: "Show every sender and consumer.", detail: "hatch events"},
		item{id: "#check", label: "Check for drift", note: "Verify AsyncAPI and Go wiring.", detail: "hatch events --check"},
		item{id: "#json", label: "Print AsyncAPI", note: "Show the complete JSON document.", detail: "hatch events --json"},
	)
}

func (m *wizard) selectEvent(topic string) {
	if m.topic == topic {
		return
	}
	delete(m.drafts, payload)
	// If there is no safe default, start with an empty editor. The developer
	// can still try a custom ProtoJSON message or select a producer's shape.
	sample, err := m.report.TryInput(topic)
	m.topic, m.cloud, m.data = topic, sample.Cloud, sample.Data
	if err != nil {
		m.editing = false
	}
}

func (m *wizard) chooseContract(id string) {
	if !strings.HasPrefix(id, "#") {
		m.topic = id
		m.goTo(1)
		return
	}
	if next, ok := strings.CutPrefix(id, "#topic/"); ok {
		m.topic = next
		m.open()
		return
	}
	if id == "#try" {
		topic := m.topic
		m.topic = ""
		m.begin("try", []step{event, payload, review})
		m.selectEvent(topic)
		m.goTo(1)
		return
	}
	m.operation = strings.TrimPrefix(id, "#")
	m.confirmed = true
}

func (m *wizard) eventHint() string {
	reader := m.report.Operations["receive."+m.topic]
	switch reader.Kind {
	case "cloudevents":
		return "Enter JSON data. Hatch adds the CloudEvent envelope."
	case "raw":
		return "Enter the original message text."
	case "proto":
		return fmt.Sprintf("Enter ProtoJSON for %s.", reader.ProtoType)
	default:
		return "Review or edit the JSON object before sending."
	}
}

type smokeWrite struct{ label, route, detail string }

// Match the single flow selected by hatch smoke. The project menu must make
// the actual write visible before dispatching the command.
func smokeTarget(p *scaffold.Project) smokeWrite {
	switch {
	case p == nil:
		return smokeWrite{}
	case p.Orders():
		return smokeWrite{"Write a sample order?", "POST /orders", "Creates an order on the running service and keeps its receipt."}
	case p.Submissions():
		return smokeWrite{"Write a sample job?", "POST /examples", "Creates a job on the running service and keeps its receipt."}
	case p.Template == "catalog":
		return smokeWrite{"Write a temporary product?", "POST /products", "Creates and then deletes one temporary product on the running service."}
	case p.WithKVAPI:
		return smokeWrite{"Write a temporary key?", "PUT /kv/{key}", "Creates and then deletes one temporary key on the running service."}
	default:
		return smokeWrite{}
	}
}

package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

func routeDetail(r scaffold.HTTPRoute) string {
	info := r.OperationID + "  ·  " + r.Auth
	if r.Publishes != "" {
		info += "  →  " + r.Publishes
	}
	if r.Summary != "" {
		info += "  ·  " + r.Summary
	}
	return info
}

func (m *wizard) routeRows() []item {
	var rows []item
	if m.current() == endpoints {
		for _, r := range m.routes {
			id := r.Method + " " + r.Path
			info := r.Auth + "  ·  " + r.OperationID
			if r.Publishes != "" {
				info = r.Auth + "  →  " + r.Publishes
			}
			rows = append(rows, item{id: id, label: r.Method + "  " + r.Path, note: info, detail: routeDetail(r)})
		}
	} else if topic := m.endpoint.Publishes; topic != "" {
		rows = append(rows, item{id: "#topic", label: "Follow event", note: topic, detail: "Inspect the message and consumer for " + topic + "."})
	}
	rows = append(rows, item{id: "#check", label: "Check contracts", note: "Verify HTTP and event links locally.", detail: "hatch contracts"})
	if m.options.Current.WithInfraEndpoints {
		rows = append(rows, item{id: "#live", label: "Compare live", note: "Compare with the running service.", detail: "hatch contracts --live   ·   Only public GET requests. No writes."})
	}
	return append(rows,
		item{id: "#list", label: "Print HTTP routes", note: "Show all operations in the terminal.", detail: "hatch api routes"},
		item{id: "#export", label: "Print OpenAPI", note: "Bundle the local document as JSON.", detail: "hatch api export"})
}

func (m *wizard) chooseRoute(id string) error {
	if !strings.HasPrefix(id, "#") {
		for _, r := range m.routes {
			if r.Method+" "+r.Path == id {
				m.endpoint = r
				m.goTo(1)
				return nil
			}
		}
		return fmt.Errorf("unknown route %q", id)
	}
	if id == "#topic" {
		if err := m.loadEvents(); err != nil {
			return err
		}
		topic := m.endpoint.Publishes
		if _, ok := m.report.Channels[topic]; !ok {
			return fmt.Errorf("missing topic %q, run hatch contracts", topic)
		}
		m.topic = topic
		m.begin("events", []step{contracts, topicActions})
		m.goTo(1)
		return nil
	}
	m.operation = strings.TrimPrefix(id, "#")
	m.confirmed = true
	return nil
}

func (m *wizard) previewMessage(lines []string, topic string, w, h int) []string {
	if h-len(lines) < 3 || w < 24 {
		return lines
	}
	example, err := m.report.Example(topic)
	if err != nil {
		return lines
	}
	var compact bytes.Buffer
	if json.Compact(&compact, example) != nil {
		return lines
	}
	lines = append(lines, "", faint.Render("╰─ ")+accent.Render("EXAMPLE"))
	for _, line := range note(strings.ReplaceAll(compact.String(), `,"`, `, "`), w-2, h-len(lines)) {
		lines = append(lines, "  "+mint.Render(line))
	}
	return lines
}

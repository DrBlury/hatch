package ui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/scaffold"
)

func TestBrowseContractAndTryCustomEvent(t *testing.T) {
	p, err := scaffold.LoadProject("../../examples/fulfillment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := launcher(t, &p)
	typeText(m, "/contracts")
	key(m, tea.KeyEnter)
	if m.current() != contracts || m.confirmed {
		t.Fatal(m.View())
	}
	typeText(m, "/shipments.in")
	if !strings.Contains(m.View(), "POST /shipments") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	if m.current() != topicActions || m.topic != "shipments.in" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	if m.current() != payload || !strings.Contains(m.input.Value(), "tracking_number") || strings.Contains(m.input.Value(), "\n") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyCtrlU)
	typeText(m, "bad JSON")
	key(m, tea.KeyEnter)
	if m.current() != payload || m.problem == nil || m.confirmed {
		t.Fatal("malformed JSON reached review")
	}
	key(m, tea.KeyCtrlU)
	typeText(m, `{"order_id":"42","tracking_number":"DE123"}`)
	key(m, tea.KeyEnter)
	if m.current() != review || m.confirmed {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	r := m.request()
	if !m.confirmed || r.Action != "try" || r.Topic != "shipments.in" || !strings.Contains(r.Data, "DE123") {
		t.Fatalf("unexpected request: %+v", r)
	}
}

func TestContractActionsAndExamples(t *testing.T) {
	p, _ := scaffold.Preset("orders")
	p.ProjectName, p.Module = "shop", "shop"
	for _, tt := range []struct{ query, operation string }{
		{"/drift", "check"}, {"/print asyncapi", "json"}, {"/print event map", "map"},
	} {
		m := launcher(t, &p)
		if err := m.chooseHome("events"); err != nil {
			t.Fatal(err)
		}
		typeText(m, tt.query)
		key(m, tea.KeyEnter)
		if !m.confirmed || m.action != "events" || m.operation != tt.operation {
			t.Fatalf("selection %s: %v", tt.query, m.request())
		}
	}
	m := launcher(t, &p)
	typeText(m, "/contracts")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	typeText(m, "/print example")
	key(m, tea.KeyEnter)
	if !m.confirmed || m.operation != "example" || m.topic != "orders.created" {
		t.Fatal(m.request())
	}
}

func TestTryInputsFromContract(t *testing.T) {
	for _, tt := range []struct{ preset, topic, field string }{
		{"worker", "jobs.in", "message"}, {"orders", "orders.created", "unit_price_cents"},
		{"orders", "orders.priced", "total_cents"}, {"cache", "cache.put", "ttl_seconds"},
		{"api", "example.input", "name"}, {"catalog", "products.changed", "record"},
		{"pipeline", "simulator.input", "sequence"}, {"pipeline", "simulator.output", "processed"},
	} {
		t.Run(tt.topic, func(t *testing.T) {
			p, _ := scaffold.Preset(tt.preset)
			p.ProjectName, p.Module = "demo", "demo"
			m := launcher(t, &p)
			typeText(m, "/try")
			key(m, tea.KeyEnter)
			typeText(m, "/"+tt.topic)
			key(m, tea.KeyEnter)
			var data map[string]any
			if err := json.Unmarshal([]byte(m.input.Value()), &data); err != nil || data[tt.field] == nil {
				t.Fatalf("bad default: %s (%v)", m.input.Value(), err)
			}
			key(m, tea.KeyEnter)
			if m.current() != review || m.confirmed {
				t.Fatal(m.View())
			}
		})
	}
}

func TestLiveSmokeRequiresExplicitReview(t *testing.T) {
	for _, tt := range []struct {
		preset        string
		withKV        bool
		route, impact string
	}{
		{"orders", true, "POST /orders", "keeps its receipt"},
		{"api", false, "POST /examples", "keeps its receipt"},
		{"catalog", true, "POST /products", "deletes one temporary product"},
		{"cache", false, "PUT /kv/{key}", "deletes one temporary key"},
		{"worker", false, "", ""}, {"minimal", false, "", ""},
	} {
		t.Run(tt.preset, func(t *testing.T) {
			p, _ := scaffold.Preset(tt.preset)
			p.ProjectName, p.Module = "demo", "demo"
			if tt.withKV {
				p.WithKVAPI, p.KV = true, "memory"
			}
			m := launcher(t, &p)
			if tt.route == "" {
				if slices.ContainsFunc(m.items(), func(row item) bool { return row.id == "smoke" }) {
					t.Fatal("unsupported live action")
				}
				return
			}
			typeText(m, "/smoke")
			key(m, tea.KeyEnter)
			if m.confirmed || m.current() != review || !strings.Contains(m.View(), tt.route) || !strings.Contains(m.View(), tt.impact) {
				t.Fatal(m.View())
			}
			key(m, tea.KeyCtrlR)
			if m.confirmed {
				t.Fatal("skipped confirmation")
			}
			key(m, tea.KeyDown)
			key(m, tea.KeyEnter)
			if m.confirmed || m.current() != home {
				t.Fatal("cancel failed")
			}
			typeText(m, "/smoke")
			key(m, tea.KeyEnter)
			key(m, tea.KeyEnter)
			if !m.confirmed || m.request().Action != "smoke" {
				t.Fatal(m.request())
			}
		})
	}
}

func TestReceiptLookupAndTemplateComparison(t *testing.T) {
	for _, tc := range []struct{ starter, path string }{{"orders", "/orders/"}, {"api", "/examples/"}, {"minimal", ""}, {"worker", ""}, {"catalog", ""}, {"cache", ""}} {
		t.Run(tc.starter, func(t *testing.T) {
			p, err := scaffold.Preset(tc.starter)
			if err != nil {
				t.Fatal(err)
			}
			p.ProjectName, p.Module = "studio", "studio"
			m := launcher(t, &p)
			typeText(m, "/diff")
			key(m, tea.KeyEnter)
			if !m.confirmed || m.request().Action != "diff" {
				t.Fatal(m.View())
			}
			m = launcher(t, &p)
			if tc.path == "" {
				if slices.ContainsFunc(m.items(), func(row item) bool { return row.id == "receipt" }) {
					t.Fatal("unavailable lookup in menu")
				}
				return
			}
			typeText(m, "/receipt")
			key(m, tea.KeyEnter)
			if m.current() != receiptID || m.confirmed {
				t.Fatal(m.View())
			}
			typeText(m, "//other.example")
			key(m, tea.KeyEnter)
			if m.problem == nil || m.current() != receiptID {
				t.Fatal("cross-origin lookup allowed")
			}
			key(m, tea.KeyCtrlU)
			typeText(m, "record-1")
			key(m, tea.KeyEnter)
			if m.current() != submissionID {
				t.Fatal(m.View())
			}
			typeText(m, "bad/id")
			key(m, tea.KeyEnter)
			if m.problem == nil || m.current() != submissionID {
				t.Fatal("bad request ID allowed")
			}
			key(m, tea.KeyCtrlU)
			typeText(m, "a:trace.42")
			key(m, tea.KeyEnter)
			if m.current() != review || m.confirmed || !strings.Contains(m.View(), "GET") || !strings.Contains(m.View(), "a:trace.42") {
				t.Fatal(m.View())
			}
			key(m, tea.KeyDown)
			key(m, tea.KeyEnter)
			key(m, tea.KeyCtrlU)
			typeText(m, tc.path+"record-2")
			key(m, tea.KeyEnter)
			if m.current() != submissionID || m.input.Value() != "" || m.requestID != "" {
				t.Fatal("previous request ID carried to a different submission")
			}
			key(m, tea.KeyEnter)
			if m.current() != review || !strings.Contains(m.View(), "record ID only") {
				t.Fatal(m.View())
			}
			key(m, tea.KeyCtrlR)
			if m.confirmed {
				t.Fatal("skipped review")
			}
			key(m, tea.KeyEnter)
			r := m.request()
			if !m.confirmed || r.Action != "receipt" || r.ReceiptPath != tc.path+"record-2" || r.RequestID != "" {
				t.Fatal("incorrect receipt lookup")
			}
		})
	}
}

func TestCompactReceiptReviewShowsBothIDs(t *testing.T) {
	p, _ := scaffold.Preset("orders")
	m := launcher(t, &p)
	m.width, m.height = 58, 17
	typeText(m, "/receipt")
	key(m, tea.KeyEnter)
	record, request := strings.Repeat("A", 26), strings.Repeat("B", 26)
	typeText(m, "/orders/"+record)
	key(m, tea.KeyEnter)
	typeText(m, request)
	key(m, tea.KeyEnter)
	screen := m.View()
	if !strings.Contains(screen, record) || !strings.Contains(screen, request) || !strings.Contains(screen, "GET  /orders/{id}") {
		t.Fatal(screen)
	}
	key(m, tea.KeyEnter)
	if !m.confirmed || m.request().RequestID != request || m.request().ReceiptPath != "/orders/"+record {
		t.Fatal("mismatched receipt")
	}
}

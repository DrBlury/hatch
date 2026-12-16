package ui

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/scaffold"
)

func TestMultiTopicHandlerWizard(t *testing.T) {
	m := &wizard{steps: handlerSteps, handler: scaffold.Handler{Type: "json"}, width: 90, height: 24}
	m.open()
	typeText(m, "Route")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	typeText(m, "orders.web, orders.shop")
	key(m, tea.KeyEnter)
	typeText(m, "stock,orders.shop")
	key(m, tea.KeyEnter)
	if m.current() != publish || m.problem == nil || !strings.Contains(m.problem.Error(), "loop") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyCtrlU)
	typeText(m, "stock, audit")
	key(m, tea.KeyEnter)
	if m.current() != review || m.confirmed || m.handler.Consume != "orders.web,orders.shop" || m.handler.Publish != "stock,audit" {
		t.Fatal(m.View())
	}
	for _, name := range []string{"orders.web", "orders.shop", "stock", "audit"} {
		if !strings.Contains(m.View(), name) {
			t.Errorf("missing %s in %s", name, m.View())
		}
	}
}

func TestFollowHandlerTopics(t *testing.T) {
	p, _ := scaffold.Preset("minimal")
	p.ProjectName, p.Module = "demo", "demo"
	p.Handlers = []scaffold.Handler{
		{Name: "Route", Type: "json", Consume: "orders.web,orders.shop", Publish: "stock,audit"},
	}
	m := launcher(t, &p)
	if err := m.chooseHome("events"); err != nil {
		t.Fatal(err)
	}
	m.chooseContract("orders.web")
	checkLinks := func(names ...string) {
		t.Helper()
		for _, name := range names {
			if !slices.ContainsFunc(m.items(), func(row item) bool { return row.id == "#topic/"+name }) {
				t.Fatalf("no link to %s from %s: %s", name, m.topic, m.View())
			}
		}
	}
	checkLinks("stock", "audit")
	m.chooseContract("#topic/audit")
	checkLinks("orders.web", "orders.shop")
	m.chooseContract("#topic/orders.shop")
	m.chooseContract("#try")
	if m.current() != payload || m.topic != "orders.shop" || m.input.Value() == "" || m.confirmed {
		t.Fatal(m.View())
	}
}

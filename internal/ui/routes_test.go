package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/scaffold"
)

func httpMenu(t *testing.T) *wizard {
	t.Helper()
	p, err := scaffold.LoadProject("../../examples/storefront.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := launcher(t, &p)
	calls := 0
	m.options.Routes = func() ([]scaffold.HTTPRoute, error) {
		calls++
		if calls > 1 {
			t.Fatal("reloaded spec during menu navigation")
		}
		plan, err := p.Render()
		if err != nil {
			return nil, err
		}
		doc, err := plan.OpenAPI(t.Context())
		if err != nil {
			return nil, err
		}
		return scaffold.HTTPRoutes(doc), nil
	}
	typeText(m, "/http routes")
	key(m, tea.KeyEnter)
	if m.current() != endpoints || m.confirmed {
		t.Fatal(m.View())
	}
	return m
}

func TestBrowseHTTPToEventAndReceipt(t *testing.T) {
	m := httpMenu(t)
	check := func(stage step, contains string) {
		t.Helper()
		if m.current() != stage || m.confirmed || !strings.Contains(m.View(), contains) {
			t.Fatal(m.View())
		}
		for _, size := range [][2]int{{8, 3}, {35, 12}, {64, 20}, {80, 24}, {120, 31}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertBounds(t, m.View(), size[0], size[1])
		}
	}
	typeText(m, "/orders.created")
	check(endpoints, "createOrder")
	key(m, tea.KeyEnter)
	check(routeActions, "Follow event")
	key(m, tea.KeyEnter)
	check(topicActions, "unit_price_cents")
	typeText(m, "/follow")
	key(m, tea.KeyEnter)
	check(topicActions, "total_cents")
	key(m, tea.KeyBackspace)
	check(contracts, "orders.priced")
	if m.filtered()[m.cursor].id != "orders.priced" {
		t.Fatal("lost selected topic")
	}
	typeText(m, "/orders.priced")
	if m.filtered()[0].id != "orders.priced" {
		t.Fatal("a mention outranked the topic itself")
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	check(payload, "total_cents")
}

func TestHTTPMenuActionsAndFailure(t *testing.T) {
	for _, test := range []struct{ query, op string }{
		{"compare live", "live"}, {"check contracts", "check"}, {"print http routes", "list"}, {"print openapi", "export"},
	} {
		m := httpMenu(t)
		typeText(m, "/"+test.query)
		key(m, tea.KeyEnter)
		if !m.confirmed || m.operation != test.op || m.action != "routes" {
			t.Fatal(m.View())
		}
	}
	m := httpMenu(t)
	m.options.Routes = func() ([]scaffold.HTTPRoute, error) { return nil, errors.New("stale indexes") }
	if err := m.chooseHome("routes"); err == nil || m.confirmed {
		t.Fatal("invalid HTTP spec was ignored")
	}
	p, _ := scaffold.Preset("worker")
	for _, row := range homeItems(&p) {
		if row.id == "routes" {
			t.Error("offered HTTP actions for worker")
		}
	}
}

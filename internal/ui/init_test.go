package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/scaffold"
)

func key(m *wizard, key tea.KeyType) { m.Update(tea.KeyMsg{Type: key}) }
func typeText(m *wizard, s string)   { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }

func TestProjectWizard(t *testing.T) {
	p, err := scaffold.Preset("worker")
	if err != nil {
		t.Fatal(err)
	}
	m := &wizard{steps: []step{name, starter, module, transport, features, review}, project: p, width: 72, height: 22}
	m.open()
	key(m, tea.KeyEnter)
	if m.problem == nil || m.current() != name {
		t.Error("allowed blank name")
	}
	typeText(m, "shop")
	key(m, tea.KeyEnter)
	m.Update(tea.WindowSizeMsg{Width: 32, Height: 16})
	typeText(m, "jjjj")
	if !strings.Contains(m.View(), "orders") {
		t.Fatal("selection scrolled out of view")
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	typeText(m, "jj ")
	key(m, tea.KeyEnter)
	if m.current() != review || m.confirmed {
		t.Fatal("skipped review")
	}
	key(m, tea.KeyShiftTab)
	if m.current() != features {
		t.Fatal("back navigation failed")
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	if !m.confirmed || m.project.Template != "orders" || m.project.Module != "shop" || !m.project.WithSimulator || !m.project.WithInfraEndpoints {
		t.Fatalf("final recipe: %+v", m.project)
	}
}

func TestCatalogSelection(t *testing.T) {
	p, _ := scaffold.Preset("worker")
	p.ProjectName = "shop"
	m := &wizard{steps: []step{starter, module}, project: p, width: 72, height: 22}
	m.open()
	typeText(m, "jjjjj")
	key(m, tea.KeyEnter)
	if m.project.Template != "catalog" || len(m.project.Handlers) != 1 || len(m.project.Resources) != 1 {
		t.Fatalf("missing catalog resources: %+v", m.project)
	}
	key(m, tea.KeyShiftTab)
	typeText(m, "jj")
	key(m, tea.KeyEnter)
	if m.project.Template != "worker" || len(m.project.Handlers) != 0 || len(m.project.Resources) != 0 {
		t.Fatal("catalog resources leaked into worker")
	}
}

func TestHandlerWizard(t *testing.T) {
	m := &wizard{steps: []step{handlerName, kind, consume, publish, review}, handler: scaffold.Handler{Type: "proto"}, width: 60, height: 15}
	m.open()
	typeText(m, "Job")
	key(m, tea.KeyEnter)
	key(m, tea.KeyUp)
	key(m, tea.KeyEnter)
	typeText(m, "jobs.in")
	key(m, tea.KeyEnter)
	typeText(m, "jobs.out")
	key(m, tea.KeyEnter)
	if m.handler.Type != "json" || m.current() != review || !strings.Contains(m.View(), "jobs.out") {
		t.Fatalf("review: %s", m.View())
	}
	_, quit := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if quit == nil || m.confirmed {
		t.Fatal("could not cancel")
	}
}

package ui

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/scaffold"
)

func TestScenarioBuilder(t *testing.T) {
	for _, s := range scaffold.Scenarios {
		for _, profile := range scaffold.Profiles {
			t.Run(s.Name+"/"+profile.ID, func(t *testing.T) {
				m := launcher(t, nil)
				typeText(m, "/scenarios")
				key(m, tea.KeyEnter)
				if m.current() != scenario || !strings.Contains(m.View(), s.Title) {
					t.Fatal(m.View())
				}
				chooseRow(t, m, s.Name)
				if m.current() != scenarioProfile || !strings.Contains(m.View(), s.Title) {
					t.Fatal(m.View())
				}
				chooseRow(t, m, profile.ID)
				if m.current() != name || m.project.Scenario != s.Name || !m.quick {
					t.Fatal(m.View())
				}
				typeText(m, "demo")
				key(m, tea.KeyEnter)
				p := m.project
				if m.current() != review || m.confirmed || m.planError != nil || p.Module != "demo" ||
					p.Template != "minimal" || !p.WithAPIWeaver || !p.WithInfraEndpoints || p.WithExamples {
					t.Fatalf("%v\n%s", m.planError, m.View())
				}
				if profile.ID == "local" {
					if p.DB() != "sqlite" || m.operation != "" {
						t.Fatal(m.View())
					}
				} else if p.DB() != "postgres" || m.operation != "up" {
					t.Fatal(m.View())
				}
				for _, text := range []string{s.Name, s.Title, profile.ID, p.ScenarioPath(), "CASE.md"} {
					if !strings.Contains(m.View(), text) {
						t.Fatalf("missing %q\n%s", text, m.View())
					}
				}
				for _, file := range []string{"CASE.md", "exercise.json", "expected.json", "internal/domain/domain.go"} {
					if !slices.Contains(m.files, file) {
						t.Fatalf("missing %s", file)
					}
				}
				key(m, tea.KeyEnter)
				if !m.confirmed || m.request().Project.Scenario != s.Name || m.request().Action != "init" {
					t.Fatal("selected scenario lost on confirmation")
				}
			})
		}
	}
}

func TestScenarioProjectOverridesAndGuards(t *testing.T) {
	p, err := scaffold.ScenarioProject("inventory", "backend")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module, p.Transport = "picker", "example.org/ops/picker", "kafka"
	p.Runtime.Ports = map[string]int{"api": 8877}
	p.Runtime.Secrets = []string{"SESSION_KEY"}
	p.Runtime.Auth = "none"
	options := launcher(t, nil).options
	options.Operation, options.Profile = "dev", "backend"
	m := projectWizard(p, options)
	m.width, m.height = 100, 28
	m.open()
	key(m, tea.KeyEnter)
	if m.planError != nil || !strings.Contains(m.View(), "backend · edited") || m.current() != review {
		t.Fatalf("%v\n%s", m.planError, m.View())
	}
	chooseRow(t, m, string(scenarioProfile))
	key(m, tea.KeyEnter)
	if m.project.Transport != "kafka" || m.project.Module != p.Module || m.operation != "dev" {
		t.Fatal("opening the profile replaced explicit CLI choices")
	}
	chooseRow(t, m, string(database))
	if len(m.items()) != 2 {
		t.Fatal("unexpected journal database options")
	}
	for _, row := range m.items() {
		if row.id != "sqlite" && row.id != "postgres" {
			t.Fatalf("offered incompatible database %s", row.id)
		}
	}
	key(m, tea.KeyShiftTab)
	chooseRow(t, m, string(features))
	for _, id := range []string{"HTTP API", "Probes & API docs", "Example handlers"} {
		m.cursor = slices.IndexFunc(m.items(), func(r item) bool { return r.id == id })
		key(m, tea.KeySpace)
		if m.problem == nil || !m.project.WithAPIWeaver || !m.project.WithInfraEndpoints || m.project.WithExamples {
			t.Fatalf("mandatory feature changed: %s", id)
		}
	}
	key(m, tea.KeyEnter)
	chooseRow(t, m, string(scenario))
	chooseRow(t, m, "reconciliation")
	chooseRow(t, m, string(scenarioProfile))
	chooseRow(t, m, "local")
	if m.planError != nil || m.project.Scenario != "reconciliation" || m.project.DB() != "sqlite" ||
		m.project.Module != p.Module || m.project.Port("api") != 8877 || m.project.Runtime.Auth != "none" ||
		!slices.Equal(m.project.Runtime.Secrets, p.Runtime.Secrets) || m.operation != "dev" {
		t.Fatalf("%v\n%s", m.planError, m.View())
	}
}

func TestScenarioNavigation(t *testing.T) {
	m := launcher(t, nil)
	chooseRow(t, m, "init")
	typeText(m, "warehouse")
	key(m, tea.KeyEnter)
	typeText(m, "s")
	key(m, tea.KeyShiftTab)
	if m.current() != starter || m.project.ProjectName != "warehouse" {
		t.Fatal(m.View())
	}
	typeText(m, "s")
	chooseRow(t, m, "inventory")
	key(m, tea.KeyEnter)
	if m.current() != review || m.project.ProjectName != "warehouse" || m.project.DB() != "sqlite" || m.project.Scenario != "inventory" {
		t.Fatal(m.View())
	}
	typeText(m, "0")
	key(m, tea.KeyEnter)
	if m.current() != environment {
		t.Fatal("could not reach the tenth review row")
	}
	key(m, tea.KeyEsc)
	chooseRow(t, m, "scenarios")
	chooseRow(t, m, "rollout")
	chooseRow(t, m, "full")
	key(m, tea.KeyShiftTab)
	if m.current() != scenarioProfile || m.items()[m.cursor].id != "full" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	chooseRow(t, m, "init")
	if m.project.Scenario != "" || m.profile != "" || m.operation != "" || m.quick {
		t.Fatal("cancelled scenario leaked into a starter")
	}
}

func TestScenarioCustomRecipe(t *testing.T) {
	p, err := scaffold.ScenarioProject("rollout", "")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module, p.Transport = "delivery", "example.org/delivery", "rabbitmq"
	m := projectWizard(p, launcher(t, nil).options)
	m.width, m.height = 80, 24
	m.open()
	key(m, tea.KeyEnter)
	if m.profileLabel() != "custom" || m.planError != nil {
		t.Fatal(m.View())
	}
	chooseRow(t, m, string(scenarioProfile))
	if m.items()[m.cursor].id != "custom" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	if m.project.Scenario != "rollout" || m.project.Transport != "rabbitmq" || m.confirmed {
		t.Fatal("reviewing an imported project silently replaced its recipe")
	}
}

func TestScenarioTerminalSizes(t *testing.T) {
	p, err := scaffold.ScenarioProject("inventory", "")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "warehouse", "warehouse"
	m := launcher(t, &p)
	check := func() {
		t.Helper()
		for _, size := range [][2]int{{20, 8}, {35, 14}, {45, 18}, {80, 24}, {110, 31}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertBounds(t, m.View(), size[0], size[1])
			if m.action == "exercise" && size[0] >= 45 {
				if view := m.View(); !strings.Contains(view, "POST /warehouses/{scope}/commands") || !strings.Contains(view, "persist") {
					t.Fatal(view)
				}
			}
		}
	}
	chooseRow(t, m, "exercise")
	check()
	chooseRow(t, m, "cancel")
	chooseRow(t, m, "scenarios")
	check()
	chooseRow(t, m, "inventory")
	check()
	chooseRow(t, m, "local")
	check()
	typeText(m, "warehouse")
	key(m, tea.KeyEnter)
	check()
}

func TestScenarioProjectActions(t *testing.T) {
	for _, s := range scaffold.Scenarios {
		t.Run(s.Name, func(t *testing.T) {
			p, err := scaffold.ScenarioProject(s.Name, "local")
			if err != nil {
				t.Fatal(err)
			}
			p.ProjectName, p.Module = "sample", "sample"
			m := launcher(t, &p)
			chooseRow(t, m, "exercise")
			if m.current() != review || m.confirmed {
				t.Fatal("exercise needs explicit confirmation")
			}
			for _, text := range []string{s.Title, "new demo scope", "persist", "POST " + p.ScenarioPath() + "/{scope}/commands", "hatch exercise"} {
				if !strings.Contains(m.View(), text) {
					t.Fatalf("missing %q\n%s", text, m.View())
				}
			}
			chooseRow(t, m, "cancel")
			if m.current() != home || m.confirmed {
				t.Fatal("could not cancel write")
			}
			chooseRow(t, m, "receipt")
			typeText(m, "/operations/op_1")
			key(m, tea.KeyEnter)
			if !strings.Contains(m.View(), "Hatch-Submission-ID") {
				t.Fatal(m.View())
			}
			typeText(m, "original:1")
			key(m, tea.KeyEnter)
			if m.confirmed || !strings.Contains(m.View(), "GET   /operations/op_1") {
				t.Fatal(m.View())
			}
			key(m, tea.KeyEnter)
			if !m.confirmed || m.request().ReceiptPath != "/operations/op_1" || m.request().RequestID != "original:1" {
				t.Fatal("operation lookup lost its correlation")
			}
			m = launcher(t, &p)
			chooseRow(t, m, "exercise")
			key(m, tea.KeyEnter)
			if !m.confirmed || m.request().Action != "exercise" {
				t.Fatal("exercise approval did not dispatch")
			}
		})
	}
	p, _ := scaffold.Preset("orders")
	if err := launcher(t, &p).chooseHome("exercise"); err == nil {
		t.Fatal("offered scenario exercise on an ordinary starter")
	}
}

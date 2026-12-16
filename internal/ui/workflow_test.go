package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/dev"
	"github.com/drblury/hatch/internal/scaffold"
)

func launcher(t *testing.T, current *scaffold.Project) *wizard {
	t.Helper()
	m := &wizard{options: Options{Current: current, NoMotion: true, Preview: func(r Request) ([]string, error) {
		if r.Action != "init" {
			return nil, nil
		}
		files, err := r.Project.Render()
		return files.Names(), err
	}}, steps: []step{home}, fromHome: true, width: 100, height: 28}
	m.open()
	return m
}

func TestNewWizardProjectsChooseFreePorts(t *testing.T) {
	for _, path := range []string{"init", "browse", "discover"} {
		m := launcher(t, nil)
		if err := m.chooseHome(path); err != nil {
			t.Fatal(err)
		}
		m.chooseStarter("catalog")
		if !m.project.Runtime.AutoPorts {
			t.Fatalf("new project from %s would reuse busy ports", path)
		}
	}
}

func TestReservedModuleReview(t *testing.T) {
	m := launcher(t, nil)
	typeText(m, "/integration")
	key(m, tea.KeyEnter)
	typeText(m, "/redis commander")
	key(m, tea.KeyEnter)
	typeText(m, "log")
	key(m, tea.KeyCtrlR)
	if m.planError != nil || m.current() != review || m.project.Module != "example.com/log-service" {
		t.Fatal(m.View())
	}
	typeText(m, "1")
	key(m, tea.KeyEnter)
	typeText(m, "book")
	key(m, tea.KeyEnter)
	if m.planError != nil || m.project.Module != "logbook" || m.current() != review {
		t.Fatal(m.View())
	}
}

func TestExploreAndEditPlan(t *testing.T) {
	m := launcher(t, nil)
	if m.tick() != nil || m.advance() != nil {
		t.Fatal("motion enabled")
	}
	typeText(m, "/integration")
	key(m, tea.KeyEnter)
	typeText(m, "/redis commander")
	key(m, tea.KeyEnter)
	if m.current() != name || m.project.KV != "redis" || !m.project.Tool("redis-commander") {
		t.Fatal(m.View())
	}
	typeText(m, "store")
	key(m, tea.KeyCtrlR)
	if m.current() != review || m.planError != nil || m.project.Module != "store" || m.confirmed {
		t.Fatal(m.View())
	}
	typeText(m, "f")
	key(m, tea.KeyEnd)
	if !m.showFiles || m.fileCursor != len(m.files)-1 || !strings.Contains(m.View(), "Planned files") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	typeText(m, "1")
	key(m, tea.KeyEnter)
	typeText(m, "front")
	key(m, tea.KeyEnter)
	if m.planError != nil || m.project.Module != "storefront" || m.current() != review {
		t.Fatal(m.View())
	}
	typeText(m, "7")
	key(m, tea.KeyEnter)
	typeText(m, "/grafana")
	key(m, tea.KeyEnter)
	if !m.project.Tool("grafana") || !m.project.Tool("prometheus") || !m.project.MetricsEnabled {
		t.Fatal(m.View())
	}
	key(m, tea.KeyUp)
	key(m, tea.KeySpace)
	if m.problem == nil || !m.project.Tool("prometheus") {
		t.Fatal("removed a required tool")
	}
	key(m, tea.KeyEnter)
	if m.planError != nil || m.confirmed || m.current() != review {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	if !m.confirmed || m.action != "init" || !slices.Contains(m.files, "internal/kv/redis.go") {
		t.Fatalf("request %v files %v", m.request(), m.files)
	}
}

func TestWizardGuardrails(t *testing.T) {
	m := launcher(t, nil)
	m.options.Preview = func(Request) ([]string, error) { return nil, errors.New("directory already exists") }
	typeText(m, "/miss")
	key(m, tea.KeyDown)
	key(m, tea.KeyEnter)
	if m.problem == nil || m.current() != home {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	key(m, tea.KeyEnter)
	typeText(m, "shop")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	typeText(m, "example.org/team/shop")
	key(m, tea.KeyShiftTab)
	key(m, tea.KeyEnter)
	if m.input.Value() != "example.org/team/shop" {
		t.Fatal("lost the draft module")
	}
	key(m, tea.KeyCtrlR)
	key(m, tea.KeyEnter)
	if m.confirmed || m.planError == nil || !strings.Contains(m.View(), "already exists") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	if m.current() != home || m.confirmed {
		t.Fatal("cancelled setup did not return to home")
	}
}

func TestProjectActions(t *testing.T) {
	p, _ := scaffold.Preset("orders")
	p.ProjectName, p.Module = "shop", "shop"
	m := launcher(t, &p)
	typeText(m, "/try")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	if m.topic != "orders.created" || !strings.Contains(m.input.Value(), "clay") {
		t.Fatalf("unexpected payload: %v", m.request())
	}
	key(m, tea.KeyEnter)
	if m.current() != review || m.confirmed {
		t.Fatal("must review the message first")
	}
	key(m, tea.KeyEsc)
	typeText(m, "/development")
	key(m, tea.KeyEnter)
	if m.action != "dev" || !m.confirmed {
		t.Fatal("did not launch development")
	}
}

func assertBounds(t *testing.T, v string, width, height int) {
	t.Helper()
	if lipgloss.Width(v) > width || lipgloss.Height(v) > height {
		t.Fatalf("view %d×%d exceeds %d×%d\n%s", lipgloss.Width(v), lipgloss.Height(v), width, height, v)
	}
}

func TestResponsiveWizard(t *testing.T) {
	p, _ := scaffold.Preset("cache")
	p.Module, p.ProjectName = "example.org/team/shop", "shop"
	m := launcher(t, &p)
	m.project = p
	for _, stage := range [][]step{{home}, {discover}, projectSteps, resourceSteps, handlerSteps, {event, payload, review}, {stack, review}} {
		m.steps = stage
		for i, s := range stage {
			m.goTo(i)
			if m.input.Focused() {
				typeText(m, "李🍊/長い名前")
			}
			for _, size := range [][2]int{{8, 3}, {20, 8}, {24, 10}, {32, 14}, {49, 20}, {80, 24}, {100, 30}, {180, 60}} {
				w, h := size[0], size[1]
				m.Update(tea.WindowSizeMsg{Width: w, Height: h})
				m.problem = nil
				assertBounds(t, m.View(), w, h)
				if !m.input.Focused() {
					key(m, tea.KeyEnd)
					if h >= 12 && !strings.Contains(m.View(), "›") {
						t.Fatalf("selection vanished for %s at %dx%d\n%s", s, w, h, m.View())
					}
				}
				m.problem = errors.New(strings.Repeat("choose a valid name ", 5))
				assertBounds(t, m.View(), w, h)
				m.problem = nil
				key(m, tea.KeyF1)
				if !m.help {
					t.Fatal("no help")
				}
				assertBounds(t, m.View(), w, h)
				key(m, tea.KeyEsc)
			}
		}
	}
}

func TestDevelopmentConsole(t *testing.T) {
	d := &devScreen{title: "shop", width: 94, height: 24, restart: make(chan struct{}, 1), still: true}
	send := func(s string) { d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	if d.tick() != nil {
		t.Fatal("motion enabled")
	}
	for i := range 501 {
		d.Update(dev.Event{Line: fmt.Sprintf("line %d", i)})
	}
	d.Update(dev.Event{Line: `{"level":"INFO","msg":"Order priced","id":"abc","total_cents":3897}`})
	if len(d.lines) != 500 || !strings.Contains(d.View(), "total_cents=3897") {
		t.Fatal(d.View())
	}
	send("p")
	d.Update(dev.Event{IsError: true, Line: "\x1b[31mfailed\x1b[0m"})
	if strings.Contains(d.View(), "failed") {
		t.Fatal("pause did not freeze the view")
	}
	send("pe")
	if !strings.Contains(d.View(), "failed") || len(d.filtered()) != 1 || strings.Contains(d.filtered()[0].message, "\x1b") {
		t.Fatal(d.View())
	}
	send("e/order")
	d.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(d.filtered()) != 1 || !strings.Contains(d.View(), "Order priced") {
		t.Fatal(d.View())
	}
	d.Update(tea.KeyMsg{Type: tea.KeyEsc})
	d.Update(dev.Event{State: "running", Line: "Build 2", Links: []dev.Link{{Name: "Dashboard", URL: "http://localhost:9009/"}}})
	d.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !strings.Contains(d.View(), "localhost:9009") {
		t.Fatal(d.View())
	}
	for _, size := range [][2]int{{12, 5}, {24, 10}, {40, 15}, {100, 24}} {
		d.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for range 2 {
			assertBounds(t, d.View(), size[0], size[1])
			d.Update(tea.KeyMsg{Type: tea.KeyTab})
		}
	}
	d.Update(tea.KeyMsg{Type: tea.KeyEsc})
	send("rr")
	if len(d.restart) != 1 {
		t.Fatal("queued duplicate restarts")
	}
	send("c")
	if len(d.filtered()) != 0 {
		t.Fatal("failed to clear")
	}
}

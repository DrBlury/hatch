package ui

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/drblury/hatch/internal/scaffold"
)

func chooseRow(t *testing.T, m *wizard, id string) {
	t.Helper()
	n := slices.IndexFunc(m.items(), func(row item) bool { return row.id == id })
	if n < 0 {
		t.Fatalf("%s not found on %s", id, m.current())
	}
	m.cursor = n
	key(m, tea.KeyEnter)
	if m.problem != nil {
		t.Fatalf("%s: %v\n%s", id, m.problem, m.View())
	}
}

func TestProfileReviewAndLocalSetup(t *testing.T) {
	for _, profile := range []string{"local", "backend", "full"} {
		t.Run(profile, func(t *testing.T) {
			m := launcher(t, nil)
			typeText(m, "/quick")
			key(m, tea.KeyEnter)
			if m.current() != profiles {
				t.Fatal(m.View())
			}
			chooseRow(t, m, profile)
			typeText(m, "market")
			key(m, tea.KeyEnter)
			if m.current() != review || m.confirmed || m.planError != nil || m.project.Module != "market" || !m.project.Bearer() || !m.project.Runtime.AutoPorts {
				t.Fatal(m.View())
			}
			if profile == "local" {
				if m.operation != "" || m.project.HasServices() {
					t.Fatal(m.View())
				}
			} else if m.operation != "up" || !strings.Contains(m.View(), "Create & start stack") {
				t.Fatal(m.View())
			}
			typeText(m, "9")
			key(m, tea.KeyEnter)
			if m.current() != environment {
				t.Fatal(m.View())
			}
			chooseRow(t, m, "startup")
			if profile != "local" && m.operation != "" {
				t.Fatal("failed to choose files only")
			}
			key(m, tea.KeyLeft)
			if profile != "local" && m.operation != "up" {
				t.Fatal("failed to undo startup change")
			}
			chooseRow(t, m, "auth")
			if m.project.Bearer() {
				t.Fatal("did not disable token")
			}
			key(m, tea.KeySpace)
			if !m.project.Bearer() {
				t.Fatal("did not enable token")
			}
			typeText(m, "/app secrets")
			key(m, tea.KeyEnter)
			if !m.input.Focused() || m.searching {
				t.Fatal(m.View())
			}
			typeText(m, "session_key, webhook_secret")
			key(m, tea.KeyEnter)
			if !slices.Equal(m.project.Runtime.Secrets, []string{"SESSION_KEY", "WEBHOOK_SECRET"}) {
				t.Fatal(m.View())
			}
			chooseRow(t, m, "port/api")
			typeText(m, "70000")
			key(m, tea.KeyEnter)
			if m.problem == nil || m.project.Port("api") != 8080 || !m.input.Focused() {
				t.Fatal(m.View())
			}
			key(m, tea.KeyCtrlU)
			typeText(m, "8765")
			key(m, tea.KeyEnter)
			chooseRow(t, m, "port/api")
			key(m, tea.KeyCtrlU)
			key(m, tea.KeyEsc)
			if m.current() != environment || m.input.Focused() || m.project.Port("api") != 8765 {
				t.Fatal(m.View())
			}
			chooseRow(t, m, "set/level")
			if m.project.Setting("level") != "warn" {
				t.Fatal(m.View())
			}
			chooseRow(t, m, "set/retries")
			typeText(m, "2")
			key(m, tea.KeyCtrlR)
			if m.current() != review || m.planError != nil || m.project.Setting("retries") != "2" || m.confirmed {
				t.Fatal(m.View())
			}
			key(m, tea.KeyEnter)
			if !m.confirmed || m.request().Project.Port("api") != 8765 {
				t.Fatal("failed to confirm editable plan")
			}
		})
	}
}

func TestCancelQuickStartDoesNotCarryStartupIntoNewProject(t *testing.T) {
	m := launcher(t, nil)
	chooseRow(t, m, "quick")
	chooseRow(t, m, "backend")
	key(m, tea.KeyEsc)
	chooseRow(t, m, "init")
	typeText(m, "demo")
	key(m, tea.KeyEnter)
	if m.current() != starter || m.operation != "" || m.project.Bearer() {
		t.Fatal(m.View())
	}
}

func TestSwitchingComponentsRemovesInactiveSettings(t *testing.T) {
	m := launcher(t, nil)
	chooseRow(t, m, "quick")
	chooseRow(t, m, "backend")
	typeText(m, "events")
	key(m, tea.KeyEnter)
	m.project.Runtime.Ports = map[string]int{"broker": 8010, "api": 8770}
	chooseRow(t, m, string(transport))
	chooseRow(t, m, "channel")
	if _, ok := m.project.Runtime.Ports["broker"]; ok || m.project.Port("api") != 8770 || m.planError != nil {
		t.Fatal(m.View())
	}
	chooseRow(t, m, string(environment))
	chooseRow(t, m, "port/api")
	key(m, tea.KeyCtrlU)
	key(m, tea.KeyEnter)
	if m.project.Port("api") != 8080 {
		t.Fatal(m.View())
	}
	chooseRow(t, m, "secrets")
	typeText(m, "HATCH_BROKER_PASSWORD")
	key(m, tea.KeyEnter)
	if m.problem == nil || len(m.project.Runtime.Secrets) > 0 {
		t.Fatal("accepted a reserved key")
	}
	key(m, tea.KeyEsc)
	chooseRow(t, m, "continue")
	if m.current() != review || m.planError != nil {
		t.Fatal(m.View())
	}
}

func TestProjectSetupActions(t *testing.T) {
	p, _ := scaffold.Preset("orders")
	if err := p.ApplyProfile("backend"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"config", "setup", "dev-deps", "live"} {
		m := launcher(t, &p)
		chooseRow(t, m, action)
		if !m.confirmed || m.request().Action != action {
			t.Fatal("bad project action", action)
		}
	}
}

func TestInteractivePortReview(t *testing.T) {
	p, err := scaffold.Preset("orders")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "orchard", "orchard"
	if err = p.ApplyProfile("backend"); err != nil {
		t.Fatal(err)
	}
	p.Runtime.AutoPorts = false
	p.Runtime.Ports = map[string]int{"api": 8930}
	m := launcher(t, &p)
	m.project = p
	m.options.Preview = func(r Request) ([]string, error) {
		if r.Setup.ReviewedChanges != nil {
			t.Error("confirmed before review")
		}
		if r.Setup.AutoPorts {
			return []string{"APP_SERVER_PORT"}, nil
		}
		return nil, nil
	}
	m.begin("configure", []step{environment, review})
	chooseRow(t, m, "auto")
	key(m, tea.KeyCtrlR)
	if !strings.Contains(m.View(), "8930 → free on save") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	r := m.request().Setup
	if !m.confirmed || !r.AutoPorts || !slices.Equal(r.ReviewedChanges, []string{"APP_SERVER_PORT"}) {
		t.Fatal("missing port review")
	}
}

func TestConfigureChangesAreLocalAndReviewed(t *testing.T) {
	p, err := scaffold.Preset("orders")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "orchard", "orchard"
	if err = p.ApplyProfile("backend"); err != nil {
		t.Fatal(err)
	}
	p.Runtime.AutoPorts = false
	p.Runtime.Ports = map[string]int{"api": 8930}
	p.Runtime.Settings = map[string]string{"level": "warn"}
	p.Runtime.Secrets = []string{"SESSION_KEY"}
	m := launcher(t, &p)
	m.project = p
	m.options.Preview = func(r Request) ([]string, error) {
		if len(r.Setup.Rotate) == 0 {
			return nil, nil
		}
		return []string{"SESSION_KEY", "APP_SERVER_PORT", "LOGGER_LEVEL"}, nil
	}
	m.begin("configure", []step{environment, review})
	for _, row := range m.items() {
		if slices.Contains([]string{"auth", "startup", "secrets", "rotate/HATCH_DB_PASSWORD"}, row.id) {
			t.Fatalf("unexpected %s", row.id)
		}
	}
	chooseRow(t, m, "rotate/SESSION_KEY")
	chooseRow(t, m, "set/level")
	chooseRow(t, m, "port/api")
	key(m, tea.KeyCtrlU)
	typeText(m, "8531")
	key(m, tea.KeyCtrlR)
	if m.confirmed || m.current() != review || m.planError != nil || !strings.Contains(m.View(), "SESSION_KEY") {
		t.Fatal(m.View())
	}
	typeText(m, "f")
	if !m.showFiles || !strings.Contains(m.View(), "LOGGER_LEVEL") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	if !strings.Contains(m.View(), "8930 → 8531") || !strings.Contains(m.View(), "warn → error") {
		t.Fatal(m.View())
	}
	chooseRow(t, m, "port/api")
	if m.current() != environment || m.items()[m.cursor].id != "port/api" {
		t.Fatal("did not return to selected setting")
	}
	key(m, tea.KeyCtrlR)
	key(m, tea.KeyEnter)
	r := m.request().Setup
	if !m.confirmed || !slices.Equal(r.ReviewedChanges, m.files) || r.AutoPorts || !slices.Equal(r.Rotate, []string{"SESSION_KEY"}) || !slices.Equal(r.Ports, []string{"api=8531"}) || !slices.Equal(r.Settings, []string{"level=error"}) {
		t.Fatalf("wrong setup changes: %+v", r)
	}
	if p.Port("api") != 8930 || p.Setting("level") != "warn" {
		t.Fatal("mutated original settings")
	}
}

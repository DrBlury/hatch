package ui

import (
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/scaffold"
)

func TestDeploymentRestoresLocalStack(t *testing.T) {
	p, err := scaffold.Preset("orders")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "dispatch", "example.org/dispatch"
	p.Transport, p.KV = "nats", "bbolt"
	p.SelectDatabase("mysql")
	p.Runtime.Auth = "none"
	p.Runtime.AutoPorts = false
	p.Runtime.Ports = map[string]int{"broker": 6201, "api": 8092}
	p.Runtime.Settings = map[string]string{"poison-queue": "dispatch.failed"}
	p.MetricsEnabled, p.WebUIEnabled = false, false
	m := projectWizard(p, launcher(t, nil).options)
	m.width, m.height = 120, 34
	m.goTo(len(m.steps) - 1)
	if m.planError != nil {
		t.Fatal(m.planError)
	}
	chooseRow(t, m, string(destination))
	chooseRow(t, m, "kubernetes")
	chooseRow(t, m, "idle")
	if m.planError != nil || m.project.DB() != "postgres" || m.project.KV != "redis" || !m.project.Bearer() || m.project.Port("broker") == 6201 {
		t.Fatal(m.planError, m.View())
	}
	// New identity and secret names belong to the service, not the old stack.
	m.project.Module = "example.org/revised"
	m.project.Runtime.Secrets = []string{"SESSION_KEY"}
	chooseRow(t, m, string(destination))
	chooseRow(t, m, "shared")
	chooseRow(t, m, string(destination))
	chooseRow(t, m, "local")
	if m.planError != nil || m.project.Module != "example.org/revised" || !slices.Equal(m.project.Runtime.Secrets, []string{"SESSION_KEY"}) ||
		m.project.Transport != "nats" || m.project.DB() != "mysql" || m.project.KV != "bbolt" || m.project.Bearer() || m.project.Runtime.AutoPorts ||
		m.project.Port("broker") != 6201 || m.project.Port("api") != 8092 || m.project.Setting("poison-queue") != "dispatch.failed" || m.project.WebUIEnabled || m.project.MetricsEnabled {
		t.Fatalf("lost local settings on a target round trip: %+v %v", m.project, m.planError)
	}
}

func TestChangeDestinationFromReview(t *testing.T) {
	for _, start := range []string{"examples", "quick", "scenarios"} {
		t.Run(start, func(t *testing.T) {
			m := launcher(t, nil)
			chooseRow(t, m, start)
			switch start {
			case "examples":
				chooseRow(t, m, "parcel-scans")
			case "scenarios":
				chooseRow(t, m, "inventory")
				chooseRow(t, m, "local")
			case "quick":
				chooseRow(t, m, "local")
			}
			if m.input.Value() == "" {
				typeText(m, "parcel")
			}
			key(m, tea.KeyEnter)
			if m.current() != review || m.planError != nil {
				t.Fatal(m.planError, m.View())
			}
			old := m.project
			chooseRow(t, m, string(destination))
			chooseRow(t, m, "kubernetes")
			chooseRow(t, m, "queue")
			if m.planError != nil || !m.project.Kubernetes() || m.project.Scaling != "queue" || m.operation != "" {
				t.Fatal(m.planError, m.View())
			}
			chooseRow(t, m, string(destination))
			chooseRow(t, m, "local")
			if m.planError != nil || m.project.Transport != old.Transport || m.project.DB() != old.DB() || m.project.KVName() != old.KVName() || m.project.Scenario != old.Scenario || m.project.ProjectName != old.ProjectName {
				t.Fatal(m.planError, m.View())
			}
		})
	}
}

func TestWizardReplicaTargets(t *testing.T) {
	for _, start := range []string{"quick", "scenarios", "init"} {
		t.Run(start, func(t *testing.T) {
			m := launcher(t, nil)
			chooseRow(t, m, start)
			if start == "scenarios" {
				chooseRow(t, m, "inventory")
			}
			if start != "init" {
				chooseRow(t, m, "kubernetes")
			}
			typeText(m, "count-stock")
			key(m, tea.KeyEnter)
			if start == "init" {
				chooseRow(t, m, "catalog")
				key(m, tea.KeyEnter)
				if m.current() != destination || m.items()[m.cursor].id != "local" {
					t.Fatal(m.View())
				}
				chooseRow(t, m, "kubernetes")
			}
			if m.current() != traffic || m.items()[m.cursor].id != "fixed" {
				t.Fatal(m.View())
			}
			chooseRow(t, m, "idle")
			if start == "init" {
				if m.current() != keys {
					t.Fatal(m.View())
				}
				for _, r := range m.items() {
					if r.id == "memory" || r.id == "bbolt" {
						t.Fatalf("offered local keys %s", r.id)
					}
				}
				chooseRow(t, m, "none")
				key(m, tea.KeyEnter)
				key(m, tea.KeyEnter)
				if m.current() != environment {
					t.Fatal(m.View())
				}
				for _, r := range m.items() {
					if r.id == "auth" || r.id == "set/poison-queue" {
						t.Fatal(r)
					}
				}
				chooseRow(t, m, "continue")
			}
			if m.current() != review || m.planError != nil || m.project.Scaling != "idle" || !m.project.Kubernetes() || !m.project.Bearer() || m.operation != "" || !slices.Contains(m.files, "deploy/helm/Chart.yaml") {
				t.Fatal(m.planError, m.View())
			}
			chooseRow(t, m, string(destination))
			chooseRow(t, m, "shared")
			if m.current() != review || m.planError != nil || m.project.Scaling != "" || !m.project.Distributed() || m.project.Kubernetes() || slices.Contains(m.files, "deploy/helm/Chart.yaml") {
				t.Fatal(m.planError, m.View())
			}
			chooseRow(t, m, string(destination))
			chooseRow(t, m, "kubernetes")
			chooseRow(t, m, "queue")
			chooseRow(t, m, string(traffic))
			chooseRow(t, m, "fixed")
			if m.current() != review || m.planError != nil || m.project.Scaling != "fixed" {
				t.Fatal(m.planError, m.View())
			}
			chooseRow(t, m, string(destination))
			chooseRow(t, m, "local")
			if m.current() != review || m.planError != nil || m.project.Distributed() || m.project.Scaling != "" {
				t.Fatal(m.planError, m.View())
			}
		})
	}
}

func TestTerminalDeliveryChoices(t *testing.T) {
	for _, tc := range []struct {
		target, input, output string
		eligible              bool
	}{
		{"kubernetes", "notify", "", true}, {"shared", "notify", "", true}, {"local", "notify", "", false},
		{"shared", "orders,returns", "", false}, {"kubernetes", "orders", "notify", false},
	} {
		p, _ := scaffold.Preset("orders")
		p.ProjectName, p.Module = "parcel", "parcel"
		if err := p.ApplyTarget(tc.target); err != nil {
			t.Fatal(err)
		}
		m := launcher(t, &p)
		chooseRow(t, m, "add")
		typeText(m, "Dispatch")
		key(m, tea.KeyEnter)
		chooseRow(t, m, "json")
		typeText(m, tc.input)
		key(m, tea.KeyEnter)
		if p.Distributed() {
			if m.current() != subscription {
				t.Fatal(m.View())
			}
			key(m, tea.KeyEnter)
		}
		if tc.output != "" {
			typeText(m, tc.output)
		}
		key(m, tea.KeyEnter)
		if tc.eligible {
			if m.current() != recipient || m.items()[m.cursor].id != "here" || m.handler.DeliverHTTP {
				t.Fatalf("unexpected opt-in: %s", m.View())
			}
			chooseRow(t, m, "https")
			if m.current() != review || !m.request().Handler.DeliverHTTP || m.handler.Validate() != nil {
				t.Fatal(m.View())
			}
			chooseRow(t, m, string(publish))
			typeText(m, "out")
			key(m, tea.KeyEnter)
		}
		if m.current() != review || m.handler.DeliverHTTP || slices.Contains(m.steps, recipient) || m.planError != nil {
			t.Fatal(m.View())
		}
	}
}

func TestTerminalNamedRecipient(t *testing.T) {
	p, _ := scaffold.Preset("orders")
	p.ProjectName, p.Module = "parcel", "parcel"
	if err := p.ApplyTarget("kubernetes"); err != nil {
		t.Fatal(err)
	}
	m := launcher(t, &p)
	chooseRow(t, m, "add")
	typeText(m, "Ship")
	key(m, tea.KeyEnter)
	chooseRow(t, m, "json")
	typeText(m, "ship")
	key(m, tea.KeyEnter)
	typeText(m, "shipping")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	chooseRow(t, m, "here")
	// Switching to a new recipient during review still asks every question.
	chooseRow(t, m, string(recipient))
	chooseRow(t, m, "named")
	key(m, tea.KeyEnter)
	if m.problem == nil || m.current() != recipientName {
		t.Fatal("empty name must never fall back to the shared endpoint")
	}
	typeText(m, "shipping-us")
	key(m, tea.KeyEnter)
	typeText(m, "label-v1")
	key(m, tea.KeyEnter)
	typeText(m, "id=record.id,sku=record.data.sku")
	key(m, tea.KeyEnter)
	if m.current() != recipientPolicy || m.items()[m.cursor].id != "review" {
		t.Fatal(m.View())
	}
	chooseRow(t, m, "idempotent-lookup")
	h := m.request().Handler
	if m.current() != review || h.Validate() != nil || h.Subscription != "shipping" || h.Recipient != "shipping-us" || h.DeliveryAction != "label-v1" ||
		h.DeliveryFields != "id=record.id,sku=record.data.sku" || h.DeliveryPolicy != "idempotent" || !h.DeliveryLookup || !h.DeliverHTTP {
		t.Fatal(m.View())
	}
	chooseRow(t, m, string(recipientPolicy))
	if m.items()[m.cursor].id != "idempotent-lookup" {
		t.Fatal(m.View())
	}
	chooseRow(t, m, "review")
	if m.handler.DeliveryLookup || m.handler.DeliveryPolicy != "review" {
		t.Fatal(m.View())
	}
	chooseRow(t, m, string(publish))
	typeText(m, "other")
	key(m, tea.KeyEnter)
	if m.current() != review || m.handler.SendsHTTP() || m.handler.Validate() != nil || slices.Contains(m.steps, recipientName) {
		t.Fatal(m.View())
	}
}

func TestNoScalingWithoutConsumers(t *testing.T) {
	m := launcher(t, nil)
	chooseRow(t, m, "init")
	typeText(m, "posts")
	key(m, tea.KeyEnter)
	chooseRow(t, m, "minimal")
	key(m, tea.KeyEnter)
	chooseRow(t, m, "kubernetes")
	if m.current() != keys || slices.Contains(m.steps, traffic) {
		t.Fatal(m.View())
	}
	chooseRow(t, m, "none")
	key(m, tea.KeyEnter)
	for _, keyName := range []string{"Key-value API", "Example handlers"} {
		m.cursor = slices.IndexFunc(m.items(), func(row item) bool { return row.id == keyName })
		key(m, tea.KeySpace)
	}
	if m.current() != features || !m.project.WithAPIWeaver || m.project.KV != "redis" || !m.project.Bearer() || !slices.Contains(m.steps, traffic) {
		t.Fatal(m.View())
	}
	key(m, tea.KeySpace)
	if m.current() != features || slices.Contains(m.steps, traffic) {
		t.Fatal(m.View())
	}
}

func TestReviewReplicaSettingsFromManifest(t *testing.T) {
	p, _ := scaffold.Preset("worker")
	p.ProjectName, p.Module = "run-worker", "run-worker"
	if err := p.ApplyTarget("kubernetes"); err != nil {
		t.Fatal(err)
	}
	p.Scaling = "queue"
	m := projectWizard(p, launcher(t, nil).options)
	m.width, m.height = 80, 26
	m.open()
	key(m, tea.KeyCtrlR)
	chooseRow(t, m, string(traffic))
	if m.items()[m.cursor].id != "queue" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyShiftTab)
	if m.current() != review {
		t.Fatal(m.View())
	}
	chooseRow(t, m, string(features))
	m.cursor = slices.IndexFunc(m.items(), func(row item) bool { return row.id == "Prometheus endpoint" })
	key(m, tea.KeySpace)
	if m.problem == nil || !m.project.MetricsEnabled {
		t.Fatal("dropped health listener")
	}
}

package ui

import (
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestOperationAccessTracksTransportAndWebUI(t *testing.T) {
	p, err := scaffold.Preset("orders")
	if err != nil {
		t.Fatal(err)
	}
	p.Module, p.ProjectName = "shop", "shop"
	m := launcher(t, nil)
	m.project = p
	toggle := func(want string) {
		t.Helper()
		if err := m.setting(item{id: "operations"}, 1); err != nil {
			t.Fatal(err)
		}
		if got := m.project.Operations(); got != want {
			t.Fatalf("wanted %s, got %s", want, got)
		}
	}
	toggle("read")
	toggle("off")
	m.project.Transport = "sqlite"
	toggle("read")
	toggle("replay")
	if m.project.Setting("poison-queue") != "" {
		t.Error("SQL replay bypassed")
	}
	for _, row := range m.environmentItems() {
		if row.id == "set/poison-queue" {
			t.Fatal("offered an incompatible failure topic in replay mode")
		}
	}
	m.project.Transport = "nats"
	m.syncSettings()
	if m.project.Operations() != "read" {
		t.Error("unsupported replay option")
	}
	m.project.WebUIEnabled = false
	m.syncSettings()
	if m.project.Operations() != "off" {
		t.Error("dashboard closed with a key enabled")
	}
}

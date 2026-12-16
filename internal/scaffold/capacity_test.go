package scaffold

import (
	"testing"
)

func TestBudgetIncludesRolloutAndOnlyGeneratedRoles(t *testing.T) {
	for _, tc := range []struct {
		starter, scale                              string
		available, want, workers, minimum, defaults int
		setting                                     string
	}{
		{"orders", "fixed", 56, 56, 3, 30, 56, ""},
		{"orders", "fixed", 55, 48, 2, 30, 56, "worker.replicas=2"},
		{"orders", "fixed", 35, 35, 3, 30, 56, "connections.application=2,connections.queue=3"},
		{"orders", "fixed", 29, 0, 0, 30, 56, ""},
		{"orders", "idle", 96, 96, 8, 30, 96, ""},
		{"orders", "idle", 64, 64, 4, 30, 96, "worker.scaling.maxReplicas=4"},
		{"orders", "queue", 40, 40, 4, 30, 96, "connections.application=2,connections.queue=3,worker.scaling.maxReplicas=4"},
		{"orders", "queue", 30, 30, 2, 30, 96, "connections.application=2,connections.queue=3,worker.scaling.maxReplicas=2"},
		{"worker", "fixed", 24, 24, 2, 15, 32, "worker.replicas=2"},
	} {
		p := deployed(t, tc.starter)
		p.Scaling = tc.scale
		if tc.starter == "worker" {
			p.WithAPIWeaver = false
		}
		b := p.SizeConnections(tc.available)
		if b.Required != tc.want || b.Workers != tc.workers || b.HelmSet != tc.setting || b.Fits != (tc.want != 0) || b.Minimum != tc.minimum || b.Default != tc.defaults || b.Required > b.Available {
			t.Errorf("%s %s %d got %+v", tc.starter, tc.scale, tc.available, b)
		}
	}
	p := deployed(t, "minimal")
	p.WithAPIWeaver = true
	if b := p.SizeConnections(16); !b.Fits || b.Workers != 0 || b.Required != 15 || b.Minimum != 15 || b.Default != 24 || b.HelmSet != "connections.application=2,connections.queue=3" {
		t.Error(b)
	}
	p.WithAPIWeaver = false
	if b := p.SizeConnections(50); b.Fits {
		t.Error("empty pod plan should not fit")
	}
}

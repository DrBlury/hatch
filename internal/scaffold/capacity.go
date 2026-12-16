package scaffold

import (
	"fmt"
	"strings"
)

// ConnectionBudget sizes the original chart, including one surge pod for
// each active deployment. The operator reserves capacity for other clients,
// maintenance and terminating pods before choosing Available.
type ConnectionBudget struct {
	Available   int    `json:"available"`
	Default     int    `json:"default_with_surge"`
	Minimum     int    `json:"minimum_with_surge"`
	Fits        bool   `json:"fits"`
	Required    int    `json:"recommended_with_surge,omitempty"`
	Application int    `json:"application_pool,omitempty"`
	Queue       int    `json:"queue_pool,omitempty"`
	Workers     int    `json:"worker_cap"`
	HelmSet     string `json:"helm_set,omitempty"`
}

// SizeConnections preserves both API replicas and room for at least two
// worker replicas where applicable. A KEDA cap is distinct from its minimum.
// Do not edit the project or silently turn off redundancy to fit a database.
func (p Project) SizeConnections(available int) ConnectionBudget {
	plan := p.ReplicaPlan()
	result := ConnectionBudget{Available: available, Default: plan.Peak + plan.Surge}
	if plan.Peak == 0 {
		return result
	}
	base := plan.API + plan.Surge/plan.PerPod
	minimumPods := base + min(2, plan.MaxWorkers)
	result.Minimum = 5 * minimumPods
	if available < result.Minimum {
		return result
	}
	result.Fits = true
	result.Application, result.Queue = 3, 5
	var values []string
	if available < minimumPods*plan.PerPod {
		result.Application, result.Queue = 2, 3
		values = append(values, "connections.application=2", "connections.queue=3")
	}
	perPod := result.Application + result.Queue
	result.Workers = min(plan.MaxWorkers, available/perPod-base)
	if result.Workers < plan.MaxWorkers {
		setting := "worker.replicas"
		if p.ScaleMode() != "fixed" {
			setting = "worker.scaling.maxReplicas"
		}
		values = append(values, fmt.Sprintf("%s=%d", setting, result.Workers))
	}
	result.Required = (base + result.Workers) * perPod
	result.HelmSet = strings.Join(values, ",")
	return result
}

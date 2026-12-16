package ui

import (
	"errors"
	"slices"

	"github.com/drblury/hatch/internal/scaffold"
)

const (
	recipient   step = "What happens after processing?"
	destination step = "Where will this run?"
	traffic     step = "How often does work arrive?"
)

func deploymentSteps(p scaffold.Project) []step {
	kind := starter
	if p.Scenario != "" {
		kind = scenario
	}
	route := []step{name, kind, module, destination}
	if !p.Distributed() {
		route = append(route, transport, database)
	}
	if p.Kubernetes() && len(p.ConsumerTopics()) > 0 {
		route = append(route, traffic)
	}
	return append(route, keys, tools, features, environment, review)
}

func (m *wizard) selectDestination(id string) error {
	p := &m.project
	if id == "local" {
		if p.Distributed() {
			base, err := scaffold.Preset(p.Template)
			if p.Scenario != "" {
				base, err = scaffold.ScenarioProject(p.Scenario, "local")
			}
			if err != nil {
				return err
			}
			p.Transport = base.Transport
			p.SelectDatabase(base.DB())
			if p.HasKV() && base.HasKV() {
				p.KV = base.KV
			}
		}
		p.Target, p.Scaling = "", ""
	} else if id != p.Target {
		if p.WithSimulator {
			return errors.New("the simulator runs on one computer. Choose a worker or an API for replicas")
		}
		if err := p.ApplyTarget(id); err != nil {
			return err
		}
	}
	m.syncSettings()
	m.steps = deploymentSteps(*p)
	return nil
}

// Ask about HTTPS only for a terminal JSON route with one input. Choosing
// a different format, a fan-out, or multiple inputs removes the opt-in.
func (m *wizard) handlerDestination() {
	m.steps = handlerSteps
	p := m.options.Current
	h := &m.handler
	if p != nil && p.Distributed() && h.Type == "json" && len(h.Inputs()) == 1 && h.Publish == "" {
		m.steps = []step{handlerName, kind, consume, publish, recipient, review}
	} else {
		h.DeliverHTTP = false
	}
}

// Keep the active step when enabling or removing the first local consumer.
func (m *wizard) refreshDeploymentSteps() {
	if m.action != "init" || !slices.Contains(m.steps, destination) {
		return
	}
	active := m.current()
	next := deploymentSteps(m.project)
	if i := slices.Index(next, active); i >= 0 {
		m.steps, m.index = next, i
	}
}

// Quick start still asks about scaling. Nothing is installed in a cluster.
func (m *wizard) reviewOrScale() {
	if m.project.Module == "" {
		m.project.Module = scaffold.DefaultModule(m.project.ProjectName)
	}
	if i := slices.Index(m.steps, traffic); i >= 0 && len(m.project.ConsumerTopics()) > 0 {
		m.goTo(i)
		return
	}
	m.goTo(len(m.steps) - 1)
}

func (m *wizard) startReplicas(id string) error {
	p, err := scaffold.Preset("orders")
	if err != nil {
		return err
	}
	if err = p.ApplyTarget(id); err != nil {
		return err
	}
	m.project, m.operation, m.quick = p, "", true
	m.begin("init", deploymentSteps(p))
	return nil
}

package ui

import (
	"errors"
	"maps"
	"slices"

	"github.com/drblury/hatch/internal/scaffold"
)

const (
	subscription    step = "Does this handler need its own copy?"
	recipient       step = "What happens after processing?"
	recipientName   step = "Which HTTPS recipient?"
	recipientAction step = "Which action?"
	recipientFields step = "Which fields should be sent?"
	recipientPolicy step = "What if the reply is lost?"
	destination     step = "Where will this run?"
	traffic         step = "How often does work arrive?"
)

func deploymentSteps(p scaffold.Project) []step {
	kind := starter
	if p.Scenario != "" {
		if !p.Distributed() {
			return scenarioSteps
		}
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

// A target changes the transport, persistence and available settings. Keep
// a local draft through any number of shared/Kubernetes switches. The name,
// module, domain features and secret names belong to the service throughout.
func (m *wizard) rememberLocalStack() {
	p := m.project
	p.Runtime.Ports = maps.Clone(p.Runtime.Ports)
	p.Runtime.Settings = maps.Clone(p.Runtime.Settings)
	m.localStack = &p
}

func (m *wizard) restoreLocalStack() error {
	p := &m.project
	if p.SendsHTTP() {
		return errors.New("keep shared or Kubernetes workers for idempotent HTTPS delivery")
	}
	old := m.localStack
	if old != nil && old.Template == p.Template && old.Scenario == p.Scenario {
		p.Transport, p.Database, p.WithDatabase, p.KV = old.Transport, old.Database, old.WithDatabase, old.KV
		p.Runtime.Ports, p.Runtime.Settings = old.Runtime.Ports, old.Runtime.Settings
		p.Runtime.AutoPorts, p.Runtime.Operations = old.Runtime.AutoPorts, old.Runtime.Operations
		p.MetricsEnabled, p.WebUIEnabled = old.MetricsEnabled, old.WebUIEnabled
		if old.WithAPIWeaver == p.WithAPIWeaver {
			p.WithInfraEndpoints, p.Runtime.Auth = old.WithInfraEndpoints, old.Runtime.Auth
		}
		m.localStack = nil
		return nil
	}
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
	return nil
}

func (m *wizard) selectDestination(id string) error {
	p := &m.project
	if id == "local" {
		if p.WithWorkflows {
			return errors.New("turn off Timers & joins in Features before selecting a local service")
		}
		if p.Distributed() {
			if err := m.restoreLocalStack(); err != nil {
				return err
			}
		}
		p.Target, p.Scaling = "", ""
		if p.Scenario != "" && (m.profile == "kubernetes" || m.profile == "shared") {
			m.profile = profileFor(*p)
		}
	} else if id != p.Target {
		if p.WithSimulator {
			return errors.New("the simulator runs on one computer. Choose a worker or an API for replicas")
		}
		if !p.Distributed() {
			m.rememberLocalStack()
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
		m.steps = []step{handlerName, kind, consume, publish, recipient}
		if m.namedDelivery() {
			m.steps = append(m.steps, recipientName, recipientAction, recipientFields, recipientPolicy)
		}
		m.steps = append(m.steps, review)
	} else {
		h.ClearDelivery()
	}
	if p != nil && p.Distributed() {
		m.steps = slices.Insert(slices.Clone(m.steps), slices.Index(m.steps, consume)+1, subscription)
	}
	if !m.namedDelivery() {
		for _, field := range []step{recipientName, recipientAction, recipientFields} {
			delete(m.drafts, field)
		}
	}
}

// A policy is selected before the user fills in the name.
func (m *wizard) namedDelivery() bool {
	return m.handler.Recipient != "" || m.handler.DeliveryPolicy != ""
}

func (m *wizard) recoveryPolicy() string {
	policy := m.handler.DeliveryPolicy
	if policy == "" {
		policy = "review"
	}
	if m.handler.DeliveryLookup {
		policy += "-lookup"
	}
	return policy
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

package ui

import (
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

const (
	scenario        step = "Choose a business scenario"
	scenarioProfile step = "Choose infrastructure"
)

var scenarioSteps = []step{name, scenario, scenarioProfile, module, destination, transport, database, keys, tools, features, environment, review}

func projectWizard(p scaffold.Project, options Options) *wizard {
	m := &wizard{options: options, action: "init", project: p, operation: options.Operation, quick: options.Quick, steps: projectSteps}
	if p.Scenario != "" {
		// The CLI already expanded the profile and applied explicit overrides.
		// Opening a wizard must not replace that recipe with an empty starter.
		m.steps, m.quick, m.profile = scenarioSteps, true, options.Profile
		if m.profile == "" {
			m.profile = profileFor(p)
		}
	}
	if p.Distributed() || !m.quick && p.Scenario == "" {
		m.steps = deploymentSteps(p)
	}
	return m
}

// Saved recipes contain concrete settings, not the name of their initial
// profile. Show an inferred label only when the infrastructure matches.
func profileFor(p scaffold.Project) string {
	for _, profile := range scaffold.Profiles {
		base, err := scaffold.ScenarioProject(p.Scenario, profile.ID)
		if err == nil && p.Transport == base.Transport && p.DB() == base.DB() &&
			p.KVName() == base.KVName() && slices.Equal(p.Tools, base.Tools) {
			return profile.ID
		}
	}
	return "custom"
}

func (m *wizard) profileLabel() string {
	if m.project.Distributed() {
		return m.project.DeploymentSummary()
	}
	if m.profile == "" {
		return profileFor(m.project)
	}
	if profileFor(m.project) != m.profile {
		return m.profile + " · edited"
	}
	return m.profile
}

func scenarioRows() []item {
	rows := make([]item, 0, len(scaffold.Scenarios))
	for _, s := range scaffold.Scenarios {
		rows = append(rows, item{id: s.Name, label: s.Title, note: "/" + s.Collection, detail: s.Description + "."})
	}
	return rows
}

func (m *wizard) openScenarios() {
	m.scenarioSource, m.choice = m.current(), ""
	m.begin("scenarios", []step{scenario, scenarioProfile})
}

func (m *wizard) leaveScenarios() {
	switch m.scenarioSource {
	case starter:
		m.begin("init", projectSteps)
		m.goTo(slices.Index(projectSteps, starter))
	case browse:
		m.begin("browse", []step{browse})
	case profiles:
		m.begin("quick", []step{profiles})
	default:
		m.begin("", []step{home})
	}
}

func (m *wizard) startScenario(id string) error {
	distributed := id == "kubernetes" || id == "shared"
	base := id
	if distributed {
		base = "local"
	}
	p, err := scaffold.ScenarioProject(m.choice, base)
	if err != nil {
		return err
	}
	if m.scenarioSource == starter {
		p.ProjectName, p.Module = m.project.ProjectName, m.project.Module
		p.Runtime.Secrets, p.Runtime.Settings, p.Runtime.Ports = m.project.Runtime.Secrets, m.project.Runtime.Settings, m.project.Runtime.Ports
		if m.project.Runtime.Auth != "" {
			p.Runtime.Auth = m.project.Runtime.Auth
		}
	}
	steps := scenarioSteps
	if distributed {
		p.KV = ""
		if err = p.ApplyTarget(id); err != nil {
			return err
		}
		steps = deploymentSteps(p)
	}
	m.project, m.profile, m.quick = p, id, true
	m.operation = m.options.Operation
	if !m.options.DryRun && m.operation == "" && id != "local" && !distributed {
		m.operation = "up"
	}
	m.scenarioSource = home
	m.syncSettings()
	m.begin("init", steps)
	if p.ProjectName != "" {
		m.reviewOrScale()
	}
	return nil
}

// Switching infrastructure in review keeps the service name, code additions,
// runtime settings and explicit startup choice. Re-selecting the same profile
// leaves any individual overrides untouched.
func (m *wizard) changeProfile(id string) error {
	if id == m.profile {
		return nil
	}
	p := &m.project
	base, err := scaffold.ScenarioProject(p.Scenario, id)
	if err != nil {
		return err
	}
	if p.Tool("jaeger") {
		p.WithOTEL = base.WithOTEL
	}
	p.SelectDatabase(base.DB())
	p.Transport, p.KV, p.Tools = base.Transport, base.KV, base.Tools
	m.profile = id
	return nil
}

func projectTitle(p scaffold.Project) string {
	if s := p.ScenarioInfo(); s.Title != "" {
		return s.Title
	}
	return p.Template
}

func (m *wizard) scenarioSummary() string {
	startup := m.startup()
	if m.options.DryRun {
		startup = "Preview only"
	}
	return strings.Join([]string{m.project.Scenario, m.profileLabel(), startup}, "  ·  ")
}

func exerciseRows() []item {
	return []item{
		{id: "confirm", label: "Run exercise", note: "hatch exercise", detail: "Checks each operation, its history and the final state against expected.json."},
		{id: "cancel", label: "Cancel", note: "Back to project", detail: "Use Check a receipt to read an existing operation."},
	}
}

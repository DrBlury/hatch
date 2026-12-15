package ui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

var (
	accent      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F46A2C"))
	muted       = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#61645E", Dark: "#A7ABA3"})
	title       = lipgloss.NewStyle().Bold(true)
	ErrCanceled = errors.New("setup cancelled, no files written")
)

func Interactive() bool { return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd()) }

type step string

const (
	name        step = "Service name"
	starter     step = "Choose a template"
	module      step = "Go module path"
	transport   step = "Choose a transport"
	features    step = "Service features"
	handlerName step = "Handler name"
	kind        step = "Message format"
	consume     step = "Consume topic"
	publish     step = "Publish topic"
	review      step = "Review"
)

type wizard struct {
	project                      scaffold.Project
	handler                      scaffold.Handler
	steps                        []step
	index, cursor, width, height int
	input                        textinput.Model
	problem                      error
	confirmed                    bool
}

type toggle struct {
	label string
	value *bool
}

func (m *wizard) toggles() []toggle {
	p := &m.project
	return []toggle{
		{"HTTP API", &p.WithAPIWeaver}, {"Probes & API docs", &p.WithInfraEndpoints},
		{"Simulator", &p.WithSimulator}, {"Example handlers", &p.WithExamples},
		{"Dashboard", &p.WebUIEnabled}, {"Prometheus", &p.MetricsEnabled},
		{"MongoDB support", &p.WithDatabase}, {"OpenTelemetry", &p.WithOTEL},
	}
}

func Init(p scaffold.Project) (scaffold.Project, error) {
	m := &wizard{project: p, steps: []step{name, starter, module, transport, features, review}}
	err := m.run()
	return m.project, err
}

func Add(h scaffold.Handler) (scaffold.Handler, error) {
	m := &wizard{handler: h, steps: []step{handlerName, kind, consume, publish, review}}
	err := m.run()
	return m.handler, err
}

func (m *wizard) run() error {
	m.width, m.height = 78, 24
	m.open()
	if _, err := tea.NewProgram(m, tea.WithOutput(os.Stderr), tea.WithInput(os.Stdin)).Run(); err != nil {
		return err
	}
	if !m.confirmed {
		return ErrCanceled
	}
	return nil
}

func (m *wizard) Init() tea.Cmd { return textinput.Blink }
func (m *wizard) current() step { return m.steps[m.index] }
func (m *wizard) choices() []string {
	switch m.current() {
	case starter:
		return scaffold.StarterNames()
	case transport:
		return serviceconfig.Transports
	case kind:
		return scaffold.HandlerKinds
	case features:
		var items []string
		for _, t := range m.toggles() {
			mark := "[ ]"
			if *t.value {
				mark = "[✓]"
			}
			items = append(items, mark+" "+t.label)
		}
		return items
	}
	return nil
}
func (m *wizard) open() {
	m.problem = nil
	m.cursor = 0
	m.input = textinput.New()
	m.input.CharLimit = 200
	m.input.Width = max(8, min(m.width-9, 65))
	m.input.Prompt = accent.Render("› ")
	var v, hint string
	switch m.current() {
	case name:
		v, hint = m.project.ProjectName, "my-service"
	case module:
		v, hint = m.project.Module, m.project.ProjectName
	case starter:
		m.cursor = max(0, slices.Index(scaffold.StarterNames(), m.project.Template))
	case transport:
		m.cursor = max(0, slices.Index(serviceconfig.Transports, m.project.Transport))
	case handlerName:
		v, hint = m.handler.Name, "OrderCreated"
	case kind:
		m.cursor = max(0, slices.Index(scaffold.HandlerKinds, m.handler.Type))
	case consume:
		v, hint = m.handler.Consume, "orders.created"
	case publish:
		v, hint = m.handler.Publish, "Optional"
	}
	m.input.Placeholder = hint
	m.input.SetValue(v)
	if hint != "" {
		m.input.Focus()
	}
}
func (m *wizard) next() error {
	value := strings.TrimSpace(m.input.Value())
	switch m.current() {
	case name:
		if err := scaffold.ValidateName(value); err != nil {
			return err
		}
		if m.project.Module == m.project.ProjectName {
			m.project.Module = ""
		}
		m.project.ProjectName = value
	case starter:
		chosen := m.choices()[m.cursor]
		if chosen != m.project.Template {
			p, _ := scaffold.Preset(chosen)
			m.project.Template = p.Template
			m.project.Features = p.Features
			m.project.Handlers = p.Handlers
			m.project.Resources = p.Resources
			m.project.Schemas = p.Schemas
			m.project.Endpoints = p.Endpoints
		}
	case module:
		if value == "" {
			value = m.project.ProjectName
		}
		m.project.Module = value
		if err := scaffold.ValidateModule(value); err != nil {
			return err
		}
	case transport:
		m.project.Transport = m.choices()[m.cursor]
	case features:
		if err := m.project.Validate(); err != nil {
			return err
		}
	case handlerName:
		if err := scaffold.ValidateIdentifier(value); err != nil {
			return err
		}
		m.handler.Name = value
	case kind:
		m.handler.Type = m.choices()[m.cursor]
		if m.handler.Type != "proto" {
			m.handler.ProtoType = ""
		}
	case consume:
		if value == "" {
			return errors.New("enter an incoming topic")
		}
		m.handler.Consume = value
	case publish:
		m.handler.Publish = value
		if err := m.handler.Validate(); err != nil {
			return err
		}
	case review:
		m.confirmed = true
		return nil
	}
	m.index++
	m.open()
	return nil
}

func (m *wizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		if key.Width > 0 && key.Height > 0 {
			m.width, m.height = key.Width, key.Height
		}
		m.input.Width = max(8, min(m.width-9, 65))
	case tea.KeyMsg:
		m.problem = nil
		options := m.choices()
		if len(options) > 0 && key.Type == tea.KeyRunes && len(key.Runes) > 1 && !key.Paste {
			for _, r := range key.Runes {
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			}
			return m, nil
		}
		switch key.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit
		case "shift+tab", "ctrl+b":
			if m.index > 0 {
				m.index--
				m.open()
			}
			return m, textinput.Blink
		case "enter":
			m.problem = m.next()
			if m.confirmed {
				return m, tea.Quit
			}
			return m, textinput.Blink
		}
		if len(options) > 0 {
			switch key.String() {
			case "up", "k":
				m.cursor = (m.cursor + len(options) - 1) % len(options)
			case "down", "j", "tab":
				m.cursor = (m.cursor + 1) % len(options)
			case " ":
				if m.current() == features {
					p := &m.project
					t := m.toggles()[m.cursor]
					*t.value = !*t.value
					if !p.WithAPIWeaver && t.value == &p.WithAPIWeaver {
						p.WithInfraEndpoints = false
					}
					if p.WithInfraEndpoints {
						p.WithAPIWeaver = true
					}
				}
			}
			return m, nil
		}
	}
	if !m.input.Focused() {
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

var descriptions = map[string]string{
	"channel": "In memory, no broker required", "io": "Append-only local file", "sqlite": "Local SQL queue with CGO",
	"postgres": "PostgreSQL queue", "nats": "NATS Core", "nats-jetstream": "Durable NATS stream",
	"kafka": "Kafka consumer group", "rabbitmq": "AMQP queues", "aws": "SNS and SQS with a local emulator", "http": "HTTP message delivery",
	"proto": "Protobuf JSON using structpb.Struct", "json": "Pass a JSON object through", "raw": "Process arbitrary bytes", "cloudevents": "Consume by CloudEvents type",
}

func (m *wizard) View() string {
	if m.confirmed {
		return ""
	}
	var b strings.Builder
	line := func(s string) { b.WriteString("  " + s + "\n") }
	width := max(16, min(70, m.width-4))
	wrap := lipgloss.NewStyle().Width(width)
	line("")
	line(accent.Render("◒ HATCH") + muted.Render(fmt.Sprintf("   /   %02d of %02d", m.index+1, len(m.steps))))
	line(title.Render(string(m.current())))
	line("")
	help := "enter next"
	if m.current() == review {
		if m.steps[0] == name {
			p := m.project
			line(wrap.Render(p.Module))
			line(accent.Render(p.Template) + "   ·   " + p.Transport)
			var enabled []string
			for _, t := range m.toggles() {
				if *t.value {
					enabled = append(enabled, t.label)
				}
			}
			if len(enabled) > 0 {
				line(wrap.Render(strings.Join(enabled, " · ")))
			}
		} else {
			h := m.handler
			line(wrap.Render(h.Name + "   ·   " + h.Type))
			flow := h.Consume + " → " + h.Name
			if h.Publish != "" {
				flow += " → " + h.Publish
			}
			line(wrap.Render(flow))
		}
		help = "enter confirm"
	} else if items := m.choices(); len(items) > 0 {
		n := min(len(items), max(3, m.height-10))
		start := min(max(0, m.cursor-n+1), len(items)-n)
		for i := start; i < start+n; i++ {
			key := items[i]
			label := key
			desc := descriptions[key]
			if m.current() == starter {
				desc = scaffold.Starters[i].Description
			}
			if desc != "" && width > len(desc)+21 {
				label = fmt.Sprintf("%-16s%s", key, desc)
			}
			if m.cursor == i {
				line(accent.Render("› " + label))
			} else {
				line("  " + label)
			}
		}
		if m.current() == starter {
			line("")
			line(muted.Render(wrap.Render(scaffold.Starters[m.cursor].Flow)))
		}
		help = "↑↓ select   enter next"
		if m.current() == features {
			help = "↑↓ move   space toggle   enter next"
		}
	} else {
		line(m.input.View())
		if m.current() == module {
			line(muted.Render("Enter uses the service name"))
		}
		if m.current() == publish {
			line(muted.Render("Leave blank for a final consumer"))
		}
	}
	line("")
	if m.problem != nil {
		line(accent.Render(wrap.Render(m.problem.Error())))
	}
	if m.index > 0 {
		help += "   shift+tab back"
	}
	line(muted.Render(wrap.Render(help + "   esc cancel")))
	return b.String()
}

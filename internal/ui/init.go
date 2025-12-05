package ui

import (
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("205")).
			Bold(true).
			Padding(1, 0)

	questionStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("252")).
			MarginTop(1).
			MarginBottom(1)

	selectedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("205")).
			Bold(true)

	helpStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241")).
			MarginTop(1)

	successStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("42")).
			Bold(true)

	errorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196")).
			Bold(true)
)

type InitModel struct {
	projectNameInput textinput.Model
	transportList    list.Model
	withHandlers     bool
	withSimulator    bool
	metricsEnabled   bool
	webUIEnabled     bool
	withAPIWeaver    bool
	withInfraEndpoints bool
	currentStep      step
	yesNoSelection   bool // true for Yes, false for No
	width            int
	height           int
	err              error
}

type step int

const (
	stepProjectName step = iota
	stepTransport
	stepHandlers
	stepSimulator
	stepMetrics
	stepWebUI
	stepAPIWeaver
	stepInfraEndpoints
	stepComplete
)

type InitResult struct {
	ProjectName        string
	Transport          string
	WithHandlers       bool
	WithSimulator      bool
	MetricsEnabled     bool
	WebUIEnabled       bool
	WithAPIWeaver      bool
	WithInfraEndpoints bool
}

var transports = []string{
	"kafka",
	"rabbitmq",
	"nats",
	"aws",
	"http",
	"io",
	"sqlite",
	"postgres",
	"channel",
}

func NewInitModel() InitModel {
	ti := textinput.New()
	ti.Placeholder = "my-service"
	ti.Focus()
	ti.CharLimit = 50
	ti.Width = 50

	items := make([]list.Item, len(transports))
	for i, t := range transports {
		items[i] = item{title: t, desc: getTransportDesc(t)}
	}

	l := list.New(items, itemDelegate{}, 50, 14)
	l.Title = "Select Transport"
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(true)
	l.Styles.Title = titleStyle
	l.Styles.TitleBar = lipgloss.NewStyle().
		Foreground(lipgloss.Color("205")).
		Bold(true)

	return InitModel{
		projectNameInput:   ti,
		transportList:      l,
		currentStep:        stepProjectName,
		withHandlers:       false,
		withSimulator:      false,
		metricsEnabled:     true, // Default to enabled
		webUIEnabled:       true, // Default to enabled
		withAPIWeaver:      false,
		withInfraEndpoints: true, // Default to enabled if APIWeaver is selected
		yesNoSelection:     true, // Default to Yes
	}
}

func getTransportDesc(transport string) string {
	descs := map[string]string{
		"kafka":    "Apache Kafka - Distributed event streaming",
		"rabbitmq": "RabbitMQ - Message broker",
		"nats":     "NATS - Lightweight messaging system",
		"aws":      "AWS SQS/SNS - Cloud messaging",
		"http":     "HTTP - RESTful event handling",
		"io":       "IO - Standard I/O streams",
		"sqlite":   "SQLite - File-based queue",
		"postgres": "PostgreSQL - Database-backed queue",
		"channel":  "Channel - In-memory Go channels (testing)",
	}
	if desc, ok := descs[transport]; ok {
		return desc
	}
	return "Event transport"
}

func (m InitModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m InitModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit

		case "enter":
			return m.handleEnter()

		case "up", "k":
			if m.isYesNoStep() {
				m.yesNoSelection = true
				return m, nil
			}

		case "down", "j":
			if m.isYesNoStep() {
				m.yesNoSelection = false
				return m, nil
			}

		case "y", "Y":
			if m.isYesNoStep() {
				m.yesNoSelection = true
				return m.handleEnter()
			}

		case "n", "N":
			if m.isYesNoStep() {
				m.yesNoSelection = false
				return m.handleEnter()
			}
		}
	}

	var cmd tea.Cmd
	switch m.currentStep {
	case stepProjectName:
		m.projectNameInput, cmd = m.projectNameInput.Update(msg)
	case stepTransport:
		m.transportList, cmd = m.transportList.Update(msg)
	}

	return m, cmd
}

func (m InitModel) handleEnter() (tea.Model, tea.Cmd) {
	switch m.currentStep {
	case stepProjectName:
		name := strings.TrimSpace(m.projectNameInput.Value())
		if name == "" {
			m.err = fmt.Errorf("project name cannot be empty")
			return m, nil
		}
		if err := validateProjectName(name); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.currentStep = stepTransport
		return m, nil

	case stepTransport:
		selected := m.transportList.SelectedItem()
		if selected == nil {
			return m, nil
		}
		m.currentStep = stepHandlers
		m.yesNoSelection = true // Reset to Yes for handlers question
		return m, nil

	case stepHandlers:
		if m.yesNoSelection {
			m.withHandlers = true
			m.currentStep = stepSimulator
			m.yesNoSelection = true // Reset to Yes for next question
		} else {
			m.withHandlers = false
			m.currentStep = stepComplete
			return m, tea.Quit
		}
		return m, nil

	case stepSimulator:
		if m.yesNoSelection {
			m.withSimulator = true
			m.currentStep = stepMetrics
			m.yesNoSelection = m.metricsEnabled // Use current value as default
		} else {
			m.withSimulator = false
			m.currentStep = stepMetrics
			m.yesNoSelection = m.metricsEnabled // Use current value as default
		}
		return m, nil

	case stepMetrics:
		m.metricsEnabled = m.yesNoSelection
		m.currentStep = stepWebUI
		m.yesNoSelection = m.webUIEnabled // Use current value as default
		return m, nil

	case stepWebUI:
		m.webUIEnabled = m.yesNoSelection
		m.currentStep = stepAPIWeaver
		m.yesNoSelection = m.withAPIWeaver // Use current value as default
		return m, nil

	case stepAPIWeaver:
		m.withAPIWeaver = m.yesNoSelection
		if m.withAPIWeaver {
			m.currentStep = stepInfraEndpoints
			m.yesNoSelection = m.withInfraEndpoints // Use current value as default
		} else {
			m.currentStep = stepComplete
			return m, tea.Quit
		}
		return m, nil

	case stepInfraEndpoints:
		m.withInfraEndpoints = m.yesNoSelection
		m.currentStep = stepComplete
		return m, tea.Quit
	}

	return m, nil
}

func (m InitModel) isYesNoStep() bool {
	return m.currentStep == stepHandlers ||
		m.currentStep == stepSimulator ||
		m.currentStep == stepMetrics ||
		m.currentStep == stepWebUI ||
		m.currentStep == stepAPIWeaver ||
		m.currentStep == stepInfraEndpoints
}

func (m InitModel) View() string {
	if m.width == 0 {
		return "Loading..."
	}

	var s strings.Builder

	// Title
	s.WriteString(titleStyle.Render("✨ Protoflow Project Initialization ✨"))
	s.WriteString("\n\n")

	// Error message
	if m.err != nil {
		s.WriteString(errorStyle.Render("Error: " + m.err.Error()))
		s.WriteString("\n\n")
	}

	switch m.currentStep {
	case stepProjectName:
		s.WriteString(questionStyle.Render("What would you like to name your project?"))
		s.WriteString("\n\n")
		s.WriteString(m.projectNameInput.View())
		s.WriteString("\n")
		s.WriteString(helpStyle.Render("Press Enter to continue"))

	case stepTransport:
		s.WriteString(questionStyle.Render("Which transport would you like to use?"))
		s.WriteString("\n\n")
		s.WriteString(m.transportList.View())
		s.WriteString("\n")
		s.WriteString(helpStyle.Render("↑/↓ to navigate, Enter to select"))

	case stepHandlers:
		s.WriteString(questionStyle.Render("Would you like to generate example handlers?"))
		s.WriteString("\n\n")
		if m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ Yes"))
		} else {
			s.WriteString("  Yes")
		}
		s.WriteString("\n")
		if !m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ No"))
		} else {
			s.WriteString("  No")
		}
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("↑/↓ or Y/N to select, Enter to confirm"))

	case stepSimulator:
		s.WriteString(questionStyle.Render("Would you like to include an event simulator?"))
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("The simulator will emit events every 5 seconds"))
		s.WriteString("\n\n")
		if m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ Yes"))
		} else {
			s.WriteString("  Yes")
		}
		s.WriteString("\n")
		if !m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ No"))
		} else {
			s.WriteString("  No")
		}
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("↑/↓ or Y/N to select, Enter to confirm"))

	case stepMetrics:
		s.WriteString(questionStyle.Render("Would you like to enable metrics?"))
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("Metrics provide Prometheus-compatible endpoints for monitoring"))
		s.WriteString("\n\n")
		if m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ Yes"))
		} else {
			s.WriteString("  Yes")
		}
		s.WriteString("\n")
		if !m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ No"))
		} else {
			s.WriteString("  No")
		}
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("↑/↓ or Y/N to select, Enter to confirm"))

	case stepWebUI:
		s.WriteString(questionStyle.Render("Would you like to enable WebUI (API)?"))
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("WebUI provides a web interface for monitoring and debugging"))
		s.WriteString("\n\n")
		if m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ Yes"))
		} else {
			s.WriteString("  Yes")
		}
		s.WriteString("\n")
		if !m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ No"))
		} else {
			s.WriteString("  No")
		}
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("↑/↓ or Y/N to select, Enter to confirm"))

	case stepAPIWeaver:
		s.WriteString(questionStyle.Render("Would you like to add APIWeaver (HTTP API)?"))
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("APIWeaver provides OpenAPI-based HTTP endpoints with generated handlers"))
		s.WriteString("\n\n")
		if m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ Yes"))
		} else {
			s.WriteString("  Yes")
		}
		s.WriteString("\n")
		if !m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ No"))
		} else {
			s.WriteString("  No")
		}
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("↑/↓ or Y/N to select, Enter to confirm"))

	case stepInfraEndpoints:
		s.WriteString(questionStyle.Render("Would you like to include default infrastructure endpoints?"))
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("Includes /healthz, /readyz, /info/status, /info/version, and API docs"))
		s.WriteString("\n\n")
		if m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ Yes"))
		} else {
			s.WriteString("  Yes")
		}
		s.WriteString("\n")
		if !m.yesNoSelection {
			s.WriteString(selectedStyle.Render("→ No"))
		} else {
			s.WriteString("  No")
		}
		s.WriteString("\n\n")
		s.WriteString(helpStyle.Render("↑/↓ or Y/N to select, Enter to confirm"))

	case stepComplete:
		// This shouldn't be shown, but just in case
		s.WriteString(successStyle.Render("Configuration complete!"))
	}

	s.WriteString("\n\n")
	s.WriteString(helpStyle.Render("Press Ctrl+C or Q to quit"))

	return s.String()
}

func validateProjectName(name string) error {
	if name == "" {
		return fmt.Errorf("project name cannot be empty")
	}

	invalidChars := []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|"}
	for _, char := range invalidChars {
		if strings.Contains(name, char) {
			return fmt.Errorf("project name cannot contain: %s", char)
		}
	}

	return nil
}

// item represents a list item
type item struct {
	title string
	desc  string
}

func (i item) FilterValue() string { return i.title }

// itemDelegate handles rendering list items
type itemDelegate struct{}

func (d itemDelegate) Height() int                             { return 1 }
func (d itemDelegate) Spacing() int                            { return 0 }
func (d itemDelegate) Update(_ tea.Msg, _ *list.Model) tea.Cmd { return nil }
func (d itemDelegate) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	i, ok := listItem.(item)
	if !ok {
		return
	}

	var style lipgloss.Style
	if index == m.Index() {
		style = selectedStyle
	} else {
		style = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	}

	title := style.Render(i.title)
	desc := lipgloss.NewStyle().
		Foreground(lipgloss.Color("241")).
		Render("  " + i.desc)

	fmt.Fprint(w, lipgloss.JoinHorizontal(lipgloss.Left, title, desc))
}

// RunInitUI runs the interactive init UI and returns the result
func RunInitUI() (InitResult, error) {
	m := NewInitModel()
	p := tea.NewProgram(m, tea.WithAltScreen())

	finalModel, err := p.Run()
	if err != nil {
		return InitResult{}, err
	}

	model, ok := finalModel.(InitModel)
	if !ok {
		return InitResult{}, fmt.Errorf("unexpected model type")
	}

	if model.currentStep != stepComplete {
		return InitResult{}, fmt.Errorf("initialization cancelled")
	}

	selectedTransport := model.transportList.SelectedItem()
	if selectedTransport == nil {
		return InitResult{}, fmt.Errorf("no transport selected")
	}

	return InitResult{
		ProjectName:        strings.TrimSpace(model.projectNameInput.Value()),
		Transport:          selectedTransport.(item).title,
		WithHandlers:       model.withHandlers,
		WithSimulator:      model.withSimulator,
		MetricsEnabled:     model.metricsEnabled,
		WebUIEnabled:       model.webUIEnabled,
		WithAPIWeaver:      model.withAPIWeaver,
		WithInfraEndpoints: model.withInfraEndpoints,
	}, nil
}

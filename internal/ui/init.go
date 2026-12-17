// Package ui contains Hatch's keyboard-driven terminal interface. Each
// wizard builds a request in memory. Commands own every project write.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/scaffold"
)

var ErrCanceled = errors.New("setup cancelled, no files written")

func Interactive() bool {
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd()) && os.Getenv("TERM") != "dumb"
}
func AutoLaunch() bool { return Interactive() && term.IsTerminal(os.Stdout.Fd()) }

type step string

const (
	home         step = "Home"
	profiles     step = "Quick start"
	environment  step = "Local setup"
	browse       step = "Explore templates"
	recipes      step = "Built-in examples"
	discover     step = "Integrations"
	name         step = "Service name"
	starter      step = "Choose a template"
	module       step = "Go module path"
	transport    step = "Choose a transport"
	database     step = "Application database"
	keys         step = "Key-value store"
	tools        step = "Developer tools"
	features     step = "Service features"
	handlerName  step = "Handler name"
	kind         step = "Message format"
	consume      step = "Input topics"
	publish      step = "Output topics"
	resourceName step = "Resource name"
	route        step = "Collection path"
	fields       step = "Record fields"
	change       step = "Change topic"
	event        step = "Choose an event"
	contracts    step = "Event contracts"
	endpoints    step = "HTTP routes"
	routeActions step = "Route actions"
	topicActions step = "Topic actions"
	payload      step = "Event data"
	receiptID    step = "Receipt ID or path"
	submissionID step = "Original request ID"
	stack        step = "Local stack"
	review       step = "Review"
)

var projectSteps = deploymentSteps(scaffold.Project{})
var handlerSteps = []step{handlerName, kind, consume, publish, review}
var resourceSteps = []step{resourceName, route, fields, change, review}

type Request struct {
	Action                 string
	Setup                  scaffold.SetupOptions
	Project                scaffold.Project
	Handler                scaffold.Handler
	Resource               scaffold.Resource
	Topic, Data, Operation string
	ReceiptPath, RequestID string
	Cloud                  bool
}
type Options struct {
	Context                 context.Context
	Version                 string
	Operation               string
	Profile                 string
	Current                 *scaffold.Project
	Preview                 func(Request) ([]string, error)
	Routes                  func() ([]scaffold.HTTPRoute, error)
	NoMotion, DryRun, Quick bool
}

type wizard struct {
	options                             Options
	fromHome                            bool
	quick                               bool
	scenarioSource                      step
	choice, profile                     string
	field                               item
	fresh                               bool
	rotate                              []string
	action                              string
	project                             scaffold.Project
	localStack                          *scaffold.Project
	handler                             scaffold.Handler
	resource                            scaffold.Resource
	topic, data, operation              string
	receiptPath, requestID              string
	report                              scaffold.EventReport
	endpoint                            scaffold.HTTPRoute
	routes                              []scaffold.HTTPRoute
	cloud                               bool
	steps                               []step
	index, cursor, width, height        int
	input                               textinput.Model
	problem                             error
	confirmed                           bool
	editing, help, searching, showFiles bool
	filter                              string
	files                               []string
	drafts                              map[step]string
	fileCursor                          int
	planError                           error
	motion                              motion
}

func (m *wizard) request() Request {
	return Request{
		Action: m.action, Setup: m.setupChanges(), Project: m.project,
		Handler: m.handler, Resource: m.resource, Topic: m.topic, Data: m.data,
		Cloud: m.cloud, Operation: m.operation,
		ReceiptPath: m.receiptPath, RequestID: m.requestID,
	}
}

func Launch(options Options) (Request, error) {
	m := &wizard{options: options, steps: []step{home}, fromHome: true}
	err := m.run()
	return m.request(), err
}
func Init(p scaffold.Project, options Options) (Request, error) {
	m := projectWizard(p, options)
	err := m.run()
	return m.request(), err
}
func Add(h scaffold.Handler, options Options) (scaffold.Handler, error) {
	m := &wizard{options: options, action: "add", handler: h, steps: handlerSteps}
	m.handlerDestination()
	err := m.run()
	return m.handler, err
}
func Resource(r scaffold.Resource, options Options) (scaffold.Resource, error) {
	m := &wizard{options: options, action: "resource", resource: r, steps: resourceSteps}
	err := m.run()
	return m.resource, err
}

func (m *wizard) run() error {
	if !Interactive() {
		return errors.New("open a terminal to start Hatch, or use hatch --help for scriptable commands")
	}
	m.width, m.height = 80, 24
	if w, h, err := term.GetSize(os.Stderr.Fd()); err == nil && w > 0 && h > 0 {
		m.width, m.height = w, h
	}
	m.options.NoMotion = m.options.NoMotion || os.Getenv("HATCH_NO_MOTION") != ""
	m.open()
	opts := []tea.ProgramOption{tea.WithOutput(os.Stderr), tea.WithInput(os.Stdin), tea.WithAltScreen(), tea.WithFPS(45)}
	if m.options.Context != nil {
		opts = append(opts, tea.WithContext(m.options.Context))
	}
	if _, err := tea.NewProgram(m, opts...).Run(); err != nil {
		if errors.Is(err, tea.ErrProgramKilled) {
			return ErrCanceled
		}
		return err
	}
	if !m.confirmed {
		return ErrCanceled
	}
	return nil
}
func (m *wizard) Init() tea.Cmd { return tea.Batch(m.tick(), m.blink()) }
func (m *wizard) blink() tea.Cmd {
	if m.options.NoMotion || !m.input.Focused() {
		return nil
	}
	return textinput.Blink
}
func (m *wizard) current() step { return m.steps[m.index] }
func (m *wizard) open() {
	m.problem, m.planError = nil, nil
	m.cursor, m.fileCursor = 0, 0
	m.searching, m.showFiles, m.help, m.filter = false, false, false, ""
	m.field = item{}
	m.input = textinput.New()
	m.input.CharLimit = 200
	m.input.Width = m.inputWidth()
	m.input.Prompt = accent.Render("› ")
	m.input.PlaceholderStyle = muted
	m.input.Cursor.Style = accent
	if m.options.NoMotion {
		m.input.Cursor.SetMode(cursor.CursorStatic)
	}
	var v, hint string
	var id string
	switch m.current() {
	case name:
		v, hint = m.project.ProjectName, "my-service"
	case module:
		v, hint = m.project.Module, scaffold.DefaultModule(m.project.ProjectName)
	case starter:
		id = m.project.Template
	case scenario:
		id = m.project.Scenario
		if m.action == "scenarios" {
			id = m.choice
		}
	case scenarioProfile:
		id = m.profile
	case destination:
		id = m.project.Target
		if id == "" {
			id = "local"
		}
	case recipient:
		if m.namedDelivery() {
			id = "named"
		} else if m.handler.DeliverHTTP {
			id = "https"
		} else {
			id = "here"
		}
	case recipientName:
		v, hint = m.handler.Recipient, "billing"
	case recipientAction:
		v, hint = m.handler.DeliveryAction, "post"
	case recipientFields:
		v, hint = m.handler.DeliveryFields, "id=record.id,amount=record.data.cents"
		m.input.CharLimit = 4096
	case recipientPolicy:
		id = m.recoveryPolicy()
	case traffic:
		id = m.project.ScaleMode()
	case transport:
		id = m.project.Transport
	case database:
		id = m.project.DB()
	case keys:
		id = m.project.KVName()
	case handlerName:
		v, hint = m.handler.Name, "OrderCreated"
	case kind:
		id = m.handler.Type
		if m.handler.ProtoType == scaffold.ParcelType {
			id = scaffold.ParcelType
		}
	case consume:
		v, hint = m.handler.Consume, "orders.web, orders.shop"
		m.input.CharLimit = 2048
	case subscription:
		v, hint = m.handler.Subscription, "Optional, e.g. billing"
		m.input.CharLimit = 63
	case publish:
		v, hint = m.handler.Publish, "stock.reserve, audit.orders"
		m.input.CharLimit = 2048
	case resourceName:
		v, hint = m.resource.Name, "Ticket"
	case route:
		v, hint = m.resource.Path, defaultRoute(m.resource)
	case fields:
		v, hint = m.resource.Properties, "title:string:required,closed:boolean"
		m.input.CharLimit = 2048
	case change:
		v, hint = m.resource.Publish, "Optional"
	case endpoints:
		id = m.endpoint.Method + " " + m.endpoint.Path
	case event, contracts:
		m.problem = m.loadEvents()
		id = m.topic
	case receiptID:
		v, hint = m.receiptPath, m.options.Current.SubmissionPath()+"/…"
	case submissionID:
		v, hint = m.requestID, "Optional"
	case payload:
		v, hint = m.data, "Enter a message"
		m.input.CharLimit = 64 << 10
	case review:
		m.files = nil
		if m.options.Preview != nil {
			m.files, m.planError = m.options.Preview(m.request())
		}
	}
	if id != "" {
		for i, item := range m.items() {
			if item.id == id {
				m.cursor = i
				break
			}
		}
	}
	if hint != "" {
		if draft, ok := m.drafts[m.current()]; ok {
			v = draft
			delete(m.drafts, m.current())
		}
		m.input.Placeholder = hint
		m.input.SetValue(v)
		m.input.CursorEnd()
		m.input.Focus()
	}
	m.motion.open(m.progress(), m.options.NoMotion)
}

func defaultRoute(r scaffold.Resource) string { r.Path = ""; return r.Route() }
func (m *wizard) goTo(n int) {
	m.index = max(0, min(len(m.steps)-1, n))
	m.open()
}
func (m *wizard) begin(action string, steps []step) {
	m.localStack = nil
	m.action = action
	m.drafts = make(map[step]string)
	m.steps = steps
	m.editing = false
	m.goTo(0)
}
func (m *wizard) chooseHome(id string) error {
	m.operation, m.quick, m.profile = "", false, ""
	switch id {
	case "quick":
		m.begin(id, []step{profiles})
	case "scenarios":
		m.openScenarios()
	case "examples":
		m.begin(id, []step{recipes})
	case "init", "browse", "discover":
		m.project, _ = scaffold.Preset("worker")
		m.project.Runtime.AutoPorts = true
		switch id {
		case "init":
			m.begin(id, deploymentSteps(m.project))
		case "browse":
			m.begin(id, []step{browse})
		case "discover":
			m.begin(id, []step{discover})
		}
	case "add":
		m.handler = scaffold.Handler{Type: "json"}
		m.begin(id, handlerSteps)
	case "resource":
		m.resource = scaffold.Resource{}
		m.begin(id, resourceSteps)
	case "try":
		m.topic, m.data = "", ""
		m.begin(id, []step{event, payload, review})
	case "routes":
		if m.options.Routes == nil {
			return errors.New("HTTP routes require a service with an API")
		}
		routes, err := m.options.Routes()
		if err != nil {
			return err
		}
		m.routes = routes
		m.endpoint = scaffold.HTTPRoute{}
		m.begin(id, []step{endpoints, routeActions})
	case "events":
		m.topic = ""
		m.begin(id, []step{contracts, topicActions})
	case "receipt":
		if m.options.Current == nil || m.options.Current.SubmissionPath() == "" {
			return errors.New("this service has no order, job or operation receipts")
		}
		m.receiptPath, m.requestID = "", ""
		m.begin(id, []step{receiptID, submissionID, review})
	case "smoke":
		if smokeTarget(m.options.Current).route == "" {
			return errors.New("this service has no supported live smoke test")
		}
		m.begin(id, []step{review})
	case "exercise":
		if m.options.Current == nil || m.options.Current.ScenarioPath() == "" {
			return errors.New("this service has no scenario exercise")
		}
		m.begin(id, []step{review})
	case "stack":
		m.begin(id, []step{stack, review})
	case "dlq", "studio", "doctor", "inspect", "dev", "dev-deps", "setup", "config", "live", "diff":
		m.action = id
		m.confirmed = true
	case "quit":
		m.action = ""
		m.confirmed = true
	}
	return nil
}
func (m *wizard) chooseStarter(id string) {
	if id == m.project.Template {
		return
	}
	old := m.project
	p, _ := scaffold.Preset(id)
	p.ProjectName, p.Module, p.Transport = old.ProjectName, old.Module, old.Transport
	if old.Database != "" {
		p.SelectDatabase(old.Database)
	}
	if old.HasKV() && (old.Template != "cache" || old.KV != "memory") {
		p.KV = old.KV
	}
	p.Tools = slices.Clone(old.Tools)
	p.Runtime = old.Runtime
	if old.Bearer() {
		p.WithAPIWeaver, p.WithInfraEndpoints = true, true
	}
	if old.Distributed() {
		p.Target, p.Scaling = old.Target, old.Scaling
		p.Transport = "postgres"
		p.SelectDatabase("postgres")
		if len(p.ConsumerTopics()) == 0 {
			p.Scaling = ""
		}
	}
	m.project = p
	m.syncSettings()
}
func (m *wizard) selectIntegration(id string) {
	category, id, _ := strings.Cut(id, "/")
	p := &m.project
	switch category {
	case "database":
		p.SelectDatabase(id)
	case "kv":
		p.KV = id
	case "tools":
		if id == "adminer" {
			p.SelectDatabase("postgres")
		}
		if id == "redis-commander" {
			p.KV = "redis"
		}
		p.Tools = []string{id}
	case "transport":
		p.Transport = id
	}
	p.Resolve()
	m.begin("init", projectSteps)
}

func (m *wizard) next() error {
	value := strings.TrimSpace(m.input.Value())
	var selected item
	if !m.input.Focused() {
		items := m.filtered()
		if len(items) == 0 {
			return errors.New("no results, clear the search with Esc")
		}
		selected = items[m.cursor]
	}
	switch m.current() {
	case home:
		return m.chooseHome(selected.id)
	case profiles:
		return m.startProfile(selected.id)
	case scenario:
		if m.action == "scenarios" {
			m.choice = selected.id
			m.goTo(1)
			return nil
		}
		m.project.Scenario = selected.id
	case scenarioProfile:
		if m.action == "scenarios" {
			return m.startScenario(selected.id)
		}
		if err := m.changeProfile(selected.id); err != nil {
			return err
		}
	case environment:
		if m.input.Focused() {
			return m.saveSetting(value)
		}
		if selected.id != "continue" {
			return m.setting(selected, 1)
		}
		if err := m.project.Validate(); err != nil {
			return err
		}
	case recipes:
		p, err := examples.Project(selected.id)
		if err != nil {
			return err
		}
		// Keep the full recipe intact on the fast path. Selecting a project
		// never starts Compose. All settings remain editable in Review.
		m.project, m.quick, m.operation = p, true, ""
		steps := projectSteps
		if p.Scenario != "" {
			m.profile, steps = profileFor(p), scenarioSteps
		}
		m.syncSettings()
		m.begin("init", steps)
		return nil
	case browse:
		m.chooseStarter(selected.id)
		m.begin("init", deploymentSteps(m.project))
		return nil
	case discover:
		m.selectIntegration(selected.id)
		return nil
	case name:
		if err := scaffold.ValidateName(value); err != nil {
			return err
		}
		if m.project.Module == scaffold.DefaultModule(m.project.ProjectName) {
			m.project.Module = ""
			if m.editing {
				m.project.Module = scaffold.DefaultModule(value)
			}
		}
		m.project.ProjectName = value
		if m.quick && !m.editing {
			m.reviewOrScale()
			return nil
		}
	case starter:
		m.chooseStarter(selected.id)
	case module:
		if value == "" {
			value = scaffold.DefaultModule(m.project.ProjectName)
		}
		if err := scaffold.ValidateModule(value); err != nil {
			return err
		}
		m.project.Module = value
	case destination:
		if err := m.selectDestination(selected.id); err != nil {
			return err
		}
		if m.editing && m.project.Kubernetes() && len(m.project.ConsumerTopics()) > 0 {
			m.goTo(slices.Index(m.steps, traffic))
			return nil
		}
	case traffic:
		m.project.Scaling = selected.id
		if m.quick && !m.editing {
			m.goTo(len(m.steps) - 1)
			return nil
		}
	case transport:
		m.project.Transport = selected.id
	case database:
		if m.project.DB() != selected.id {
			m.project.SelectDatabase(selected.id)
		}
	case keys:
		if selected.id == "none" && m.project.Template == "cache" {
			return errors.New("choose a store for the cache starter")
		}
		m.project.KV = selected.id
		if !m.project.HasKV() {
			m.project.WithKVAPI = false
		}
	case features, tools:
		m.syncSettings()
		if err := m.project.Validate(); err != nil {
			return err
		}
	case handlerName:
		if err := scaffold.ValidateIdentifier(value); err != nil {
			return err
		}
		m.handler.Name = value
	case kind:
		m.handler.Type = selected.id
		if selected.id == scaffold.ParcelType {
			m.handler.Type, m.handler.ProtoType = "proto", scaffold.ParcelType
		} else if m.handler.Type != "proto" || m.handler.ProtoType == scaffold.ParcelType {
			m.handler.ProtoType = ""
		}
	case consume:
		h := m.handler
		h.ClearDelivery()
		h.Consume, h.Publish = value, ""
		if err := h.Validate(); err != nil {
			return err
		}
		m.handler.Consume = strings.Join(h.Inputs(), ",")
	case subscription:
		h := m.handler
		h.ClearDelivery()
		h.Subscription = value
		if err := h.Validate(); err != nil {
			return err
		}
		m.handler.Subscription = value
	case publish:
		h := m.handler
		h.ClearDelivery()
		h.Publish = value
		if err := h.Validate(); err != nil {
			return err
		}
		m.handler.Publish = strings.Join(h.Outputs(), ",")
	case recipient:
		if selected.id == "named" {
			m.handler.DeliverHTTP = true
			if m.handler.Recipient == "" {
				m.handler.DeliveryPolicy = "review"
				m.editing = false
			}
		} else {
			m.handler.ClearDelivery()
			m.handler.DeliverHTTP = selected.id == "https"
		}
	case recipientName, recipientAction, recipientFields, recipientPolicy:
		h := m.handler
		switch m.current() {
		case recipientName:
			h.Recipient = value
		case recipientAction:
			h.DeliveryAction = value
		case recipientFields:
			h.DeliveryFields = value
		case recipientPolicy:
			h.DeliveryPolicy, h.DeliveryLookup = strings.CutSuffix(selected.id, "-lookup")
			if h.DeliveryPolicy == "review" {
				h.DeliveryAttempts = 0
			}
		}
		if _, err := h.DeliverySettings(); err != nil {
			return err
		}
		m.handler = h
	case resourceName:
		if err := scaffold.ValidateIdentifier(value); err != nil {
			return err
		}
		if m.resource.Path == defaultRoute(m.resource) {
			m.resource.Path = ""
		}
		m.resource.Name = value
	case route:
		if value == "" {
			value = defaultRoute(m.resource)
		}
		if !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "{} ") {
			return errors.New("enter a static path such as /tickets")
		}
		m.resource.Path = value
	case fields:
		if value == "" {
			value = m.input.Placeholder
		}
		m.resource.Properties = value
	case change:
		m.resource.Publish = value
	case endpoints, routeActions:
		return m.chooseRoute(selected.id)
	case contracts, topicActions:
		m.chooseContract(selected.id)
		return nil
	case event:
		m.selectEvent(selected.id)
	case receiptID:
		target, err := m.options.Current.ReceiptPath(value)
		if err != nil {
			return err
		}
		if target != m.receiptPath {
			// A different record cannot inherit the last POST's identity.
			m.requestID = ""
			m.editing = false
			delete(m.drafts, submissionID)
		}
		m.receiptPath = target
	case submissionID:
		if value != "" && !scaffold.ValidRequestID(value) {
			return errors.New("use the original request ID, or leave this blank")
		}
		m.requestID = value
	case payload:
		reader := m.report.Operations["receive."+m.topic]
		if reader.Kind != "raw" && !json.Valid([]byte(value)) {
			return errors.New("enter valid JSON before continuing")
		}
		if reader.Kind == "json" && !strings.HasPrefix(value, "{") {
			return errors.New("this handler needs a JSON object")
		}
		m.data = m.input.Value()
	case stack:
		m.operation = selected.id
	case review:
		if selected.id == "cancel" {
			m.begin("", []step{home})
			return nil
		}
		if m.cursor > 0 {
			m.editing = true
			if m.action == "configure" {
				m.goTo(0)
				for i, row := range m.items() {
					if row.id == selected.id {
						m.cursor = i
						break
					}
				}
				return nil
			}
			// Review keeps established shortcuts even when a conditional
			// question was asked earlier in the wizard.
			m.goTo(slices.Index(m.steps, step(selected.id)))
			return nil
		}
		if m.planError != nil {
			return m.planError
		}
		m.confirmed = true
		return nil
	}
	if m.action == "add" {
		m.handlerDestination()
	}
	if m.action == "init" {
		m.syncSettings()
	}
	if m.editing {
		m.editing = false
		m.goTo(len(m.steps) - 1)
	} else {
		m.goTo(m.index + 1)
	}
	return nil
}

func (m *wizard) back() {
	if m.editing {
		m.editing = false
		m.goTo(len(m.steps) - 1)
		return
	}
	if m.index > 0 {
		if m.input.Focused() {
			if m.drafts == nil {
				m.drafts = make(map[step]string)
			}
			m.drafts[m.current()] = m.input.Value()
		}
		m.goTo(m.index - 1)
	} else if m.action == "scenarios" {
		m.leaveScenarios()
	} else if m.fromHome && m.quick && m.current() == name && m.project.Scenario != "" {
		m.choice = m.project.Scenario
		m.begin("scenarios", []step{scenario, scenarioProfile})
		m.goTo(1)
	} else if m.fromHome && m.quick && m.current() == name {
		m.begin("quick", []step{profiles})
	} else if m.fromHome {
		m.begin("", []step{home})
	}
}

func (m *wizard) toggle() error {
	rows := m.filtered()
	if len(rows) == 0 {
		return nil
	}
	row := rows[m.cursor]
	if row.lock != "" {
		return errors.New(row.lock)
	}
	p := &m.project
	switch m.current() {
	case tools:
		if i := slices.Index(p.Tools, row.id); i >= 0 {
			p.Tools = slices.Delete(p.Tools, i, i+1)
		} else {
			p.Tools = append(p.Tools, row.id)
		}
	case features:
		for _, t := range m.toggles() {
			if t.label != row.id {
				continue
			}
			*t.value = !*t.value
			if t.value == &p.WithAPIWeaver && !*t.value {
				p.WithInfraEndpoints = false
				p.WithKVAPI = false
			}
			if p.WithInfraEndpoints || p.WithKVAPI {
				p.WithAPIWeaver = true
			}
			if p.WithKVAPI && !p.HasKV() {
				if p.Distributed() {
					p.KV = "redis"
				} else {
					p.KV = "memory"
				}
			}
			break
		}
	default:
		return fmt.Errorf("no toggle on %s", m.current())
	}
	m.syncSettings()
	return nil
}

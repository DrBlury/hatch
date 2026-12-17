package ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

// Quick start takes the same editable project through the same review and
// collision checks as a custom build. No project is written by the wizard.
func (m *wizard) startProfile(id string) error {
	if id == "kubernetes" || id == "shared" {
		return m.startReplicas(id)
	}
	p, err := scaffold.Preset("orders")
	if err != nil {
		return err
	}
	if err = p.ApplyProfile(id); err != nil {
		return err
	}
	m.project, m.operation, m.quick = p, "", true
	if id != "local" {
		m.operation = "up"
	}
	m.begin("init", projectSteps)
	return nil
}

func (m *wizard) startup() string {
	switch m.operation {
	case "dev":
		return "Run with Go"
	case "up":
		return "Start full stack"
	case "deps":
		return "Start dependencies"
	default:
		return "Create files only"
	}
}

func quantity(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// Review shows before/after values only for public fields. A key rotation
// displays a name and a verb. Values never pass through the terminal model.
func (m *wizard) changeRows() []item {
	p, base := m.project, m.options.Current
	opts := m.setupChanges()
	var rows []item
	for _, key := range opts.Rotate {
		rows = append(rows, item{id: "rotate/" + key, label: key, note: "Rotate on save", detail: "Previous credentials stop working when the service reloads."})
	}
	if opts.AutoPorts {
		rows = append(rows, item{id: "auto", label: "Port conflicts", note: "Reassign busy ports", detail: "Hatch picks free ports when applying the changes."})
	}
	for _, b := range p.Bindings() {
		if v := p.Port(b.ID); v != base.Port(b.ID) {
			rows = append(rows, item{id: "port/" + b.ID, label: portTitles[b.ID] + " port", note: fmt.Sprintf("%d → %d", base.Port(b.ID), v), detail: b.Key})
		} else if opts.AutoPorts && !m.fresh && slices.Contains(m.files, b.Key) {
			rows = append(rows, item{id: "port/" + b.ID, label: portTitles[b.ID] + " port", note: fmt.Sprintf("%d → free on save", v), detail: "Busy on this machine. Enter a number to keep a fixed port."})
		}
	}
	for _, s := range p.Options() {
		if v := p.Setting(s.ID); v != base.Setting(s.ID) {
			rows = append(rows, item{id: "set/" + s.ID, label: settingTitles[s.ID], note: displaySetting(base.Setting(s.ID)) + " → " + displaySetting(v), detail: s.Key})
		}
	}
	return rows
}

func (m *wizard) environmentSummary() string {
	if m.action == "configure" {
		if n := len(m.changeRows()); n > 0 {
			return quantity(n, "edit") + " · .env only"
		}
		if m.fresh {
			return "Prepare this clone"
		}
		return "Keep current values"
	}
	p := m.project
	parts := []string{m.startup()}
	if p.Operations() == "replay" {
		parts = append(parts, "SQL replay")
	} else if p.Operations() == "read" {
		parts = append(parts, "Live flow")
	}
	if p.Bearer() {
		parts = append(parts, "Bearer")
	}
	if p.Runtime.AutoPorts {
		parts = append(parts, "Free ports")
	}
	if n := len(p.Secrets()); n > 0 {
		parts = append(parts, quantity(n, "secret"))
	}
	return strings.Join(parts, " · ")
}

var portTitles = map[string]string{
	"api": "HTTP API", "dashboard": "Dashboard", "metrics": "Metrics", "db": "Database", "broker": "Broker", "kv": "Key-value",
	"s3-api": "Object storage", "s3": "S3 console", "smtp": "SMTP", "mailpit": "Mailpit", "otlp": "OTLP", "redis-commander": "Redis browser", "adminer": "Adminer", "prometheus": "Prometheus", "grafana": "Grafana", "jaeger": "Jaeger",
}

var settingTitles = map[string]string{
	"cors": "Browser origins", "poison-queue": "Poison queue",
	"message-limit": "HTTP event limit", "log": "Log format", "level": "Log level", "retries": "Handler retries", "sql-max-deliver": "SQL deliveries", "max-interruptions": "Worker interruptions", "retry-initial": "First retry", "retry-max": "Max retry delay", "timeout": "API timeout", "body-limit": "Body limit (B)", "interval": "Simulator period",
	"bind": "Listen address", "metrics-bind": "Metrics address", "kafka-offset": "Kafka offset", "nats-stream": "Stream name", "nats-group": "Consumer group", "nats-ack-wait": "Ack window", "nats-max-deliver": "Max deliveries", "kafka-group": "Kafka group", "kafka-client": "Kafka client",
}

var settingNotes = map[string]string{
	"cors":              "Allow exact origins such as http://localhost:5173. Separate with spaces. Use off to disable.",
	"poison-queue":      "Send failed messages here after retries. Use off to disable.",
	"message-limit":     "Maximum size of a broker message in bytes, up to 64 MiB.",
	"body-limit":        "Maximum HTTP body in bytes, up to 64 MiB.",
	"retries":           "Extra handler attempts per delivery. Use 0 to disable middleware retries.",
	"max-interruptions": "0 tracks lost leases. A positive threshold holds a repeatedly interrupted delivery until an operator releases it. Enable replay first.",
	"sql-max-deliver":   "1–16 SQL deliveries including the first. A successful poison forward ends delivery.",
	"timeout":           "Maximum time for each HTTP request, such as 30s.",
	"interval":          "Time between simulated events, such as 2s or 1m.",
	"retry-initial":     "Delay before retrying an event, such as 500ms.",
	"retry-max":         "Upper bound for exponential backoff, such as 12s.",
	"nats-stream":       "JetStream namespace. Use a single name without spaces or dots.",
	"nats-group":        "Workers with the same group share work. A separate group gets its own copy.",
	"nats-ack-wait":     "Time allowed for processing before redelivery. Include retries in this window.",
	"nats-max-deliver":  "Maximum number of broker delivery attempts per message.",
	"bind":              "Native listener. Leave on loopback to keep local endpoints private.",
	"metrics-bind":      "Native Prometheus scrape address. Leave on loopback for local access.",
	"kafka-group":       "Consumers in a group share Kafka partitions and committed offsets.",
	"kafka-client":      "Identifier that appears in broker logs and metrics.",
}

func (m *wizard) environmentItems() []item {
	p := m.project
	rows := []item{{id: "continue", label: "Review service", note: "Continue →", detail: m.environmentSummary()}}
	add := func(id, label, note, detail string) {
		rows = append(rows, item{id: id, label: label, note: note, detail: detail})
	}
	if m.action == "configure" {
		rows[0].label = "Review changes"
		if !m.fresh {
			for _, secret := range p.Secrets() {
				if !secret.Rotatable {
					continue
				}
				note := "Keep"
				if slices.Contains(m.rotate, secret.Key) {
					note = "Rotate on save"
				}
				add("rotate/"+secret.Key, secret.Key, note, "Change the "+secret.Purpose+" secret when you confirm. Previous credentials will stop working.")
			}
		}
	} else {
		if p.WebUIEnabled {
			label := map[string]string{"off": "Counts only", "read": "Read only", "replay": "Read + replay"}[p.Operations()]
			hint := "Generate a read token for live flow. Select SQLite or PostgreSQL transport for replay."
			if p.SQLTransport() {
				hint = "Read follows events. Replay adds a separate key for reviewed retries."
				if p.Distributed() {
					hint = "Read follows events. Replay also lets operators release held work. Set Worker interruptions for optional holds."
				}
			}
			add("operations", "Live flow", label, hint)
		}
		add("startup", "After creation", m.startup(), "Create files, run with Go and live reload, or start containers with Docker Compose.")
		if p.WithAPIWeaver && !p.Distributed() {
			mode := "Off"
			if p.Bearer() {
				mode = "Bearer token"
			}
			add("auth", "Protect routes", mode, "Generate a private token for application routes. Health probes and docs remain open.")
		}
	}
	inheritedAutoPorts := m.action == "configure" && m.fresh && p.Runtime.AutoPorts
	if len(p.Bindings()) > 0 && !inheritedAutoPorts {
		mode := "Keep ports"
		if p.Runtime.AutoPorts {
			mode = "Find free ports"
		}
		detail := "Use a free local port when a default is busy. Explicit ports stay fixed."
		if m.action == "configure" {
			detail = "Stop the stack first. Reassign busy ports and keep any ports you edit here."
		}
		add("auto", "Port conflicts", mode, detail)
	}
	if m.action != "configure" {
		note := "Add names…"
		if len(p.Runtime.Secrets) > 0 {
			note = strings.Join(p.Runtime.Secrets, ", ")
		}
		add("secrets", "App secrets", note, "Enter variable names only. Hatch generates independent random values in the private .env file.")
	}
	for _, b := range p.Bindings() {
		label := portTitles[b.ID]
		if label == "" {
			label = b.ID
		}
		text := strconv.Itoa(p.Port(b.ID))
		if _, ok := p.Runtime.Ports[b.ID]; (ok && m.action != "configure") || (m.action == "configure" && p.Port(b.ID) != m.options.Current.Port(b.ID)) {
			text += "  ·  fixed"
		}
		add("port/"+b.ID, label+" port", text, fmt.Sprintf("%s  ·  default %d. Clear the override to restore the default.", b.Key, b.Default))
	}
	for _, opt := range p.Options() {
		if opt.ID == "poison-queue" && (p.Distributed() || p.Operations() == "replay") {
			continue
		}
		if opt.ID == "max-interruptions" && p.Operations() != "replay" {
			continue
		}
		title := settingTitles[opt.ID]
		if title == "" {
			title = opt.ID
		}
		note := settingNotes[opt.ID]
		if opt.ID == "sql-max-deliver" || opt.ID == "retries" {
			if info := scaffold.SQLAttempts(p.Setting("retries"), p.Setting("sql-max-deliver"), p.Setting("poison-queue")); info != "" {
				note += " " + info
			}
		}
		if opt.ID == "message-limit" && p.Scenario != "" {
			note = fmt.Sprintf("Allow %d bytes to 64 MiB per event, including journal fields.", p.MinHTTPMessageBytes())
		}
		if values := p.SettingChoices(opt.ID); len(values) > 0 {
			note = "Choose " + strings.Join(values, " · ")
		}
		add("set/"+opt.ID, title, displaySetting(p.Setting(opt.ID)), opt.Key+"  ·  "+note)
	}
	return rows
}

func (m *wizard) setting(row item, dir int) error {
	for i, x := range m.environmentItems() {
		if x.id == row.id {
			m.cursor = i
			break
		}
	}
	m.searching, m.filter = false, ""
	p := m.project
	next := func(choices []string, value string) string {
		return choices[(slices.Index(choices, value)+len(choices)+dir)%len(choices)]
	}
	if key, ok := strings.CutPrefix(row.id, "rotate/"); ok {
		if idx := slices.Index(m.rotate, key); idx < 0 {
			m.rotate = append(m.rotate, key)
		} else {
			m.rotate = slices.Delete(m.rotate, idx, idx+1)
		}
		return nil
	}
	switch row.id {
	case "startup":
		modes := []string{"", "dev", "up"}
		if p.HasServices() {
			modes = []string{"", "dev", "deps", "up"}
		}
		m.operation = next(modes, m.operation)
		return nil
	case "operations":
		modes := []string{"off", "read"}
		if p.SQLTransport() {
			modes = append(modes, "replay")
		}
		p.Runtime.Operations = next(modes, p.Operations())
		if p.Operations() != "replay" {
			p.Runtime.Settings = maps.Clone(p.Runtime.Settings)
			delete(p.Runtime.Settings, "max-interruptions")
		}
	case "auth":
		if p.Bearer() {
			p.Runtime.Auth = "none"
		} else {
			p.Runtime.Auth = "bearer"
		}
	case "auto":
		p.Runtime.AutoPorts = !p.Runtime.AutoPorts
	default:
		id := strings.TrimPrefix(row.id, "set/")
		if values := p.SettingChoices(id); len(values) > 0 {
			if err := p.Runtime.SetOptions([]string{id + "=" + next(values, p.Setting(id))}); err != nil {
				return err
			}
		} else {
			m.beginEdit(row)
			return nil
		}
	}
	if err := p.Validate(); err != nil {
		return err
	}
	m.project = p
	return nil
}

func displaySetting(value string) string {
	if value == "" {
		return "off"
	}
	return value
}

func (m *wizard) beginEdit(row item) {
	m.field = row
	m.input.Reset()
	m.input.CharLimit = 120
	var value string
	switch {
	case row.id == "secrets":
		m.input.CharLimit = 4224
		m.input.Placeholder = "SESSION_KEY, WEBHOOK_SECRET"
		value = strings.Join(m.project.Runtime.Secrets, ", ")
	case strings.HasPrefix(row.id, "port/"):
		id := strings.TrimPrefix(row.id, "port/")
		m.input.Placeholder = strconv.Itoa(m.project.Port(id))
		for _, port := range m.project.Bindings() {
			if port.ID == id {
				m.input.Placeholder = strconv.Itoa(port.Default)
			}
		}
		if n, ok := m.project.Runtime.Ports[id]; ok {
			value = strconv.Itoa(n)
		}
	default:
		id := strings.TrimPrefix(row.id, "set/")
		for _, s := range m.project.Options() {
			if s.ID == id {
				m.input.Placeholder = s.Default
			}
		}
		if id == "cors" {
			m.input.CharLimit = 2048
			m.input.Placeholder = "http://localhost:5173"
		}
		if v, ok := m.project.Runtime.Settings[id]; ok {
			value = displaySetting(v)
		}
	}
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.input.Focus()
}

func (m *wizard) endEdit() {
	m.input.Blur()
	m.input.Reset()
	m.field = item{}
}

func (m *wizard) saveSetting(value string) error {
	p := m.project
	category, id, _ := strings.Cut(m.field.id, "/")
	switch category {
	case "secrets":
		p.Runtime.Secrets = nil
		if value != "" {
			for _, k := range strings.Split(value, ",") {
				p.Runtime.Secrets = append(p.Runtime.Secrets, strings.ToUpper(strings.TrimSpace(k)))
			}
		}
	case "port":
		p.Runtime.Ports = maps.Clone(p.Runtime.Ports)
		delete(p.Runtime.Ports, id)
		if value != "" {
			if err := p.Runtime.SetPorts([]string{id + "=" + value}); err != nil {
				return err
			}
		}
	case "set":
		p.Runtime.Settings = maps.Clone(p.Runtime.Settings)
		delete(p.Runtime.Settings, id)
		if value != "" {
			if err := p.Runtime.SetOptions([]string{id + "=" + value}); err != nil {
				return err
			}
		}
	}
	if err := p.Validate(); err != nil {
		return err
	}
	m.project = p
	m.endEdit()
	return nil
}

// Remove overrides that belong to components switched off in the builder.
func (m *wizard) syncSettings() {
	p := &m.project
	if p.Distributed() {
		p.MetricsEnabled = true
		if p.WithAPIWeaver {
			p.WithInfraEndpoints = true
			p.Runtime.Auth = "bearer"
		}
		if p.KV == "memory" || p.KV == "bbolt" {
			p.KV = "redis"
		}
		if len(p.ConsumerTopics()) == 0 {
			p.Scaling = ""
		}
		delete(p.Runtime.Settings, "poison-queue")
	}
	p.Resolve()
	if !p.WebUIEnabled {
		p.Runtime.Operations = ""
	} else if !p.SQLTransport() && p.Operations() == "replay" {
		p.Runtime.Operations = "read"
	}
	if !p.Distributed() || p.Operations() != "replay" {
		delete(p.Runtime.Settings, "max-interruptions")
	}
	if !p.WithAPIWeaver {
		p.Runtime.Auth = ""
	}
	if !p.WithOTEL && strings.HasPrefix(p.Setting("log"), "otel") {
		delete(p.Runtime.Settings, "log")
	}
	bindings, options := p.Bindings(), p.Options()
	maps.DeleteFunc(p.Runtime.Ports, func(id string, _ int) bool {
		return !slices.ContainsFunc(bindings, func(b scaffold.Binding) bool { return b.ID == id })
	})
	maps.DeleteFunc(p.Runtime.Settings, func(id, _ string) bool {
		return !slices.ContainsFunc(options, func(o scaffold.Setting) bool { return o.ID == id })
	})
	m.refreshDeploymentSteps()
	if !p.HasServices() && m.operation == "deps" {
		m.operation = ""
	}
}

// Setup edits a copy of the active file settings and returns only explicit
// changes. Neither the file's secret values nor process overrides enter the UI.
func Setup(p scaffold.Project, fresh bool, options Options) (scaffold.SetupOptions, error) {
	options.Current = &p
	m := &wizard{options: options, action: "configure", steps: []step{environment, review}, project: p, fresh: fresh}
	err := m.run()
	return m.setupChanges(), err
}

func (m *wizard) setupChanges() scaffold.SetupOptions {
	if m.action != "configure" {
		return scaffold.SetupOptions{}
	}
	p, original := m.project, m.options.Current
	opts := scaffold.SetupOptions{AutoPorts: p.Runtime.AutoPorts && !original.Runtime.AutoPorts, Rotate: slices.Clone(m.rotate), DryRun: m.options.DryRun}
	if m.confirmed && m.options.Preview != nil {
		opts.ReviewedChanges = append([]string{}, m.files...)
	}
	for _, b := range p.Bindings() {
		if v := p.Port(b.ID); v != original.Port(b.ID) {
			opts.Ports = append(opts.Ports, b.ID+"="+strconv.Itoa(v))
		}
	}
	for _, s := range p.Options() {
		if v := p.Setting(s.ID); v != original.Setting(s.ID) {
			opts.Settings = append(opts.Settings, s.ID+"="+v)
		}
	}
	return opts
}

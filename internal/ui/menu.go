package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/drblury/hatch/examples"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

type item struct {
	id, label, note, detail string
	checked                 bool
	lock                    string
}

type toggle struct {
	label       string
	value       *bool
	description string
	lock        string
}

func locked(active bool, reason string) string {
	if active {
		return reason
	}
	return ""
}
func (m *wizard) toggles() []toggle {
	p := &m.project
	needsAPI := p.Scenario != "" && p.WithAPIWeaver || slices.Contains([]string{"api", "catalog", "cache", "orders"}, p.Template) || len(p.Schemas)+len(p.Endpoints)+len(p.Resources) > 0
	exampleLock := locked(p.Template == "api", "The API template needs its example handlers.")
	if p.Scenario != "" && !p.WithExamples {
		exampleLock = "The scenario uses its own command handler."
	}
	kvHint := "Expose /kv/{key}. Defaults to memory for development."
	if p.Distributed() {
		kvHint = "Use an external KV store, Redis by default. Writes cannot share the SQL transaction."
	}
	features := []toggle{
		{"HTTP API", &p.WithAPIWeaver, "Serve validated requests with APIWeaver.", locked(needsAPI, "Required by the selected template or an existing route.")},
		{"Probes & API docs", &p.WithInfraEndpoints, "Health, readiness and local OpenAPI and AsyncAPI explorers.", locked(p.Distributed() || p.Scenario != "" && p.WithInfraEndpoints, "Required for replica diagnostics and contracts when HTTP is enabled.")},
		{"Simulator", &p.WithSimulator, "Send a sample event every five seconds.", locked(p.Distributed() || p.Template == "pipeline", "Only a single-process development service can simulate traffic.")},
		{"Example handlers", &p.WithExamples, "Send jobs through a two-stage example workflow.", exampleLock},
		{"Dashboard", &p.WebUIEnabled, "See counts and latency. Choose live flow access in Setup.", ""},
		{"Prometheus endpoint", &p.MetricsEnabled, "Expose service metrics on port 9090.", locked(p.Distributed() || p.Tool("prometheus"), "Required for internal health checks or the Prometheus collector.")},
		{"OpenTelemetry", &p.WithOTEL, "Export traces, logs and metrics over OTLP.", locked(p.Tool("jaeger"), "Required by Jaeger.")},
		{"Key-value API", &p.WithKVAPI, kvHint, locked(p.Template == "cache", "Required by the cache starter.")},
	}
	if p.Distributed() {
		features = append(features, toggle{"Timers & joins", &p.WithWorkflows, "Wait for replies or schedule work across restarts. Add your own handler logic in Go.", ""})
	}
	return features
}

var descriptions = map[string]string{
	"channel": "No setup. Events stay in this process.", "io": "Append messages to a local file.",
	"sqlite": "A file-backed queue. Requires CGO.", "postgres": "SQL queue with a local PostgreSQL container.",
	"nats": "Lightweight, live publish and subscribe.", "nats-jetstream": "Durable NATS streams with acknowledged delivery.",
	"kafka": "Partitioned topics with a consumer group.", "rabbitmq": "AMQP queues through a local broker.",
	"aws": "Develop locally with Moto and dummy keys.", "http": "Deliver events over HTTP on a separate port.",
	"proto": "Use Protobuf JSON and structpb.Struct.", "json": "Accept JSON objects without losing field precision.",
	"raw": "Handle the original bytes and metadata.", "cloudevents": "Subscribe and forward by event type.",
}

func homeItems(p *scaffold.Project) []item {
	var rows []item
	add := func(id, label, note string) { rows = append(rows, item{id: id, label: label, note: note}) }
	if p != nil {
		add("dev", "Run in development", "Rebuild on save and follow live logs. Press q to stop.")
		if p.ScenarioPath() != "" {
			add("exercise", "Run scenario exercise", "Review the "+p.Scenario+" demo before writing to a new scope.")
			add("receipt", "Check a receipt", "Read an existing operation by ID or /operations/{id}.")
		}
		add("inspect", "Inspect service", "See the recipe, subscriptions and HTTP routes.")
		add("add", "Add a handler", "Connect a topic to a handler and an optional output.")
		if p.WithAPIWeaver {
			add("resource", "Add a collection", "Generate five HTTP operations, storage and tests.")
		}
		add("events", "Event contracts", "Explore topics and payloads, check wiring or print AsyncAPI.")
		if p.WithAPIWeaver {
			add("routes", "HTTP routes", "Browse operations, follow published events or check both contracts.")
		}
		if p.SampleMessage() != "" || len(p.Handlers) > 0 {
			add("try", "Try an event", "Run a message through the project on an isolated channel.")
		}
		add("doctor", "Check service", "Validate wiring and configuration, then run Go tests.")
		add("stack", "Local stack", "Manage this service's Docker Compose stack.")
		if p.HasServices() {
			add("dev-deps", "Develop with dependencies", "Start the backing services in Docker and rebuild Go on save.")
		}
		add("config", "View configuration", "Check ports, settings and credential names. Values stay private.")
		add("setup", "Configure environment", "Edit .env ports and settings, generate missing credentials or rotate app secrets.")
		add("live", "Check running stack", "Probe the running API and local dependencies.")
		if p.WebUIEnabled && p.Operations() != "off" && p.SQLTransport() {
			add("dlq", "Dead letters", "Find failed deliveries by topic, request or message and review one at a time.")
		}
		add("diff", "Compare templates", "Review changed files and library versions without updating this project.")
		if p.Submissions() {
			add("receipt", "Check a receipt", "Look up an existing submission by ID or path. Only sends GET requests.")
		}
		if target := smokeTarget(p); target.route != "" {
			add("smoke", "Live smoke test", target.detail)
		}
	}
	add("init", "Create a service", "Build a standalone Go module in this directory.")
	add("quick", "Quick start", "Choose a local stack, shared PostgreSQL or Kubernetes.")
	add("scenarios", "Business scenarios", "Build a warehouse inventory, invoice reconciliation or canary rollout service.")
	add("studio", "Hatch Studio", "Open the local browser to design a service or edit this checkout’s settings.")
	add("browse", "Explore templates", "Pick a working service and customize it.")
	add("examples", "Browse examples", "Start from a complete recipe with preconfigured handlers and infrastructure.")
	add("discover", "Browse integrations", "Choose a broker, database, key-value store or tool.")
	add("quit", "Exit", "Return to the terminal.")
	return rows
}

func (m *wizard) items() []item {
	var rows []item
	p := &m.project
	current := m.current()
	options := func(group string, values []scaffold.Integration) {
		for _, x := range values {
			row := item{id: x.ID, label: x.Name, note: x.Description}
			if current == discover {
				if x.ID == "none" {
					continue
				}
				row.id = group + "/" + x.ID
				row.detail = group
			}
			if current == tools {
				row.checked = p.Tool(x.ID)
				if !row.checked {
					row.lock = p.ToolRequirement(x.ID)
				}
				if p.Tool("grafana") && x.ID == "prometheus" {
					row.lock = "Grafana uses Prometheus. Turn off Grafana first."
				}
			}
			if current == keys && x.ID == "none" && p.Template == "cache" {
				row.lock = "Choose a store for the cache starter."
			}
			rows = append(rows, row)
		}
	}
	switch current {
	case home:
		return homeItems(m.options.Current)
	case scenario:
		return scenarioRows()
	case profiles, scenarioProfile:
		options("profiles", scaffold.Profiles)
		for i := range rows {
			rows[i].detail = map[string]string{
				"local":   "Create files first. Start with hatch dev or select Run with Go. SQLite needs a C compiler.",
				"backend": "Start four containers in Docker. Hatch sets up a private .env, bearer token and persistent volumes.",
				"full":    "Run the complete stack in Docker. Includes mail, S3 storage, Jaeger, Prometheus and Grafana.",
			}[rows[i].id]
			if current == scenarioProfile {
				rows[i].note = map[string]string{
					"local": "SQLite · bbolt", "backend": "Postgres · Redis · NATS", "full": "Backend + developer tools",
				}[rows[i].id]
				if m.action == "init" {
					rows[i].detail = scaffold.Profiles[i].Description
				}
			}
		}
		if current == profiles || m.action == "scenarios" {
			options("targets", scaffold.Targets[1:])
		}
		if current == scenarioProfile && m.profile == "custom" {
			rows = append(rows, item{id: "custom", label: "Keep custom", note: "Current settings", detail: "Keep the transport, database, key-value store and tools from the recipe."})
		}
	case environment:
		return m.environmentItems()
	case recipes:
		for _, ex := range examples.List() {
			rows = append(rows, item{id: ex.ID, label: ex.Title, note: ex.Stack, detail: ex.Summary + "  •  hatch init --from example:" + ex.ID})
		}
	case starter, browse:
		for _, s := range scaffold.Starters {
			if p.Distributed() && s.Name == "pipeline" {
				continue
			}
			rows = append(rows, item{id: s.Name, label: s.Name, note: s.Description, detail: s.Flow})
		}
	case destination:
		if p.SendsHTTP() {
			options("targets", scaffold.Targets[1:])
		} else if p.WithSimulator {
			options("targets", scaffold.Targets[:1])
		} else {
			options("targets", scaffold.Targets)
		}
		for i := range rows {
			rows[i].detail = map[string]string{
				"local":      "Choose your own transport and storage next. An in-process queue loses work on restart.",
				"shared":     "Connect all processes to one PostgreSQL database. The inbox prevents committed SQL effects from repeating.",
				"kubernetes": "Generate a Helm chart. Replaceable workers need external PostgreSQL, a service image and a Secret.",
			}[rows[i].id]
		}
	case traffic:
		options("traffic", scaffold.ScalingModes)
		if len(p.ConsumerTopics()) == 0 {
			rows = rows[:1]
			rows[0].note = "No registered inputs. Add a handler before scaling."
		}
		for i := range rows {
			rows[i].detail = map[string]string{
				"fixed": "No autoscaler needed. Start here for predictable traffic.",
				"queue": "KEDA scales on backlog with one warm worker. Supply a separate read-only database login.",
				"idle":  "Accept a cold start to save idle capacity. KEDA needs its own PostgreSQL connection.",
			}[rows[i].id]
			preview := *p
			preview.Scaling = rows[i].id
			rows[i].detail += " " + preview.ReplicaPlan().Summary() + "."
		}
	case database:
		options("database", scaffold.Databases)
		if p.Scenario != "" {
			rows = slices.DeleteFunc(rows, func(row item) bool { return row.id != "sqlite" && row.id != "postgres" })
		}
	case keys:
		options("kv", scaffold.KeyValues)
		if p.Distributed() {
			rows = slices.DeleteFunc(rows, func(row item) bool { return row.id == "memory" || row.id == "bbolt" })
		}
	case tools:
		options("tools", scaffold.DeveloperTools)
	case transport, discover:
		if current == discover {
			options("database", scaffold.Databases)
			options("kv", scaffold.KeyValues)
			options("tools", scaffold.DeveloperTools)
		}
		for _, key := range serviceconfig.Transports {
			row := item{id: key, label: scaffold.TransportName(key), note: descriptions[key]}
			if current == discover {
				row.id = "transport/" + key
				row.detail = "transport"
			}
			rows = append(rows, row)
		}
	case features:
		for _, t := range m.toggles() {
			rows = append(rows, item{id: t.label, label: t.label, note: t.description, checked: *t.value, lock: t.lock})
		}
	case recipient:
		rows = []item{
			{id: "here", label: "Finish here", note: "Keep the result in this service.", detail: "No network call. Add your business logic to the generated handler."},
			{id: "https", label: "Send to the shared HTTPS API", note: "The receiver must deduplicate Idempotency-Key.", detail: "Sends the full JSON object. Retries reuse one key. Only choose this if the receiver saves that key with the change."},
			{id: "named", label: "Send to a named HTTPS recipient", note: "Separate credentials, selected fields and recovery.", detail: "Each recipient gets its own worker Secret. Review uncertain outcomes with hatch deliveries before resending."},
		}
	case recipientPolicy:
		rows = []item{
			{id: "review", label: "Wait for review", note: "One send. Check with the recipient before retrying.", detail: "Safest if unsure. Allow a retry or confirm receipt using hatch deliveries. Changes require replay access."},
			{id: "review-lookup", label: "Check status, then wait for review", note: "Requires the Hatch status GET contract.", detail: "A matching receipt finishes delivery. An absent or unknown result still needs review."},
			{id: "idempotent", label: "Retry with the same key", note: "Only if the recipient deduplicates Idempotency-Key.", detail: "Choose only if this API saves the key with its changes. Four sends by default. See --delivery-attempts."},
			{id: "idempotent-lookup", label: "Check status before retrying", note: "Requires both status GET and deduplication.", detail: "Only a matching absent result allows another send. An unknown result blocks retries."},
		}
	case kind:
		for _, v := range scaffold.HandlerKinds {
			rows = append(rows, item{id: v, label: v, note: descriptions[v]})
		}
		rows = append(rows, item{id: scaffold.ParcelType, label: "ParcelScan · Protobuf", note: "Include the shipping.v1 schema and Go code."})
	case event:
		return m.topicRows(true)
	case contracts, topicActions:
		return m.contractRows()
	case endpoints, routeActions:
		return m.routeRows()
	case stack:
		if m.options.Current.HasServices() {
			rows = append(rows, item{id: "deps", label: "Start dependencies", note: "Run the Go service natively with its local dependencies."})
		}
		rows = append(rows,
			item{id: "up", label: "Start full stack", note: "Build and start all containers, including the service."},
			item{id: "status", label: "Show status", note: "List containers, port mappings and health."},
			item{id: "logs", label: "Recent logs", note: "Show the last 80 lines for each container."},
			item{id: "down", label: "Stop stack", note: "Remove project containers. Keep all data volumes."})
	case review:
		if m.action == "exercise" {
			return exerciseRows()
		}
		if m.action == "smoke" {
			target := smokeTarget(m.options.Current)
			return []item{
				{id: "confirm", label: "Run live test", note: target.route, detail: target.detail},
				{id: "cancel", label: "Back to project", note: "Skip the write", detail: "Use Check running stack for a read-only health check."},
			}
		}
		cta := map[string]string{"receipt": "Read receipt", "configure": "Apply to .env", "init": "Create service", "add": "Add handler", "resource": "Create collection", "try": "Run locally", "stack": "Run stack command"}[m.action]
		if m.action == "init" {
			switch m.operation {
			case "dev":
				cta = "Create & run with Go"
			case "up":
				cta = "Create & start stack"
			case "deps":
				cta = "Create & start dependencies"
			}
		}
		if cta == "" {
			cta = "Confirm"
		}
		if m.options.DryRun {
			cta = "Preview only"
		}
		if m.planError != nil {
			cta = "Resolve the issue below"
		}
		row := item{id: "confirm", label: cta}
		if len(m.files) > 0 {
			row.note = fmt.Sprintf("%d files   ·   f to inspect", len(m.files))
			if m.action == "init" && p.Scenario != "" {
				row.note = quantity(len(m.files), "file")
			}
		}
		if m.action == "configure" {
			row.note = quantity(len(m.files), "key") + "   ·   f to inspect"
			if len(m.files) == 0 {
				row.note = "No key changes"
			}
			rows = append(rows, row)
			rows = append(rows, m.changeRows()...)
			rows = append(rows, item{id: "continue", label: "Edit settings", note: "Return to local setup", detail: "Use / to find settings, credentials and ports."})
			return rows
		}
		rows = append(rows, row)
		steps := m.steps[:len(m.steps)-1]
		// Local setup has established number keys, including 0 for a
		// scenario's environment. Keep them while adding a target shortcut.
		if !p.Distributed() && slices.Contains(steps, destination) {
			steps = append(slices.DeleteFunc(slices.Clone(steps), func(s step) bool { return s == destination }), destination)
		}
		for _, s := range steps {
			rows = append(rows, item{id: string(s), label: short(s), note: m.value(s)})
		}
	}
	return rows
}

func (m *wizard) filtered() []item {
	all := m.items()
	if m.filter == "" {
		return all
	}
	words := strings.Fields(strings.ToLower(m.filter))
	matches := slices.DeleteFunc(all, func(x item) bool {
		hay := strings.ToLower(x.label + " " + x.id + " " + x.note + " " + x.detail)
		for _, w := range words {
			if !strings.Contains(hay, w) {
				return true
			}
		}
		return false
	})
	// An exact topic or command beats a mention in another row's description.
	// Keep the remaining rows in their original order.
	query := strings.TrimSpace(m.filter)
	if i := slices.IndexFunc(matches, func(x item) bool { return strings.EqualFold(x.id, query) || strings.EqualFold(x.label, query) }); i > 0 {
		exact := matches[i]
		copy(matches[1:i+1], matches[:i])
		matches[0] = exact
	}
	return matches
}
func short(s step) string {
	if s == scenario {
		return "Scenario"
	}
	if s == scenarioProfile {
		return "Profile"
	}
	if v := map[step]string{recipient: "Delivery", recipientName: "Recipient", recipientFields: "Send", recipientAction: "Action", recipientPolicy: "Recovery", destination: "Run on", traffic: "Scaling", name: "Name", starter: "Template", module: "Module", transport: "Transport", database: "Database", keys: "Key-value", tools: "Tools", features: "Features", environment: "Setup", handlerName: "Handler", kind: "Format", consume: "Listen", subscription: "Subscription", publish: "Forward", resourceName: "Collection", route: "Path", fields: "Fields", change: "Publish", event: "Topic", payload: "Payload", receiptID: "Record ID", submissionID: "Request ID", stack: "Action"}[s]; v != "" {
		return v
	}
	return string(s)
}
func (m *wizard) value(s step) string {
	p := m.project
	switch s {
	case endpoints:
		return m.endpoint.Method + " " + m.endpoint.Path
	case contracts:
		return m.topic
	case name:
		return p.ProjectName
	case starter:
		return p.Template
	case scenario:
		if m.action == "scenarios" {
			return m.choice
		}
		return projectTitle(p)
	case scenarioProfile:
		return m.profileLabel()
	case module:
		if p.Module == "" {
			return scaffold.DefaultModule(p.ProjectName)
		}
		return p.Module
	case destination:
		if p.Kubernetes() {
			return "Kubernetes · Helm · PostgreSQL"
		}
		if p.Distributed() {
			return "Shared PostgreSQL"
		}
		return "Local"
	case traffic:
		return p.ScaleMode()
	case transport:
		return p.Transport
	case database:
		return p.DB()
	case keys:
		return p.KVName()
	case tools:
		if len(p.Tools) == 0 {
			return "none"
		}
		return strings.Join(p.Tools, ", ")
	case features:
		var active []string
		for _, x := range m.toggles() {
			if *x.value {
				label := x.label
				if m.current() == review {
					if short, ok := map[string]string{"HTTP API": "API", "Probes & API docs": "Probes", "Prometheus endpoint": "Metrics", "OpenTelemetry": "OTel", "Key-value API": "KV API"}[label]; ok {
						label = short
					}
				}
				active = append(active, label)
			}
		}
		if len(active) == 0 {
			return "none"
		}
		return strings.Join(active, ", ")
	case environment:
		return m.environmentSummary()
	case handlerName:
		return m.handler.Name
	case kind:
		if m.handler.ProtoType != "" {
			return "proto · " + m.handler.ProtoType
		}
		return m.handler.Type
	case subscription:
		if m.handler.Subscription == "" {
			return "Shared queue"
		}
		return "Independent copy · " + m.handler.Subscription
	case consume:
		return m.handler.Consume
	case recipientName:
		return m.handler.Recipient
	case recipientAction:
		if m.handler.DeliveryAction == "" {
			return "post"
		}
		return m.handler.DeliveryAction
	case recipientFields:
		if m.handler.DeliveryFields == "" {
			return "Full JSON object"
		}
		return m.handler.DeliveryFields
	case recipientPolicy:
		cfg, _ := m.handler.DeliverySettings()
		return fmt.Sprintf("%s · %d × %s", m.recoveryPolicy(), cfg.Attempts, cfg.Timeout)
	case recipient:
		if m.namedDelivery() {
			return "Named HTTPS recipient"
		}
		if m.handler.DeliverHTTP {
			return "HTTPS · recipient deduplicates"
		}
		return "Finish here"
	case publish:
		if m.handler.DeliverHTTP {
			return "No additional topic"
		}
		if m.handler.Publish == "" {
			return "consumer only"
		}
		return m.handler.Publish
	case resourceName:
		return m.resource.Name
	case route:
		return m.resource.Route()
	case fields:
		return m.resource.Properties
	case change:
		if m.resource.Publish == "" {
			return "no notifications"
		}
		return m.resource.Publish
	case event:
		return m.topic
	case receiptID:
		return strings.TrimPrefix(m.receiptPath, m.options.Current.SubmissionPath()+"/")
	case submissionID:
		if m.requestID == "" {
			return "record ID only"
		}
		return m.requestID
	case payload:
		return m.data
	case stack:
		return "hatch stack " + m.operation
	}
	return ""
}

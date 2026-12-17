package scaffold

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/serviceconfig"
)

// Targets describe where the generated service will run. Development profiles
// still work for existing projects with an empty target.
var Targets = []Integration{
	{"local", "On my computer", "No cluster. Local storage stays on this machine."},
	{"shared", "Several processes", "One PostgreSQL database for the queue and business changes. Includes a local Compose database."},
	{"kubernetes", "Kubernetes", "Replaceable replicas, a Helm chart and one external PostgreSQL database."},
}

var ScalingModes = []Integration{
	{"fixed", "Steady traffic", "Three workers. No autoscaler to install."},
	{"queue", "Bursts of work", "KEDA watches ready messages. Keep one worker warm."},
	{"idle", "Long idle periods", "KEDA can stop all workers. The first job waits for a new pod."},
}

func (p Project) Distributed() bool { return p.Target == "shared" || p.Kubernetes() }
func (p Project) Kubernetes() bool  { return p.Target == "kubernetes" }
func (p Project) ScaleMode() string {
	if p.Scaling == "" {
		return "fixed"
	}
	return p.Scaling
}

// ApplyTarget sets initial choices once. Subsequent overrides and imported
// manifests are validated instead of silently rewritten at generation time.
func (p *Project) ApplyTarget(id string) error {
	if id == "k8s" {
		id = "kubernetes"
	}
	if !slices.Contains(IDs(Targets), id) {
		return errors.New("choose --target local, shared or kubernetes")
	}
	if p.Target == id {
		return nil
	}
	wasDistributed := p.Distributed()
	previous := p.Options()
	p.Target = id
	p.Scaling = ""
	if id == "local" || wasDistributed {
		return nil
	}
	p.Transport = "postgres"
	p.SelectDatabase("postgres")
	p.MetricsEnabled, p.WebUIEnabled = true, true
	p.Runtime.AutoPorts = true
	if p.Operations() == "off" {
		p.Runtime.Operations = "read"
	}
	if p.WithKVAPI {
		p.WithAPIWeaver = true
	}
	if p.WithAPIWeaver {
		p.WithInfraEndpoints = true
		p.Runtime.Auth = "bearer"
	}
	if p.KV == "memory" || p.KV == "bbolt" {
		// Local profiles include bbolt. A scenario needs only its journal.
		if p.Scenario != "" && !p.WithKVAPI {
			p.KV = ""
		} else {
			p.KV = "redis"
		}
	}
	// Drop only the retired transport's settings when converting a recipe.
	// Keep unrelated and unknown entries visible to validation. Explicit
	// overrides are applied after this step.
	p.Runtime.Ports = maps.Clone(p.Runtime.Ports)
	delete(p.Runtime.Ports, "broker")
	if p.Runtime.Settings != nil {
		p.Runtime.Settings = maps.Clone(p.Runtime.Settings)
		delete(p.Runtime.Settings, "poison-queue")
		active := p.Options()
		for _, opt := range previous {
			if !slices.ContainsFunc(active, func(v Setting) bool { return opt.ID == v.ID }) {
				delete(p.Runtime.Settings, opt.ID)
			}
		}
	}
	return nil
}

// WorkflowScope is deterministic across pods and releases. Keep a
// readable name for ordinary projects without truncating into a collision.
func (p Project) WorkflowScope() string {
	name := strings.ToLower(p.ProjectName)
	if subscriptionName.MatchString(name) && name != "pfsub" {
		return name
	}
	return fmt.Sprintf("service-%x", sha256.Sum256([]byte(p.ProjectName)))[:40]
}

func (p Project) SendsHTTP() bool {
	return slices.ContainsFunc(p.Handlers, func(h Handler) bool { return h.SendsHTTP() })
}

func (p Project) RecipientPrefix(name string) string { return serviceconfig.RecipientPrefix(name) }

func (p Project) LegacyDelivery() bool {
	return slices.ContainsFunc(p.Handlers, func(h Handler) bool { return h.DeliverHTTP && h.Recipient == "" })
}

// Only named inputs add Secrets. Multiple routes to the same recipient
// share the credential, with a different stable key per action and input.
func (p Project) RecipientNames() []string {
	var names []string
	for _, h := range p.Handlers {
		if h.Recipient != "" {
			names = append(names, h.Recipient)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (p Project) validateTarget() error {
	if p.Target != "" && !slices.Contains(IDs(Targets), p.Target) {
		return errors.New("target must be local, shared or kubernetes")
	}
	if p.Scaling != "" && (!p.Kubernetes() || !slices.Contains(IDs(ScalingModes), p.Scaling)) {
		return errors.New("use --scaling fixed, queue or idle with --target kubernetes")
	}
	if p.WithWorkflows && !p.Distributed() {
		return errors.New("durable timers and joins require --target shared or kubernetes")
	}
	if err := p.validateSubscriptions(); err != nil {
		return err
	}
	if p.SendsHTTP() && !p.Distributed() {
		return errors.New("HTTPS delivery requires --target shared or kubernetes to preserve the same key across retries")
	}
	for _, h := range p.Handlers {
		if h.SendsHTTP() || h.hasDeliveryOptions() {
			if err := h.Validate(); err != nil {
				return fmt.Errorf("handler %q: %w", h.Name, err)
			}
		}
	}
	if len(p.RecipientNames()) > 32 {
		return errors.New("use at most 32 named recipients in one service")
	}
	if !p.Distributed() {
		return nil
	}
	switch {
	case p.Transport != "postgres" || p.DB() != "postgres":
		return errors.New("replaceable workers need --transport postgres and --database postgres so queue and writes commit together")
	case p.WithSimulator:
		return errors.New("the local simulator would run independently on every replica. Disable it with --with-simulator=false, or use --target local")
	case p.WithAPIWeaver && (!p.Bearer() || !p.WithInfraEndpoints):
		return errors.New("distributed APIs require --auth bearer and --with-probes for authenticated writes and readiness")
	case !p.MetricsEnabled:
		return errors.New("keep --with-metrics enabled for the internal readiness and health listener")
	case p.KV == "memory" || p.KV == "bbolt":
		return errors.New("a pod-local key-value store disappears on replacement. Choose --kv redis or --kv none")
	case p.Setting("poison-queue") != "":
		return errors.New("use --set poison-queue=off so transactional workers can retry and dead-letter in PostgreSQL")
	case p.ScaleMode() != "fixed" && len(p.ConsumerTopics()) == 0:
		return errors.New("queue scaling needs a worker input. Add a handler or choose fixed replicas")
	}
	return nil
}

// ConsumerTopics is also used to scope the autoscaler. A downstream topic
// without a local subscriber must not keep this deployment scaled up.
func (p Project) ConsumerTopics() []string {
	var topics []string
	if p.WithWorkflows {
		topics = append(topics, "pf.clock."+p.WorkflowScope())
	}
	if p.Template == "cache" {
		topics = append(topics, "cache.put")
	}
	if p.Worker() {
		topics = append(topics, "jobs.in")
	}
	if p.Orders() {
		topics = append(topics, "orders.created", "orders.priced")
	}
	if p.Examples() {
		topics = append(topics, "example.input", "example.output")
	}
	if p.Scenario != "" {
		topics = append(topics, p.ScenarioTopic())
	}
	for _, h := range p.Handlers {
		topics = append(topics, h.DeliveryInputs()...)
	}
	slices.Sort(topics)
	return slices.Compact(topics)
}

// ReplicaPlan describes the generated Helm defaults, before operator overrides.
// A rolling deployment also needs capacity for terminating pods.
type ReplicaPlan struct {
	API        int `json:"api"`
	MinWorkers int `json:"min_workers"`
	MaxWorkers int `json:"max_workers"`
	PerPod     int `json:"connections_per_pod"`
	Peak       int `json:"connections_at_max"`
	Surge      int `json:"additional_surge_connections"`
}

func (p Project) ReplicaPlan() ReplicaPlan {
	var b ReplicaPlan
	if !p.Kubernetes() {
		return b
	}
	b.PerPod = 8
	if p.WithAPIWeaver {
		b.API = 2
		b.Surge += b.PerPod
	}
	if len(p.ConsumerTopics()) > 0 {
		b.Surge += b.PerPod
		switch p.ScaleMode() {
		case "idle":
			b.MaxWorkers = 8
		case "queue":
			b.MinWorkers, b.MaxWorkers = 1, 8
		default:
			b.MinWorkers, b.MaxWorkers = 3, 3
		}
	}
	b.Peak = (b.API + b.MaxWorkers) * b.PerPod
	return b
}

func (b ReplicaPlan) Summary() string {
	if b.Peak == 0 {
		return "Add a handler before deploying"
	}
	workers := fmt.Sprint(b.MaxWorkers)
	if b.MinWorkers != b.MaxWorkers {
		workers = fmt.Sprintf("%d–%d", b.MinWorkers, b.MaxWorkers)
	}
	return fmt.Sprintf("%d API · %s workers · up to %d database connections", b.API, workers, b.Peak)
}

func (p Project) DeploymentSummary() string {
	if !p.Distributed() {
		return "Local development"
	}
	if !p.Kubernetes() {
		return "Shared PostgreSQL · Compose for development"
	}
	return "Kubernetes · Helm · " + p.ScaleMode() + " workers"
}

func (p Project) QueueQuery() string {
	topics := p.ConsumerTopics()
	if len(topics) == 0 {
		return "SELECT 0"
	}
	for i, name := range topics {
		topics[i] = "'" + strings.ReplaceAll(name, "'", "''") + "'"
	}
	return fmt.Sprintf("SELECT count(*) FROM protoflow.messages WHERE status = 'pending' AND available_at <= statement_timestamp() AND topic IN (%s)", strings.Join(topics, ", "))
}

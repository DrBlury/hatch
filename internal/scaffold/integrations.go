package scaffold

import (
	"fmt"
	"slices"
	"strings"
)

// Integration is shared by the terminal picker, flags, and machine-readable catalog.
type Integration struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

var transportNames = map[string]string{
	"channel": "In-process channel", "io": "File", "sqlite": "SQLite", "postgres": "PostgreSQL",
	"nats": "NATS Core", "nats-jetstream": "NATS JetStream", "kafka": "Apache Kafka",
	"rabbitmq": "RabbitMQ", "http": "HTTP", "aws": "AWS SNS + SQS",
}

func TransportName(id string) string {
	if label := transportNames[id]; label != "" {
		return label
	}
	return id
}

var Databases = []Integration{
	{"memory", "Memory", "No server. Discard local records on exit."},
	{"optional", "MongoDB on demand", "Start in memory and connect when MONGO_URL is set."},
	{"sqlite", "SQLite", "Local SQL file with WAL. Native builds need CGO."},
	{"postgres", "PostgreSQL", "Relational storage with transactional updates."},
	{"mysql", "MySQL", "MySQL 8 with InnoDB and stored JSON records."},
	{"mariadb", "MariaDB", "MariaDB 11 with InnoDB and a dedicated schema."},
	{"cockroachdb", "CockroachDB", "PostgreSQL wire protocol. One local development node."},
	{"mongodb", "MongoDB", "Persist receipts and collections in documents."},
}

var KeyValues = []Integration{
	{"none", "None", "Skip the key-value layer."},
	{"memory", "Memory", "Expiring keys in this process. No dependencies."},
	{"bbolt", "bbolt", "Transactional on-disk key-value store for one process."},
	{"redis", "Redis", "Shared keys, native TTL and append-only persistence."},
	{"valkey", "Valkey", "Redis-compatible storage with append-only persistence."},
	{"memcached", "Memcached", "Fast, volatile keys with expiration and eviction."},
	{"nats", "NATS KV", "A dedicated file-backed JetStream bucket."},
}

var DeveloperTools = []Integration{
	{"mailpit", "Mailpit", "Capture local SMTP mail and preview messages."},
	{"s3", "S3 storage", "Store objects in RustFS with the Go AWS SDK."},
	{"adminer", "Adminer", "Browse PostgreSQL, MySQL or MariaDB tables."},
	{"redis-commander", "Redis Commander", "Inspect keys in a Redis or Valkey instance."},
	{"jaeger", "Jaeger", "Collect HTTP and handler traces over OTLP."},
	{"prometheus", "Prometheus", "Scrape the service and query its metrics."},
	{"grafana", "Grafana", "Open a provisioned service dashboard with Prometheus."},
}

var ToolPorts = map[string]int{
	"mailpit": 8025, "s3": 9001, "adminer": 8083, "redis-commander": 8084,
	"jaeger": 16686, "prometheus": 9091, "grafana": 3000,
}

func IDs(options []Integration) []string {
	ids := make([]string, len(options))
	for i, x := range options {
		ids[i] = x.ID
	}
	return ids
}

func (p Project) DB() string {
	if p.Database != "" {
		return p.Database
	}
	if p.WithDatabase {
		return "optional"
	}
	return "memory"
}
func (p *Project) SelectDatabase(id string) {
	p.Database = id
	if id == "optional" {
		p.Database = ""
	}
	p.WithDatabase = id != "" && id != "memory"
}
func (p Project) Mongo() bool    { return p.DB() == "optional" || p.DB() == "mongodb" }
func (p Project) SQL() bool      { return p.PQ() || p.MySQL() || p.DB() == "sqlite" }
func (p Project) PQ() bool       { return p.DB() == "postgres" || p.DB() == "cockroachdb" }
func (p Project) MySQL() bool    { return p.DB() == "mysql" || p.DB() == "mariadb" }
func (p Project) CGO() bool      { return p.Transport == "sqlite" || p.DB() == "sqlite" }
func (p Project) DBServer() bool { return p.PQ() || p.MySQL() || p.DB() == "mongodb" }
func (p Project) DBService() string {
	if p.Mongo() {
		return "mongo"
	}
	return "database"
}
func (p Project) DatabasePort() int {
	switch p.DB() {
	case "postgres":
		if p.Transport == "postgres" && !p.Distributed() {
			return 5433
		}
		return 5432
	case "mysql", "mariadb":
		return 3306
	case "cockroachdb":
		return 26257
	case "mongodb", "optional":
		return 27017
	}
	return 0
}

func (p Project) SQLURL(compose bool) string {
	host := fmt.Sprintf("127.0.0.1:%d", p.Port("db"))
	if compose {
		host = "database:5432"
		if p.MySQL() {
			host = "database:3306"
		}
		if p.DB() == "cockroachdb" {
			host = "database:26257"
		}
	}
	switch p.DB() {
	case "sqlite":
		return "records.db"
	case "postgres":
		return "postgres://hatch@" + host + "/hatch?sslmode=disable"
	case "cockroachdb":
		return "postgres://root@" + host + "/defaultdb?sslmode=disable"
	case "mysql", "mariadb":
		return "mysql://hatch@" + host + "/hatch"
	}
	return ""
}

func (p Project) KVName() string {
	if p.KV == "" {
		return "none"
	}
	return p.KV
}
func (p Project) HasKV() bool    { return p.KVName() != "none" }
func (p Project) Redis() bool    { return p.KV == "redis" || p.KV == "valkey" }
func (p Project) KVServer() bool { return p.Redis() || p.KV == "memcached" || p.KV == "nats" }
func (p Project) KVPort() int {
	switch p.KV {
	case "redis", "valkey":
		return 6379
	case "memcached":
		return 11211
	case "nats":
		if p.Transport == "nats" || p.Transport == "nats-jetstream" {
			return 4223
		}
		return 4222
	}
	return 0
}
func (p Project) KVURL(compose bool) string {
	host := fmt.Sprintf("127.0.0.1:%d", p.Port("kv"))
	if compose {
		if p.KV == "nats" {
			host = "kv:4222"
		} else {
			host = fmt.Sprintf("kv:%d", p.KVPort())
		}
	}
	switch p.KV {
	case "bbolt":
		return "keys.db"
	case "redis", "valkey":
		return "redis://" + host + "/0"
	case "memcached":
		return host
	case "nats":
		return "nats://hatch@" + host
	}
	return ""
}
func (p Project) DataVolume() bool {
	return p.CGO() || p.Transport == "io" || p.KV == "bbolt"
}

func (p Project) Tool(id string) bool { return slices.Contains(p.Tools, id) }
func (p Project) ToolRequirement(id string) string {
	switch id {
	case "adminer":
		if !p.MySQL() && p.DB() != "postgres" {
			return "choose PostgreSQL, MySQL or MariaDB for Adminer"
		}
	case "redis-commander":
		if !p.Redis() {
			return "choose Redis or Valkey for Redis Commander"
		}
	}
	return ""
}

// Resolve implied options for abbreviated recipes, command flags, and guided setup.
func (p *Project) Resolve() {
	if p.Database != "" {
		p.SelectDatabase(p.Database)
	}
	if p.WithKVAPI {
		if p.KV == "" {
			p.KV = "memory"
			if p.Distributed() {
				p.KV = "redis"
			}
		}
		p.WithAPIWeaver = true
	}
	if p.Tool("grafana") && !p.Tool("prometheus") {
		p.Tools = append(slices.Clone(p.Tools), "prometheus")
	}
	if p.Tool("prometheus") {
		p.MetricsEnabled = true
	}
	if p.Tool("jaeger") {
		p.WithOTEL = true
	}
}

func (p Project) validateIntegrations() error {
	for _, opt := range []struct {
		name, value string
		options     []Integration
	}{
		{"database", p.DB(), Databases}, {"key-value store", p.KVName(), KeyValues},
	} {
		ids := IDs(opt.options)
		if !slices.Contains(ids, opt.value) {
			return fmt.Errorf("unknown %s %q (choose %s)", opt.name, opt.value, strings.Join(ids, ", "))
		}
	}
	if p.Template == "cache" && !p.WithKVAPI {
		return fmt.Errorf("the cache template requires --with-kv-api")
	}
	if p.WithKVAPI && (!p.WithAPIWeaver || !p.HasKV()) {
		return fmt.Errorf("the key-value API needs a key-value store and --with-api")
	}
	for i, tool := range p.Tools {
		if !slices.Contains(IDs(DeveloperTools), tool) {
			return fmt.Errorf("unknown tool %q (choose %s)", tool, strings.Join(IDs(DeveloperTools), ", "))
		}
		if slices.Contains(p.Tools[:i], tool) {
			return fmt.Errorf("duplicate tool %q", tool)
		}
		if reason := p.ToolRequirement(tool); reason != "" {
			return fmt.Errorf("%s", reason)
		}
	}
	return nil
}

// Dependencies are the Compose services needed to run the Go module natively.
func (p Project) Dependencies() []string {
	var deps []string
	if p.Broker() {
		deps = append(deps, "broker")
	}
	if p.DBServer() {
		deps = append(deps, p.DBService())
	}
	if p.KVServer() {
		deps = append(deps, "kv")
	}
	return append(deps, p.Tools...)
}

// DependencyLabels is for people. Docker commands use the original service IDs.
func (p Project) DependencyLabels() []string {
	name := func(id string, options []Integration) string {
		for _, opt := range options {
			if opt.ID == id {
				return opt.Name
			}
		}
		return id
	}
	labels := p.Dependencies()
	for i, key := range labels {
		switch key {
		case "broker":
			switch p.Transport {
			case "aws":
				labels[i] = "Moto (SNS and SQS)"
			case "postgres":
				labels[i] = "PostgreSQL queue"
			default:
				labels[i] = TransportName(p.Transport)
			}
		case "database", "mongo":
			labels[i] = name(p.DB(), Databases)
			if p.Distributed() {
				labels[i] = "PostgreSQL for data and delivery"
			}
		case "kv":
			labels[i] = name(p.KVName(), KeyValues)
		default:
			labels[i] = name(key, DeveloperTools)
		}
	}
	return labels
}

func (p Project) DependencySummary() string {
	labels := p.DependencyLabels()
	if len(labels) < 2 {
		return strings.Join(labels, "")
	}
	last := len(labels) - 1
	return strings.Join(labels[:last], ", ") + " and " + labels[last]
}

func (p Project) DependencyNames() string { return strings.Join(p.Dependencies(), " ") }
func (p Project) HasServices() bool       { return len(p.Dependencies()) > 0 }

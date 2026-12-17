package scaffold

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/serviceconfig"
)

// Runtime contains only reproducible choices. A recipe never stores a resolved
// port chosen on another machine, an installation ID, or an actual secret.
type Runtime struct {
	Operations string            `yaml:"operations,omitempty" json:"operations,omitempty"`
	Auth       string            `yaml:"auth,omitempty" json:"auth,omitempty"`
	AutoPorts  bool              `yaml:"auto_ports,omitempty" json:"auto_ports,omitempty"`
	Ports      map[string]int    `yaml:"ports,omitempty" json:"ports,omitempty"`
	Settings   map[string]string `yaml:"settings,omitempty" json:"settings,omitempty"`
	Secrets    []string          `yaml:"secrets,omitempty" json:"secrets,omitempty"`
}

var Profiles = []Integration{
	{"local", "Local files", "SQLite and bbolt. Run directly with Go, without Docker."},
	{"backend", "Backend", "NATS JetStream, PostgreSQL and Redis with a protected API."},
	{"full", "Full stack", "Backend plus mail, objects, database browsers, traces and Grafana."},
}

// ApplyProfile expands the preset once. The saved recipe is self-contained,
// so editing the options or replaying it does not reapply the preset.
func (p *Project) ApplyProfile(id string) error {
	switch id {
	case "local":
		p.Transport, p.KV = "channel", "bbolt"
		p.SelectDatabase("sqlite")
	case "backend", "full":
		p.Transport, p.KV = "nats-jetstream", "redis"
		p.SelectDatabase("postgres")
		if id == "full" {
			p.Tools = IDs(DeveloperTools)
		}
	default:
		return fmt.Errorf("unknown profile %q (choose %s)", id, strings.Join(IDs(Profiles), ", "))
	}
	p.WithAPIWeaver, p.WithInfraEndpoints, p.MetricsEnabled, p.WebUIEnabled = true, true, true, true
	p.Runtime.AutoPorts, p.Runtime.Auth, p.Runtime.Operations = true, "bearer", "read"
	p.Resolve()
	return nil
}

// Operations separates API access from the dashboard's operator roles.
// Unversioned recipes remain counter-only until explicitly upgraded.
func (p Project) Operations() string {
	if p.Runtime.Operations == "" {
		return "off"
	}
	return p.Runtime.Operations
}

func (p Project) SQLTransport() bool {
	return p.Transport == "sqlite" || p.Transport == "postgres"
}

func (p Project) defaultPoisonQueue() string {
	// The poison middleware acknowledges the original on a successful forward.
	// Let the SQL subscriber see the negative acknowledgement for native replay.
	if p.Distributed() || p.Operations() == "replay" {
		return ""
	}
	return "messages-poison"
}

func (p Project) Bearer() bool { return p.Runtime.Auth == "bearer" }

// Binding links a friendly port name, its environment key and its default
// published port. Container-internal service addresses remain independent.
type Binding struct {
	ID, Key string
	Default int
}

func (p Project) Bindings() []Binding {
	var all []Binding
	add := func(id, key string, port int) { all = append(all, Binding{id, key, port}) }
	if p.WithAPIWeaver {
		add("api", "APP_SERVER_PORT", 8080)
	}
	if p.WebUIEnabled {
		add("dashboard", "WEBUI_PORT", 8081)
	}
	if p.MetricsEnabled {
		add("metrics", "METRICS_PORT", 9090)
	}
	switch p.Transport {
	case "http":
		add("broker", "HATCH_HTTP_PORT", 8082)
	case "rabbitmq":
		add("broker", "HATCH_AMQP_PORT", 5672)
	case "postgres":
		if !p.Distributed() {
			add("broker", "HATCH_POSTGRES_PORT", 5432)
		}
	case "nats", "nats-jetstream":
		add("broker", "HATCH_NATS_PORT", 4222)
	case "kafka":
		add("broker", "HATCH_KAFKA_PORT", 9092)
	case "aws":
		add("broker", "HATCH_MOTO_PORT", 5000)
	}
	if p.Mongo() {
		add("db", "HATCH_MONGO_PORT", p.DatabasePort())
	} else if p.DBServer() {
		add("db", "HATCH_DB_PORT", p.DatabasePort())
	}
	if p.KVServer() {
		add("kv", "HATCH_KV_PORT", p.KVPort())
	}
	for _, tool := range DeveloperTools {
		if !p.Tool(tool.ID) {
			continue
		}
		name := strings.ToUpper(strings.ReplaceAll(tool.ID, "-", "_"))
		switch tool.ID {
		case "mailpit":
			add("smtp", "HATCH_SMTP_PORT", 1025)
		case "s3":
			add("s3-api", "HATCH_S3_PORT", 9000)
			name = "S3_CONSOLE"
		case "jaeger":
			add("otlp", "HATCH_OTLP_PORT", 4318)
		}
		add(tool.ID, "HATCH_"+name+"_PORT", ToolPorts[tool.ID])
	}
	return all
}
func (p Project) Port(id string) int {
	if v, ok := p.Runtime.Ports[id]; ok {
		return v
	}
	for _, b := range p.Bindings() {
		if b.ID == id {
			return b.Default
		}
	}
	return 0
}

type Setting struct {
	ID, Key, Default string
}

// MinHTTPMessageBytes covers the largest valid command plus the JSON journal
// envelope. The HTTP transport sends correlation and other metadata in headers.
// TestScenarioMessageLimits measures these sizes with Protoflow's encoder.
func (p Project) MinHTTPMessageBytes() int {
	switch p.Scenario {
	case "inventory":
		return 1383 // hold with 16 distinct 40-character SKUs
	case "reconciliation":
		return 418 // reverse_receipt with three full-length references
	case "rollout":
		return 351 // plan with three full-length labels
	default:
		return 0
	}
}

// LocalSettings hides controls that the checked-out service never read.
// A generated .env.example declares the settings understood by that version.
func (p Project) LocalSettings(sample map[string]string) Project {
	_, hasLimit := sample["PROTOFLOW_SQL_MAX_DELIVER"]
	p.legacySQL = p.SQLTransport() && !hasLimit
	return p
}

func (p Project) Options() []Setting {
	retries := "5"
	if p.Distributed() {
		retries = "0"
	}
	s := []Setting{
		{"log", "LOGGER", "json"}, {"level", "LOGGER_LEVEL", "info"},
		{"poison-queue", "POISON_QUEUE", p.defaultPoisonQueue()},
		{"retries", "PROTOFLOW_RETRY_MAX_RETRIES", retries}, {"retry-initial", "PROTOFLOW_RETRY_INITIAL_INTERVAL", "1s"}, {"retry-max", "PROTOFLOW_RETRY_MAX_INTERVAL", "16s"},
	}
	if p.WithAPIWeaver || p.WebUIEnabled {
		s = append(s, Setting{"bind", "APP_BIND_HOST", "127.0.0.1"})
	}
	if p.MetricsEnabled {
		s = append(s, Setting{"metrics-bind", "METRICS_BIND_HOST", "127.0.0.1"})
	}
	switch p.Transport {
	case "sqlite", "postgres":
		if !p.legacySQL {
			deliveries := "1"
			if p.Transport == "postgres" {
				deliveries = "4"
			}
			s = append(s, Setting{"sql-max-deliver", "PROTOFLOW_SQL_MAX_DELIVER", deliveries})
			if p.Distributed() {
				s = append(s, Setting{"max-interruptions", "PROTOFLOW_POSTGRES_MAX_INTERRUPTIONS", "0"})
			}
		}
	case "kafka":
		s = append(s, Setting{"kafka-client", "KAFKA_CLIENT_ID", p.ProjectName}, Setting{"kafka-group", "KAFKA_CONSUMER_GROUP", p.ProjectName}, Setting{"kafka-offset", "KAFKA_INITIAL_OFFSET", "oldest"})
	case "nats", "nats-jetstream":
		s = append(s, Setting{"nats-group", "NATS_CONSUMER_GROUP", p.ProjectName})
		if p.Transport == "nats-jetstream" {
			s = append(s, Setting{"nats-stream", "NATS_STREAM_NAME", "PROTOFLOW"}, Setting{"nats-max-deliver", "NATS_MAX_DELIVER", "5"}, Setting{"nats-ack-wait", "NATS_ACK_WAIT", "1m"})
		}
	case "http":
		s = append(s, Setting{"message-limit", "HTTP_MAX_MESSAGE_BYTES", "1048576"})
	}
	if p.WithAPIWeaver {
		s = append(s, Setting{"cors", "APP_SERVER_CORS_ORIGINS", ""}, Setting{"timeout", "APP_SERVER_TIMEOUT", "30s"}, Setting{"body-limit", "APP_SERVER_BODY_LIMIT", "1048576"})
	}
	if p.WithSimulator {
		s = append(s, Setting{"interval", "SIMULATOR_INTERVAL", "5s"})
	}
	return s
}

// SQLAttempts explains a persistent, retryable failure. It excludes lease
// loss, manual replay and successful forwarding to a separate poison topic.
func SQLAttempts(retries, deliveries, poison string) string {
	n, err := strconv.Atoi(retries)
	count, deliveryErr := strconv.Atoi(deliveries)
	if err != nil || deliveryErr != nil || count < 1 || count > 16 || n < 0 || n > 1000 {
		return ""
	}
	calls := func(n int) string {
		if n == 1 {
			return "1 call"
		}
		return fmt.Sprintf("%d calls", n)
	}
	if poison != "" {
		return calls(n+1) + " per delivery if every failure is retryable. Successful poison forwarding ends native retries."
	}
	return fmt.Sprintf("%d SQL × %d handler = %s if every failure is retryable. A crash or replay can add work.", count, n+1, calls((n+1)*count))
}

// SettingChoices is shared by the wizard and recipe validator.
func (p Project) SettingChoices(id string) []string {
	switch id {
	case "log":
		values := []string{"json", "pretty", "text"}
		if p.WithOTEL {
			values = append(values, "otel", "otel-and-console")
		}
		return values
	case "level":
		return []string{"debug", "info", "warn", "error"}
	case "kafka-offset":
		return []string{"oldest", "newest"}
	case "bind", "metrics-bind":
		return []string{"127.0.0.1", "::1", "0.0.0.0", "::"}
	}
	return nil
}

// LoopbackAddress selects the local client address for a native listener.
// A wildcard bind selects a family, never a remote destination.
func LoopbackAddress(bind string, port int) string {
	host := "127.0.0.1"
	if strings.Contains(bind, ":") {
		host = "::1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (p Project) Setting(id string) string {
	if v, ok := p.Runtime.Settings[id]; ok {
		return v
	}
	for _, s := range p.Options() {
		if s.ID == id {
			return s.Default
		}
	}
	return ""
}
func (r *Runtime) SetPorts(values []string) error {
	result := maps.Clone(r.Ports)
	if result == nil && len(values) > 0 {
		result = map[string]int{}
	}
	for _, entry := range values {
		k, v, _ := strings.Cut(strings.TrimSpace(entry), "=")
		n, err := strconv.Atoi(v)
		if k == "" || err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("use name=port with a port from 1 to 65535, for example api=8200")
		}
		result[k] = n
	}
	r.Ports = result
	return nil
}
func (r *Runtime) SetOptions(values []string) error {
	result := maps.Clone(r.Settings)
	if result == nil && len(values) > 0 {
		result = map[string]string{}
	}
	for _, entry := range values {
		k, v, found := strings.Cut(strings.TrimSpace(entry), "=")
		optional := k == "cors" || k == "poison-queue"
		if optional && v == "off" {
			v = ""
		}
		if !found || k == "" || v == "" && !optional {
			return fmt.Errorf("use name=value, for example level=debug")
		}
		result[k] = v
	}
	r.Settings = result
	return nil
}
func (p Project) validatePorts() error {
	active := map[string]bool{}
	used := map[int]string{}
	var names []string
	for _, b := range p.Bindings() {
		names = append(names, b.ID)
		active[b.ID] = true
		n := p.Port(b.ID)
		if n < 1 || n > 65535 {
			return fmt.Errorf("choose a port from 1 to 65535 for %s", b.ID)
		}
		if other, ok := used[n]; ok {
			_, explicit := p.Runtime.Ports[b.ID]
			_, otherExplicit := p.Runtime.Ports[other]
			if !p.Runtime.AutoPorts || explicit && otherExplicit {
				return fmt.Errorf("%s and %s both use port %d", other, b.ID, n)
			}
			if !explicit {
				continue
			}
		}
		used[n] = b.ID
	}
	for k := range p.Runtime.Ports {
		if !active[k] {
			return fmt.Errorf("port %q is unavailable (active ports: %s)", k, strings.Join(names, ", "))
		}
	}
	return nil
}

var brokerLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,126}$`)

func (p Project) validateSettings() error {
	var names []string
	for _, o := range p.Options() {
		names = append(names, o.ID)
		v := p.Setting(o.ID)
		valid := false
		switch o.ID {
		case "cors":
			valid = serviceconfig.ValidOrigins(v)
			if !valid {
				return fmt.Errorf("use space-separated origins without paths, e.g. cors=http://localhost:5173")
			}
		case "poison-queue":
			if v != "" && p.Operations() == "replay" {
				return fmt.Errorf("replay needs native SQL dead letters, use --set poison-queue=off")
			}
			if v != "" && v == p.ScenarioTopic() {
				return p.reservedTopicError("poison queue")
			}
			valid = v == "" || len(v) <= 127 && topic.MatchString(v)
		case "log", "level", "kafka-offset", "bind", "metrics-bind":
			valid = slices.Contains(p.SettingChoices(o.ID), v)
		case "kafka-client", "kafka-group", "nats-group", "nats-stream":
			valid = brokerLabel.MatchString(v) && (o.ID != "nats-stream" || !strings.Contains(v, "."))
		case "max-interruptions":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 1000000 {
				return errors.New("max-interruptions must be an integer from 0 to 1000000. Use 0 to observe only")
			}
			if n > 0 && (p.Operations() != "replay" || !p.WebUIEnabled) {
				return errors.New("a positive max-interruptions needs --operations replay so an operator can release held work")
			}
			valid = true
		case "sql-max-deliver":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 16 {
				return fmt.Errorf("sql-max-deliver must be an integer from 1 to 16, including the first SQL delivery")
			}
			valid = true
		case "body-limit", "retries", "message-limit", "nats-max-deliver":
			n, err := strconv.Atoi(v)
			if o.ID == "body-limit" || o.ID == "message-limit" {
				valid = err == nil && n > 0 && n <= 64<<20
				if o.ID == "message-limit" && valid && n < p.MinHTTPMessageBytes() {
					return fmt.Errorf("message-limit must be at least %d bytes to deliver every %s command", p.MinHTTPMessageBytes(), p.Scenario)
				}
			} else {
				valid = err == nil && n >= 0 && n <= 1000 && (n > 0 || o.ID == "retries")
			}
		default:
			d, err := time.ParseDuration(v)
			valid = err == nil && d > 0 && d <= 24*time.Hour
		}
		if !valid {
			return fmt.Errorf("invalid %s setting (default %s)", o.ID, o.Default)
		}
	}
	for k := range p.Runtime.Settings {
		if !slices.Contains(names, k) {
			return fmt.Errorf("setting %q is unavailable (choose %s)", k, strings.Join(names, ", "))
		}
	}
	initial, _ := time.ParseDuration(p.Setting("retry-initial"))
	maximum, _ := time.ParseDuration(p.Setting("retry-max"))
	if initial > maximum {
		return fmt.Errorf("retry-initial must not exceed retry-max")
	}
	return nil
}

type Secret struct {
	Key, Purpose string
	Rotatable    bool
}

func (p Project) Secrets() []Secret {
	var secrets []Secret
	if p.Bearer() {
		secrets = append(secrets, Secret{"HATCH_API_TOKEN", "HTTP bearer token", true})
	}
	if p.Operations() != "off" {
		secrets = append(secrets, Secret{"PROTOFLOW_OPERATIONS_READ_TOKEN", "Live flow and queue inspection", true})
	}
	if p.Operations() == "replay" {
		secrets = append(secrets, Secret{"PROTOFLOW_OPERATIONS_TOKEN", "Live flow and SQL replay", true})
	}
	for _, key := range p.Runtime.Secrets {
		secrets = append(secrets, Secret{key, "Application", true})
	}
	if p.MySQL() || p.DB() == "postgres" || p.Mongo() {
		secrets = append(secrets, Secret{"HATCH_DB_PASSWORD", p.DBService() + " login", false})
	}
	if p.MySQL() {
		secrets = append(secrets, Secret{"HATCH_DB_ROOT_PASSWORD", "Database administrator", false})
	}
	if !p.Distributed() && slices.Contains([]string{"postgres", "rabbitmq", "nats", "nats-jetstream"}, p.Transport) {
		secrets = append(secrets, Secret{"HATCH_BROKER_PASSWORD", "Event broker", false})
	}
	if p.Redis() || p.KV == "nats" {
		secrets = append(secrets, Secret{"HATCH_KV_PASSWORD", "Key-value store", false})
	}
	if p.Tool("s3") {
		secrets = append(secrets, Secret{"S3_SECRET_KEY", "Object storage", false})
	}
	if p.Tool("grafana") {
		secrets = append(secrets, Secret{"HATCH_GRAFANA_PASSWORD", "Grafana administrator", false})
	}
	return secrets
}

var secretKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_(KEY|SECRET|TOKEN|PASSWORD|SALT)$`)

func (p Project) validateRuntime() error {
	switch p.Operations() {
	case "off":
	case "read", "replay":
		if !p.WebUIEnabled {
			return fmt.Errorf("dashboard operations require --with-webui")
		}
		if p.Operations() == "replay" {
			if !p.SQLTransport() {
				return fmt.Errorf("replay needs the sqlite or postgres message transport, independent of application storage")
			}
		}
	default:
		return fmt.Errorf("choose off, read or replay for dashboard operations")
	}
	if !slices.Contains([]string{"", "none", "bearer"}, p.Runtime.Auth) {
		return fmt.Errorf("choose none or bearer for API authentication")
	}
	if p.Bearer() && !p.WithAPIWeaver {
		return fmt.Errorf("bearer authentication requires an HTTP API")
	}
	if len(p.Runtime.Secrets) > 64 {
		return fmt.Errorf("use at most 64 application secrets")
	}
	for i, k := range p.Runtime.Secrets {
		if !secretKey.MatchString(k) || len(k) > 64 {
			return fmt.Errorf("supply secret names only, such as SESSION_KEY, WEBHOOK_SECRET or CLIENT_TOKEN")
		}
		if slices.Contains(p.Runtime.Secrets[:i], k) {
			return fmt.Errorf("duplicate secret name %s", k)
		}
		for _, prefix := range []string{"HATCH_", "COMPOSE_", "S3_", "AWS_", "MONGO_", "MYSQL_", "POSTGRES_", "REDIS_", "DOCKER_", "GIT_", "OTEL_", "LD_", "DYLD_", "SSH_", "PROTOFLOW_"} {
			if strings.HasPrefix(k, prefix) {
				return fmt.Errorf("secret prefix %s is reserved", prefix)
			}
		}
	}
	if err := p.validatePorts(); err != nil {
		return err
	}
	return p.validateSettings()
}

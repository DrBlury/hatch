// Package serviceconfig loads and validates the service environment without
// changing process state. Diagnostics identify keys, never credential values.
package serviceconfig

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/drblury/protoflow"
)

var Transports = []string{"channel", "io", "sqlite", "postgres", "nats", "nats-jetstream", "rabbitmq", "kafka", "http", "aws"}

// ValidOrigins accepts exact browser origins only. A path, userinfo, wildcard,
// query, fragment or interpolation would not identify one trusted origin.
func ValidOrigins(raw string) bool {
	if raw == "" {
		return true
	}
	origins := strings.Split(raw, " ")
	if len(origins) > 32 {
		return false
	}
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || u.Scheme+"://"+u.Host != origin || strings.HasSuffix(u.Host, ":") {
			return false
		}
		if ip := net.ParseIP(u.Hostname()); ip == nil && !originHost.MatchString(u.Hostname()) {
			return false
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return false
			}
		}
	}
	return true
}

var originHost = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

type Defaults struct {
	Operations                                              string
	Auth                                                    bool
	Secrets                                                 []string
	CommandTopic                                            string
	MinHTTPMessageBytes                                     int
	DB, KV                                                  string
	Mail, S3                                                bool
	Name, Transport                                         string
	API, Metrics, Dashboard, Database, Telemetry, Simulator bool
}

type Config struct {
	APIToken                                                        string
	BodyLimit                                                       int
	DB, DatabaseURL, KV, KVURL                                      string
	SMTPAddress, S3Endpoint, S3Bucket, S3Access, S3Secret, S3Region string
	Protoflow                                                       protoflow.Config
	Name, Format                                                    string
	Level                                                           slog.Level
	ServerPort                                                      int
	ServerTimeout, SimulatorInterval                                time.Duration
	MongoURL, MongoDB, MongoUser, MongoPassword                     string
	Tracing, OTelMetrics, OTelLogs                                  bool
	Endpoint, ServiceName                                           string
	values                                                          map[string]string
	fileOnly                                                        bool
}

// Value gives an explicitly set environment variable (including an empty
// value) priority over .env, followed by the supplied default.
func (c *Config) Value(key, fallback string) string {
	if s, ok := os.LookupEnv(key); ok && !c.fileOnly {
		return s
	}
	if s, ok := c.values[key]; ok {
		return s
	}
	return fallback
}

// The generated development adapter is deliberately limited to local Moto.
func CheckEmulator(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !slices.Contains([]string{"localhost", "127.0.0.1", "::1", "moto"}, u.Hostname()) {
		return errors.New("AWS_ENDPOINT_URL: use localhost or the local moto service for emulation")
	}
	return nil
}

var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)

// ReadEnv accepts single-line KEY=value entries, quoted literals and comments.
// Passwords and dollar signs are literal. Shell expressions are never expanded.
func ReadEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ParseEnv(path, f)
}

// ParseEnv uses the same grammar when validating pending edits and loading a file.
func ParseEnv(path string, r io.Reader) (map[string]string, error) {
	values := map[string]string{}
	scan := bufio.NewScanner(r)
	for line := 1; scan.Scan(); line++ {
		s := strings.TrimSpace(strings.TrimPrefix(scan.Text(), "\ufeff"))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(s, "export "), "=")
		key = strings.TrimSpace(key)
		if !ok || !envKey.MatchString(key) {
			return nil, fmt.Errorf("%s:%d: expected KEY=value", path, line)
		}
		if _, ok := values[key]; ok {
			return nil, fmt.Errorf("%s:%d: duplicate %s", path, line, key)
		}
		value, _, ok = EnvValue(value)
		if !ok {
			return nil, fmt.Errorf("%s:%d: invalid quoted %s", path, line, key)
		}
		values[key] = value
	}
	return values, scan.Err()
}

// EnvValue splits an assignment after the equals sign. Use the same grammar
// when updating a key so a '#' inside an old secret is never kept as a comment.
func EnvValue(raw string) (value, suffix string, ok bool) {
	s := strings.TrimLeft(raw, " \t")
	if len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' {
				i++
				continue
			}
			if s[i] != s[0] {
				continue
			}
			rest := s[i+1:]
			trimmed := strings.TrimSpace(rest)
			return s[1:i], rest, trimmed == "" || strings.HasPrefix(trimmed, "#")
		}
		return "", "", false
	}
	for i := 1; i < len(raw); i++ {
		if raw[i] == '#' && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			left := strings.TrimRight(raw[:i], " \t")
			return strings.TrimSpace(left), raw[len(left):], true
		}
	}
	left := strings.TrimRight(raw, " \t\r")
	return strings.TrimSpace(left), raw[len(left):], true
}

func Load(path string, d Defaults, optional bool) (*Config, error) {
	values, err := ReadEnv(path)
	if err != nil && (!optional || !errors.Is(err, os.ErrNotExist)) {
		return nil, err
	}
	return FromValues(values, d)
}

// FromValues validates the effective environment without touching the filesystem.
func FromValues(values map[string]string, d Defaults) (*Config, error) {
	return parseValues(values, d, false)
}

// ValidateFile ignores process overrides while checking a proposed local file.
// A service being generated must not inherit an unrelated parent project.
func ValidateFile(values map[string]string, d Defaults) error {
	_, err := parseValues(values, d, true)
	return err
}

// Read only the dashboard roles selected in the recipe. A parent shell's
// operator key must never grant replay on a read-only service.
func (c *Config) readOperations(replay bool, problem func(string, string)) {
	p := &c.Protoflow
	read := func(key string) string {
		v := c.Value(key, "")
		if len(v) < 32 || len(v) > 256 || strings.IndexFunc(v, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			problem(key, "expected 32–256 visible ASCII characters, run hatch setup to generate a new key")
		} else if v == c.APIToken || v == p.OperationsReadToken {
			problem(key, "use separate keys for the application, read access and replay")
		}
		return v
	}
	p.OperationsReadToken = read("PROTOFLOW_OPERATIONS_READ_TOKEN")
	if !replay {
		return
	}
	p.OperationsToken = read("PROTOFLOW_OPERATIONS_TOKEN")
	if p.PubSubSystem != "sqlite" && p.PubSubSystem != "postgres" {
		problem("PUB_SUB_SYSTEM", "replay needs the sqlite or postgres message transport")
	}
	if p.PoisonQueue != "" {
		problem("POISON_QUEUE", "leave empty for native SQL replay")
	}
}

func parseValues(values map[string]string, d Defaults, fileOnly bool) (*Config, error) {
	c := &Config{values: values, fileOnly: fileOnly}
	get := c.Value
	var errs []error
	problem := func(key, reason string) { errs = append(errs, fmt.Errorf("%s: %s", key, reason)) }
	integer := func(key string, fallback, min, max int) int {
		n, e := strconv.Atoi(get(key, strconv.Itoa(fallback)))
		if e != nil || n < min || n > max {
			problem(key, fmt.Sprintf("expected an integer from %d to %d", min, max))
			return fallback
		}
		return n
	}
	toggle := func(key string, fallback bool) bool {
		v, e := strconv.ParseBool(get(key, strconv.FormatBool(fallback)))
		if e != nil {
			problem(key, "expected true or false")
		}
		return v
	}
	duration := func(key string, fallback time.Duration) time.Duration {
		v, e := time.ParseDuration(get(key, fallback.String()))
		if e != nil || v <= 0 {
			problem(key, "expected a positive duration such as 500ms or 5s")
			return fallback
		}
		return v
	}
	required := func(key string) string {
		v := get(key, "")
		if strings.TrimSpace(v) == "" {
			problem(key, "required")
		}
		return v
	}
	address := func(key string, value string, emptyHost bool) int {
		host, port, e := net.SplitHostPort(value)
		n, parseErr := strconv.Atoi(port)
		if e != nil || parseErr != nil || n < 1 || n > 65535 || (!emptyHost && host == "") {
			problem(key, "expected host:port")
		}
		return n
	}
	checkURL := func(key, value string, schemes ...string) {
		u, e := url.Parse(value)
		if e != nil || u.Hostname() == "" || !slices.Contains(schemes, u.Scheme) {
			problem(key, "expected a valid "+strings.Join(schemes, " or ")+" URL")
			return
		}
		if strings.HasSuffix(u.Host, ":") {
			problem(key, "invalid port")
		}
		if port := u.Port(); port != "" {
			if n, e := strconv.Atoi(port); e != nil || n < 1 || n > 65535 {
				problem(key, "invalid port")
			}
		}
	}
	if d.Name == "" {
		d.Name = "service"
	}
	if d.Transport == "" {
		d.Transport = "channel"
	}
	for _, key := range d.Secrets {
		required(key)
	}
	if d.Auth {
		c.APIToken = get("HATCH_API_TOKEN", "")
		if ok, _ := regexp.MatchString(`^[A-Za-z0-9._~-]{32,512}$`, c.APIToken); !ok {
			problem("HATCH_API_TOKEN", "use a 32–512 character URL-safe token or run hatch setup")
		}
	}
	c.Name = get("APP_NAME", d.Name)
	if strings.TrimSpace(c.Name) == "" {
		problem("APP_NAME", "must not be empty")
	}
	c.Format = get("LOGGER", "json")
	if !slices.Contains([]string{"text", "pretty", "json", "otel", "otel-and-console"}, c.Format) {
		problem("LOGGER", "expected text, json, pretty, otel or otel-and-console")
	}
	if e := c.Level.UnmarshalText([]byte(get("LOGGER_LEVEL", "info"))); e != nil {
		problem("LOGGER_LEVEL", "expected debug, info, warn or error")
	}
	p := &c.Protoflow
	p.PubSubSystem = get("PUB_SUB_SYSTEM", d.Transport)
	defaultPoison := "messages-poison"
	if d.Operations == "replay" {
		defaultPoison = ""
	}
	p.PoisonQueue = get("POISON_QUEUE", defaultPoison)
	if d.CommandTopic != "" && p.PoisonQueue == d.CommandTopic {
		problem("POISON_QUEUE", "choose a separate topic for failed messages, the command topic is reserved")
	}
	p.RetryMaxRetries = integer("PROTOFLOW_RETRY_MAX_RETRIES", 5, 0, 1000)
	p.RetryInitialInterval = duration("PROTOFLOW_RETRY_INITIAL_INTERVAL", time.Second)
	p.RetryMaxInterval = duration("PROTOFLOW_RETRY_MAX_INTERVAL", 16*time.Second)
	if p.RetryInitialInterval > p.RetryMaxInterval {
		problem("PROTOFLOW_RETRY_INITIAL_INTERVAL", "must not exceed PROTOFLOW_RETRY_MAX_INTERVAL")
	}
	p.HTTPBindHost = get("APP_BIND_HOST", "127.0.0.1")
	p.MetricsBindHost = get("METRICS_BIND_HOST", "127.0.0.1")
	p.MetricsEnabled = toggle("METRICS_ENABLED", d.Metrics)
	p.MetricsPort = integer("METRICS_PORT", 9090, 1, 65535)
	p.WebUIEnabled = toggle("WEBUI_ENABLED", d.Dashboard)
	p.WebUIPort = integer("WEBUI_PORT", 8081, 1, 65535)
	ports := map[int]string{}
	listen := func(key string, port int) {
		if old, ok := ports[port]; ok {
			problem(key, "port already selected by "+old)
		}
		ports[port] = key
	}
	if p.MetricsEnabled {
		listen("METRICS_PORT", p.MetricsPort)
	}
	if p.WebUIEnabled {
		listen("WEBUI_PORT", p.WebUIPort)
		if d.Operations == "read" || d.Operations == "replay" {
			c.readOperations(d.Operations == "replay", problem)
		} else if d.Operations != "" && d.Operations != "off" {
			problem("operations", "choose off, read or replay")
		}
	}
	if d.API {
		c.BodyLimit = integer("APP_SERVER_BODY_LIMIT", 1<<20, 1, 64<<20)
		if !ValidOrigins(get("APP_SERVER_CORS_ORIGINS", "")) {
			problem("APP_SERVER_CORS_ORIGINS", "use space-separated origins such as http://localhost:5173 without paths")
		}
		c.ServerPort = integer("APP_SERVER_PORT", 8080, 0, 65535)
		c.ServerTimeout = duration("APP_SERVER_TIMEOUT", 30*time.Second)
		listen("APP_SERVER_PORT", c.ServerPort)
	}
	if d.Simulator {
		c.SimulatorInterval = duration("SIMULATOR_INTERVAL", 5*time.Second)
	}
	switch p.PubSubSystem {
	case "channel":
	case "io":
		p.IOFile = required("IO_FILE")
	case "sqlite":
		p.SQLiteFile = required("SQLITE_FILE")
		p.SQLMaxDeliver = integer("PROTOFLOW_SQL_MAX_DELIVER", 1, 1, 16)
	case "nats", "nats-jetstream":
		p.NATSURL = get("NATS_URL", "")
		p.NATSConsumerGroup = get("NATS_CONSUMER_GROUP", "")
		if p.PubSubSystem == "nats-jetstream" {
			p.NATSStreamName = get("NATS_STREAM_NAME", "PROTOFLOW")
			p.NATSMaxDeliver = integer("NATS_MAX_DELIVER", 5, 1, 1000)
			p.NATSAckWait = duration("NATS_ACK_WAIT", time.Minute)
		}
		checkURL("NATS_URL", p.NATSURL, "nats", "tls", "ws", "wss")
	case "rabbitmq":
		p.RabbitMQURL = get("RABBITMQ_URL", "")
		checkURL("RABBITMQ_URL", p.RabbitMQURL, "amqp", "amqps")
	case "postgres":
		p.PostgresURL = get("POSTGRES_URL", "")
		p.SQLMaxDeliver = integer("PROTOFLOW_SQL_MAX_DELIVER", 4, 1, 16)
		checkURL("POSTGRES_URL", p.PostgresURL, "postgres", "postgresql")
	case "kafka":
		p.KafkaBrokers = strings.FieldsFunc(required("KAFKA_BROKERS"), func(r rune) bool { return r == ' ' || r == ',' })
		for _, broker := range p.KafkaBrokers {
			address("KAFKA_BROKERS", broker, false)
		}
		if len(p.KafkaBrokers) == 0 {
			problem("KAFKA_BROKERS", "expected at least one broker")
		}
		p.KafkaInitialOffset = get("KAFKA_INITIAL_OFFSET", "oldest")
		p.KafkaClientID = get("KAFKA_CLIENT_ID", c.Name)
		p.KafkaConsumerGroup = get("KAFKA_CONSUMER_GROUP", c.Name)
		if strings.TrimSpace(p.KafkaClientID) == "" {
			problem("KAFKA_CLIENT_ID", "must not be empty")
		}
		if strings.TrimSpace(p.KafkaConsumerGroup) == "" {
			problem("KAFKA_CONSUMER_GROUP", "must not be empty")
		}
	case "http":
		p.HTTPMaxMessageBytes = int64(integer("HTTP_MAX_MESSAGE_BYTES", 1<<20, max(1, d.MinHTTPMessageBytes), 64<<20))
		p.HTTPServerAddress = get("HTTP_SERVER_ADDRESS", "127.0.0.1:8082")
		listen("HTTP_SERVER_ADDRESS", address("HTTP_SERVER_ADDRESS", p.HTTPServerAddress, true))
		p.HTTPPublisherURL = strings.TrimRight(get("HTTP_PUBLISHER_URL", "http://localhost:8082"), "/") + "/"
		checkURL("HTTP_PUBLISHER_URL", p.HTTPPublisherURL, "http", "https")
	case "aws":
		p.AWSRegion = required("AWS_REGION")
		p.AWSAccountID = get("AWS_ACCOUNT_ID", "")
		p.AWSAccessKeyID = get("AWS_ACCESS_KEY_ID", "")
		p.AWSSecretAccessKey = get("AWS_SECRET_ACCESS_KEY", "")
		p.AWSEndpoint = get("AWS_ENDPOINT_URL", "")
		if p.AWSEndpoint != "" {
			checkURL("AWS_ENDPOINT_URL", p.AWSEndpoint, "http", "https")
			if err := CheckEmulator(p.AWSEndpoint); err != nil {
				errs = append(errs, err)
			}
		}
		if ok, _ := regexp.MatchString(`^[0-9]{12}$`, p.AWSAccountID); !ok {
			problem("AWS_ACCOUNT_ID", "expected a 12-digit account number")
		}
		if (p.AWSAccessKeyID == "") != (p.AWSSecretAccessKey == "") {
			problem("AWS_ACCESS_KEY_ID", "set both AWS credentials or use the SDK credential chain")
		}
	default:
		problem("PUB_SUB_SYSTEM", "choose "+strings.Join(Transports, ", "))
	}
	c.DB, c.KV = d.DB, d.KV
	if c.DB == "" {
		c.DB = "memory"
	}
	if c.KV == "" {
		c.KV = "none"
	}
	databaseURL := func(schemes ...string) {
		c.DatabaseURL = required("DATABASE_URL")
		checkURL("DATABASE_URL", c.DatabaseURL, schemes...)
		u, e := url.Parse(c.DatabaseURL)
		if e == nil && (len(u.Path) < 2 || strings.Contains(u.Path[1:], "/")) {
			problem("DATABASE_URL", "include a database name")
		}
		if c.DB == "mysql" || c.DB == "mariadb" {
			if e == nil && (u.User == nil || u.User.Username() == "" || u.Port() == "") {
				problem("DATABASE_URL", "include the user, host, port and schema")
			}
			if e == nil {
				for key := range u.Query() {
					if key != "tls" {
						problem("DATABASE_URL", "only the tls option is supported for MySQL")
					}
				}
			}
		}
	}
	switch c.DB {
	case "postgres", "cockroachdb":
		databaseURL("postgres", "postgresql")
	case "mysql", "mariadb":
		databaseURL("mysql")
	case "sqlite":
		c.DatabaseURL = required("DATABASE_URL")
		if strings.ContainsAny(c.DatabaseURL, "?#") || strings.HasPrefix(c.DatabaseURL, "file:") || c.DatabaseURL == ":memory:" {
			problem("DATABASE_URL", "use a SQLite file path")
		}
	}
	switch c.KV {
	case "redis", "valkey":
		c.KVURL = required("KV_URL")
		checkURL("KV_URL", c.KVURL, "redis", "rediss")
		if u, err := url.Parse(c.KVURL); err == nil && u.Path != "" && u.Path != "/" {
			if _, err := strconv.ParseUint(strings.TrimPrefix(u.Path, "/"), 10, 31); err != nil {
				problem("KV_URL", "expected a numeric database index")
			}
		}
	case "memcached":
		c.KVURL = required("KV_URL")
		address("KV_URL", c.KVURL, false)
	case "bbolt":
		c.KVURL = required("KV_URL")
	case "nats":
		c.KVURL = required("KV_URL")
		checkURL("KV_URL", c.KVURL, "nats", "tls")
	}
	// A queue, an application database and a bucket must never share a file.
	used := map[string]string{}
	file := func(key, path string) {
		if path == "" {
			return
		}
		clean, e := filepath.Abs(path)
		if e != nil {
			problem(key, "invalid path")
			return
		}
		if other, ok := used[clean]; ok {
			problem(key, "choose a different file from "+other)
		}
		used[clean] = key
	}
	file("SQLITE_FILE", p.SQLiteFile)
	file("IO_FILE", p.IOFile)
	if c.DB == "sqlite" {
		file("DATABASE_URL", c.DatabaseURL)
	}
	if c.KV == "bbolt" {
		file("KV_URL", c.KVURL)
	}
	if d.Mail {
		c.SMTPAddress = required("SMTP_ADDRESS")
		address("SMTP_ADDRESS", c.SMTPAddress, false)
	}
	if d.S3 {
		c.S3Endpoint = required("S3_ENDPOINT")
		checkURL("S3_ENDPOINT", c.S3Endpoint, "http", "https")
		c.S3Bucket = required("S3_BUCKET")
		c.S3Access = required("S3_ACCESS_KEY")
		c.S3Secret = required("S3_SECRET_KEY")
		c.S3Region = required("S3_REGION")
	}
	c.MongoURL = get("MONGO_URL", "")
	if c.DB == "mongodb" && c.MongoURL == "" {
		problem("MONGO_URL", "required for MongoDB")
	}
	if c.MongoURL != "" {
		if !d.Database {
			problem("MONGO_URL", "this service has no MongoDB adapter")
		}
		checkURL("MONGO_URL", c.MongoURL, "mongodb", "mongodb+srv")
		c.MongoDB = get("MONGO_DB", c.Name)
		c.MongoUser = get("MONGO_USER", "")
		c.MongoPassword = get("MONGO_PASSWORD", "")
		if (c.MongoUser == "") != (c.MongoPassword == "") {
			problem("MONGO_USER", "set both MONGO_USER and MONGO_PASSWORD or supply credentials in the URI")
		}
		if c.MongoDB == "" || strings.ContainsAny(c.MongoDB, " /\\.$\"") || len(c.MongoDB) > 63 {
			problem("MONGO_DB", "invalid database name")
		}
	}
	c.Tracing = toggle("TRACING_ENABLED", false)
	c.OTelMetrics = toggle("OTEL_METRICS_ENABLED", false)
	c.OTelLogs = c.Format == "otel" || c.Format == "otel-and-console"
	if c.Tracing || c.OTelLogs || c.OTelMetrics {
		if !d.Telemetry {
			problem("OpenTelemetry", "this project was generated without --with-otel")
		}
		c.Endpoint = strings.TrimRight(get("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318"), "/")
		checkURL("OTEL_EXPORTER_OTLP_ENDPOINT", c.Endpoint, "http", "https")
		c.ServiceName = get("SERVICE_NAME", c.Name)
		if get("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf") != "http/protobuf" {
			problem("OTEL_EXPORTER_OTLP_PROTOCOL", "use http/protobuf")
		}
	}
	// Keep passwords out of shareable URLs. Never forward a local credential
	// to an external server or override a password provided explicitly in a URL.
	local := func(u *url.URL, service string) bool {
		return slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname()) ||
			(get("HATCH_CONTAINER", "") == "1" && u.Hostname() == service)
	}
	attach := func(raw, key, service, user string) string {
		password := get(key, "")
		if password == "" || raw == "" {
			return raw
		}
		u, e := url.Parse(raw)
		if e != nil || !local(u, service) || u.User.Username() != user {
			return raw
		}
		if _, ok := u.User.Password(); ok {
			return raw
		}
		u.User = url.UserPassword(user, password)
		return u.String()
	}
	p.NATSURL = attach(p.NATSURL, "HATCH_BROKER_PASSWORD", "broker", "hatch")
	p.RabbitMQURL = attach(p.RabbitMQURL, "HATCH_BROKER_PASSWORD", "broker", "hatch")
	p.PostgresURL = attach(p.PostgresURL, "HATCH_BROKER_PASSWORD", "broker", "protoflow")
	if slices.Contains([]string{"postgres", "mysql", "mariadb"}, c.DB) {
		c.DatabaseURL = attach(c.DatabaseURL, "HATCH_DB_PASSWORD", "database", "hatch")
	}
	if c.KV == "redis" || c.KV == "valkey" {
		c.KVURL = attach(c.KVURL, "HATCH_KV_PASSWORD", "kv", "")
	}
	if c.KV == "nats" {
		c.KVURL = attach(c.KVURL, "HATCH_KV_PASSWORD", "kv", "hatch")
	}
	if u, e := url.Parse(c.MongoURL); e == nil && u.User == nil && local(u, "mongo") && c.MongoUser == "" && c.MongoPassword == "" && get("HATCH_DB_PASSWORD", "") != "" {
		c.MongoUser, c.MongoPassword = "hatch", get("HATCH_DB_PASSWORD", "")
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return c, p.Validate()
}

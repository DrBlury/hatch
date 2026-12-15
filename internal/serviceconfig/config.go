// Package serviceconfig loads and validates the service environment without
// changing process state. Diagnostics identify keys, never credential values.
package serviceconfig

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/drblury/protoflow"
)

var Transports = []string{"channel", "io", "sqlite", "postgres", "nats", "nats-jetstream", "rabbitmq", "kafka", "http", "aws"}

type Defaults struct {
	Name, Transport                                         string
	API, Metrics, Dashboard, Database, Telemetry, Simulator bool
}

type Config struct {
	Protoflow                                   protoflow.Config
	Name, Format                                string
	Level                                       slog.Level
	ServerPort                                  int
	ServerTimeout, SimulatorInterval            time.Duration
	MongoURL, MongoDB, MongoUser, MongoPassword string
	Tracing, OTelMetrics, OTelLogs              bool
	Endpoint, ServiceName                       string
	values                                      map[string]string
}

// Value gives an explicitly set environment variable (including an empty
// value) priority over .env, followed by the supplied default.
func (c *Config) Value(key, fallback string) string {
	if s, ok := os.LookupEnv(key); ok {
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
	values := map[string]string{}
	scan := bufio.NewScanner(f)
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
		value = strings.TrimSpace(value)
		if len(value) > 0 && (value[0] == '"' || value[0] == '\'') {
			end := strings.LastIndexByte(value, value[0])
			rest := strings.TrimSpace(value[end+1:])
			if end == 0 || (rest != "" && !strings.HasPrefix(rest, "#")) {
				return nil, fmt.Errorf("%s:%d: invalid quoted %s", path, line, key)
			}
			value = value[1:end]
		} else if before, _, ok := strings.Cut(value, " #"); ok {
			value = strings.TrimSpace(before)
		}
		values[key] = value
	}
	return values, scan.Err()
}

func Load(path string, d Defaults, optional bool) (*Config, error) {
	values, err := ReadEnv(path)
	if err != nil && (!optional || !errors.Is(err, os.ErrNotExist)) {
		return nil, err
	}
	c := &Config{values: values}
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
	p.PoisonQueue = get("POISON_QUEUE", "messages-poison")
	p.RetryMaxRetries = integer("PROTOFLOW_RETRY_MAX_RETRIES", 5, 0, 1000)
	p.RetryInitialInterval = duration("PROTOFLOW_RETRY_INITIAL_INTERVAL", time.Second)
	p.RetryMaxInterval = duration("PROTOFLOW_RETRY_MAX_INTERVAL", 16*time.Second)
	if p.RetryInitialInterval > p.RetryMaxInterval {
		problem("PROTOFLOW_RETRY_INITIAL_INTERVAL", "must not exceed PROTOFLOW_RETRY_MAX_INTERVAL")
	}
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
	}
	if d.API {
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
	case "nats", "nats-jetstream":
		p.NATSURL = get("NATS_URL", "")
		checkURL("NATS_URL", p.NATSURL, "nats", "tls", "ws", "wss")
	case "rabbitmq":
		p.RabbitMQURL = get("RABBITMQ_URL", "")
		checkURL("RABBITMQ_URL", p.RabbitMQURL, "amqp", "amqps")
	case "postgres":
		p.PostgresURL = get("POSTGRES_URL", "")
		checkURL("POSTGRES_URL", p.PostgresURL, "postgres", "postgresql")
	case "kafka":
		p.KafkaBrokers = strings.FieldsFunc(required("KAFKA_BROKERS"), func(r rune) bool { return r == ' ' || r == ',' })
		for _, broker := range p.KafkaBrokers {
			address("KAFKA_BROKERS", broker, false)
		}
		if len(p.KafkaBrokers) == 0 {
			problem("KAFKA_BROKERS", "expected at least one broker")
		}
		p.KafkaClientID = get("KAFKA_CLIENT_ID", c.Name)
		p.KafkaConsumerGroup = get("KAFKA_CONSUMER_GROUP", c.Name)
		if strings.TrimSpace(p.KafkaClientID) == "" {
			problem("KAFKA_CLIENT_ID", "must not be empty")
		}
		if strings.TrimSpace(p.KafkaConsumerGroup) == "" {
			problem("KAFKA_CONSUMER_GROUP", "must not be empty")
		}
	case "http":
		p.HTTPServerAddress = get("HTTP_SERVER_ADDRESS", ":8082")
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
	c.MongoURL = get("MONGO_URL", "")
	if c.MongoURL != "" {
		if !d.Database {
			problem("MONGO_URL", "this project was generated without --with-database")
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
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return c, p.Validate()
}

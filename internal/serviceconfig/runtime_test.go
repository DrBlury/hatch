package serviceconfig

import (
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestManagedCredentialsStayLocal(t *testing.T) {
	defaults := Defaults{Transport: "nats-jetstream", DB: "postgres", KV: "redis", Name: "shop"}
	values := map[string]string{
		"DATABASE_URL":      "postgres://hatch@localhost:5432/shop?sslmode=disable",
		"KV_URL":            "redis://127.0.0.1:6379/2",
		"NATS_URL":          "nats://hatch@[::1]:4222",
		"HATCH_DB_PASSWORD": "db#:/test", "HATCH_KV_PASSWORD": "kv-test", "HATCH_BROKER_PASSWORD": "broker-test",
		"NATS_CONSUMER_GROUP": "receipts", "NATS_STREAM_NAME": "SALES", "NATS_MAX_DELIVER": "7", "NATS_ACK_WAIT": "45s",
	}
	check := func(raw, password string) {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal("invalid resolved URL")
		}
		if v, ok := u.User.Password(); v != password || ok != (password != "") {
			t.Error("wrong credentials for " + u.Hostname())
		}
	}
	original := maps.Clone(values)
	c, err := parseValues(values, defaults, true)
	if err != nil {
		t.Fatal(err)
	}
	check(c.DatabaseURL, "db#:/test")
	check(c.KVURL, "kv-test")
	check(c.Protoflow.NATSURL, "broker-test")
	if !maps.Equal(values, original) || c.Protoflow.NATSConsumerGroup != "receipts" || c.Protoflow.NATSStreamName != "SALES" || c.Protoflow.NATSMaxDeliver != 7 || c.Protoflow.NATSAckWait != 45*time.Second {
		t.Fatal("wrong broker options or raw values changed")
	}
	for _, scenario := range []struct{ db, kv, nats, container, dpass, kpass, npass string }{
		{"postgres://hatch@database/store", "rediss://kv", "nats://hatch@broker", "", "", "", ""},
		{"postgres://hatch@database/store", "redis://kv", "nats://hatch@broker", "1", "db#:/test", "kv-test", "broker-test"},
		{"postgres://hatch@database.invalid/store", "rediss://other.example", "nats://hatch@broker.example", "1", "", "", ""},
		{"postgres://bob@localhost/store", "redis://other@127.0.0.1", "nats://other@localhost", "", "", "", ""},
		{"postgres://hatch:manual@localhost/store", "redis://:manual@localhost", "nats://hatch:manual@localhost", "", "manual", "manual", "manual"},
	} {
		values["DATABASE_URL"], values["KV_URL"], values["NATS_URL"], values["HATCH_CONTAINER"] = scenario.db, scenario.kv, scenario.nats, scenario.container
		c, err = parseValues(values, defaults, true)
		if err != nil {
			t.Fatal(err)
		}
		check(c.DatabaseURL, scenario.dpass)
		check(c.KVURL, scenario.kpass)
		check(c.Protoflow.NATSURL, scenario.npass)
	}
	for _, db := range []string{"mysql", "mariadb"} {
		c, err = parseValues(map[string]string{
			"DATABASE_URL":      "mysql://hatch@database:3306/shop",
			"KV_URL":            "nats://hatch@kv:4222",
			"RABBITMQ_URL":      "amqp://hatch@broker:5672/",
			"HATCH_CONTAINER":   "1",
			"HATCH_DB_PASSWORD": "db", "HATCH_KV_PASSWORD": "kv", "HATCH_BROKER_PASSWORD": "amqp",
		}, Defaults{DB: db, KV: "nats", Transport: "rabbitmq"}, true)
		if err != nil {
			t.Fatal(err)
		}
		check(c.DatabaseURL, "db")
		check(c.KVURL, "kv")
		check(c.Protoflow.RabbitMQURL, "amqp")
	}
	for _, mongo := range []string{"mongodb://mongo:27017", "mongodb://mongo.example:27017", "mongodb://other:manual@localhost"} {
		c, err = parseValues(map[string]string{
			"MONGO_URL": mongo, "HATCH_DB_PASSWORD": "db", "HATCH_CONTAINER": "1",
			"POSTGRES_URL": "postgres://protoflow@broker:5432/events", "HATCH_BROKER_PASSWORD": "events",
		}, Defaults{DB: "mongodb", Database: true, Transport: "postgres"}, true)
		if err != nil {
			t.Fatal(err)
		}
		check(c.Protoflow.PostgresURL, "events")
		if (mongo == "mongodb://mongo:27017") != (c.MongoPassword == "db" && c.MongoUser == "hatch") {
			t.Error("MongoDB credential scope")
		}
	}
}

func TestEffectiveServiceSettings(t *testing.T) {
	v := map[string]string{
		"HATCH_API_TOKEN": strings.Repeat("a", 64), "SESSION_KEY": "from-file", "APP_SERVER_BODY_LIMIT": "1024", "APP_SERVER_TIMEOUT": "3s",
		"KAFKA_BROKERS": "localhost:9092", "KAFKA_CLIENT_ID": "worker", "KAFKA_CONSUMER_GROUP": "receipts", "KAFKA_INITIAL_OFFSET": "newest",
	}
	d := Defaults{Name: "shop", API: true, Auth: true, Secrets: []string{"SESSION_KEY"}, Transport: "kafka"}
	t.Setenv("SESSION_KEY", "from-process")
	t.Setenv("HATCH_API_TOKEN", strings.Repeat("b", 64))
	file, err := parseValues(v, d, true)
	if err != nil {
		t.Fatal(err)
	}
	effective, err := FromValues(v, d)
	if err != nil {
		t.Fatal(err)
	}
	if file.APIToken != v["HATCH_API_TOKEN"] || effective.APIToken == file.APIToken || effective.Value("SESSION_KEY", "") != "from-process" || file.Value("SESSION_KEY", "") != "from-file" {
		t.Fatal("file and process configuration mixed")
	}
	if file.BodyLimit != 1024 || file.ServerTimeout != 3*time.Second || file.Protoflow.KafkaClientID != "worker" || file.Protoflow.KafkaConsumerGroup != "receipts" || file.Protoflow.KafkaInitialOffset != "newest" {
		t.Fatal("missing effective settings")
	}
	d.Transport = "http"
	v["HTTP_MAX_MESSAGE_BYTES"] = "1234"
	file, err = parseValues(v, d, true)
	if err != nil || file.Protoflow.HTTPMaxMessageBytes != 1234 {
		t.Fatalf("HTTP limit: %v", err)
	}
	for k, s := range map[string]string{"HATCH_API_TOKEN": "secret-value", "SESSION_KEY": "", "HTTP_MAX_MESSAGE_BYTES": "67108865", "APP_SERVER_BODY_LIMIT": "0", "APP_SERVER_TIMEOUT": "-1s"} {
		invalid := maps.Clone(v)
		invalid[k] = s
		if e := ValidateFile(invalid, d); e == nil || !strings.Contains(e.Error(), k) || strings.Contains(e.Error(), "secret-value") {
			t.Errorf("validation error for %s", k)
		}
	}
}

func TestBrowserOrigins(t *testing.T) {
	for _, s := range []string{"", "http://localhost:5173", "https://ui.example.org http://[::1]:8000", "http://127.0.0.1:3100"} {
		if !ValidOrigins(s) {
			t.Errorf("valid origins rejected: %q", s)
		}
	}
	for _, s := range []string{"*", "http://*", "https://*.example", "localhost:5173", "https://", "file:///tmp", "https://name:pass@example.org", "http://local:", "http://local:65536", "https://example.org/a", "https://example.org?x", "https://example.org#x", "http://localhost\nBAD=1", "http://local;etc", "http://${HOST}"} {
		if ValidOrigins(s) {
			t.Errorf("invalid origins accepted: %q", s)
		}
		err := ValidateFile(map[string]string{"APP_SERVER_CORS_ORIGINS": s}, Defaults{API: true})
		if err == nil || !strings.Contains(err.Error(), "APP_SERVER_CORS_ORIGINS") || strings.Contains(err.Error(), "pass@") {
			t.Error("expected a safe origins error")
		}
	}
}

package serviceconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfig(t *testing.T) {
	path := envFile(t, "# local settings\r\nexport PUB_SUB_SYSTEM=kafka\nKAFKA_BROKERS='first:1234, second:4567'\nLOGGER_LEVEL=warn\nCUSTOM=\"with # and $\" # comment\nPROTOFLOW_RETRY_MAX_RETRIES=3\n")
	t.Setenv("PROTOFLOW_RETRY_MAX_RETRIES", "0")
	t.Setenv("PROTOFLOW_RETRY_INITIAL_INTERVAL", "200ms")
	t.Setenv("KAFKA_CONSUMER_GROUP", "jobs")
	c, err := Load(path, Defaults{}, false)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Protoflow
	if len(p.KafkaBrokers) != 2 || p.KafkaBrokers[1] != "second:4567" || p.KafkaConsumerGroup != "jobs" || p.RetryMaxRetries != 0 || p.RetryInitialInterval != 200*time.Millisecond {
		t.Fatalf("incorrect effective settings: %v", p)
	}
	if c.Value("CUSTOM", "") != "with # and $" {
		t.Fatal("quoted value was changed")
	}
	if _, err = Load(path+".absent", Defaults{}, false); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err = Load(path+".absent", Defaults{}, true); err != nil {
		t.Fatal(err)
	}
}

func TestBadSettings(t *testing.T) {
	for _, s := range []string{
		"not-an-env-file", "K=a\nK=b", "K='no end", "PUB_SUB_SYSTEM=unknown", "PUB_SUB_SYSTEM=kafka\nKAFKA_BROKERS=host",
		"PUB_SUB_SYSTEM=rabbitmq\nRABBITMQ_URL=http://user:secret@host",
		"PUB_SUB_SYSTEM=postgres\nPOSTGRES_URL=postgres://host:99999",
		"PUB_SUB_SYSTEM=nats\nNATS_URL=oops", "PUB_SUB_SYSTEM=nats-jetstream", "PUB_SUB_SYSTEM=sqlite", "PUB_SUB_SYSTEM=io",
		"PUB_SUB_SYSTEM=aws\nAWS_ACCOUNT_ID=abc", "PUB_SUB_SYSTEM=http\nHTTP_SERVER_ADDRESS=9090",
		"PROTOFLOW_RETRY_MAX_RETRIES=-1", "PROTOFLOW_RETRY_INITIAL_INTERVAL=1m", "PROTOFLOW_RETRY_MAX_INTERVAL=broken",
		"PUB_SUB_SYSTEM=kafka\nKAFKA_BROKERS=,", "PUB_SUB_SYSTEM=kafka\nKAFKA_BROKERS=host:9092\nKAFKA_CONSUMER_GROUP=", "PUB_SUB_SYSTEM=nats\nNATS_URL=nats://localhost:", "APP_NAME=",
		"PUB_SUB_SYSTEM=aws\nAWS_REGION=us-east-1\nAWS_ACCOUNT_ID=123456789012\nAWS_ENDPOINT_URL=https://secret.example.com",
		"METRICS_ENABLED=yes", "METRICS_PORT=65536", "WEBUI_PORT=0", "METRICS_ENABLED=true\nWEBUI_ENABLED=true\nWEBUI_PORT=9090",
		"MONGO_URL=mongodb://user:secret@host", "LOGGER_LEVEL=loud", "TRACING_ENABLED=true", "OTEL_METRICS_ENABLED=true",
	} {
		if _, err := Load(envFile(t, s), Defaults{}, false); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("bad diagnostic for %q: %v", s, err)
		}
	}
}

func TestAggregateErrors(t *testing.T) {
	path := envFile(t, "APP_SERVER_PORT=8081\nWEBUI_ENABLED=true\nSIMULATOR_INTERVAL=0s\nMONGO_URL=secret\nMETRICS_PORT=invalid")
	_, err := Load(path, Defaults{API: true, Simulator: true, Database: true}, false)
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, key := range []string{"APP_SERVER_PORT", "WEBUI_PORT", "SIMULATOR_INTERVAL", "MONGO_URL", "METRICS_PORT"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("missing %s: %v", key, err)
		}
	}
}

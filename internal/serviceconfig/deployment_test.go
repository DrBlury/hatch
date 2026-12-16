package serviceconfig

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestDistributedSettings(t *testing.T) {
	base := Defaults{Name: "test", Auth: true, API: true, Transport: "postgres", DB: "postgres", Distributed: true, Dashboard: true, Operations: "replay", Metrics: true}
	values := map[string]string{
		"DATABASE_URL":     "postgres://app:never-print-this@database.example/orders?sslmode=verify-full",
		"HATCH_IN_CLUSTER": "1", "HATCH_ROLE": "worker", "PROTOFLOW_OPERATIONS_READ_TOKEN": strings.Repeat("r", 48),
	}
	cfg, err := parseValues(values, base, true)
	if err != nil {
		t.Fatal(err)
	}
	q := cfg.Protoflow
	if cfg.AppPool != 3 || q.PostgresMaxOpenConns != 5 || q.PostgresTimeouts.Idle != 15*time.Second ||
		q.PostgresTimeouts.Statement != 15*time.Second || q.SQLMaxDeliver != 4 || q.PoisonQueue != "" || q.RetryMaxRetries != 0 ||
		cfg.DatabaseURL != q.PostgresURL || !strings.Contains(q.PostgresURL, "connect_timeout=5") || cfg.APIToken != "" || q.OperationsToken != "" {
		t.Error("wrong replica defaults")
	}
	invalid := []struct{ k, v string }{
		{"HATCH_API_TLS", "1"}, {"HATCH_API_TLS", "true"}, {"HATCH_IN_CLUSTER", "yes"}, {"HATCH_ROLE", "api"}, {"HATCH_ROLE", "all"}, {"HATCH_ROLE", "watcher"}, {"PUB_SUB_SYSTEM", "channel"},
		{"POSTGRES_URL", values["DATABASE_URL"]}, {"DATABASE_URL", "postgres://app:never-print-this@localhost/orders?sslmode=disable"},
		{"DATABASE_URL", values["DATABASE_URL"] + "&host=other"}, {"DATABASE_URL", values["DATABASE_URL"] + "&sslmode=require"},
		{"DATABASE_URL", values["DATABASE_URL"] + "&connect_timeout=0"}, {"DATABASE_URL", values["DATABASE_URL"] + "&connect_timeout=61"},
		{"POISON_QUEUE", "bypass"}, {"METRICS_ENABLED", "false"}, {"HATCH_DB_MAX_OPEN", "1"}, {"PROTOFLOW_POSTGRES_MAX_OPEN", "2"},
		{"PROTOFLOW_POSTGRES_STATEMENT_SECONDS", "0"}, {"PROTOFLOW_POSTGRES_STATEMENT_SECONDS", "86401"},
		{"PROTOFLOW_POSTGRES_IDLE_SECONDS", "-1"}, {"PROTOFLOW_POSTGRES_IDLE_SECONDS", "7m"},
	}
	for _, tc := range invalid {
		clone := maps.Clone(values)
		clone[tc.k] = tc.v
		err := ValidateFile(clone, base)
		if err == nil || strings.Contains(err.Error(), "never-print-this") {
			t.Errorf("validation failed for %s", tc.k)
		}
	}
	values["HATCH_ROLE"] = "api"
	values["HATCH_API_TLS"] = "1"
	values["HATCH_API_TOKEN"] = strings.Repeat("a", 48)
	values["PROTOFLOW_OPERATIONS_TOKEN"] = strings.Repeat("b", 48)
	values["HATCH_DB_MAX_OPEN"] = "6"
	values["PROTOFLOW_POSTGRES_MAX_OPEN"] = "7"
	values["PROTOFLOW_POSTGRES_STATEMENT_SECONDS"] = "12"
	values["PROTOFLOW_POSTGRES_IDLE_SECONDS"] = "21"
	cfg, err = parseValues(values, base, true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppPool != 6 || cfg.Protoflow.PostgresMaxOpenConns != 7 || cfg.Protoflow.PostgresTimeouts.Idle != 21*time.Second ||
		cfg.Protoflow.PostgresTimeouts.Statement != 12*time.Second || cfg.Protoflow.OperationsToken == "" || cfg.APIToken == "" {
		t.Error("API settings lost")
	}
	delete(values, "HATCH_IN_CLUSTER")
	values["HATCH_ROLE"] = "all"
	values["DATABASE_URL"] = "postgres://hatch@127.0.0.1:5532/hatch?sslmode=disable"
	values["HATCH_DB_PASSWORD"] = "development-only"
	cfg, err = parseValues(values, base, true)
	if err != nil || cfg.DatabaseURL != cfg.Protoflow.PostgresURL || !strings.Contains(cfg.DatabaseURL, "development-only") {
		t.Fatalf("shared development credentials: %v", err)
	}
	values["DATABASE_URL"] = "postgres://app@example.org/orders?sslmode=disable"
	if err := ValidateFile(values, base); err == nil {
		t.Fatal("remote database without verified TLS accepted")
	}
}

package commands

import (
	"os"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name, env string
		valid     bool
	}{
		{"default", "", true},
		{"kafka", "PUB_SUB_SYSTEM=kafka\nKAFKA_BROKERS=localhost:9092\nKAFKA_CONSUMER_GROUP=test-group", true},
		{"rabbit", "PUB_SUB_SYSTEM=rabbitmq\nRABBITMQ_URL=amqp://user:secret@localhost:5672/test?secret", true},
		{"bad", "PUB_SUB_SYSTEM=kafka\nKAFKA_BROKERS=secret", false},
		{"malformed", "a secret", false},
	} {
		if err := os.WriteFile(tc.name, []byte(tc.env), 0600); err != nil {
			t.Fatal(err)
		}
		output, err := execute(t, "validate", "--config", tc.name, "--verbose")
		if tc.valid != (err == nil) {
			t.Errorf("%s: %v", tc.name, err)
		}
		if strings.Contains(output, "secret") || err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("leaked credential for %s", tc.name)
		}
	}
	t.Setenv("PUB_SUB_SYSTEM", "channel")
	if out := runCLI(t, "validate", "kafka"); !strings.Contains(out, "channel") {
		t.Fatal("process environment ignored")
	}
	if _, err := execute(t, "validate", "missing"); err == nil {
		t.Fatal("missing file ignored")
	}
	if _, err := execute(t, "validate", "rabbit", "--config", "kafka"); err == nil {
		t.Fatal("ambiguous path")
	}
}

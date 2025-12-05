package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".env")

	// Create a valid .env file
	configContent := `PUB_SUB_SYSTEM=kafka
KAFKA_BROKERS=localhost:9092
KAFKA_CONSUMER_GROUP=test-group
`
	os.WriteFile(configPath, []byte(configContent), 0644)

	config, err := loadConfig(configPath)
	if err != nil {
		t.Errorf("loadConfig() failed for valid config: %v", err)
	}
	if config == nil {
		t.Error("loadConfig() returned nil config")
		return
	}
	if config.PubSubSystem != "kafka" {
		t.Errorf("Expected PUB_SUB_SYSTEM 'kafka', got '%s'", config.PubSubSystem)
	}
	if len(config.KafkaBrokers) == 0 || config.KafkaBrokers[0] != "localhost:9092" {
		t.Errorf("Expected kafka broker 'localhost:9092', got %v", config.KafkaBrokers)
	}
	if config.KafkaConsumerGroup != "test-group" {
		t.Errorf("Expected consumer group 'test-group', got '%s'", config.KafkaConsumerGroup)
	}
}

func TestLoadConfig_InvalidFile(t *testing.T) {
	_, err := loadConfig("/nonexistent/.env")
	if err == nil {
		t.Error("loadConfig() should fail for nonexistent file")
	}
}

func TestLoadConfig_EmptyFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".env")

	// Create empty .env file
	os.WriteFile(configPath, []byte(""), 0644)

	config, err := loadConfig(configPath)
	if err != nil {
		t.Errorf("loadConfig() should handle empty file, got error: %v", err)
	}
	if config == nil {
		t.Error("loadConfig() returned nil config")
	}
}

func TestRedactURL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"short URL", "amqp://localhost", "***REDACTED***"},
		{"long URL", "amqp://user:password@localhost:5672/vhost?query=value", "amqp://user:passwo***REDACTED***"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := redactURL(tt.input)
			if tt.name == "short URL" && result != "***REDACTED***" {
				t.Errorf("Expected '***REDACTED***', got '%s'", result)
			}
			if tt.name == "long URL" && !strings.Contains(result, "***REDACTED***") {
				t.Errorf("Expected result to contain '***REDACTED***', got '%s'", result)
			}
		})
	}
}

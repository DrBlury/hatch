package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteTemplate(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	tmpl := "Hello {{ .ProjectName }}"
	data := map[string]interface{}{
		"ProjectName": "World",
	}

	err := scaffolder.writeTemplate("test.txt", tmpl, data)
	if err != nil {
		t.Fatalf("writeTemplate() failed: %v", err)
	}

	filePath := filepath.Join(projectPath, "test.txt")
	content, _ := os.ReadFile(filePath)

	if !strings.Contains(string(content), "Hello World") {
		t.Errorf("Template not executed correctly. Got: %s", string(content))
	}
}

func TestWriteFile(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	content := "test content"
	err := scaffolder.writeFile("test.txt", content)
	if err != nil {
		t.Fatalf("writeFile() failed: %v", err)
	}

	filePath := filepath.Join(projectPath, "test.txt")
	readContent, _ := os.ReadFile(filePath)

	if string(readContent) != content {
		t.Errorf("Expected '%s', got '%s'", content, string(readContent))
	}
}

func TestGenerateDockerCompose(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	tests := []struct {
		name     string
		transport string
		shouldExist bool
	}{
		{"kafka", "kafka", true},
		{"rabbitmq", "rabbitmq", true},
		{"nats", "nats", true},
		{"postgres", "postgres", true},
		{"channel", "channel", false},
		{"sqlite", "sqlite", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testPath := filepath.Join(tmpDir, "test-"+tt.name)
			os.MkdirAll(testPath, 0755)

			scaffolder := NewScaffolder(testPath, "test-service", tt.transport, false, false, true, true, false, false, true, true)

			err := scaffolder.generateDockerCompose()
			if err != nil {
				t.Fatalf("generateDockerCompose() failed: %v", err)
			}

			dockerComposePath := filepath.Join(testPath, "docker-compose.yml")
			exists := false
			if _, err := os.Stat(dockerComposePath); err == nil {
				exists = true
			}

			if exists != tt.shouldExist {
				t.Errorf("Expected docker-compose.yml to exist=%v, got=%v", tt.shouldExist, exists)
			}
		})
	}
}

package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandlerGenerator_GenerateProtoHandler(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	generator := NewHandlerGenerator(projectRoot, "OrderCreated", "proto", "orders.created", "orders.processed")

	content := generator.generateProtoHandler()

	// Check that template was executed correctly
	if !strings.Contains(content, "RegisterOrderCreated") {
		t.Error("Expected RegisterOrderCreated function")
	}
	if !strings.Contains(content, "orders.created") {
		t.Error("Expected consume queue")
	}
	if !strings.Contains(content, "orders.processed") {
		t.Error("Expected publish queue")
	}
	if !strings.Contains(content, "RegisterProtoHandler") {
		t.Error("Expected RegisterProtoHandler call")
	}
}

func TestHandlerGenerator_GenerateJSONHandler(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	generator := NewHandlerGenerator(projectRoot, "ProcessPayment", "json", "payments.process", "")

	content := generator.generateJSONHandler()

	// Check that template was executed correctly
	if !strings.Contains(content, "RegisterProcessPayment") {
		t.Error("Expected RegisterProcessPayment function")
	}
	if !strings.Contains(content, "ProcessPaymentInput") {
		t.Error("Expected ProcessPaymentInput type")
	}
	if !strings.Contains(content, "ProcessPaymentOutput") {
		t.Error("Expected ProcessPaymentOutput type")
	}
	if !strings.Contains(content, "payments.process") {
		t.Error("Expected consume queue")
	}
	if !strings.Contains(content, "RegisterJSONHandler") {
		t.Error("Expected RegisterJSONHandler call")
	}
}

func TestHandlerGenerator_GenerateCloudEventsHandler(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	generator := NewHandlerGenerator(projectRoot, "CloudEventHandler", "cloudevents", "com.example.order.created", "")

	content := generator.generateCloudEventsHandler()

	// Check that template was executed correctly
	if !strings.Contains(content, "RegisterCloudEventHandler") {
		t.Error("Expected RegisterCloudEventHandler function")
	}
	if !strings.Contains(content, "com.example.order.created") {
		t.Error("Expected event type")
	}
	if !strings.Contains(content, "RegisterCloudEventsHandler") {
		t.Error("Expected RegisterCloudEventsHandler call")
	}
}

func TestHandlerGenerator_Generate(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	// Create a dummy main.go
	mainPath := filepath.Join(projectRoot, "main.go")
	mainContent := `package main

import "github.com/drblury/protoflow"

func main() {
	// TODO: Register your handlers here
}
`
	os.WriteFile(mainPath, []byte(mainContent), 0644)

	generator := NewHandlerGenerator(projectRoot, "TestHandler", "proto", "test.queue", "")

	err := generator.Generate()
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Check that handler file was created
	handlerPath := filepath.Join(projectRoot, "handlers", "testhandler.go")
	if _, err := os.Stat(handlerPath); os.IsNotExist(err) {
		t.Error("Handler file was not created")
	}

	// Check handler content
	handlerContent, _ := os.ReadFile(handlerPath)
	if !strings.Contains(string(handlerContent), "RegisterTestHandler") {
		t.Error("Handler file does not contain RegisterTestHandler")
	}
}

func TestHandlerGenerator_ExecuteTemplate(t *testing.T) {
	generator := NewHandlerGenerator("", "Test", "proto", "queue", "")

	tmpl := "Hello {{ .HandlerName }}"
	result := generator.executeTemplate(tmpl, map[string]interface{}{
		"HandlerName": "World",
	})

	if !strings.Contains(result, "Hello World") {
		t.Errorf("Template execution failed. Got: %s", result)
	}
}

func TestExtractModuleName(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)

	// Create go.mod
	goModPath := filepath.Join(projectRoot, "go.mod")
	goModContent := "module github.com/test/project\n\ngo 1.21\n"
	os.WriteFile(goModPath, []byte(goModContent), 0644)

	moduleName := extractModuleName(projectRoot)
	if moduleName != "github.com/test/project" {
		t.Errorf("Expected 'github.com/test/project', got '%s'", moduleName)
	}
}

func TestExtractModuleName_NotFound(t *testing.T) {
	tmpDir := t.TempDir()
	moduleName := extractModuleName(tmpDir)
	if moduleName != "" {
		t.Errorf("Expected empty string, got '%s'", moduleName)
	}
}

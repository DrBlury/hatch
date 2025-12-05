package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandlerGenerator_GenerateRawHandler(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	generator := NewHandlerGenerator(projectRoot, "RawHandler", "raw", "raw.queue", "")

	content := generator.generateRawHandler()

	if !strings.Contains(content, "RegisterRawHandler") {
		t.Error("Expected RegisterRawHandler function")
	}
	if !strings.Contains(content, "raw.queue") {
		t.Error("Expected consume queue")
	}
}

func TestHandlerGenerator_UnsupportedType(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	generator := NewHandlerGenerator(projectRoot, "Test", "invalid", "queue", "")

	err := generator.generateHandlerFile()
	if err == nil {
		t.Error("Expected error for unsupported handler type")
	}
	if !strings.Contains(err.Error(), "unsupported") {
		t.Errorf("Expected 'unsupported' in error, got: %v", err)
	}
}

func TestHandlerGenerator_UpdateRegistry_NoRegistry(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	generator := NewHandlerGenerator(projectRoot, "TestHandler", "proto", "test.queue", "")

	// Should not error if registry doesn't exist
	err := generator.updateRegistry()
	if err != nil {
		t.Errorf("updateRegistry() should not error when registry doesn't exist: %v", err)
	}
}

func TestHandlerGenerator_UpdateRegistry_AlreadyRegistered(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)
	os.MkdirAll(filepath.Join(projectRoot, "handlers"), 0755)

	// Create registry with handler already registered
	registryPath := filepath.Join(projectRoot, "handlers", "registry.go")
	registryContent := `package handlers

func RegisterAll(svc interface{}) error {
	RegisterTestHandler(svc)
	return nil
}
`
	os.WriteFile(registryPath, []byte(registryContent), 0644)

	generator := NewHandlerGenerator(projectRoot, "TestHandler", "proto", "test.queue", "")

	err := generator.updateRegistry()
	if err != nil {
		t.Errorf("updateRegistry() should not error when already registered: %v", err)
	}
}

func TestHandlerGenerator_ExecuteTemplate_Error(t *testing.T) {
	generator := NewHandlerGenerator("", "Test", "proto", "queue", "")

	// Invalid template
	invalidTemplate := "{{ .NonExistentField"
	result := generator.executeTemplate(invalidTemplate, map[string]interface{}{})

	if !strings.Contains(result, "Error") {
		t.Error("Expected error message in result for invalid template")
	}
}

func TestExtractModuleName_WithModule(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)

	goModPath := filepath.Join(projectRoot, "go.mod")
	goModContent := "module github.com/test/project\n\ngo 1.21\n"
	os.WriteFile(goModPath, []byte(goModContent), 0644)

	moduleName := extractModuleName(projectRoot)
	if moduleName != "github.com/test/project" {
		t.Errorf("Expected 'github.com/test/project', got '%s'", moduleName)
	}
}

func TestExtractModuleName_NoModule(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)

	moduleName := extractModuleName(projectRoot)
	if moduleName != "" {
		t.Errorf("Expected empty string, got '%s'", moduleName)
	}
}

func TestExtractModuleName_InvalidGoMod(t *testing.T) {
	tmpDir := t.TempDir()
	projectRoot := filepath.Join(tmpDir, "test-project")
	os.MkdirAll(projectRoot, 0755)

	goModPath := filepath.Join(projectRoot, "go.mod")
	goModContent := "invalid go.mod content"
	os.WriteFile(goModPath, []byte(goModContent), 0644)

	moduleName := extractModuleName(projectRoot)
	if moduleName != "" {
		t.Errorf("Expected empty string for invalid go.mod, got '%s'", moduleName)
	}
}

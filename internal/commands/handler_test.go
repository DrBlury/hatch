package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateHandlerName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"valid name", "OrderCreated", false},
		{"valid with numbers", "Order123", false},
		{"valid camelCase", "processPayment", false},
		{"empty name", "", true},
		{"contains slash", "Order/Created", true},
		{"contains backslash", "Order\\Created", true},
		{"contains colon", "Order:Created", true},
		{"contains asterisk", "Order*Created", true},
		{"contains question mark", "Order?Created", true},
		{"contains quotes", "Order\"Created", true},
		{"contains less than", "Order<Created", true},
		{"contains greater than", "Order>Created", true},
		{"contains pipe", "Order|Created", true},
		{"contains space", "Order Created", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateHandlerName(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateHandlerName(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestFindProjectRoot(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	defer os.Chdir(originalDir)

	// Create a project structure
	projectRoot := filepath.Join(tmpDir, "project")
	subDir := filepath.Join(projectRoot, "sub", "dir")
	os.MkdirAll(subDir, 0755)

	// Create go.mod in project root
	goModPath := filepath.Join(projectRoot, "go.mod")
	os.WriteFile(goModPath, []byte("module test\n"), 0644)

	// Change to subdirectory
	os.Chdir(subDir)

	// Should find project root
	found, err := findProjectRoot()
	if err != nil {
		t.Fatalf("findProjectRoot() failed: %v", err)
	}

	// Use filepath.EvalSymlinks to handle /private/var vs /var on macOS
	foundEval, _ := filepath.EvalSymlinks(found)
	wantEval, _ := filepath.EvalSymlinks(projectRoot)
	if foundEval != wantEval {
		t.Errorf("findProjectRoot() = %v, want %v", found, projectRoot)
	}
}

func TestFindProjectRoot_WithEnv(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	defer os.Chdir(originalDir)

	// Create a project structure
	projectRoot := filepath.Join(tmpDir, "project")
	subDir := filepath.Join(projectRoot, "sub", "dir")
	os.MkdirAll(subDir, 0755)

	// Create .env in project root (no go.mod)
	envPath := filepath.Join(projectRoot, ".env")
	os.WriteFile(envPath, []byte("PUB_SUB_SYSTEM=channel\n"), 0644)

	// Change to subdirectory
	os.Chdir(subDir)

	// Should find project root
	found, err := findProjectRoot()
	if err != nil {
		t.Fatalf("findProjectRoot() failed: %v", err)
	}

	// Use filepath.EvalSymlinks to handle /private/var vs /var on macOS
	foundEval, _ := filepath.EvalSymlinks(found)
	wantEval, _ := filepath.EvalSymlinks(projectRoot)
	if foundEval != wantEval {
		t.Errorf("findProjectRoot() = %v, want %v", found, projectRoot)
	}
}

func TestFindProjectRoot_NotFound(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	defer os.Chdir(originalDir)

	// Create a directory without go.mod or .env
	testDir := filepath.Join(tmpDir, "not-a-project")
	os.MkdirAll(testDir, 0755)
	os.Chdir(testDir)

	// Should not find project root
	_, err := findProjectRoot()
	if err == nil {
		t.Error("Expected error when project root not found")
	}
}

func TestRunHandlerAdd_InvalidHandlerType(t *testing.T) {
	err := runHandlerAdd("TestHandler", "invalid-type", "queue", "")
	if err == nil {
		t.Error("Expected error for invalid handler type")
	}
}

func TestRunHandlerAdd_InvalidHandlerName(t *testing.T) {
	err := runHandlerAdd("", "proto", "queue", "")
	if err == nil {
		t.Error("Expected error for invalid handler name")
	}
}

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateProjectName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"valid name", "my-service", false},
		{"valid with numbers", "service123", false},
		{"valid with hyphens", "my-awesome-service", false},
		{"empty name", "", true},
		{"contains slash", "my/service", true},
		{"contains backslash", "my\\service", true},
		{"contains colon", "my:service", true},
		{"contains asterisk", "my*service", true},
		{"contains question mark", "my?service", true},
		{"contains quotes", "my\"service", true},
		{"contains less than", "my<service", true},
		{"contains greater than", "my>service", true},
		{"contains pipe", "my|service", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateProjectName(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateProjectName(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestContains(t *testing.T) {
	tests := []struct {
		name  string
		slice []string
		item  string
		want  bool
	}{
		{"found", []string{"a", "b", "c"}, "b", true},
		{"not found", []string{"a", "b", "c"}, "d", false},
		{"empty slice", []string{}, "a", false},
		{"case sensitive", []string{"A", "B", "C"}, "a", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := contains(tt.slice, tt.item); got != tt.want {
				t.Errorf("contains() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunInit(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	defer os.Chdir(originalDir)

	os.Chdir(tmpDir)

	projectName := "test-project"
	transport := "channel"
	withExamples := false
	withSimulator := false
	metricsEnabled := true
	webUIEnabled := true

	withAPIWeaver := false
	withInfraEndpoints := false
	withDatabase := true
	withOTEL := true
	err := runInit(projectName, transport, withExamples, withSimulator, metricsEnabled, webUIEnabled, withAPIWeaver, withInfraEndpoints, withDatabase, withOTEL)
	if err != nil {
		t.Fatalf("runInit() failed: %v", err)
	}

	// Check that project directory was created
	projectPath := filepath.Join(tmpDir, projectName)
	if _, err := os.Stat(projectPath); os.IsNotExist(err) {
		t.Error("Project directory was not created")
	}

	// Check that main.go was created
	mainPath := filepath.Join(projectPath, "main.go")
	if _, err := os.Stat(mainPath); os.IsNotExist(err) {
		t.Error("main.go was not created")
	}
}

func TestRunInit_InvalidProjectName(t *testing.T) {
	err := runInit("", "channel", false, false, true, true, false, false, true, true)
	if err == nil {
		t.Error("Expected error for empty project name")
	}
}

func TestRunInit_InvalidTransport(t *testing.T) {
	err := runInit("test", "invalid-transport", false, false, true, true, false, false, true, true)
	if err == nil {
		t.Error("Expected error for invalid transport")
	}
}

func TestRunInit_DefaultTransport(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	defer os.Chdir(originalDir)

	os.Chdir(tmpDir)

	projectName := "test-project-default"
	transport := "" // Empty transport should default to "channel"
	withExamples := false
	withSimulator := false
	metricsEnabled := true
	webUIEnabled := true

	withAPIWeaver := false
	withInfraEndpoints := false
	withDatabase := true
	withOTEL := true
	err := runInit(projectName, transport, withExamples, withSimulator, metricsEnabled, webUIEnabled, withAPIWeaver, withInfraEndpoints, withDatabase, withOTEL)
	if err != nil {
		t.Fatalf("runInit() failed: %v", err)
	}

	// Check that .env contains channel transport
	envPath := filepath.Join(tmpDir, projectName, ".env")
	content, _ := os.ReadFile(envPath)
	contentStr := string(content)
	if !strings.Contains(contentStr, "channel") {
		t.Errorf("Expected default transport 'channel' in .env. Got: %s", contentStr)
	}
}

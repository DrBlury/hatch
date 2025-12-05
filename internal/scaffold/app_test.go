package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateAppPackage(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "app"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "usecase"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "events"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "pkg", "logging"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "pkg", "logging", "metrics"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "pkg", "logging", "tracing"), 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateAppPackage()
	if err != nil {
		t.Fatalf("generateAppPackage() failed: %v", err)
	}

	// Check that app.go was created
	appPath := filepath.Join(projectPath, "internal", "app", "app.go")
	if _, err := os.Stat(appPath); os.IsNotExist(err) {
		t.Error("internal/app/app.go was not created")
	}

	// Check that bootstrap.go was created
	bootstrapPath := filepath.Join(projectPath, "internal", "app", "bootstrap.go")
	if _, err := os.Stat(bootstrapPath); os.IsNotExist(err) {
		t.Error("internal/app/bootstrap.go was not created")
	}

	// Check that config.go was created
	configPath := filepath.Join(projectPath, "internal", "app", "config.go")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Error("internal/app/config.go was not created")
	}

	// Check app.go content
	appContent, _ := os.ReadFile(appPath)
	if !strings.Contains(string(appContent), "Run") {
		t.Error("app.go does not contain Run function")
	}
}

func TestGenerateUsecasePackage(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "usecase"), 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateUsecasePackage()
	if err != nil {
		t.Fatalf("generateUsecasePackage() failed: %v", err)
	}

	// Check that usecase.go was created
	usecasePath := filepath.Join(projectPath, "internal", "usecase", "usecase.go")
	if _, err := os.Stat(usecasePath); os.IsNotExist(err) {
		t.Error("internal/usecase/usecase.go was not created")
	}

	// Check usecase.go content
	usecaseContent, _ := os.ReadFile(usecasePath)
	if !strings.Contains(string(usecaseContent), "AppLogic") {
		t.Error("usecase.go does not contain AppLogic")
	}
}

func TestGenerateEventsPackage(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "events"), 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateEventsPackage()
	if err != nil {
		t.Fatalf("generateEventsPackage() failed: %v", err)
	}

	// Check that events_setup.go was created
	eventsSetupPath := filepath.Join(projectPath, "internal", "events", "events_setup.go")
	if _, err := os.Stat(eventsSetupPath); os.IsNotExist(err) {
		t.Error("internal/events/events_setup.go was not created")
	}

	// Check that validator.go was created
	validatorPath := filepath.Join(projectPath, "internal", "events", "validator.go")
	if _, err := os.Stat(validatorPath); os.IsNotExist(err) {
		t.Error("internal/events/validator.go was not created")
	}

	// Check that config.go was created
	configPath := filepath.Join(projectPath, "internal", "events", "config.go")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Error("internal/events/config.go was not created")
	}
}

func TestGenerateDatabasePackage(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "database"), 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateDatabasePackage()
	if err != nil {
		t.Fatalf("generateDatabasePackage() failed: %v", err)
	}

	// Check that db.go was created
	dbPath := filepath.Join(projectPath, "internal", "database", "db.go")
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		t.Error("internal/database/db.go was not created")
	}

	// Check that config.go was created
	configPath := filepath.Join(projectPath, "internal", "database", "config.go")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Error("internal/database/config.go was not created")
	}
}

func TestGeneratePreCommitConfig(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generatePreCommitConfig()
	if err != nil {
		t.Fatalf("generatePreCommitConfig() failed: %v", err)
	}

	// Check that .pre-commit-config.yaml was created
	preCommitPath := filepath.Join(projectPath, ".pre-commit-config.yaml")
	if _, err := os.Stat(preCommitPath); os.IsNotExist(err) {
		t.Error(".pre-commit-config.yaml was not created")
	}

	// Check content
	content, _ := os.ReadFile(preCommitPath)
	if !strings.Contains(string(content), "pre-commit") {
		t.Error(".pre-commit-config.yaml does not contain expected content")
	}
}

func TestGenerateTaskfile(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateTaskfile()
	if err != nil {
		t.Fatalf("generateTaskfile() failed: %v", err)
	}

	// Check that taskfile.yml was created
	taskfilePath := filepath.Join(projectPath, "taskfile.yml")
	if _, err := os.Stat(taskfilePath); os.IsNotExist(err) {
		t.Error("taskfile.yml was not created")
	}

	// Check content
	content, _ := os.ReadFile(taskfilePath)
	if !strings.Contains(string(content), "version") {
		t.Error("taskfile.yml does not contain expected content")
	}
}

func TestGenerateEnvExample(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateEnvExample()
	if err != nil {
		t.Fatalf("generateEnvExample() failed: %v", err)
	}

	// Check that .env.example was created
	envExamplePath := filepath.Join(projectPath, ".env.example")
	if _, err := os.Stat(envExamplePath); os.IsNotExist(err) {
		t.Error(".env.example was not created")
	}

	// Check content
	content, _ := os.ReadFile(envExamplePath)
	if !strings.Contains(string(content), "kafka") {
		t.Error(".env.example does not contain transport")
	}
}

func TestGenerateLoggingPackages(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)
	os.MkdirAll(filepath.Join(projectPath, "pkg", "logging"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "pkg", "logging", "metrics"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "pkg", "logging", "tracing"), 0755)

	scaffolder := NewScaffolder(projectPath, "test-service", "kafka", false, false, true, true, false, false, true, true)

	err := scaffolder.generateLoggingPackages()
	if err != nil {
		t.Fatalf("generateLoggingPackages() failed: %v", err)
	}

	// Check that logging.go was created
	loggingPath := filepath.Join(projectPath, "pkg", "logging", "logging.go")
	if _, err := os.Stat(loggingPath); os.IsNotExist(err) {
		t.Error("pkg/logging/logging.go was not created")
	}

	// Check that tracing.go was created
	tracingPath := filepath.Join(projectPath, "pkg", "logging", "tracing", "tracing.go")
	if _, err := os.Stat(tracingPath); os.IsNotExist(err) {
		t.Error("pkg/logging/tracing/tracing.go was not created")
	}

	// Check that metrics.go was created
	metricsPath := filepath.Join(projectPath, "pkg", "logging", "metrics", "metrics.go")
	if _, err := os.Stat(metricsPath); os.IsNotExist(err) {
		t.Error("pkg/logging/metrics/metrics.go was not created")
	}
}

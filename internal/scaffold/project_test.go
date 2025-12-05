package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffolder_Scaffold(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	projectName := "test-service"
	transport := "kafka"

	scaffolder := NewScaffolder(projectPath, projectName, transport, false, false, true, true, false, false, true, true)

	err := scaffolder.Scaffold()
	if err != nil {
		t.Fatalf("Scaffold() failed: %v", err)
	}

	// Check that directories were created
	handlersDir := filepath.Join(projectPath, "handlers")
	if _, err := os.Stat(handlersDir); os.IsNotExist(err) {
		t.Error("handlers directory was not created")
	}

	internalDir := filepath.Join(projectPath, "internal")
	if _, err := os.Stat(internalDir); os.IsNotExist(err) {
		t.Error("internal directory was not created")
	}

	// Check that main.go was created
	mainPath := filepath.Join(projectPath, "main.go")
	if _, err := os.Stat(mainPath); os.IsNotExist(err) {
		t.Error("main.go was not created")
	}

	// Check main.go content
	mainContent, _ := os.ReadFile(mainPath)
	if !strings.Contains(string(mainContent), "test-service") {
		t.Error("main.go does not contain project name")
	}
	if !strings.Contains(string(mainContent), "app.LoadConfig") {
		t.Error("main.go does not use app.LoadConfig")
	}
	if !strings.Contains(string(mainContent), "app.Run") {
		t.Error("main.go does not use app.Run")
	}

	// Check that internal/app package was created
	appGoPath := filepath.Join(projectPath, "internal", "app", "app.go")
	if _, err := os.Stat(appGoPath); os.IsNotExist(err) {
		t.Error("internal/app/app.go was not created")
	}

	// Check that internal/usecase package was created
	usecasePath := filepath.Join(projectPath, "internal", "usecase", "usecase.go")
	if _, err := os.Stat(usecasePath); os.IsNotExist(err) {
		t.Error("internal/usecase/usecase.go was not created")
	}

	// Check that handlers/registry.go was created
	registryPath := filepath.Join(projectPath, "handlers", "registry.go")
	if _, err := os.Stat(registryPath); os.IsNotExist(err) {
		t.Error("handlers/registry.go was not created")
	}

	// Check that .env.example was created
	envExamplePath := filepath.Join(projectPath, ".env.example")
	if _, err := os.Stat(envExamplePath); os.IsNotExist(err) {
		t.Error(".env.example was not created")
	}

	// Check .env.example content
	envExampleContent, _ := os.ReadFile(envExamplePath)
	if !strings.Contains(string(envExampleContent), "kafka") {
		t.Error(".env.example does not contain transport")
	}

	// Check that go.mod was created
	goModPath := filepath.Join(projectPath, "go.mod")
	if _, err := os.Stat(goModPath); os.IsNotExist(err) {
		t.Error("go.mod was not created")
	}

	// Check that README.md was created
	readmePath := filepath.Join(projectPath, "README.md")
	if _, err := os.Stat(readmePath); os.IsNotExist(err) {
		t.Error("README.md was not created")
	}

	// Check that .gitignore was created
	gitignorePath := filepath.Join(projectPath, ".gitignore")
	if _, err := os.Stat(gitignorePath); os.IsNotExist(err) {
		t.Error(".gitignore was not created")
	}
}

func TestScaffolder_ScaffoldWithExamples(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	projectName := "test-service"
	transport := "channel"

	scaffolder := NewScaffolder(projectPath, projectName, transport, true, false, true, true, false, false, true, true)

	err := scaffolder.Scaffold()
	if err != nil {
		t.Fatalf("Scaffold() failed: %v", err)
	}

	// Check that example handler was created
	examplePath := filepath.Join(projectPath, "handlers", "example.go")
	if _, err := os.Stat(examplePath); os.IsNotExist(err) {
		t.Error("example.go was not created")
	}
}

func TestScaffolder_GenerateMain(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "app"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "internal", "usecase"), 0755)
	os.MkdirAll(filepath.Join(projectPath, "handlers"), 0755)

	scaffolder := NewScaffolder(projectPath, "my-service", "rabbitmq", false, false, true, true, false, false, true, true)

	err := scaffolder.generateMain()
	if err != nil {
		t.Fatalf("generateMain() failed: %v", err)
	}

	mainPath := filepath.Join(projectPath, "main.go")
	content, _ := os.ReadFile(mainPath)

	if !strings.Contains(string(content), "my-service") {
		t.Error("main.go does not contain project name")
	}
	if !strings.Contains(string(content), "app.LoadConfig") {
		t.Error("main.go does not use app.LoadConfig")
	}
	if !strings.Contains(string(content), "app.Run") {
		t.Error("main.go does not use app.Run")
	}
}

func TestScaffolder_GenerateEnv(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "my-service", "nats", false, false, true, true, false, false, true, true)

	err := scaffolder.generateEnv()
	if err != nil {
		t.Fatalf("generateEnv() failed: %v", err)
	}

	envPath := filepath.Join(projectPath, ".env")
	content, _ := os.ReadFile(envPath)

	if !strings.Contains(string(content), "nats") {
		t.Error(".env does not contain transport")
	}
	if !strings.Contains(string(content), "NATS_URL") {
		t.Error(".env does not contain NATS URL")
	}
}

func TestScaffolder_GenerateGoMod(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "my-module", "channel", false, false, true, true, false, false, true, true)

	err := scaffolder.generateGoMod()
	if err != nil {
		t.Fatalf("generateGoMod() failed: %v", err)
	}

	goModPath := filepath.Join(projectPath, "go.mod")
	content, _ := os.ReadFile(goModPath)

	if !strings.Contains(string(content), "module my-module") {
		t.Error("go.mod does not contain module name")
	}
}

func TestScaffolder_GenerateREADME(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "my-service", "postgres", false, false, true, true, false, false, true, true)

	err := scaffolder.generateREADME()
	if err != nil {
		t.Fatalf("generateREADME() failed: %v", err)
	}

	readmePath := filepath.Join(projectPath, "README.md")
	content, _ := os.ReadFile(readmePath)

	if !strings.Contains(string(content), "# my-service") {
		t.Error("README.md does not contain project name")
	}
	if !strings.Contains(string(content), "postgres") {
		t.Error("README.md does not contain transport")
	}
}

func TestScaffolder_GenerateGitignore(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "my-service", "channel", false, false, true, true, false, false, true, true)

	err := scaffolder.generateGitignore()
	if err != nil {
		t.Fatalf("generateGitignore() failed: %v", err)
	}

	gitignorePath := filepath.Join(projectPath, ".gitignore")
	content, _ := os.ReadFile(gitignorePath)

	if !strings.Contains(string(content), "*.exe") {
		t.Error(".gitignore does not contain expected content")
	}
}

func TestScaffolder_WriteTemplate(t *testing.T) {
	tmpDir := t.TempDir()
	projectPath := filepath.Join(tmpDir, "test-service")
	os.MkdirAll(projectPath, 0755)

	scaffolder := NewScaffolder(projectPath, "test", "channel", false, false, true, true, false, false, true, true)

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

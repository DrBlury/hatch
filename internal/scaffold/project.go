package scaffold

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

//go:embed templates/project/main.go.tmpl
var mainTemplate string

//go:embed templates/project/go.mod.tmpl
var goModTemplate string

//go:embed templates/project/README.md.tmpl
var readmeTemplate string

//go:embed templates/project/.gitignore.tmpl
var gitignoreTemplate string

//go:embed templates/project/example_handler.go.tmpl
var exampleHandlerTemplate string

//go:embed templates/project/Dockerfile.tmpl
var dockerfileTemplate string

//go:embed templates/project/docker-compose.kafka.tmpl
var dockerComposeKafkaTemplate string

//go:embed templates/project/docker-compose.rabbitmq.tmpl
var dockerComposeRabbitMQTemplate string

//go:embed templates/project/docker-compose.nats.tmpl
var dockerComposeNATSTemplate string

//go:embed templates/project/docker-compose.postgres.tmpl
var dockerComposePostgresTemplate string

//go:embed templates/project/.dockerignore.tmpl
var dockerignoreTemplate string

//go:embed templates/project/handlers/registry.go.tmpl
var handlersRegistryTemplate string

//go:embed templates/project/internal/simulator/simulator.go.tmpl
var simulatorTemplate string

//go:embed templates/project/handlers/simulator_handler.go.tmpl
var simulatorHandlerTemplate string

// APIWeaver templates
//
//go:embed templates/project/api/api.yml.tmpl
var openAPISpecTemplate string

//go:embed templates/project/internal/server/handler/apihandler/api.go.tmpl
var apiHandlerTemplate string

//go:embed templates/project/internal/server/server.go.tmpl
var httpServerTemplate string

//go:embed templates/project/internal/server/config.go.tmpl
var serverConfigTemplate string

//go:embed templates/project/api/resources/_index.yml.tmpl
var resourcesIndexTemplate string

//go:embed templates/project/api/resources/probes/healthz.yml.tmpl
var healthzEndpointTemplate string

//go:embed templates/project/api/resources/probes/readyz.yml.tmpl
var readyzEndpointTemplate string

//go:embed templates/project/api/resources/info/status.yml.tmpl
var statusEndpointTemplate string

//go:embed templates/project/api/resources/info/version.yml.tmpl
var versionEndpointTemplate string

//go:embed templates/project/api/resources/info/openapi_json.yml.tmpl
var openapiJSONEndpointTemplate string

//go:embed templates/project/api/resources/info/openapi_html.yml.tmpl
var openapiHTMLEndpointTemplate string

//go:embed templates/project/api/schemas/_index.yml.tmpl
var schemasIndexTemplate string

//go:embed templates/project/api/schemas/types/ProbeStatus.yml.tmpl
var probeStatusSchemaTemplate string

//go:embed templates/project/api/schemas/types/Version.yml.tmpl
var versionSchemaTemplate string

//go:embed templates/project/api/schemas/errors/ProblemDetails.yml.tmpl
var problemDetailsSchemaTemplate string

//go:embed templates/project/api/resources/examples/create.yml.tmpl
var exampleEndpointTemplate string

//go:embed templates/project/api/schemas/requests/ExampleRequest.yml.tmpl
var exampleRequestSchemaTemplate string

// App orchestration templates
//
//go:embed templates/project/internal/app/app.go.tmpl
var appTemplate string

//go:embed templates/project/internal/app/bootstrap.go.tmpl
var bootstrapTemplate string

//go:embed templates/project/internal/app/http_server.go.tmpl
var appHTTPServerTemplate string

//go:embed templates/project/internal/app/config.go.tmpl
var appConfigTemplate string

// Use case templates
//
//go:embed templates/project/internal/usecase/usecase.go.tmpl
var usecaseTemplate string

// Database templates
//
//go:embed templates/project/internal/database/db.go.tmpl
var databaseTemplate string

//go:embed templates/project/internal/database/config.go.tmpl
var databaseConfigTemplate string

// Events templates
//
//go:embed templates/project/internal/events/events_setup.go.tmpl
var eventsSetupTemplate string

//go:embed templates/project/internal/events/validator.go.tmpl
var validatorTemplate string

//go:embed templates/project/internal/events/config.go.tmpl
var eventsConfigTemplate string

// Configuration templates
//
//go:embed templates/project/.pre-commit-config.yaml.tmpl
var preCommitConfigTemplate string

//go:embed templates/project/taskfile.yml.tmpl
var taskfileTemplate string

// OTEL logging templates
//
//go:embed templates/project/pkg/logging/logging.go.tmpl
var loggingTemplate string

//go:embed templates/project/pkg/logging/tracing/tracing.go.tmpl
var tracingTemplate string

//go:embed templates/project/pkg/logging/metrics/metrics.go.tmpl
var metricsTemplate string

type Scaffolder struct {
	projectPath        string
	projectName        string
	transport          string
	withExamples       bool
	withSimulator      bool
	metricsEnabled     bool
	webUIEnabled       bool
	withAPIWeaver      bool
	withInfraEndpoints bool
	withDatabase       bool
	withOTEL           bool
}

func NewScaffolder(projectPath, projectName, transport string, withExamples, withSimulator, metricsEnabled, webUIEnabled, withAPIWeaver, withInfraEndpoints, withDatabase, withOTEL bool) *Scaffolder {
	return &Scaffolder{
		projectPath:        projectPath,
		projectName:        projectName,
		transport:          transport,
		withExamples:       withExamples,
		withSimulator:      withSimulator,
		metricsEnabled:     metricsEnabled,
		webUIEnabled:       webUIEnabled,
		withAPIWeaver:      withAPIWeaver,
		withInfraEndpoints: withInfraEndpoints,
		withDatabase:       withDatabase,
		withOTEL:           withOTEL,
	}
}

func (s *Scaffolder) Scaffold() error {
	// Create directories
	dirs := []string{
		filepath.Join(s.projectPath, "handlers"),
		filepath.Join(s.projectPath, "internal", "app"),
		filepath.Join(s.projectPath, "internal", "usecase"),
		filepath.Join(s.projectPath, "internal", "events"),
	}
	if s.withDatabase {
		dirs = append(dirs, filepath.Join(s.projectPath, "internal", "database"))
	}
	// Always create logging package directories (used even without OTEL)
	dirs = append(dirs,
		filepath.Join(s.projectPath, "pkg", "logging"),
		filepath.Join(s.projectPath, "pkg", "logging", "metrics"),
		filepath.Join(s.projectPath, "pkg", "logging", "tracing"),
	)
	if s.withSimulator {
		dirs = append(dirs, filepath.Join(s.projectPath, "internal", "simulator"))
	}
	if s.withAPIWeaver {
		dirs = append(dirs,
			filepath.Join(s.projectPath, "api", "resources", "examples"),
			filepath.Join(s.projectPath, "api", "resources", "info"),
			filepath.Join(s.projectPath, "api", "resources", "probes"),
			filepath.Join(s.projectPath, "api", "schemas", "types"),
			filepath.Join(s.projectPath, "api", "schemas", "errors"),
			filepath.Join(s.projectPath, "api", "schemas", "requests"),
			filepath.Join(s.projectPath, "internal", "server", "handler", "apihandler"),
		)
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	// Generate main.go
	if err := s.generateMain(); err != nil {
		return err
	}

	// Generate handler registry
	if err := s.generateHandlerRegistry(); err != nil {
		return err
	}

	// Generate .env (keeping for backward compatibility, but .env.example is preferred)
	if err := s.generateEnv(); err != nil {
		return err
	}

	// Generate .env.example
	if err := s.generateEnvExample(); err != nil {
		return err
	}

	// Generate go.mod
	if err := s.generateGoMod(); err != nil {
		return err
	}

	// Generate README
	if err := s.generateREADME(); err != nil {
		return err
	}

	// Generate .gitignore
	if err := s.generateGitignore(); err != nil {
		return err
	}

	// Generate .dockerignore
	if err := s.generateDockerignore(); err != nil {
		return err
	}

	// Generate Dockerfile
	if err := s.generateDockerfile(); err != nil {
		return err
	}

	// Generate docker-compose.yml based on transport
	if err := s.generateDockerCompose(); err != nil {
		return err
	}

	// Generate example handlers (if requested)
	if s.withExamples {
		if err := s.generateExampleHandlers(); err != nil {
			return err
		}
	}

	// Generate simulator (if requested)
	if s.withSimulator {
		if err := s.generateSimulator(); err != nil {
			return err
		}
		if err := s.generateSimulatorHandler(); err != nil {
			return err
		}
	}

	// Generate APIWeaver files (if requested)
	if s.withAPIWeaver {
		if err := s.generateAPIWeaverFiles(); err != nil {
			return err
		}
	}

	// Generate app orchestration package
	if err := s.generateAppPackage(); err != nil {
		return err
	}

	// Generate use case package
	if err := s.generateUsecasePackage(); err != nil {
		return err
	}

	// Generate events package
	if err := s.generateEventsPackage(); err != nil {
		return err
	}

	// Generate database package (if requested)
	if s.withDatabase {
		if err := s.generateDatabasePackage(); err != nil {
			return err
		}
	}

	// Generate pre-commit config
	if err := s.generatePreCommitConfig(); err != nil {
		return err
	}

	// Generate Taskfile
	if err := s.generateTaskfile(); err != nil {
		return err
	}

	// Generate logging packages (always generate, even without OTEL for structure)
	if err := s.generateLoggingPackages(); err != nil {
		return err
	}

	return nil
}

func (s *Scaffolder) generateMain() error {
	return s.writeTemplate("main.go", mainTemplate, map[string]interface{}{
		"ProjectName":   s.projectName,
		"Transport":     s.transport,
		"WithExamples":  s.withExamples,
		"WithSimulator": s.withSimulator,
		"WithAPIWeaver": s.withAPIWeaver,
		"WithDatabase":  s.withDatabase,
		"WithOTEL":      s.withOTEL,
	})
}

func (s *Scaffolder) generateEnv() error {
	var envContent string
	metricsEnabled := "false"
	if s.metricsEnabled {
		metricsEnabled = "true"
	}
	webUIEnabled := "false"
	if s.webUIEnabled {
		webUIEnabled = "true"
	}

	switch s.transport {
	case "kafka":
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=kafka
POISON_QUEUE=failed.messages

# Kafka Configuration
KAFKA_BROKERS=localhost:9092
KAFKA_CONSUMER_GROUP=%s

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, s.projectName, metricsEnabled, webUIEnabled)
	case "rabbitmq":
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=rabbitmq
POISON_QUEUE=failed.messages

# RabbitMQ Configuration
RABBITMQ_URL=amqp://guest:guest@localhost:5672/

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, metricsEnabled, webUIEnabled)
	case "nats":
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=nats
POISON_QUEUE=failed.messages

# NATS Configuration
NATS_URL=nats://localhost:4222

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, metricsEnabled, webUIEnabled)
	case "postgres":
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=postgres
POISON_QUEUE=failed.messages

# PostgreSQL Configuration
POSTGRES_URL=postgres://protoflow:protoflow@localhost:5432/protoflow?sslmode=disable

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, metricsEnabled, webUIEnabled)
	case "sqlite":
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=sqlite
POISON_QUEUE=failed.messages

# SQLite Configuration
SQLITE_FILE=queue.db

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, metricsEnabled, webUIEnabled)
	case "aws":
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=aws
POISON_QUEUE=failed.messages

# AWS Configuration
AWS_REGION=us-east-1
AWS_ACCOUNT_ID=123456789012

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, metricsEnabled, webUIEnabled)
	default:
		envContent = fmt.Sprintf(`# Transport Configuration
PUB_SUB_SYSTEM=%s
POISON_QUEUE=failed.messages

# Metrics Configuration
METRICS_ENABLED=%s
METRICS_PORT=9090

# WebUI Configuration
WEBUI_ENABLED=%s
WEBUI_PORT=8081
`, s.transport, metricsEnabled, webUIEnabled)
	}

	return s.writeFile(".env", envContent)
}

func (s *Scaffolder) generateEnvExample() error {
	// Create .env.example from template
	envExampleTemplate := `# Environment variables for {{ .ProjectName }}
# Copy this file to .env and customize as needed

# Application Configuration
APP_NAME={{ .ProjectName }}
VERSION=dev-local
TZ=UTC

{{- if .WithAPIWeaver }}
# HTTP Server Configuration
APP_SERVER_PORT=8080
APP_SERVER_TIMEOUT=5m
APP_SERVER_BASE_URL=http://localhost:8080
APP_SERVER_QUIETDOWN_ROUTES="/healthz /readyz /info/status"
APP_SERVER_HIDE_HEADERS=Authorization

# Router CORS
APP_SERVER_CORS_ALLOW_CREDENTIALS=false
APP_SERVER_CORS_HEADERS=*
APP_SERVER_CORS_METHODS=GET,POST,PUT,DELETE,OPTIONS
APP_SERVER_CORS_ORIGINS=*
{{- end }}

{{- if .WithOTEL }}
# Logger Configuration
# Supported values: text, json, pretty, otel, otel-and-console
LOGGER=json
LOGGER_LEVEL=debug

# OpenTelemetry Configuration
TRACING_ENABLED=false
METRICS_ENABLED=false
SERVICE_NAME={{ .ProjectName }}

# OTEL Protocol
OTEL_EXPORTER_OTLP_PROTOCOL=grpc
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317

# OTEL Logs
OTEL_LOGS_EXPORTER=
OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=
OTEL_EXPORTER_OTLP_LOGS_HEADERS=

# OTEL Traces
OTEL_TRACES_EXPORTER=
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=
OTEL_EXPORTER_OTLP_TRACES_HEADERS=

# OTEL Metrics
OTEL_METRICS_EXPORTER=
OTEL_EXPORTER_OTLP_METRICS_ENDPOINT=
OTEL_EXPORTER_OTLP_METRICS_HEADERS=
{{- end }}

{{- if .WithDatabase }}
# MongoDB Configuration
MONGO_URL=mongodb://localhost:27017
MONGO_DB={{ .ProjectName }}
MONGO_USER=
MONGO_PASSWORD=
{{- end }}

# Transport Configuration
PUBSUB_SYSTEM={{ .Transport }}

{{- if eq .Transport "kafka" }}
# Kafka Configuration
KAFKA_BROKERS_URL=localhost:9092
KAFKA_CLIENT_ID={{ .ProjectName }}
KAFKA_CONSUMER_GROUP_ID={{ .ProjectName }}
{{- else if eq .Transport "rabbitmq" }}
# RabbitMQ Configuration
RABBITMQ_URL=amqp://guest:guest@localhost:5672/
{{- else if eq .Transport "nats" }}
# NATS Configuration
NATS_URL=nats://localhost:4222
{{- else if eq .Transport "aws" }}
# AWS Configuration
AWS_REGION=us-east-1
AWS_ACCOUNT_ID=123456789012
AWS_ACCESS_KEY_ID=
AWS_SECRET_ACCESS_KEY=
AWS_ENDPOINT_URL=
{{- else if eq .Transport "postgres" }}
# PostgreSQL Configuration
POSTGRES_URL=postgres://user:password@localhost:5432/{{ .ProjectName }}?sslmode=disable
{{- else if eq .Transport "sqlite" }}
# SQLite Configuration
SQLITE_FILE=queue.db
{{- end }}

# Protoflow Configuration
PROTOFLOW_POISON_QUEUE=messages-poison
PROTOFLOW_RETRY_MAX_RETRIES=5
PROTOFLOW_RETRY_INITIAL_INTERVAL=1s
PROTOFLOW_RETRY_MAX_INTERVAL=16s
PROTOFLOW_WEBUI_ENABLED=true
PROTOFLOW_WEBUI_PORT=8081

# Event Queue Configuration
{{- if .WithSimulator }}
EVENTS_DEMO_CONSUME_QUEUE=messages
EVENTS_DEMO_PUBLISH_QUEUE=messages-processed
{{- end }}
EVENTS_EXAMPLE_CONSUME_QUEUE=example-records
EVENTS_EXAMPLE_PUBLISH_QUEUE=example-records-processed
`

	return s.writeTemplate(".env.example", envExampleTemplate, map[string]interface{}{
		"ProjectName":   s.projectName,
		"Transport":     s.transport,
		"WithAPIWeaver": s.withAPIWeaver,
		"WithOTEL":      s.withOTEL,
		"WithDatabase":  s.withDatabase,
		"WithSimulator": s.withSimulator,
	})
}

func (s *Scaffolder) generateGoMod() error {
	return s.writeTemplate("go.mod", goModTemplate, map[string]interface{}{
		"ProjectName":   s.projectName,
		"WithSimulator": s.withSimulator,
		"WithAPIWeaver": s.withAPIWeaver,
		"WithDatabase":  s.withDatabase,
		"WithOTEL":      s.withOTEL,
	})
}

func (s *Scaffolder) generateREADME() error {
	return s.writeTemplate("README.md", readmeTemplate, map[string]interface{}{
		"ProjectName": s.projectName,
		"Transport":   s.transport,
	})
}

func (s *Scaffolder) generateGitignore() error {
	return s.writeFile(".gitignore", gitignoreTemplate)
}

func (s *Scaffolder) generateDockerignore() error {
	return s.writeFile(".dockerignore", dockerignoreTemplate)
}

func (s *Scaffolder) generateSimulator() error {
	return s.writeFile("internal/simulator/simulator.go", simulatorTemplate)
}

func (s *Scaffolder) generateSimulatorHandler() error {
	return s.writeFile("handlers/simulator_handler.go", simulatorHandlerTemplate)
}

func (s *Scaffolder) generateInternalPackages() error {
	// Note: internal/config and internal/service are now replaced by internal/app
	// Keeping this for backward compatibility but these are no longer used in the new architecture
	return nil
}

func (s *Scaffolder) generateHandlerRegistry() error {
	return s.writeTemplate("handlers/registry.go", handlersRegistryTemplate, map[string]interface{}{
		"WithExamples":  s.withExamples,
		"WithSimulator": s.withSimulator,
	})
}

func (s *Scaffolder) generateExampleHandlers() error {
	return s.writeFile("handlers/example.go", exampleHandlerTemplate)
}

func (s *Scaffolder) generateDockerfile() error {
	return s.writeTemplate("Dockerfile", dockerfileTemplate, map[string]interface{}{
		"ProjectName": s.projectName,
	})
}

func (s *Scaffolder) generateDockerCompose() error {
	var template string
	switch s.transport {
	case "kafka":
		template = dockerComposeKafkaTemplate
	case "rabbitmq":
		template = dockerComposeRabbitMQTemplate
	case "nats":
		template = dockerComposeNATSTemplate
	case "postgres":
		template = dockerComposePostgresTemplate
	default:
		// For channel, sqlite, aws, http, io - no docker-compose needed
		return nil
	}

	return s.writeTemplate("docker-compose.yml", template, map[string]interface{}{
		"ProjectName": s.projectName,
	})
}

func (s *Scaffolder) writeTemplate(filename, tmplContent string, data interface{}) error {
	tmpl, err := template.New(filename).Parse(tmplContent)
	if err != nil {
		return fmt.Errorf("failed to parse template: %w", err)
	}

	filePath := filepath.Join(s.projectPath, filename)
	file, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	defer file.Close()

	if err := tmpl.Execute(file, data); err != nil {
		return fmt.Errorf("failed to execute template: %w", err)
	}

	return nil
}

func (s *Scaffolder) writeFile(filename, content string) error {
	filePath := filepath.Join(s.projectPath, filename)
	return os.WriteFile(filePath, []byte(content), 0644)
}

// RegenerateResourcesIndex scans the api/resources directory and regenerates _index.yml
func RegenerateResourcesIndex(projectRoot string) error {
	resourcesDir := filepath.Join(projectRoot, "api", "resources")
	indexFile := filepath.Join(resourcesDir, "_index.yml")

	index := make(map[string]interface{})

	// Walk through resources directory
	err := filepath.Walk(resourcesDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip directories and index file itself
		if info.IsDir() || filepath.Base(path) == "_index.yml" {
			return nil
		}

		// Only process YAML files
		if filepath.Ext(path) != ".yml" {
			return nil
		}

		// Calculate relative path from api/resources
		relPath, err := filepath.Rel(resourcesDir, path)
		if err != nil {
			return err
		}

		// Convert file path to API path
		// e.g., examples/create.yml -> /examples
		apiPath := "/" + strings.TrimSuffix(relPath, ".yml")
		apiPath = strings.ReplaceAll(apiPath, "\\", "/")

		// Add to index
		index[apiPath] = map[string]interface{}{
			"$ref": "./" + relPath,
		}

		return nil
	})

	if err != nil {
		return fmt.Errorf("failed to walk resources directory: %w", err)
	}

	// Write index file
	output, err := yaml.Marshal(index)
	if err != nil {
		return fmt.Errorf("failed to marshal index: %w", err)
	}

	// Add header comment
	content := "# Generated by hatch\n# Run `hatch api regenerate-indexes` after adding endpoints.\n\n" + string(output)

	return os.WriteFile(indexFile, []byte(content), 0644)
}

// RegenerateSchemasIndex scans the api/schemas directory and regenerates _index.yml
func RegenerateSchemasIndex(projectRoot string) error {
	schemasDir := filepath.Join(projectRoot, "api", "schemas")
	indexFile := filepath.Join(schemasDir, "_index.yml")

	index := make(map[string]interface{})

	// Process each schema type directory
	schemaTypes := []string{"types", "requests", "errors"}

	for _, schemaType := range schemaTypes {
		typeDir := filepath.Join(schemasDir, schemaType)

		// Check if directory exists
		if _, err := os.Stat(typeDir); os.IsNotExist(err) {
			continue
		}

		// Walk through schema type directory
		err := filepath.Walk(typeDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}

			// Skip directories
			if info.IsDir() {
				return nil
			}

			// Only process YAML files
			if filepath.Ext(path) != ".yml" {
				return nil
			}

			// Get schema name (filename without extension)
			schemaName := strings.TrimSuffix(info.Name(), ".yml")

			// Calculate relative path from api/schemas
			relPath, err := filepath.Rel(schemasDir, path)
			if err != nil {
				return err
			}

			// Add to index
			index[schemaName] = map[string]interface{}{
				"$ref": "./" + relPath,
			}

			return nil
		})

		if err != nil {
			return fmt.Errorf("failed to walk %s directory: %w", schemaType, err)
		}
	}

	// Organize schemas by type
	typesSchemas := make(map[string]interface{})
	requestsSchemas := make(map[string]interface{})
	errorsSchemas := make(map[string]interface{})

	for name, ref := range index {
		refStr := fmt.Sprintf("%v", ref)
		if strings.Contains(refStr, "types/") {
			typesSchemas[name] = ref
		} else if strings.Contains(refStr, "requests/") {
			requestsSchemas[name] = ref
		} else if strings.Contains(refStr, "errors/") {
			errorsSchemas[name] = ref
		}
	}

	// Build organized index
	organizedIndex := make(map[string]interface{})
	if len(typesSchemas) > 0 {
		for name, ref := range typesSchemas {
			organizedIndex[name] = ref
		}
	}
	if len(requestsSchemas) > 0 {
		for name, ref := range requestsSchemas {
			organizedIndex[name] = ref
		}
	}
	if len(errorsSchemas) > 0 {
		for name, ref := range errorsSchemas {
			organizedIndex[name] = ref
		}
	}

	// Write using YAML marshal for proper formatting
	output, err := yaml.Marshal(organizedIndex)
	if err != nil {
		return fmt.Errorf("failed to marshal index: %w", err)
	}

	// Add header comment
	content := "# Generated by hatch\n# Run `hatch api regenerate-indexes` after adding schemas.\n\n" + string(output)

	return os.WriteFile(indexFile, []byte(content), 0644)
}

func (s *Scaffolder) generateAppPackage() error {
	templateData := map[string]interface{}{
		"ProjectName":   s.projectName,
		"Transport":     s.transport,
		"WithExamples":  s.withExamples,
		"WithSimulator": s.withSimulator,
		"WithAPIWeaver": s.withAPIWeaver,
		"WithDatabase":  s.withDatabase,
		"WithOTEL":      s.withOTEL,
	}

	if err := s.writeTemplate("internal/app/app.go", appTemplate, templateData); err != nil {
		return err
	}
	if err := s.writeTemplate("internal/app/bootstrap.go", bootstrapTemplate, templateData); err != nil {
		return err
	}
	if err := s.writeTemplate("internal/app/config.go", appConfigTemplate, templateData); err != nil {
		return err
	}
	if s.withAPIWeaver {
		if err := s.writeTemplate("internal/app/http_server.go", appHTTPServerTemplate, templateData); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scaffolder) generateUsecasePackage() error {
	return s.writeTemplate("internal/usecase/usecase.go", usecaseTemplate, map[string]interface{}{
		"ProjectName":  s.projectName,
		"WithDatabase": s.withDatabase,
	})
}

func (s *Scaffolder) generateEventsPackage() error {
	templateData := map[string]interface{}{
		"ProjectName":   s.projectName,
		"WithSimulator": s.withSimulator,
		"WithDatabase":  s.withDatabase,
	}

	if err := s.writeTemplate("internal/events/events_setup.go", eventsSetupTemplate, templateData); err != nil {
		return err
	}
	if err := s.writeTemplate("internal/events/validator.go", validatorTemplate, templateData); err != nil {
		return err
	}
	return s.writeTemplate("internal/events/config.go", eventsConfigTemplate, templateData)
}

func (s *Scaffolder) generateDatabasePackage() error {
	if err := s.writeTemplate("internal/database/db.go", databaseTemplate, map[string]interface{}{
		"ProjectName": s.projectName,
	}); err != nil {
		return err
	}
	return s.writeTemplate("internal/database/config.go", databaseConfigTemplate, nil)
}

func (s *Scaffolder) generatePreCommitConfig() error {
	return s.writeTemplate(".pre-commit-config.yaml", preCommitConfigTemplate, map[string]interface{}{
		"ProjectName": s.projectName,
	})
}

func (s *Scaffolder) generateTaskfile() error {
	return s.writeTemplate("taskfile.yml", taskfileTemplate, map[string]interface{}{
		"ProjectName":  s.projectName,
		"Transport":    s.transport,
		"WithDatabase": s.withDatabase,
	})
}

func (s *Scaffolder) generateLoggingPackages() error {
	templateData := map[string]interface{}{
		"ProjectName": s.projectName,
		"WithOTEL":    s.withOTEL,
	}

	if err := s.writeTemplate("pkg/logging/logging.go", loggingTemplate, templateData); err != nil {
		return err
	}
	if err := s.writeTemplate("pkg/logging/tracing/tracing.go", tracingTemplate, templateData); err != nil {
		return err
	}
	return s.writeTemplate("pkg/logging/metrics/metrics.go", metricsTemplate, templateData)
}

func (s *Scaffolder) generateAPIWeaverFiles() error {
	// Generate OpenAPI spec
	if err := s.generateOpenAPISpec(); err != nil {
		return err
	}

	// Generate API handler
	if err := s.generateAPIHandler(); err != nil {
		return err
	}

	// Generate HTTP server
	if err := s.generateHTTPServer(); err != nil {
		return err
	}

	// Generate infrastructure endpoints if requested
	if s.withInfraEndpoints {
		if err := s.generateInfraEndpoints(); err != nil {
			return err
		}
	}

	// Generate example endpoint
	if err := s.generateExampleEndpoint(); err != nil {
		return err
	}

	return nil
}

func (s *Scaffolder) generateOpenAPISpec() error {
	return s.writeTemplate("api/api.yml", openAPISpecTemplate, map[string]interface{}{
		"ProjectName":        s.projectName,
		"WithInfraEndpoints": s.withInfraEndpoints,
	})
}

func (s *Scaffolder) generateAPIHandler() error {
	return s.writeTemplate("internal/server/handler/apihandler/api.go", apiHandlerTemplate, map[string]interface{}{
		"ProjectName":        s.projectName,
		"WithInfraEndpoints": s.withInfraEndpoints,
	})
}

func (s *Scaffolder) generateHTTPServer() error {
	if err := s.writeTemplate("internal/server/server.go", httpServerTemplate, map[string]interface{}{
		"ProjectName": s.projectName,
	}); err != nil {
		return err
	}
	return s.writeTemplate("internal/server/config.go", serverConfigTemplate, map[string]interface{}{
		"ProjectName": s.projectName,
	})
}

func (s *Scaffolder) generateInfraEndpoints() error {
	// Generate resources index
	if err := s.writeTemplate("api/resources/_index.yml", resourcesIndexTemplate, map[string]interface{}{
		"WithInfraEndpoints": s.withInfraEndpoints,
	}); err != nil {
		return err
	}

	// Generate schemas index
	if err := s.writeTemplate("api/schemas/_index.yml", schemasIndexTemplate, map[string]interface{}{
		"WithInfraEndpoints": s.withInfraEndpoints,
	}); err != nil {
		return err
	}

	// Generate probe endpoints
	if err := s.writeFile("api/resources/probes/healthz.yml", healthzEndpointTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/resources/probes/readyz.yml", readyzEndpointTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/resources/info/status.yml", statusEndpointTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/resources/info/version.yml", versionEndpointTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/resources/info/openapi_json.yml", openapiJSONEndpointTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/resources/info/openapi_html.yml", openapiHTMLEndpointTemplate); err != nil {
		return err
	}

	// Generate schemas
	if err := s.writeFile("api/schemas/types/ProbeStatus.yml", probeStatusSchemaTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/schemas/types/Version.yml", versionSchemaTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/schemas/errors/ProblemDetails.yml", problemDetailsSchemaTemplate); err != nil {
		return err
	}

	return nil
}

func (s *Scaffolder) generateExampleEndpoint() error {
	if err := s.writeFile("api/resources/examples/create.yml", exampleEndpointTemplate); err != nil {
		return err
	}
	if err := s.writeFile("api/schemas/requests/ExampleRequest.yml", exampleRequestSchemaTemplate); err != nil {
		return err
	}
	return nil
}

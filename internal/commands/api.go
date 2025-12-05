package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	apiStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color("205")).
		Bold(true)

	apiSuccessStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color("42")).
		Bold(true)

	apiErrorStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color("196")).
		Bold(true)
)

func NewAPICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "api",
		Short: "Manage API endpoints and schemas",
		Long:  "Commands for managing OpenAPI endpoints, schemas, and regenerating indexes",
	}

	cmd.AddCommand(NewAPIAddEndpointCmd())
	cmd.AddCommand(NewAPIGenerateSchemaCmd())
	cmd.AddCommand(NewAPIRegenerateIndexesCmd())

	return cmd
}

func NewAPIAddEndpointCmd() *cobra.Command {
	var (
		method        string
		path          string
		operationID   string
		tag           string
		summary       string
		description   string
		requestBody   bool
		responseSchema string
	)

	cmd := &cobra.Command{
		Use:   "add-endpoint <name>",
		Short: "Add a new API endpoint",
		Long: `Add a new API endpoint to your OpenAPI specification.

This command:
  - Creates the endpoint YAML file in api/resources/
  - Adds the endpoint to api/resources/_index.yml
  - Generates handler method stub in internal/server/handler/apihandler/
  - Includes proper error responses (400, 500) with ProblemDetails`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			endpointName := args[0]

			if method == "" {
				method = "get"
			}
			if path == "" {
				path = "/" + strings.ToLower(strings.ReplaceAll(endpointName, " ", "-"))
			}
			if operationID == "" {
				operationID = strings.ToLower(method) + strings.ReplaceAll(endpointName, " ", "")
			}
			if tag == "" {
				tag = "Examples"
			}
			if summary == "" {
				summary = endpointName
			}

			return runAPIAddEndpoint(endpointName, method, path, operationID, tag, summary, description, requestBody, responseSchema)
		},
	}

	cmd.Flags().StringVarP(&method, "method", "m", "get", "HTTP method (get, post, put, delete, patch)")
	cmd.Flags().StringVarP(&path, "path", "p", "", "API path (default: /{endpoint-name})")
	cmd.Flags().StringVarP(&operationID, "operation-id", "o", "", "Operation ID (default: {method}{name})")
	cmd.Flags().StringVarP(&tag, "tag", "t", "", "OpenAPI tag (default: Examples)")
	cmd.Flags().StringVarP(&summary, "summary", "s", "", "Endpoint summary")
	cmd.Flags().StringVarP(&description, "description", "d", "", "Endpoint description")
	cmd.Flags().BoolVar(&requestBody, "request-body", false, "Include request body")
	cmd.Flags().StringVarP(&responseSchema, "response", "r", "", "Response schema reference (e.g., ExampleRequest)")

	return cmd
}

func NewAPIGenerateSchemaCmd() *cobra.Command {
	var (
		schemaType string
		properties string
	)

	cmd := &cobra.Command{
		Use:   "generate-schema <name>",
		Short: "Generate a new schema",
		Long: `Generate a new schema for your OpenAPI specification.

This command:
  - Creates the schema YAML file in api/schemas/
  - Adds the schema to api/schemas/_index.yml
  - Supports types, requests, and errors`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			schemaName := args[0]

			if schemaType == "" {
				schemaType = "types"
			}

			return runAPIGenerateSchema(schemaName, schemaType, properties)
		},
	}

	cmd.Flags().StringVarP(&schemaType, "type", "t", "types", "Schema type (types, requests, errors)")
	cmd.Flags().StringVarP(&properties, "properties", "p", "", "Comma-separated list of properties (name:type:required)")

	return cmd
}

func NewAPIRegenerateIndexesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "regenerate-indexes",
		Short: "Regenerate API index files",
		Long: `Regenerate the _index.yml files for resources and schemas.

This command scans the api/ directory and updates:
  - api/resources/_index.yml
  - api/schemas/_index.yml`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAPIRegenerateIndexes()
		},
	}

	return cmd
}

func runAPIAddEndpoint(endpointName, method, path, operationID, tag, summary, description string, requestBody bool, responseSchema string) error {
	// Find project root (look for api/ directory)
	projectRoot, err := findAPIProjectRoot()
	if err != nil {
		return fmt.Errorf("not in a protoflow project: %w", err)
	}

	// Normalize path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	// Create endpoint file
	endpointFile := filepath.Join(projectRoot, "api", "resources", strings.TrimPrefix(path, "/")+".yml")
	endpointDir := filepath.Dir(endpointFile)
	if err := os.MkdirAll(endpointDir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Generate endpoint YAML
	endpointYAML := generateEndpointYAML(method, operationID, tag, summary, description, requestBody, responseSchema)
	if err := os.WriteFile(endpointFile, []byte(endpointYAML), 0644); err != nil {
		return fmt.Errorf("failed to write endpoint file: %w", err)
	}

	// Add to resources index
	if err := addToResourcesIndex(projectRoot, path, endpointFile); err != nil {
		return fmt.Errorf("failed to update resources index: %w", err)
	}

	// Generate handler method
	if err := addHandlerMethod(projectRoot, operationID, method, path); err != nil {
		return fmt.Errorf("failed to add handler method: %w", err)
	}

	fmt.Println(apiSuccessStyle.Render("✓") + " Endpoint added successfully!")
	fmt.Printf("  Created: %s\n", endpointFile)
	fmt.Printf("  Handler: internal/server/handler/apihandler/api.go\n")

	return nil
}

func runAPIGenerateSchema(schemaName, schemaType, properties string) error {
	projectRoot, err := findAPIProjectRoot()
	if err != nil {
		return fmt.Errorf("not in a protoflow project: %w", err)
	}

	// Determine schema directory
	var schemaDir string
	switch schemaType {
	case "types":
		schemaDir = filepath.Join(projectRoot, "api", "schemas", "types")
	case "requests":
		schemaDir = filepath.Join(projectRoot, "api", "schemas", "requests")
	case "errors":
		schemaDir = filepath.Join(projectRoot, "api", "schemas", "errors")
	default:
		return fmt.Errorf("invalid schema type: %s (must be types, requests, or errors)", schemaType)
	}

	if err := os.MkdirAll(schemaDir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Generate schema YAML
	schemaFile := filepath.Join(schemaDir, schemaName+".yml")
	schemaYAML := generateSchemaYAML(schemaName, schemaType, properties)
	if err := os.WriteFile(schemaFile, []byte(schemaYAML), 0644); err != nil {
		return fmt.Errorf("failed to write schema file: %w", err)
	}

	// Add to schemas index
	if err := addToSchemasIndex(projectRoot, schemaName, schemaFile); err != nil {
		return fmt.Errorf("failed to update schemas index: %w", err)
	}

	fmt.Println(apiSuccessStyle.Render("✓") + " Schema generated successfully!")
	fmt.Printf("  Created: %s\n", schemaFile)

	return nil
}

func runAPIRegenerateIndexes() error {
	projectRoot, err := findAPIProjectRoot()
	if err != nil {
		return fmt.Errorf("not in a protoflow project: %w", err)
	}

	// Regenerate resources index
	if err := scaffold.RegenerateResourcesIndex(projectRoot); err != nil {
		return fmt.Errorf("failed to regenerate resources index: %w", err)
	}

	// Regenerate schemas index
	if err := scaffold.RegenerateSchemasIndex(projectRoot); err != nil {
		return fmt.Errorf("failed to regenerate schemas index: %w", err)
	}

	fmt.Println(apiSuccessStyle.Render("✓") + " Indexes regenerated successfully!")

	return nil
}

func findAPIProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		apiDir := filepath.Join(dir, "api")
		if _, err := os.Stat(apiDir); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("api directory not found")
		}
		dir = parent
	}
}

func generateEndpointYAML(method, operationID, tag, summary, description string, requestBody bool, responseSchema string) string {
	method = strings.ToLower(method)

	var yaml strings.Builder
	yaml.WriteString("---\n")
	yaml.WriteString(fmt.Sprintf("%s:\n", method))
	yaml.WriteString(fmt.Sprintf("  tags:\n    - %s\n", tag))
	yaml.WriteString(fmt.Sprintf("  summary: %s\n", summary))
	if description != "" {
		yaml.WriteString(fmt.Sprintf("  description: %s\n", description))
	}
	yaml.WriteString(fmt.Sprintf("  operationId: %s\n", operationID))

	if requestBody {
		yaml.WriteString("  requestBody:\n")
		yaml.WriteString("    required: true\n")
		yaml.WriteString("    content:\n")
		yaml.WriteString("      application/json:\n")
		if responseSchema != "" {
			yaml.WriteString(fmt.Sprintf("        schema:\n          $ref: \"../../schemas/_index.yml#/%s\"\n", responseSchema))
		} else {
			yaml.WriteString("        schema:\n          type: object\n")
		}
	}

	yaml.WriteString("  responses:\n")

	// Success response
	statusCode := "200"
	if method == "post" {
		statusCode = "201"
	}
	yaml.WriteString(fmt.Sprintf("    \"%s\":\n", statusCode))
	yaml.WriteString(fmt.Sprintf("      description: %s\n", summary))
	if responseSchema != "" {
		yaml.WriteString("      content:\n")
		yaml.WriteString("        application/json:\n")
		yaml.WriteString(fmt.Sprintf("          schema:\n            $ref: \"../../schemas/_index.yml#/%s\"\n", responseSchema))
	}

	// 400 Bad Request
	yaml.WriteString("    \"400\":\n")
	yaml.WriteString("      description: Invalid request\n")
	yaml.WriteString("      content:\n")
	yaml.WriteString("        application/problem+json:\n")
	yaml.WriteString("          schema:\n")
	yaml.WriteString("            $ref: \"../../schemas/_index.yml#/ProblemDetails\"\n")

	// 500 Internal Server Error
	yaml.WriteString("    \"500\":\n")
	yaml.WriteString("      description: Internal server error\n")
	yaml.WriteString("      content:\n")
	yaml.WriteString("        application/problem+json:\n")
	yaml.WriteString("          schema:\n")
	yaml.WriteString("            $ref: \"../../schemas/_index.yml#/ProblemDetails\"\n")

	yaml.WriteString("\n  security:\n    - bearerAuth: []\n")

	return yaml.String()
}

func generateSchemaYAML(schemaName, schemaType, properties string) string {
	var yaml strings.Builder

	title := schemaName
	if schemaType == "requests" {
		title = schemaName + " Request"
	} else if schemaType == "errors" {
		title = schemaName
	}

	yaml.WriteString(fmt.Sprintf("title: %s\n", title))
	yaml.WriteString("type: object\n")
	yaml.WriteString(fmt.Sprintf("description: %s\n", title))

	if properties != "" {
		yaml.WriteString("properties:\n")
		props := strings.Split(properties, ",")
		var required []string
		for _, prop := range props {
			parts := strings.Split(strings.TrimSpace(prop), ":")
			if len(parts) >= 2 {
				propName := strings.TrimSpace(parts[0])
				propType := strings.TrimSpace(parts[1])
				isRequired := len(parts) >= 3 && strings.TrimSpace(parts[2]) == "true"

				yaml.WriteString(fmt.Sprintf("  %s:\n", propName))
				yaml.WriteString(fmt.Sprintf("    type: %s\n", propType))
				yaml.WriteString(fmt.Sprintf("    description: %s\n", propName))

				if isRequired {
					required = append(required, propName)
				}
			}
		}
		if len(required) > 0 {
			yaml.WriteString("required:\n")
			for _, req := range required {
				yaml.WriteString(fmt.Sprintf("  - %s\n", req))
			}
		}
	} else {
		yaml.WriteString("properties:\n")
		yaml.WriteString("  # Add properties here\n")
	}

	yaml.WriteString("additionalProperties: false\n")

	return yaml.String()
}

func addToResourcesIndex(projectRoot, path, endpointFile string) error {
	indexFile := filepath.Join(projectRoot, "api", "resources", "_index.yml")

	// Read existing index
	data, err := os.ReadFile(indexFile)
	if err != nil {
		return fmt.Errorf("failed to read index file: %w", err)
	}

	var index map[string]interface{}
	if err := yaml.Unmarshal(data, &index); err != nil {
		return fmt.Errorf("failed to parse index file: %w", err)
	}

	// Add new endpoint
	relPath, err := filepath.Rel(filepath.Dir(indexFile), endpointFile)
	if err != nil {
		return fmt.Errorf("failed to calculate relative path: %w", err)
	}
	relPath = strings.TrimSuffix(relPath, ".yml")

	index[path] = map[string]interface{}{
		"$ref": "./" + relPath + ".yml",
	}

	// Write back
	output, err := yaml.Marshal(index)
	if err != nil {
		return fmt.Errorf("failed to marshal index: %w", err)
	}

	return os.WriteFile(indexFile, output, 0644)
}

func addToSchemasIndex(projectRoot, schemaName, schemaFile string) error {
	indexFile := filepath.Join(projectRoot, "api", "schemas", "_index.yml")

	// Read existing index
	data, err := os.ReadFile(indexFile)
	if err != nil {
		return fmt.Errorf("failed to read index file: %w", err)
	}

	var index map[string]interface{}
	if err := yaml.Unmarshal(data, &index); err != nil {
		return fmt.Errorf("failed to parse index file: %w", err)
	}

	// Add new schema
	relPath, err := filepath.Rel(filepath.Dir(indexFile), schemaFile)
	if err != nil {
		return fmt.Errorf("failed to calculate relative path: %w", err)
	}
	relPath = strings.TrimSuffix(relPath, ".yml")

	index[schemaName] = map[string]interface{}{
		"$ref": "./" + relPath + ".yml",
	}

	// Write back
	output, err := yaml.Marshal(index)
	if err != nil {
		return fmt.Errorf("failed to marshal index: %w", err)
	}

	return os.WriteFile(indexFile, output, 0644)
}

func addHandlerMethod(projectRoot, operationID, method, path string) error {
	handlerFile := filepath.Join(projectRoot, "internal", "server", "handler", "apihandler", "api.go")

	// Read existing handler
	data, err := os.ReadFile(handlerFile)
	if err != nil {
		return fmt.Errorf("failed to read handler file: %w", err)
	}

	// Generate handler method
	methodName := strings.Title(strings.ReplaceAll(operationID, "-", ""))
	handlerMethod := fmt.Sprintf(`
// %s handles %s %s
func (h *APIHandler) %s(w http.ResponseWriter, r *http.Request) {
	// TODO: Implement your business logic here
	h.log.Info("%s called")

	// Example response
	response := map[string]interface{}{
		"message": "Success",
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = response
	// json.NewEncoder(w).Encode(response)
}
`, methodName, strings.ToUpper(method), path, methodName, methodName)

	// Append to file
	content := string(data) + handlerMethod
	return os.WriteFile(handlerFile, []byte(content), 0644)
}

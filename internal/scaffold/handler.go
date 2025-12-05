package scaffold

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed templates/handlers/proto.tmpl
var protoHandlerTemplate string

//go:embed templates/handlers/json.tmpl
var jsonHandlerTemplate string

//go:embed templates/handlers/cloudevents.tmpl
var cloudeventsHandlerTemplate string

//go:embed templates/handlers/raw.tmpl
var rawHandlerTemplate string

type HandlerGenerator struct {
	projectRoot string
	handlerName string
	handlerType string
	consume     string
	publish     string
}

func NewHandlerGenerator(projectRoot, handlerName, handlerType, consume, publish string) *HandlerGenerator {
	return &HandlerGenerator{
		projectRoot: projectRoot,
		handlerName: handlerName,
		handlerType: handlerType,
		consume:     consume,
		publish:     publish,
	}
}

func (g *HandlerGenerator) Generate() error {
	// Generate handler file
	if err := g.generateHandlerFile(); err != nil {
		return err
	}

	// Update registry.go to register handler
	if err := g.updateRegistry(); err != nil {
		return err
	}

	return nil
}

func (g *HandlerGenerator) generateHandlerFile() error {
	var content string
	var filename string

	switch g.handlerType {
	case "proto":
		content = g.generateProtoHandler()
		filename = fmt.Sprintf("%s.go", strings.ToLower(g.handlerName))
	case "json":
		content = g.generateJSONHandler()
		filename = fmt.Sprintf("%s.go", strings.ToLower(g.handlerName))
	case "raw":
		content = g.generateRawHandler()
		filename = fmt.Sprintf("%s.go", strings.ToLower(g.handlerName))
	case "cloudevents":
		content = g.generateCloudEventsHandler()
		filename = fmt.Sprintf("%s.go", strings.ToLower(g.handlerName))
	default:
		return fmt.Errorf("unsupported handler type: %s", g.handlerType)
	}

	handlerPath := filepath.Join(g.projectRoot, "handlers", filename)
	return os.WriteFile(handlerPath, []byte(content), 0644)
}

func (g *HandlerGenerator) generateProtoHandler() string {
	return g.executeTemplate(protoHandlerTemplate, map[string]interface{}{
		"HandlerName":      g.handlerName,
		"HandlerNameLower": strings.ToLower(g.handlerName),
		"Consume":          g.consume,
		"Publish":          g.publish,
	})
}

func (g *HandlerGenerator) generateJSONHandler() string {
	return g.executeTemplate(jsonHandlerTemplate, map[string]interface{}{
		"HandlerName":      g.handlerName,
		"HandlerNameLower": strings.ToLower(g.handlerName),
		"Consume":          g.consume,
		"Publish":          g.publish,
	})
}

func (g *HandlerGenerator) generateRawHandler() string {
	return g.executeTemplate(rawHandlerTemplate, map[string]interface{}{
		"HandlerName":      g.handlerName,
		"HandlerNameLower": strings.ToLower(g.handlerName),
		"Consume":          g.consume,
		"Publish":          g.publish,
	})
}

func (g *HandlerGenerator) generateCloudEventsHandler() string {
	return g.executeTemplate(cloudeventsHandlerTemplate, map[string]interface{}{
		"HandlerName":      g.handlerName,
		"HandlerNameLower": strings.ToLower(g.handlerName),
		"Consume":          g.consume,
	})
}

func (g *HandlerGenerator) executeTemplate(tmplContent string, data interface{}) string {
	tmpl, err := template.New("handler").Parse(tmplContent)
	if err != nil {
		// Fallback to error message if template parsing fails
		return fmt.Sprintf("// Error generating template: %v\n", err)
	}

	var buf strings.Builder
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Sprintf("// Error executing template: %v\n", err)
	}

	return buf.String()
}

func (g *HandlerGenerator) updateRegistry() error {
	registryPath := filepath.Join(g.projectRoot, "handlers", "registry.go")

	// Read existing registry.go
	content, err := os.ReadFile(registryPath)
	if err != nil {
		// If registry.go doesn't exist, that's okay - handler can be registered manually
		return nil
	}

	contentStr := string(content)

	// Check if handler is already registered
	if strings.Contains(contentStr, fmt.Sprintf("Register%s", g.handlerName)) {
		return nil // Already registered
	}

	// Find the comment about adding more handlers and insert before it
	// Look for common patterns like "// Add more handler" or "// Example:"
	insertPattern := "// Add more handler"
	if !strings.Contains(contentStr, insertPattern) {
		insertPattern = "// Example:"
	}
	if !strings.Contains(contentStr, insertPattern) {
		// If no pattern found, add before the closing brace
		insertPattern = "\n\treturn nil\n}"
	}

	// Create the registration code
	registrationCode := fmt.Sprintf("\tif err := Register%s(svc); err != nil {\n\t\treturn err\n\t}\n\n", g.handlerName)

	// Insert the registration before the pattern
	newContent := strings.Replace(
		contentStr,
		insertPattern,
		registrationCode+insertPattern,
		1,
	)

	return os.WriteFile(registryPath, []byte(newContent), 0644)
}

func extractModuleName(projectRoot string) string {
	goModPath := filepath.Join(projectRoot, "go.mod")
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return ""
	}

	// Simple parsing - look for "module " line
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}

	return ""
}

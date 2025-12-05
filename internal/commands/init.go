package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

var (
	initStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("205")).
			Bold(true)

	successStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("42")).
			Bold(true)

	errorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196")).
			Bold(true)
)

func NewInitCmd() *cobra.Command {
	var (
		transport     string
		withExamples  bool
		withSimulator bool
		interactive   bool
	)

	cmd := &cobra.Command{
		Use:   "init [project-name]",
		Short: "Initialize a new Protoflow project",
		Long: `Scaffold a new Protoflow service project with all necessary files.

This command creates:
  - Project directory structure
  - main.go with service setup
  - Configuration via environment variables
  - Example handlers (if --with-examples is set)
  - Event simulator (if --with-simulator is set)
  - go.mod with dependencies

Examples:
  hatch init                    # Interactive mode
  hatch init my-service         # Quick init with defaults
  hatch init my-service --transport kafka
  hatch init my-service --transport postgres --with-examples --with-simulator`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var projectName string
			if len(args) > 0 {
				projectName = args[0]
			}

			// Always use interactive mode if no project name provided
			if projectName == "" {
				return runInteractiveInit()
			}

			// Non-interactive mode with provided args
			// Default to enabling database and OTEL for better production-ready scaffolding
			metricsEnabled := true
			webUIEnabled := true
			withAPIWeaver := false
			withInfraEndpoints := false
			withDatabase := true
			withOTEL := true
			return runInit(projectName, transport, withExamples, withSimulator, metricsEnabled, webUIEnabled, withAPIWeaver, withInfraEndpoints, withDatabase, withOTEL)
		},
	}

	cmd.Flags().StringVarP(&transport, "transport", "t", "", "Transport type (kafka, rabbitmq, nats, aws, http, io, sqlite, postgres, channel)")
	cmd.Flags().BoolVar(&withExamples, "with-examples", false, "Include example handlers")
	cmd.Flags().BoolVar(&withSimulator, "with-simulator", false, "Include event simulator")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", true, "Use interactive mode (default when no args provided)")

	return cmd
}

func runInteractiveInit() error {
	result, err := ui.RunInitUI()
	if err != nil {
		return fmt.Errorf("interactive initialization cancelled: %w", err)
	}

	// Default to enabling database and OTEL for better production-ready scaffolding
	withDatabase := true
	withOTEL := true
	return runInit(result.ProjectName, result.Transport, result.WithHandlers, result.WithSimulator, result.MetricsEnabled, result.WebUIEnabled, result.WithAPIWeaver, result.WithInfraEndpoints, withDatabase, withOTEL)
}

func runInit(projectName, transport string, withExamples, withSimulator, metricsEnabled, webUIEnabled, withAPIWeaver, withInfraEndpoints, withDatabase, withOTEL bool) error {
	if projectName == "" {
		return fmt.Errorf("project name is required")
	}

	// Validate project name
	if err := validateProjectName(projectName); err != nil {
		return err
	}

	// Set default transport
	if transport == "" {
		transport = "channel" // Default to channel for easy testing
	}

	// Validate transport
	validTransports := []string{"kafka", "rabbitmq", "nats", "aws", "http", "io", "sqlite", "postgres", "channel"}
	if !contains(validTransports, transport) {
		return fmt.Errorf("invalid transport: %s. Valid options: %s", transport, strings.Join(validTransports, ", "))
	}

	// Show spinner
	spinner := ui.NewSpinner("Creating project...")
	spinner.Start()
	defer spinner.Stop()

	// Create project directory
	projectPath := filepath.Join(".", projectName)
	if err := os.MkdirAll(projectPath, 0755); err != nil {
		return fmt.Errorf("failed to create project directory: %w", err)
	}

	// Scaffold project
	scaffolder := scaffold.NewScaffolder(projectPath, projectName, transport, withExamples, withSimulator, metricsEnabled, webUIEnabled, withAPIWeaver, withInfraEndpoints, withDatabase, withOTEL)
	if err := scaffolder.Scaffold(); err != nil {
		spinner.Stop()
		return fmt.Errorf("failed to scaffold project: %w", err)
	}

	// Run go mod tidy and download dependencies
	spinner.Stop()
	fmt.Print("Downloading dependencies... ")

	// First, run go mod tidy to update go.mod and go.sum (this also downloads dependencies)
	tidyCmd := exec.Command("go", "mod", "tidy")
	tidyCmd.Dir = projectPath
	tidyCmd.Stdout = nil
	tidyCmd.Stderr = nil
	if err := tidyCmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "\nWarning: failed to run 'go mod tidy': %v\n", err)
		fmt.Fprintf(os.Stderr, "You may need to run 'go mod tidy' manually in the project directory\n")
	} else {
		// Then, ensure all dependencies are downloaded and cached
		downloadCmd := exec.Command("go", "mod", "download")
		downloadCmd.Dir = projectPath
		downloadCmd.Stdout = nil
		downloadCmd.Stderr = nil
		// Don't fail if download fails - tidy already downloaded what's needed
		_ = downloadCmd.Run()
		fmt.Println("done")
	}

	// Print success message
	fmt.Println()
	fmt.Println(successStyle.Render("✓") + " Project created successfully!")
	fmt.Println()
	fmt.Println("Next steps:")
	fmt.Printf("  cd %s\n", projectName)
	fmt.Println("  Configure your transport via environment variables (see .env file)")
	fmt.Println("  go run main.go")
	fmt.Println()

	return nil
}

func validateProjectName(name string) error {
	if name == "" {
		return fmt.Errorf("project name cannot be empty")
	}

	// Check for invalid characters
	invalidChars := []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|"}
	for _, char := range invalidChars {
		if strings.Contains(name, char) {
			return fmt.Errorf("project name cannot contain: %s", char)
		}
	}

	return nil
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

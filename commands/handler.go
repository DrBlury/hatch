package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func NewHandlerCmd() *cobra.Command {
	var (
		handlerType string
		consume     string
		publish     string
		interactive bool
	)

	cmd := &cobra.Command{
		Use:   "add <handler-name>",
		Short: "Add a new handler to your project",
		Long: `Generate boilerplate code for a new handler.

This command creates:
  - Handler function with correct signature
  - Handler registration code
  - Adds handler to main.go

Examples:
  hatch handler add OrderHandler --type json --consume orders.created --publish orders.processed
  hatch handler add PaymentHandler --type proto --consume payments.process
  hatch handler add RawHandler --type raw --consume raw.messages
  hatch handler add CloudEventHandler --type cloudevents --consume com.example.order.created`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			handlerName := args[0]

			if interactive {
				return runInteractiveHandler(handlerName, handlerType, consume, publish)
			}

			return runHandlerAdd(handlerName, handlerType, consume, publish)
		},
	}

	cmd.Flags().StringVarP(&handlerType, "type", "t", "json", "Handler type (json, proto, raw, cloudevents)")
	cmd.Flags().StringVarP(&consume, "consume", "c", "", "Consume queue/topic (required)")
	cmd.Flags().StringVarP(&publish, "publish", "p", "", "Publish queue/topic (optional)")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", true, "Use interactive mode")

	cmd.MarkFlagRequired("consume")

	return cmd
}

func runInteractiveHandler(handlerName, handlerType, consume, publish string) error {
	// For now, fall back to non-interactive if consume is provided
	if consume != "" {
		return runHandlerAdd(handlerName, handlerType, consume, publish)
	}

	// TODO: Implement interactive mode with Charm survey
	return fmt.Errorf("interactive mode requires --consume flag for now")
}

func runHandlerAdd(handlerName, handlerType, consume, publish string) error {
	// Validate handler name
	if err := validateHandlerName(handlerName); err != nil {
		return err
	}

	// Validate handler type
	validTypes := []string{"proto", "json", "raw", "cloudevents"}
	if !contains(validTypes, handlerType) {
		return fmt.Errorf("invalid handler type: %s. Valid options: %s", handlerType, strings.Join(validTypes, ", "))
	}

	// Find project root (look for go.mod or .env)
	projectRoot, err := findProjectRoot()
	if err != nil {
		return fmt.Errorf("not in a Protoflow project: %w", err)
	}

	// Show spinner
	spinner := ui.NewSpinner("Generating handler...")
	spinner.Start()
	defer spinner.Stop()

	// Generate handler
	generator := scaffold.NewHandlerGenerator(projectRoot, handlerName, handlerType, consume, publish)
	if err := generator.Generate(); err != nil {
		return fmt.Errorf("failed to generate handler: %w", err)
	}

	spinner.Stop()

	// Print success message
	fmt.Println()
	fmt.Println(successStyle.Render("✓") + " Handler generated successfully!")
	fmt.Println()
	fmt.Printf("Handler: %s\n", handlerName)
	fmt.Printf("Type: %s\n", handlerType)
	fmt.Printf("Consume: %s\n", consume)
	if publish != "" {
		fmt.Printf("Publish: %s\n", publish)
	}
	fmt.Println()

	return nil
}

func validateHandlerName(name string) error {
	if name == "" {
		return fmt.Errorf("handler name cannot be empty")
	}

	// Check for invalid characters
	invalidChars := []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|", " "}
	for _, char := range invalidChars {
		if strings.Contains(name, char) {
			return fmt.Errorf("handler name cannot contain: %s", char)
		}
	}

	return nil
}

func findProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		// Check for go.mod or .env
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		if _, err := os.Stat(filepath.Join(dir, ".env")); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", fmt.Errorf("project root not found")
}

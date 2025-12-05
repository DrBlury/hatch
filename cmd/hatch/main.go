package main

import (
	"fmt"
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/commands"
	"github.com/spf13/cobra"
)

var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

var rootStyle = lipgloss.NewStyle().
	Foreground(lipgloss.Color("205")).
	Bold(true)

func main() {
	rootCmd := &cobra.Command{
		Use:   "hatch",
		Short: rootStyle.Render("Hatch") + " - Event-driven architecture toolkit",
		Long: `A beautiful, interactive CLI tool for Protoflow.

Built with Charm components for an exceptional developer experience.

Examples:
  hatch init my-service
  hatch handler add OrderCreated --type proto --consume orders.created
  hatch validate .env`,
		Version: fmt.Sprintf("%s (commit: %s, built: %s)", version, commit, date),
		SilenceUsage: true,
		SilenceErrors: true,
	}

	// Add commands
	rootCmd.AddCommand(commands.NewInitCmd())
	rootCmd.AddCommand(commands.NewHandlerCmd())
	rootCmd.AddCommand(commands.NewValidateCmd())
	rootCmd.AddCommand(commands.NewAPICmd())

	// Customize version template
	rootCmd.SetVersionTemplate(rootStyle.Render("Hatch") + " {{.Version}}\n")

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "%s %s\n", rootStyle.Render("Error:"), err.Error())
		os.Exit(1)
	}
}

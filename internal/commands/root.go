package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/ui"
	"github.com/muesli/termenv"
	"github.com/spf13/cobra"
)

func Root(version string) *cobra.Command {
	var noColor bool
	root := &cobra.Command{
		Use: "hatch", Short: "Create and extend event-driven Go services",
		Long:    "Hatch  /  Build a Go service with Protoflow\n\nRun hatch in a terminal to start the interactive builder. Inside a service,\nuse the project menu to develop, test and extend it.",
		Example: "  hatch studio\n  hatch profiles\n  hatch init shop --profile backend --up\n  cd shop\n  hatch smoke\n  hatch down",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if ui.AutoLaunch() {
				return launch(cmd, args)
			}
			return cmd.Help()
		},
		Version: version, SilenceErrors: true, SilenceUsage: true,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			if noColor || os.Getenv("NO_COLOR") != "" {
				lipgloss.SetColorProfile(termenv.Ascii)
			}
		},
	}
	root.PersistentFlags().BoolVar(&noColor, "no-color", false, "Disable terminal colors")
	root.PersistentFlags().Bool("no-motion", false, "Disable interface animations and blinking")
	root.SetVersionTemplate("Hatch {{.Version}}\n")
	handlers := &cobra.Command{Use: "handler", Short: "Manage event handlers"}
	handlers.AddCommand(NewHandlerCmd())
	group := func(id, title string, commands ...*cobra.Command) {
		root.AddGroup(&cobra.Group{ID: id, Title: title})
		for _, cmd := range commands {
			cmd.GroupID = id
		}
		root.AddCommand(commands...)
	}
	group("create", "Get started", tuiCmd(), studioCmd(), NewInitCmd(), examplesCmd(), profilesCmd(), templatesCmd(), scenariosCmd(), integrationsCmd())
	group("setup", "Configure a service", setupCmd(), configCmd(), secretsCmd(), clusterCmd(), NewValidateCmd(), contractsCmd(), bundleCmd(), diffCmd())
	group("develop", "Develop locally", devCmd(), stackShortcut("up"), stackShortcut("down"), stackCmd(), statusCmd(), inspectCmd(), tryCmd(), requestCmd(), receiptCmd(), traceCmd(), dlqCmd(), interruptionsCmd(), deliveriesCmd(), exerciseCmd(), smokeCmd(), doctorCmd())
	group("extend", "Extend a service", NewHandlerCmd(), handlers, NewAPICmd(), eventsCmd(), githubCmd())
	return root
}

func printJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func templatesCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{
		Use: "templates [name]", Aliases: []string{"template"}, Short: "Browse built-in service starters",
		Args: cobra.MaximumNArgs(1),
	}
	show := func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			if machine {
				return printJSON(cmd, scaffold.Starters)
			}
			cmd.Println("HATCH   /   SERVICE TEMPLATES")
			for _, s := range scaffold.Starters {
				cmd.Printf("  %-12s  %s\n", s.Name, s.Description)
			}
			cmd.Println("\n  hatch templates show orders\n  hatch init shop --template orders")
			return nil
		}
		for _, s := range scaffold.Starters {
			if s.Name == args[0] {
				if machine {
					return printJSON(cmd, s)
				}
				cmd.Printf("%s   /   %s\n\n  %s\n\n  hatch init my-service --template %s\n", s.Name, s.Description, s.Flow, s.Name)
				return nil
			}
		}
		_, err := scaffold.Preset(args[0])
		return err
	}
	cmd.RunE = show
	cmd.PersistentFlags().BoolVar(&machine, "json", false, "Print JSON")
	cmd.AddCommand(&cobra.Command{Use: "show <name>", Short: "Show the event flow", Args: cobra.ExactArgs(1), RunE: show}, &cobra.Command{Use: "list", Short: "List starters", Args: cobra.NoArgs, RunE: show})
	return cmd
}

func findProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err = os.Stat(filepath.Join(dir, "handlers", "registry.go")); err == nil {
				return dir, nil
			}
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", errors.New("run this command inside a Hatch service with go.mod and handlers/registry.go")
}

func editProject(cmd *cobra.Command, folders []string, dry bool, change scaffold.Change) error {
	dir, err := findProjectRoot()
	if err != nil {
		return err
	}
	names, err := scaffold.Edit(dir, folders, dry, change)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		cmd.Println("Already up to date")
		return nil
	}
	if dry {
		cmd.Println("Planned changes")
	} else {
		cmd.Println("Updated project")
	}
	for _, name := range names {
		cmd.Println("  " + name)
	}
	return nil
}

func inspectCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{
		Use: "inspect", Short: "Show the service recipe, handlers and API routes", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := findProjectRoot()
			if err != nil {
				return err
			}
			p, err := scaffold.LoadProject(filepath.Join(root, scaffold.Manifest))
			if err != nil {
				return err
			}
			if err = p.Validate(); err != nil {
				return err
			}
			if machine {
				return printJSON(cmd, p)
			}
			cmd.Printf("%s   /   %s\n%s   ·   %s\n", p.ProjectName, p.Template, p.Module, p.Transport)
			cmd.Printf("Storage   %s   ·   Keys   %s\n", p.DB(), p.KVName())
			if len(p.Tools) > 0 {
				cmd.Printf("Tools     %s\n", strings.Join(p.Tools, ", "))
			}
			if p.WithKVAPI {
				cmd.Println("  GET  PUT  DELETE   /kv/{key}")
			}
			for _, s := range scaffold.Starters {
				if s.Name == p.Template {
					cmd.Printf("\n  %s\n", s.Flow)
				}
			}
			if p.WithSimulator && p.Template != "pipeline" {
				cmd.Println("  simulator.input → simulator.output → audit")
			}
			if p.Examples() && p.Template != "api" {
				cmd.Println("  example.input → example.output → example-receipts")
			}
			for _, h := range p.Handlers {
				cmd.Printf("  %s → %s (%s)", h.Consume, h.Name, h.Type)
				if h.Publish != "" {
					cmd.Print(" → " + h.Publish)
				}
				cmd.Println()
			}
			for _, r := range p.Resources {
				cmd.Printf("  %s  ·  %s  ·  create, list, get, replace, delete", r.Name, r.Route())
				if r.Publish != "" {
					cmd.Print(" → " + r.Publish)
				}
				cmd.Println()
			}
			for _, e := range p.Endpoints {
				cmd.Printf("  %-7s %s  ·  %s\n", strings.ToUpper(e.Method), e.Path, e.OperationID)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&machine, "json", false, "Print the project recipe as JSON")
	return cmd
}

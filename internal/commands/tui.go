package commands

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func terminalOptions(cmd *cobra.Command, dry bool) ui.Options {
	still, _ := cmd.Flags().GetBool("no-motion")
	profile, _ := cmd.Flags().GetString("profile")
	if profile == "" && cmd.Flags().Changed("scenario") {
		profile = "local"
	}
	return ui.Options{Context: cmd.Context(), Version: cmd.Root().Version, Profile: profile, NoMotion: still || os.Getenv("HATCH_NO_MOTION") != "", DryRun: dry, Preview: preview}
}

// Preview uses the same generation functions and collision checks as a write.
func preview(r ui.Request) ([]string, error) {
	switch r.Action {
	case "init":
		if _, err := os.Lstat(r.Project.ProjectName); err == nil {
			return nil, fmt.Errorf("%s already exists, choose another name", r.Project.ProjectName)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		files, err := r.Project.Render()
		return files.Names(), err
	case "add", "resource":
		dir, err := findProjectRoot()
		if err != nil {
			return nil, err
		}
		if r.Action == "add" {
			return scaffold.Edit(dir, r.Handler.EditSources(), true, r.Handler.Add)
		}
		return scaffold.Edit(dir, []string{"api", "internal"}, true, r.Resource.Add)
	}
	return nil, nil
}

func launch(cmd *cobra.Command, _ []string) error {
	options := terminalOptions(cmd, false)
	if dir, err := findProjectRoot(); err == nil {
		p, err := scaffold.LoadProject(filepath.Join(dir, scaffold.Manifest))
		if err == nil {
			if err = p.Validate(); err != nil {
				return err
			}
			options.Current = &p
			if p.WithAPIWeaver {
				options.Routes = func() ([]scaffold.HTTPRoute, error) {
					doc, err := indexedAPI(cmd.Context(), dir)
					if err != nil {
						return nil, err
					}
					return scaffold.HTTPRoutes(doc), nil
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	r, err := ui.Launch(options)
	if err != nil {
		return err
	}
	var sub *cobra.Command
	var args []string
	switch r.Action {
	case "":
		return nil
	case "init":
		return createProject(cmd, r.Project, false, false, r.Operation)
	case "add":
		return editProject(cmd, r.Handler.EditSources(), false, r.Handler.Add)
	case "resource":
		return editProject(cmd, []string{"api", "internal"}, false, r.Resource.Add)
	case "dev", "dev-deps":
		sub = devCmd()
		if r.Action == "dev-deps" {
			args = []string{"--deps"}
		}
	case "inspect":
		sub = inspectCmd()
	case "studio":
		sub = studioCmd()
	case "setup":
		sub = setupCmd()
		args = []string{"--interactive"}
	case "config":
		sub = configCmd()
	case "doctor":
		sub = doctorCmd()
	case "live":
		sub = statusCmd()
	case "dlq":
		sub = dlqCmd()
		args = []string{"--interactive"}
	case "smoke":
		sub = smokeCmd()
	case "exercise":
		sub = exerciseCmd()
	case "diff":
		sub = diffCmd()
	case "receipt":
		sub = receiptCmd()
		args = []string{"--include"}
		if r.RequestID != "" {
			args = append(args, "--request-id", r.RequestID)
		}
		args = append(args, "--", r.ReceiptPath)
	case "routes":
		switch r.Operation {
		case "export":
			sub = apiExportCmd()
		case "check", "live":
			sub = contractsCmd()
			if r.Operation == "live" {
				args = []string{"--live"}
			}
		default:
			sub = apiRoutesCmd()
		}
	case "events":
		sub = eventsCmd()
		switch r.Operation {
		case "example":
			args = []string{"--example", r.Topic}
		case "json", "check":
			args = []string{"--" + r.Operation}
		}
	case "stack":
		sub = stackCmd()
		args = []string{r.Operation}
	case "try":
		sub = tryCmd()
		args = []string{"--data", r.Data}
		if r.Cloud {
			args = append(args, "--cloudevent")
		}
		args = append(args, "--", r.Topic)
	default:
		return fmt.Errorf("unknown action %q", r.Action)
	}
	// An explicitly empty slice keeps Cobra from parsing os.Args a second time.
	sub.Flags().Bool("no-motion", options.NoMotion, "Disable animations")
	sub.SetArgs(append([]string{}, args...))
	sub.SetOut(cmd.OutOrStdout())
	sub.SetErr(cmd.ErrOrStderr())
	sub.SilenceUsage, sub.SilenceErrors = true, true
	return sub.ExecuteContext(cmd.Context())
}
func tuiCmd() *cobra.Command {
	return &cobra.Command{Use: "tui", Short: "Launch the interactive service builder", Args: cobra.NoArgs, RunE: launch}
}

func integrationsCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{
		Use: "integrations", Short: "List application databases, key-value stores and local tools", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if machine {
				return printJSON(cmd, map[string][]scaffold.Integration{"databases": scaffold.Databases, "kv": scaffold.KeyValues, "tools": scaffold.DeveloperTools})
			}
			for _, section := range []struct {
				title, flag string
				items       []scaffold.Integration
			}{
				{"Application storage", "--database", scaffold.Databases}, {"Key-value stores", "--kv", scaffold.KeyValues}, {"Local tools", "--tools", scaffold.DeveloperTools},
			} {
				cmd.Printf("%s   %s\n", section.title, section.flag)
				for _, x := range section.items {
					cmd.Printf("  %-18s  %s\n", x.ID, x.Description)
				}
				cmd.Println()
			}
			cmd.Println("  hatch init shop --template orders --database postgres --kv redis --tools adminer,mailpit")
			return nil
		},
	}
	cmd.Flags().BoolVar(&machine, "json", false, "Print JSON")
	return cmd
}

func stackCmd() *cobra.Command {
	var dry bool
	cmd := &cobra.Command{
		Use: "stack [deps|up|status|logs|down]", Short: "Run the generated Docker Compose stack",
		Long:      "Start just the dependencies with deps or the full service with up. Down stops the project and keeps data volumes.",
		ValidArgs: []string{"deps", "up", "status", "logs", "down"},
		Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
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
			op := "status"
			if len(args) != 0 {
				op = args[0]
			}
			return runStack(cmd, root, p, op, dry)
		},
	}
	cmd.Flags().BoolVar(&dry, "dry-run", false, "Preview the Docker command")
	return cmd
}

func stackShortcut(op string) *cobra.Command {
	var dry bool
	short := "Start the complete service and its infrastructure"
	if op == "down" {
		short = "Stop containers and preserve local volumes"
	}
	cmd := &cobra.Command{Use: op, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		dir, p, err := currentProject()
		if err != nil {
			return err
		}
		return runStack(cmd, dir, p, op, dry)
	}}
	cmd.Flags().BoolVar(&dry, "dry-run", false, "Preview the Docker command")
	return cmd
}

func runStack(cmd *cobra.Command, root string, p scaffold.Project, op string, dry bool) error {
	compose := []string{"compose", "-f", "docker-compose.yml"}
	env := os.Environ()
	switch op {
	case "deps":
		if !p.HasServices() {
			if !dry {
				if err := prepare(cmd, root, p, scaffold.SetupOptions{}, false); err != nil {
					return err
				}
			}
			cmd.Println("No external dependencies. Start the service with hatch dev.")
			return nil
		}
		env = append(env, "HATCH_SCRAPE_MODE=native")
		compose = append(compose, "up", "-d", "--wait")
		compose = append(compose, p.Dependencies()...)
	case "up":
		compose = append(compose, "up", "--build", "-d", "--wait", "--wait-timeout", "180")
	case "status":
		compose = append(compose, "ps", "-a")
	case "logs":
		compose = append(compose, "logs", "--no-color", "--tail", "80")
	case "down":
		if p.DB() == "optional" {
			compose = append(compose, "--profile", "mongo")
		}
		compose = append(compose, "down")
	}
	if dry {
		prefix := ""
		if op == "deps" && p.Tool("prometheus") {
			prefix = "HATCH_SCRAPE_MODE=native "
		}
		cmd.Println(prefix + "docker " + strings.Join(compose, " "))
		return nil
	}
	if op == "deps" || op == "up" {
		if err := prepare(cmd, root, p, scaffold.SetupOptions{}, false); err != nil {
			return err
		}
	}
	proc := exec.CommandContext(cmd.Context(), "docker", compose...)
	proc.Dir, proc.Env = root, env
	if err := executeStack(cmd, proc, p, op); err != nil {
		return err
	}
	if op == "down" {
		cmd.Println("✓ Stack stopped   ·   local data preserved")
	}
	if op == "up" {
		cmd.Println("✓ Stack ready   ·   hatch status to check   ·   hatch down to stop")
	}
	if op == "deps" {
		cmd.Println("✓ Dependencies ready   ·   hatch down to stop")
	}
	if op == "up" || op == "deps" {
		return printAddresses(cmd, p, root, true)
	}
	return nil
}

func printAddresses(cmd *cobra.Command, p scaffold.Project, dir string, live bool) error {
	path := filepath.Join(dir, ".env")
	cfg, err := effectiveConfig(path, false)
	if err != nil {
		return err
	}
	if p.WebUIEnabled || p.MetricsEnabled || p.WithAPIWeaver || len(p.Tools) > 0 {
		cmd.Println("\n" + ui.Heading("Local addresses"))
	}
	local := p
	local.Tools = nil
	if live {
		cfg = publishedConfig(cmd.Context(), dir, cfg)
	}
	for _, link := range devLinks(local, cfg, nil) {
		cmd.Printf("  %-18s %s\n", link.Name, link.URL)
	}
	printTools(cmd, p, dir, live)
	return nil
}

func printTools(cmd *cobra.Command, p scaffold.Project, dir string, live bool) {
	if len(p.Tools) == 0 {
		return
	}
	values, _ := serviceconfig.ReadEnv(filepath.Join(dir, ".env"))
	for _, x := range scaffold.DeveloperTools {
		if !p.Tool(x.ID) {
			continue
		}
		port := toolPort(x.ID, values)
		if live && port == 0 {
			internal := scaffold.ToolPorts[x.ID]
			switch x.ID {
			case "adminer":
				internal = 8080
			case "redis-commander":
				internal = 8081
			case "prometheus":
				internal = 9090
			}
			proc := exec.CommandContext(cmd.Context(), "docker", "compose", "-f", "docker-compose.yml", "port", x.ID, strconv.Itoa(internal))
			proc.Dir = dir
			if out, err := proc.Output(); err == nil {
				_, raw, _ := net.SplitHostPort(strings.TrimSpace(string(out)))
				port, _ = strconv.Atoi(raw)
			}
		}
		if port > 0 && port <= 65535 {
			cmd.Printf("  %-18s http://localhost:%d/\n", x.Name, port)
		} else {
			cmd.Printf("  %-18s see hatch stack status for the assigned port\n", x.Name)
		}
	}
}

func toolPort(tool string, values map[string]string) int {
	id := strings.ToUpper(strings.ReplaceAll(tool, "-", "_"))
	if tool == "s3" {
		id = "S3_CONSOLE"
	}
	key := "HATCH_" + id + "_PORT"
	raw, ok := os.LookupEnv(key)
	if !ok {
		raw = values[key]
	}
	if raw == "" {
		return scaffold.ToolPorts[tool]
	}
	port, _ := strconv.Atoi(raw)
	return port
}

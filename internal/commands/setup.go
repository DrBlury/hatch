package commands

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func currentProject() (string, scaffold.Project, error) {
	dir, err := findProjectRoot()
	if err != nil {
		return "", scaffold.Project{}, err
	}
	p, err := scaffold.LoadProject(filepath.Join(dir, scaffold.Manifest))
	if err == nil {
		err = p.Validate()
	}
	return dir, p, err
}

// Cobra's StringSlice uses a CSV reader, which accepts just the first record
// of multiline input. These options are repeated comma lists, with no quoting
// or newlines inside a value. Avoid echoing rejected input in diagnostics.
func expandOptions(groups ...*[]string) error {
	for _, group := range groups {
		var values []string
		for _, raw := range *group {
			if strings.ContainsAny(raw, "\r\n") {
				return errors.New("use a single line per flag, or repeat the flag")
			}
			if raw == "" {
				continue
			}
			for part := range strings.SplitSeq(raw, ",") {
				values = append(values, strings.TrimSpace(part))
			}
		}
		*group = values
	}
	return nil
}

func runtimeFlags(cmd *cobra.Command, opts *scaffold.SetupOptions) {
	f := cmd.Flags()
	f.StringArrayVar(&opts.Ports, "port", nil, "Published port overrides, e.g. api=8300,db=5544,kv=6380")
	f.BoolVar(&opts.AutoPorts, "auto-ports", false, "Pick free local ports when defaults are busy")
	f.StringArrayVar(&opts.Settings, "set", nil, "Change runtime settings, e.g. level=debug,retries=3,nats-ack-wait=1m (hatch config lists active settings)")
	complete(cmd, "port", []string{"api=", "dashboard=", "metrics=", "broker=", "db=", "kv=", "smtp=", "mailpit=", "s3-api=", "s3=", "adminer=", "redis-commander=", "jaeger=", "otlp=", "prometheus=", "grafana="})
	complete(cmd, "set", []string{"log=", "level=", "cors=", "poison-queue=", "retries=", "sql-max-deliver=", "max-interruptions=", "retry-initial=", "retry-max=", "timeout=", "body-limit=", "interval=", "bind=", "metrics-bind=", "message-limit=", "nats-stream=", "nats-group=", "nats-ack-wait=", "nats-max-deliver=", "kafka-group=", "kafka-client=", "kafka-offset="})
}

func setupCmd() *cobra.Command {
	var interactive bool
	var opts scaffold.SetupOptions
	cmd := &cobra.Command{
		Use: "setup", Short: "Prepare a private .env or change local ports and settings", Args: cobra.NoArgs,
		Example: "  hatch setup -i\n  hatch setup\n  hatch setup --auto-ports --port api=8210 --set level=debug,timeout=20s",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			if err = expandOptions(&opts.Ports, &opts.Settings); err != nil {
				return err
			}
			if interactive {
				opts, err = configureInteractive(cmd, dir, p, opts.DryRun)
				if err != nil {
					return err
				}
			}
			if err = prepare(cmd, dir, p, opts, true); err != nil {
				return err
			}
			if !opts.DryRun {
				if len(opts.Rotate)+len(opts.Settings)+len(opts.Ports) > 0 || opts.AutoPorts {
					cmd.Println("hatch dev reloads .env automatically. Run hatch up again for containers.")
				}
				return showConfig(cmd, dir, p, false)
			}
			return nil
		},
	}
	runtimeFlags(cmd, &opts)
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Review and edit local settings in the terminal")
	for _, name := range []string{"port", "auto-ports", "set"} {
		cmd.MarkFlagsMutuallyExclusive("interactive", name)
	}
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Preview changed key names without updating .env")
	return cmd
}

func configureInteractive(cmd *cobra.Command, dir string, p scaffold.Project, dry bool) (scaffold.SetupOptions, error) {
	local, fresh, err := setupProject(dir, p)
	if err != nil {
		return scaffold.SetupOptions{}, err
	}
	options := terminalOptions(cmd, dry)
	options.Preview = func(req ui.Request) ([]string, error) {
		edit := req.Setup
		edit.DryRun = true
		plan, err := p.Configure(dir, edit)
		return plan.Changed, err
	}
	return ui.Setup(local, fresh, options)
}

func localControls(dir string, p scaffold.Project) scaffold.Project {
	if !p.SQLTransport() {
		return p
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return p.LocalSettings(nil)
	}
	defer func() { _ = root.Close() }()
	raw, err := readDiffFile(root, ".env.example")
	if err != nil {
		return p.LocalSettings(nil)
	}
	sample, err := serviceconfig.ParseEnv(".env.example", bytes.NewReader(raw))
	if err != nil {
		return p.LocalSettings(nil)
	}
	return p.LocalSettings(sample)
}

// Project the file's allowlisted, validated settings into the editor. Do not
// copy environment values into the recipe or read ambient shell overrides.
func setupProject(dir string, p scaffold.Project) (scaffold.Project, bool, error) {
	p = localControls(dir, p)
	name := filepath.Join(dir, ".env")
	info, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return p, true, nil
	}
	if err != nil {
		return p, false, err
	}
	if !info.Mode().IsRegular() {
		return p, false, errors.New("refusing non-regular file .env")
	}
	values, err := serviceconfig.ReadEnv(name)
	if err != nil {
		return p, false, err
	}
	p.Runtime.AutoPorts = false
	p.Runtime.Ports = map[string]int{}
	p.Runtime.Settings = map[string]string{}
	for _, b := range p.Bindings() {
		if value, ok := values[b.Key]; ok {
			port, err := strconv.Atoi(value)
			if err != nil {
				return p, false, fmt.Errorf("%s: invalid port", b.Key)
			}
			p.Runtime.Ports[b.ID] = port
		}
	}
	for _, s := range p.Options() {
		if v, ok := values[s.Key]; ok {
			p.Runtime.Settings[s.ID] = v
		}
	}
	return p, false, p.Validate()
}

func prepare(cmd *cobra.Command, dir string, p scaffold.Project, opts scaffold.SetupOptions, verbose bool) error {
	result, err := p.Configure(dir, opts)
	if err != nil {
		return fmt.Errorf("prepare .env: %w", err)
	}
	switch {
	case opts.DryRun:
		cmd.Println("Dry run   ·   .env will stay unchanged")
	case result.Created:
		cmd.Println("✓ Created private .env")
	case result.Permissions || len(result.Changed) > 0:
		cmd.Println("✓ Updated private .env")
	case verbose:
		cmd.Println("✓ Local settings already up to date")
	}
	if verbose && len(result.Changed) > 0 {
		cmd.Printf("  Keys   %s\n", strings.Join(result.Changed, ", "))
	}
	return nil
}

func profilesCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{Use: "profiles", Short: "Compare ready-to-run infrastructure choices", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if machine {
				return printJSON(cmd, scaffold.Profiles)
			}
			cmd.Println(ui.Heading("Infrastructure profiles"))
			for _, opt := range scaffold.Profiles {
				cmd.Printf("  %-10s %s\n", opt.ID, opt.Description)
			}
			cmd.Println("\n  hatch init shop --profile backend --up")
			cmd.Println("  hatch init shop --template catalog --profile local")
			return nil
		}}
	cmd.Flags().BoolVar(&machine, "json", false, "Print JSON")
	return cmd
}

func secretsCmd() *cobra.Command {
	var dry, machine bool
	cmd := &cobra.Command{Use: "secrets", Short: "Check managed secret names and rotate application keys", Args: cobra.NoArgs}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		dir, p, err := currentProject()
		if err != nil {
			return err
		}
		values, err := serviceconfig.ReadEnv(filepath.Join(dir, ".env"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		type entry struct {
			Name       string `json:"name"`
			Purpose    string `json:"purpose"`
			Configured bool   `json:"configured"`
			Rotatable  bool   `json:"rotatable"`
		}
		rows := []entry{}
		for _, s := range p.Secrets() {
			rows = append(rows, entry{s.Key, s.Purpose, values[s.Key] != "", s.Rotatable})
		}
		if machine {
			return printJSON(cmd, rows)
		}
		if len(rows) == 0 {
			cmd.Println("No managed credentials for this service.")
			return nil
		}
		cmd.Println(ui.Heading("Private .env   ·   values hidden"))
		for _, row := range rows {
			status := "missing"
			if row.Configured {
				status = "set"
			}
			cmd.Printf("  %-32s  %-8s  %s\n", row.Name, status, row.Purpose)
		}
		cmd.Println("Run hatch setup to fill missing keys. Keep .env with your local volume backups.")
		return nil
	}
	cmd.Flags().BoolVar(&machine, "json", false, "Print names and status only")
	list := &cobra.Command{Use: "list", Short: "List managed keys without their values", Args: cobra.NoArgs, RunE: cmd.RunE}
	list.Flags().BoolVar(&machine, "json", false, "Print names and status only")
	cmd.AddCommand(list)
	rotate := &cobra.Command{Use: "rotate <key> [key...]", Short: "Replace API or application secrets in .env", Args: cobra.MinimumNArgs(1),
		Example: "  hatch secrets rotate HATCH_API_TOKEN SESSION_KEY --dry-run",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			if err = prepare(cmd, dir, p, scaffold.SetupOptions{Rotate: args, DryRun: dry}, true); err != nil {
				return err
			}
			if !dry {
				cmd.Println("hatch dev reloads .env automatically. Run hatch up again for containers.")
			}
			return nil
		}}
	rotate.Flags().BoolVar(&dry, "dry-run", false, "Check requested names without updating .env")
	cmd.AddCommand(rotate)
	return cmd
}

func configCmd() *cobra.Command {
	var machine bool
	cmd := &cobra.Command{Use: "config", Short: "Show local ports, runtime settings and addresses without secrets", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			return showConfig(cmd, dir, p, machine)
		}}
	cmd.Flags().BoolVar(&machine, "json", false, "Print JSON")
	return cmd
}

func showConfig(cmd *cobra.Command, dir string, p scaffold.Project, machine bool) error {
	p = localControls(dir, p)
	path := filepath.Join(dir, ".env")
	cfg, err := effectiveConfig(path, false)
	if err != nil {
		return err
	}
	values, err := serviceconfig.ReadEnv(path)
	if err != nil {
		return err
	}
	ports := map[string]int{}
	for _, b := range p.Bindings() {
		n, e := strconv.Atoi(cfg.Value(b.Key, strconv.Itoa(p.Port(b.ID))))
		if e != nil || n < 0 || n > 65535 {
			return fmt.Errorf("%s: invalid port", b.Key)
		}
		ports[b.ID] = n
	}
	settings := map[string]string{}
	for _, s := range p.Options() {
		settings[s.ID] = cfg.Value(s.Key, s.Default)
	}
	auth := "none"
	if p.Bearer() {
		auth = "bearer"
	}
	links := devLinks(p, publishedConfig(cmd.Context(), dir, cfg), values)
	if machine {
		urls := map[string]string{}
		for _, link := range links {
			urls[link.Name] = link.URL
		}
		return printJSON(cmd, map[string]any{"name": p.ProjectName, "auth": auth, "operations": p.Operations(), "ports": ports, "settings": settings, "urls": urls, "services": p.Dependencies()})
	}
	cmd.Printf("\n%s   ·   %s   ·   auth %s   ·   operations %s\n", p.ProjectName, p.Template, auth, p.Operations())
	cmd.Println(ui.Heading("Local ports"))
	for _, b := range p.Bindings() {
		cmd.Printf("  %-18s %-6d   %s\n", b.ID, ports[b.ID], b.Key)
	}
	cmd.Println(ui.Heading("Runtime"))
	for _, s := range p.Options() {
		value := settings[s.ID]
		if value == "" {
			value = "off"
		}
		cmd.Printf("  %-18s %s\n", s.ID, value)
	}
	if detail := scaffold.SQLAttempts(settings["retries"], settings["sql-max-deliver"], settings["poison-queue"]); detail != "" {
		cmd.Println("  " + detail)
	}
	if len(links) > 0 {
		cmd.Println(ui.Heading("Local addresses"))
	}
	for _, link := range links {
		cmd.Printf("  %-18s %s\n", link.Name, link.URL)
	}
	return nil
}

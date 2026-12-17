package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func NewInitCmd() *cobra.Command {
	var starter, transport, module, database, kv string
	var from planSource
	var imported importOptions
	var subscription string
	var tools, secrets []string
	var auth, profile, scenario, operations, target, scaling string
	var opts scaffold.SetupOptions
	var up, deps, dev bool
	var interactive, dry, skip bool
	var features scaffold.Features
	var github githubOptions
	cmd := &cobra.Command{
		Use: "init [name]", Short: "Generate a standalone Go service",
		Example: "  hatch init\n  hatch init inventory --openapi inventory.yaml --operation findInventory\n  hatch init orders --target kubernetes\n  hatch init fulfill --template worker --target shared\n  hatch init warehouse --scenario inventory --profile backend --up\n  hatch init shop --profile backend --secret SESSION_KEY --up\n  hatch init billing --template pipeline --transport nats\n  hatch init orders --template orders --module example.com/shop/orders\n  hatch init staging --from ../shop/hatch.yaml --dry-run\n  hatch init staging --from shop.zip --sha256 \"$EXPECTED_SHA256\" --dry-run",
		Args:    cobra.MaximumNArgs(1),
	}
	f := cmd.Flags()
	f.StringVar(&target, "target", "", "Runtime target (local, shared, kubernetes). Shared and Kubernetes commit SQL writes and outputs together")
	f.StringVar(&scaling, "scaling", "", "Worker scaling for Kubernetes (fixed, queue, idle). Queue and idle require KEDA")
	complete(cmd, "target", scaffold.IDs(scaffold.Targets))
	complete(cmd, "scaling", scaffold.IDs(scaffold.ScalingModes))
	f.StringVar(&profile, "profile", "", "Infrastructure preset (local, backend, full). Defaults to the orders starter")
	f.StringVar(&scenario, "scenario", "", "Generate a complete case with a command journal ("+strings.Join(scaffold.ScenarioNames(), ", ")+")")
	complete(cmd, "scenario", scaffold.ScenarioNames())
	f.StringVar(&operations, "operations", "", "Dashboard access (off, read, replay). Replay needs SQLite or PostgreSQL transport")
	complete(cmd, "operations", []string{"off", "read", "replay"})
	f.StringVar(&auth, "auth", "", "Application API access (bearer, none)")
	f.StringArrayVar(&secrets, "secret", nil, "Generate private application keys by name, e.g. SESSION_KEY,WEBHOOK_SECRET")
	f.BoolVar(&dev, "dev", false, "Start dependencies and run the Go service with live rebuilds")
	f.BoolVar(&up, "up", false, "Build and start the full Docker Compose stack after creation")
	f.BoolVar(&deps, "deps", false, "Start only the local dependencies for native development")
	runtimeFlags(cmd, &opts)
	f.Lookup("auto-ports").Usage = "Find available ports on first setup (on for new projects, follows the recipe with --from)"
	complete(cmd, "profile", scaffold.IDs(scaffold.Profiles))
	complete(cmd, "auth", []string{"none", "bearer"})
	f.StringVar(&starter, "template", "worker", "Starter ("+strings.Join(scaffold.StarterNames(), ", ")+")")
	f.StringVar(&imported.file, "openapi", "", "Create an authenticated API from a local OpenAPI document or - for stdin")
	f.StringVar(&subscription, "subscription", "", "Name the first consumer on each --accept topic for --target shared or kubernetes. Use hatch add for more copies")
	imported.flags(cmd)
	from.flags(cmd, "Replay a saved hatch.yaml or the recipe in a verified .zip bundle")
	f.StringVarP(&transport, "transport", "t", "", "Event transport ("+strings.Join(serviceconfig.Transports, ", ")+")")
	f.StringVar(&database, "database", "", "Application storage ("+strings.Join(scaffold.IDs(scaffold.Databases), ", ")+")")
	f.StringVar(&kv, "kv", "", "Key-value store ("+strings.Join(scaffold.IDs(scaffold.KeyValues), ", ")+")")
	f.StringArrayVar(&tools, "tools", nil, "Local tools ("+strings.Join(scaffold.IDs(scaffold.DeveloperTools), ", ")+")")
	f.StringVar(&module, "module", "", "Go module path (defaults to a path derived from the project name)")
	f.BoolVarP(&interactive, "interactive", "i", false, "Open the wizard, also used when no name is supplied")
	f.BoolVar(&dry, "dry-run", false, "Render and list files without writing or downloading")
	f.BoolVar(&skip, "skip-tidy", false, "Leave dependency resolution for later")
	f.StringVar(&github.repo, "github", "", "Publish a new GitHub repository (owner/repo). Preview with --dry-run")
	github.visibilityFlag(cmd, "github-visibility")
	type option struct {
		flag, desc string
		field      func(*scaffold.Features) *bool
	}
	options := []option{
		{"with-kv-api", "Expose GET, PUT and DELETE on /kv/{key}", func(v *scaffold.Features) *bool { return &v.WithKVAPI }},
		{"with-api", "APIWeaver HTTP API", func(v *scaffold.Features) *bool { return &v.WithAPIWeaver }},
		{"with-probes", "Health, readiness, version, OpenAPI and AsyncAPI routes", func(v *scaffold.Features) *bool { return &v.WithInfraEndpoints }},
		{"with-examples", "Example message and receipt handlers", func(v *scaffold.Features) *bool { return &v.WithExamples }},
		{"with-workflows", "Enable PostgreSQL joins, cancellable timers and deadlines for shared or Kubernetes workers", func(v *scaffold.Features) *bool { return &v.WithWorkflows }},
		{"with-simulator", "Periodic two-stage event simulator", func(v *scaffold.Features) *bool { return &v.WithSimulator }},
		{"with-metrics", "Prometheus metrics", func(v *scaffold.Features) *bool { return &v.MetricsEnabled }},
		{"with-webui", "Live handler dashboard", func(v *scaffold.Features) *bool { return &v.WebUIEnabled }},
		{"with-database", "Optional MongoDB receipt and outgoing message store", func(v *scaffold.Features) *bool { return &v.WithDatabase }},
		{"with-otel", "OTLP traces, metrics and logs", func(v *scaffold.Features) *bool { return &v.WithOTEL }},
	}
	for _, o := range options {
		f.BoolVar(o.field(&features), o.flag, false, o.desc+" (defaults to template setting)")
	}
	complete(cmd, "transport", serviceconfig.Transports)
	complete(cmd, "template", scaffold.StarterNames())
	complete(cmd, "database", scaffold.IDs(scaffold.Databases))
	complete(cmd, "kv", scaffold.IDs(scaffold.KeyValues))
	complete(cmd, "tools", scaffold.IDs(scaffold.DeveloperTools))
	cmd.MarkFlagsMutuallyExclusive("profile", "from")
	cmd.MarkFlagsMutuallyExclusive("target", "profile")
	cmd.MarkFlagsMutuallyExclusive("up", "deps", "dev")
	cmd.MarkFlagsMutuallyExclusive("dev", "skip-tidy")
	cmd.MarkFlagsMutuallyExclusive("up", "skip-tidy")

	cmd.MarkFlagsMutuallyExclusive("from", "template", "scenario", "openapi")
	cmd.MarkFlagsMutuallyExclusive("database", "with-database")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if f.Changed("github") || f.Changed("github-visibility") {
			if err := github.validate(); err != nil {
				return err
			}
			if skip && !dry {
				return errors.New("publishing to GitHub requires go.sum for CI, omit --skip-tidy")
			}
		}
		if err := expandOptions(&tools, &secrets, &opts.Ports, &opts.Settings); err != nil {
			return err
		}
		if (profile != "" || target != "" && target != "local") && !f.Changed("template") {
			starter = "orders"
		}
		if f.Changed("subscription") && (!f.Changed("openapi") || !f.Changed("accept") || subscription == "") {
			return errors.New("use --subscription NAME with --openapi FILE and --accept ID=TOPIC for a shared or Kubernetes service")
		}
		if !f.Changed("openapi") && (f.Changed("operation") || f.Changed("reply") || f.Changed("accept")) {
			return errors.New("--operation, --reply and --accept require --openapi FILE")
		}
		p, err := scaffold.Preset(starter)
		if f.Changed("openapi") {
			if len(args) != 1 || interactive {
				return errors.New("provide a service name, for example hatch init inventory --openapi FILE")
			}
			p, err = imported.project(cmd, subscription)
		} else if f.Changed("scenario") {
			p, err = scaffold.ScenarioProject(scenario, profile)
		} else if from.path != "" {
			p, err = from.initProject(cmd)
		}
		if err != nil {
			return err
		}
		if profile != "" && scenario == "" {
			if err = p.ApplyProfile(profile); err != nil {
				return err
			}
		}
		if f.Changed("target") {
			auto := p.Runtime.AutoPorts
			if err = p.ApplyTarget(target); err != nil {
				return err
			}
			if from.path != "" {
				p.Runtime.AutoPorts = auto
			}
			if p.Distributed() && scenario != "" && !f.Changed("kv") {
				p.KV = ""
			}
		}
		if f.Changed("scaling") {
			p.Scaling = scaling
		}
		if f.Changed("auth") {
			p.Runtime.Auth = auth
		}
		// Choose free defaults for new services only. Omitting auto_ports
		// from a saved recipe has always meant to keep its fixed defaults.
		if f.Changed("auto-ports") {
			p.Runtime.AutoPorts = opts.AutoPorts
		} else if from.path == "" {
			p.Runtime.AutoPorts = true
		}
		if f.Changed("secret") {
			p.Runtime.Secrets = secrets
		}
		if err = p.Runtime.SetPorts(opts.Ports); err != nil {
			return err
		}
		if err = p.Runtime.SetOptions(opts.Settings); err != nil {
			return err
		}
		if len(args) > 0 {
			if p.Module == scaffold.DefaultModule(p.ProjectName) {
				p.Module = ""
			}
			p.ProjectName = args[0]
		}
		if f.Changed("module") {
			p.Module = module
		}
		if f.Changed("transport") {
			p.Transport = transport
		}
		if p.Transport == "jetstream" {
			p.Transport = "nats-jetstream"
		}
		for _, o := range options {
			if f.Changed(o.flag) {
				*o.field(&p.Features) = *o.field(&features)
			}
		}
		if f.Changed("operations") {
			if operations == "" {
				return errors.New("choose --operations off, read or replay")
			}
			p.Runtime.Operations = operations
			if operations != "off" && !f.Changed("with-webui") {
				p.WebUIEnabled = true
			}
		} else if f.Changed("with-webui") && !p.WebUIEnabled {
			p.Runtime.Operations = ""
		}
		if f.Changed("database") {
			if database == "" {
				return errors.New("choose --database memory to skip persistence")
			}
			p.SelectDatabase(database)
		}
		if f.Changed("with-database") {
			p.Database = ""
		}
		if f.Changed("kv") {
			p.KV = kv
		}
		if f.Changed("tools") {
			p.Tools = tools
		}
		if p.WithKVAPI && f.Changed("with-api") && !p.WithAPIWeaver {
			return errors.New("--with-kv-api requires the HTTP API")
		}
		if (p.Tool("grafana") || p.Tool("prometheus")) && f.Changed("with-metrics") && !p.MetricsEnabled {
			return errors.New("--tools prometheus requires --with-metrics")
		}
		if p.Tool("jaeger") && f.Changed("with-otel") && !p.WithOTEL {
			return errors.New("--tools jaeger requires --with-otel")
		}
		if p.Distributed() && !f.Changed("with-api") && (p.WithKVAPI || p.WithInfraEndpoints || p.Bearer()) {
			p.WithAPIWeaver = true
		}
		if p.Distributed() && p.WithAPIWeaver {
			if !f.Changed("auth") && p.Runtime.Auth == "" {
				p.Runtime.Auth = "bearer"
			}
			if !f.Changed("with-probes") {
				p.WithInfraEndpoints = true
			}
		}
		p.Resolve()
		if p.Bearer() && !f.Changed("with-api") {
			p.WithAPIWeaver = true
		}
		launch := ""
		if dev {
			launch = "dev"
		} else if up {
			launch = "up"
		} else if deps {
			launch = "deps"
		}
		if p.WithInfraEndpoints && !f.Changed("with-api") {
			p.WithAPIWeaver = true
		}
		if interactive || (!f.Changed("interactive") && p.ProjectName == "") {
			if !ui.Interactive() {
				return errors.New("interactive setup needs a terminal, or provide a name such as hatch init shop --template orders")
			}
			options := terminalOptions(cmd, dry)
			options.Operation, options.Quick = launch, profile != ""
			result, e := ui.Init(p, options)
			p, launch, err = result.Project, result.Operation, e
			if err != nil {
				return err
			}
		}
		if p.Module == "" {
			p.Module = scaffold.DefaultModule(p.ProjectName)
		}
		return createWithGitHub(cmd, p, dry, skip, launch, github)
	}
	return cmd
}

func createProject(cmd *cobra.Command, p scaffold.Project, dry, skip bool, launch string) error {
	return createWithGitHub(cmd, p, dry, skip, launch, githubOptions{})
}

func createWithGitHub(cmd *cobra.Command, p scaffold.Project, dry, skip bool, launch string, github githubOptions) error {
	if skip && (launch == "up" || launch == "dev") {
		return errors.New("starting a full stack requires go mod tidy, omit --skip-tidy")
	}

	files, err := p.Render()
	if err != nil {
		return err
	}
	var baseline scaffold.Files
	if github.repo != "" {
		baseline, err = p.SourceFiles(files)
		if err != nil {
			return err
		}
	}
	if dry || !ui.AutoLaunch() {
		kind := p.Template
		if p.Scenario != "" {
			kind = p.ScenarioInfo().Title
		}
		cmd.Printf("%s   /   %s   ·   %s\n", p.ProjectName, kind, p.Transport)
	}
	if p.Distributed() {
		cmd.Println("  " + p.DeploymentSummary())
		if len(p.SubscriptionQueues()) != 0 {
			cmd.Println("  Run hatch events to review independent deliveries. Declare all subscriptions before traffic.")
		}
		cmd.Println("  A single PostgreSQL transaction commits each handler's SQL and outgoing messages.")
		if p.Kubernetes() {
			cmd.Println("  deploy/README.md lists image, TLS and Secret requirements. No cluster is changed.")
			if p.WithAPIWeaver || len(p.ConsumerTopics()) > 0 {
				cmd.Println("  Try hatch cluster to review credentials and sizing. Use --budget N for a connection limit.")
			}
		}
	}
	if dry {
		if baseline != nil {
			cmd.Println("Local service   /   " + p.ProjectName)
		}
		for _, name := range files.Names() {
			cmd.Printf("  %s\n", name)
		}
		if !skip {
			cmd.Println("  go.sum (go mod tidy)")
		}
		if len(p.Secrets()) > 0 {
			cmd.Printf("  %d private .env keys will be generated at creation\n", len(p.Secrets()))
		}
		if launch == "dev" {
			cmd.Println("  hatch dev --deps")
		} else if launch != "" {
			cmd.Println("  hatch stack " + launch)
		}
		if baseline != nil {
			github.preview(cmd, baseline)
		}
		cmd.Println("Dry run complete. No files written.")
		return nil
	}
	if err = installProject(cmd.Context(), p.ProjectName, files, skip, terminalOptions(cmd, dry).NoMotion); err != nil {
		return err
	}
	fileCount := len(files)
	if !skip {
		fileCount++
	}
	cmd.Println(ui.Created(p, fileCount))
	if n := len(p.Secrets()); n > 0 {
		cmd.Printf("  %d random credentials saved in .env   ·   hatch secrets lists names only\n", n)
	}
	cmd.Println("  cd " + p.ProjectName)
	if baseline != nil {
		if err = github.publish(cmd, baseline, nil); err != nil {
			cmd.Printf("  Preview again from inside %s with hatch github %s --visibility %s\n", p.ProjectName, github.repo, github.visibility)
			return fmt.Errorf("created %s locally, but GitHub publishing failed: %w", p.ProjectName, err)
		}
	}
	if skip {
		cmd.Println("  go mod tidy")
	}
	if p.SampleMessage() == "" && len(p.Handlers) == 0 && !p.WithKVAPI {
		cmd.Println("  # Optional first handler")
		cmd.Println("  hatch add First --type json --consume events.in")
	}
	if launch == "" {
		if p.HasServices() {
			cmd.Println("  hatch dev --deps")
		} else {
			cmd.Println("  hatch dev")
		}
	} else if launch != "dev" {
		if err = runStack(cmd, p.ProjectName, p, launch, false); err != nil {
			return fmt.Errorf("created %s, but startup failed: %w\nRetry inside %s with hatch stack %s", p.ProjectName, err, p.ProjectName, launch)
		}
	}
	if launch == "deps" && p.HasServices() {
		cmd.Println("  hatch dev")
	}
	if sample := p.SampleMessage(); sample != "" {
		cmd.Println("\n" + ui.Heading("Try an isolated event"))
		cmd.Println("  " + sample)
	}
	if request := p.SampleRequest(); request != "" {
		heading := "Send a request in another terminal"
		if launch == "up" {
			heading = "Send a request"
		}
		cmd.Println("\n" + ui.Heading(heading))
		cmd.Println("  " + request)
		if p.Distributed() && strings.Contains(request, " --key ") {
			cmd.Println("  Repeat the same key and body to recover this result. Use a fresh key for a new write.")
		}
	}
	if p.Scenario == "" && !p.Submissions() && !p.WithKVAPI && len(p.Resources) == 0 && len(p.Endpoints) == 0 && p.WithAPIWeaver {
		cmd.Println("\n  Add a resource with hatch api add-resource Ticket --path /tickets --properties title:string:required")
	}
	if launch == "dev" {
		dir, err := filepath.Abs(p.ProjectName)
		if err != nil {
			return err
		}
		return developProject(cmd, dir, true, true, false)
	}
	if launch == "" {
		return printAddresses(cmd, p, p.ProjectName, false)
	}
	return nil
}

func installProject(ctx context.Context, name string, files scaffold.Files, skip, still bool) error {
	return installProjectAt(ctx, ".", name, files, skip, still)
}

func installProjectAt(ctx context.Context, parent, name string, files scaffold.Files, skip, still bool) error {
	if err := scaffold.ValidateName(name); err != nil {
		return err
	}
	dst := filepath.Join(parent, name)
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("%s already exists, choose another project name", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".hatch-"+name+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err = files.WriteNew(tmp); err != nil {
		return err
	}
	if !skip {
		spinner := ui.NewSpinner("Resolving Go dependencies")
		if !still {
			spinner.Start()
		}
		err = gomodule.Tidy(ctx, tmp)
		spinner.Stop()
		if err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Chmod(tmp, 0755); err != nil {
		return err
	}
	return os.Rename(filepath.Clean(tmp), dst)
}

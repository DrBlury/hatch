package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func NewInitCmd() *cobra.Command {
	var starter, transport, module, from string
	var interactive, dry, skip bool
	var features scaffold.Features
	cmd := &cobra.Command{
		Use: "init [name]", Short: "Generate a standalone Go service",
		Example: "  hatch init\n  hatch init billing --template pipeline --transport nats\n  hatch init orders --template orders --module example.com/shop/orders\n  hatch init staging --from ../shop/hatch.yaml --dry-run",
		Args:    cobra.MaximumNArgs(1),
	}
	f := cmd.Flags()
	f.StringVar(&starter, "template", "worker", "Starter ("+strings.Join(scaffold.StarterNames(), ", ")+")")
	f.StringVar(&from, "from", "", "Replay a saved hatch.yaml")
	f.StringVarP(&transport, "transport", "t", "", "Event transport ("+strings.Join(serviceconfig.Transports, ", ")+")")
	f.StringVar(&module, "module", "", "Go module path (defaults to the project name)")
	f.BoolVarP(&interactive, "interactive", "i", false, "Open the wizard, also used when no name is supplied")
	f.BoolVar(&dry, "dry-run", false, "Render and list files without writing or downloading")
	f.BoolVar(&skip, "skip-tidy", false, "Leave dependency resolution for later")
	type option struct {
		flag, desc string
		field      func(*scaffold.Features) *bool
	}
	options := []option{
		{"with-api", "APIWeaver HTTP API", func(v *scaffold.Features) *bool { return &v.WithAPIWeaver }},
		{"with-probes", "Health, readiness, version and OpenAPI routes", func(v *scaffold.Features) *bool { return &v.WithInfraEndpoints }},
		{"with-examples", "Example message and receipt handlers", func(v *scaffold.Features) *bool { return &v.WithExamples }},
		{"with-simulator", "Periodic two-stage event simulator", func(v *scaffold.Features) *bool { return &v.WithSimulator }},
		{"with-metrics", "Prometheus metrics", func(v *scaffold.Features) *bool { return &v.MetricsEnabled }},
		{"with-webui", "Live handler dashboard", func(v *scaffold.Features) *bool { return &v.WebUIEnabled }},
		{"with-database", "Optional MongoDB receipt and outgoing message store", func(v *scaffold.Features) *bool { return &v.WithDatabase }},
		{"with-otel", "OTLP traces, metrics and logs", func(v *scaffold.Features) *bool { return &v.WithOTEL }},
	}
	for _, o := range options {
		f.BoolVar(o.field(&features), o.flag, false, o.desc+" (defaults to template setting)")
	}
	cmd.MarkFlagsMutuallyExclusive("from", "template")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		p, err := scaffold.Preset(starter)
		if from != "" {
			p, err = scaffold.LoadProject(from)
		}
		if err != nil {
			return err
		}
		if len(args) > 0 {
			if p.Module == p.ProjectName {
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
		if p.WithInfraEndpoints && !f.Changed("with-api") {
			p.WithAPIWeaver = true
		}
		if interactive || (!f.Changed("interactive") && p.ProjectName == "") {
			if !ui.Interactive() {
				return errors.New("interactive setup needs a terminal, or provide a name such as hatch init shop --template orders")
			}
			p, err = ui.Init(p)
			if err != nil {
				return err
			}
		}
		if p.Module == "" {
			p.Module = p.ProjectName
		}
		return createProject(cmd, p, dry, skip)
	}
	return cmd
}

func createProject(cmd *cobra.Command, p scaffold.Project, dry, skip bool) error {
	files, err := p.Render()
	if err != nil {
		return err
	}
	cmd.Printf("%s   /   %s   ·   %s\n", p.ProjectName, p.Template, p.Transport)
	if dry {
		for _, name := range files.Names() {
			cmd.Printf("  %s\n", name)
		}
		if !skip {
			cmd.Println("  go.sum (go mod tidy)")
		}
		cmd.Println("Dry run complete. No files written.")
		return nil
	}
	if err = installProject(cmd.Context(), p.ProjectName, files, skip); err != nil {
		return err
	}
	cmd.Printf("Created %s\n\n  cd %s\n", p.Module, p.ProjectName)
	if skip {
		cmd.Println("  go mod tidy")
	}
	if sample := p.SampleMessage(); sample != "" {
		cmd.Println("  " + sample)
	} else if len(p.Handlers) == 0 {
		cmd.Println("  # Optional first handler")
		cmd.Println("  hatch add First --type json --consume events.in")
	}
	if p.Broker() {
		cmd.Println("  docker compose up -d --wait broker")
	}
	cmd.Println("  go run .")
	if request := p.SampleRequest(); request != "" {
		cmd.Println("\nIn another terminal")
		cmd.Println("  " + request)
	}
	if !p.Submissions() && len(p.Resources) == 0 && len(p.Endpoints) == 0 && p.WithAPIWeaver {
		cmd.Println("\n  Add a resource with hatch api add-resource Ticket --path /tickets --properties title:string:required")
	}
	if p.WebUIEnabled {
		cmd.Println("\n  Dashboard   http://localhost:8081/")
	}
	if p.MetricsEnabled {
		cmd.Println("  Metrics     http://localhost:9090/metrics")
	}
	if p.WithInfraEndpoints {
		cmd.Println("  OpenAPI     http://localhost:8080/info/openapi.html")
	}
	return nil
}

func installProject(ctx context.Context, name string, files scaffold.Files, skip bool) error {
	if err := scaffold.ValidateName(name); err != nil {
		return err
	}
	if _, err := os.Lstat(name); err == nil {
		return fmt.Errorf("%s already exists, choose another project name", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.MkdirTemp(".", ".hatch-"+name+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err = files.WriteNew(tmp); err != nil {
		return err
	}
	if !skip {
		spinner := ui.NewSpinner("Resolving Go dependencies")
		spinner.Start()
		tidy := exec.CommandContext(ctx, "go", "mod", "tidy")
		tidy.Dir = tmp
		tidy.Env = append(os.Environ(), "GOWORK=off")
		output, err := tidy.CombinedOutput()
		spinner.Stop()
		if err != nil {
			return fmt.Errorf("go mod tidy failed: %w\n%s", err, output)
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Chmod(tmp, 0755); err != nil {
		return err
	}
	return os.Rename(filepath.Clean(tmp), name)
}

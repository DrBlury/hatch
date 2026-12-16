package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/dev"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func devCmd() *cobra.Command {
	var plain, watch, deps bool
	cmd := &cobra.Command{
		Use: "dev", Short: "Run the service and rebuild when source files change", Args: cobra.NoArgs,
		Long: "Build and run the current project. A failed compilation keeps the previous service running. Use --deps to start brokers, databases and tools first. They stay running until hatch down. A go.work in this project enables local modules and watches APIWeaver and Protoflow edits. Set GOWORK=off to test pinned versions.",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := findProjectRoot()
			if err != nil {
				return err
			}
			return developProject(cmd, dir, deps, watch, plain)
		},
	}
	cmd.Flags().BoolVar(&deps, "deps", false, "Start and wait for Compose dependencies before building")
	cmd.Flags().BoolVar(&plain, "plain", false, "Stream plain logs, including when attached to a terminal")
	cmd.Flags().BoolVar(&watch, "watch", true, "Rebuild on source, contract and environment changes")
	return cmd
}

func developProject(cmd *cobra.Command, dir string, deps, watch, plain bool) error {
	p, err := scaffold.LoadProject(filepath.Join(dir, scaffold.Manifest))
	if err != nil {
		return err
	}
	if err = p.Validate(); err != nil {
		return err
	}
	if deps && p.HasServices() {
		if err = runStack(cmd, dir, p, "deps", false); err != nil {
			return err
		}
	} else if _, err = os.Stat(filepath.Join(dir, ".env")); os.IsNotExist(err) {
		if err = prepare(cmd, dir, p, scaffold.SetupOptions{}, false); err != nil {
			return err
		}
	}
	opts := dev.Options{Dir: dir, Watch: watch, Check: func() ([]dev.Link, error) {
		path := filepath.Join(dir, ".env")
		c, err := effectiveConfig(path, true)
		if err != nil {
			return nil, err
		}
		values, _ := serviceconfig.ReadEnv(path)
		return devLinks(p, c, values), nil
	}}
	if ui.AutoLaunch() && watch && !plain {
		info := []string{p.Template, p.Transport, p.DB()}
		if p.HasKV() {
			info = append(info, p.KV)
		}
		if p.HasServices() {
			if deps {
				info = append(info, "Dependencies running")
			} else {
				info = append(info, "Dependencies via hatch stack deps")
			}
		}
		return ui.Develop(cmd.Context(), opts, p.ProjectName, strings.Join(info, "  ·  "), terminalOptions(cmd, false).NoMotion)
	}
	return dev.Run(cmd.Context(), opts, func(e dev.Event) {
		if e.State != "" {
			cmd.PrintErrln("hatch  ·  " + e.State + "  ·  " + e.Line)
			return
		}
		if e.IsError {
			cmd.PrintErrln(e.Line)
		} else {
			cmd.Println(e.Line)
		}
	})
}

// Only expose local addresses in the console. Connection strings may contain
// secrets and must stay in the environment.
func devLinks(p scaffold.Project, c *serviceconfig.Config, values map[string]string) []dev.Link {
	var links []dev.Link
	add := func(name string, port int, path, bind string) {
		if port > 0 && port <= 65535 {
			address := scaffold.LoopbackAddress(bind, port)
			if bind == "" {
				address = fmt.Sprintf("localhost:%d", port)
			}
			links = append(links, dev.Link{Name: name, URL: "http://" + address + path})
		}
	}
	if c.Protoflow.WebUIEnabled {
		add("Dashboard", c.Protoflow.WebUIPort, "/", c.Protoflow.HTTPBindHost)
	}
	if p.WithInfraEndpoints {
		add("API explorer", c.ServerPort, "/info/openapi.html", c.Protoflow.HTTPBindHost)
		add("Event explorer", c.ServerPort, "/info/asyncapi.html", c.Protoflow.HTTPBindHost)
		add("Readiness", c.ServerPort, "/readyz", c.Protoflow.HTTPBindHost)
	} else if p.WithAPIWeaver {
		add("API base", c.ServerPort, "/", c.Protoflow.HTTPBindHost)
	}
	if c.Protoflow.MetricsEnabled {
		add("Metrics", c.Protoflow.MetricsPort, "/metrics", c.Protoflow.MetricsBindHost)
	}
	for _, tool := range scaffold.DeveloperTools {
		if p.Tool(tool.ID) {
			add(tool.Name, toolPort(tool.ID, values), "/", "")
		}
	}
	return links
}

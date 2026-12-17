package commands

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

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
		Long: "Build and run the current project. A failed compilation keeps the previous service running. Use --deps to start brokers, databases and tools first. They stay running until hatch down. A go.work in this project enables local modules and watches APIWeaver and Protoflow edits. Set GOWORK=off to test pinned versions. In an interactive console, press o to open the project's API explorer or t to review a local request when available. Enter sends it once. After a publication, press f to follow the request with dashboard read access.",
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
	if p.CGO() {
		if err := checkSQLiteBuild(cmd.Context(), dir); err != nil {
			return err
		}
	}
	if err = checkSavedPorts(cmd.Context(), dir, p, deps); err != nil {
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
	interactive := ui.AutoLaunch() && watch && !plain
	opts := dev.Options{Dir: dir, Watch: watch, Check: func() (dev.Launch, error) {
		// Both the route and the key can change during watch. Derive the
		// console from the same manifest that validates this build.
		project, err := scaffold.LoadProject(filepath.Join(dir, scaffold.Manifest))
		if err != nil {
			return dev.Launch{}, err
		}
		if err = project.Validate(); err != nil {
			return dev.Launch{}, err
		}
		path := filepath.Join(dir, ".env")
		c, err := serviceconfig.Load(path, project.Defaults(), true)
		if err != nil {
			return dev.Launch{}, err
		}
		values, _ := serviceconfig.ReadEnv(path)
		next := dev.Launch{Links: devLinks(project, c, values)}
		if interactive {
			if checkLocalOperation(cmd.Context(), dir, project.FirstRequest()) == nil {
				next.Example = devExample(project, c)
			}
			next.Explorer = devExplorer(cmd.Context(), dir, project, c, openLocalPage)
		}
		return next, nil
	}}
	if interactive {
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
			if e.State == "running" {
				for _, link := range e.Links {
					cmd.PrintErrln("  " + link.Name + "  " + link.URL)
				}
			}
			return
		}
		if e.IsError {
			cmd.PrintErrln(e.Line)
		} else {
			cmd.Println(e.Line)
		}
	})
}

var exampleID = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

func consoleReader(p scaffold.Project, c *serviceconfig.Config) *traceClient {
	pf := &c.Protoflow
	if p.Operations() == "off" || !p.WebUIEnabled || !pf.WebUIEnabled || pf.WebUIPort < 1 || pf.WebUIPort > 65535 || pf.WebUIPort == c.ServerPort {
		return nil
	}
	// Never fall back to the operator credential for this read-only view.
	reader := pf.OperationsReadToken
	if len(reader) < 32 || len(reader) > 256 || reader == pf.OperationsToken || reader == c.APIToken {
		return nil
	}
	client := &traceClient{client: dashboardHTTPClient(), address: scaffold.LoopbackAddress(pf.HTTPBindHost, pf.WebUIPort), token: reader}
	for _, s := range p.Secrets() {
		if v := c.Value(s.Key, ""); v != "" {
			client.private = append(client.private, v)
		}
	}
	return client
}

// dev runs a native process. Never discover a Compose port, use a proxy,
// follow a redirect, run a shell, or retry a mutation from the console.
func devExample(p scaffold.Project, c *serviceconfig.Config) *dev.Example {
	r := p.FirstRequest()
	if r.Method == "" || c.ServerPort < 1 || c.ServerPort > 65535 {
		return nil
	}
	if _, err := localPath(r.Path); err != nil {
		return nil
	}
	api := &localAPI{
		transactional: p.Distributed(), kv: p.WithKVAPI,
		address: scaffold.LoopbackAddress(c.Protoflow.HTTPBindHost, c.ServerPort),
		client:  http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}},
	}
	if p.Bearer() {
		if c.APIToken == "" {
			return nil
		}
		api.token = c.APIToken
	}
	sample := &dev.Example{
		Method: r.Method, Address: api.address, Path: r.Path, Body: r.Body,
		Send: func(ctx context.Context) dev.Outcome {
			var body io.Reader
			if r.Body != "" {
				body = strings.NewReader(r.Body)
			}
			reply, err := api.callWithHeaders(ctx, r.Method, r.Path, body, "", "", r.Headers)
			if err != nil {
				return dev.Outcome{}
			}
			result := dev.Outcome{Code: reply.code}
			if id, err := api.writeID(reply); err == nil && exampleID.MatchString(id) {
				result.RequestID = id
				if events := reply.header.Values("Hatch-Event"); len(events) == 1 && events[0] == "published" && reply.code >= 200 && reply.code < 300 {
					result.Published = true
				}
			}
			return result
		},
	}
	if reader := consoleReader(p, c); reader != nil {
		sample.Read = reader.Timeline
		sample.Dashboard = reader.address
	}
	return sample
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

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

type liveCheck struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Path    string `json:"path,omitempty"`
	OK      bool   `json:"ok"`
	Result  string `json:"result"`
}

// Only probe local published ports. Never request a configured external URL,
// send credentials, use a proxy or follow a redirect.
func localAddress(bind string, port int) string {
	host := "127.0.0.1"
	if strings.Contains(bind, ":") {
		host = "::1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// Native listeners may use IPv6. The generated Compose service publishes
// to IPv4 loopback even for those projects. Only prefer that address when
// this project's service is running, never retry a request at another host.
func publishedConfig(ctx context.Context, dir string, c *serviceconfig.Config) *serviceconfig.Config {
	if !strings.Contains(c.Protoflow.HTTPBindHost, ":") && !strings.Contains(c.Protoflow.MetricsBindHost, ":") {
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", "docker-compose.yml", "ps", "-q", "--status", "running", "service")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		return c
	}
	local := *c
	local.Protoflow.HTTPBindHost = "127.0.0.1"
	local.Protoflow.MetricsBindHost = "127.0.0.1"
	return &local
}

func localChecks(p scaffold.Project, c *serviceconfig.Config) ([]liveCheck, error) {
	var checks []liveCheck
	for _, b := range p.Bindings() {
		port, err := strconv.Atoi(c.Value(b.Key, strconv.Itoa(p.Port(b.ID))))
		if err != nil || port < 0 || port > 65535 {
			return nil, fmt.Errorf("%s: invalid port", b.Key)
		}
		if port == 0 {
			continue
		}
		path, bind := "", ""
		switch b.ID {
		case "api":
			bind = c.Protoflow.HTTPBindHost
			if p.WithInfraEndpoints {
				path = "/readyz"
			}
		case "dashboard":
			if !c.Protoflow.WebUIEnabled {
				continue
			}
			bind, path = c.Protoflow.HTTPBindHost, "/api/handlers"
		case "metrics":
			if !c.Protoflow.MetricsEnabled {
				continue
			}
			bind, path = c.Protoflow.MetricsBindHost, "/metrics"
		case "db":
			if p.DB() == "optional" && c.MongoURL == "" {
				continue
			}
		case "grafana":
			path = "/api/health"
		case "prometheus":
			path = "/-/ready"
		case "s3-api":
			path = "/minio/health/live"
		case "mailpit":
			path = "/livez"
		}
		checks = append(checks, liveCheck{Name: b.ID, Address: localAddress(bind, port), Path: path})
	}
	return checks, nil
}

func (c *liveCheck) probe(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	c.OK, c.Result = false, "unreachable"
	if c.Path == "" {
		conn, err := new(net.Dialer).DialContext(ctx, "tcp", c.Address)
		if err == nil {
			_ = conn.Close()
			c.OK, c.Result = true, "TCP open"
		}
		return
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+c.Address+c.Path, nil)
	if err != nil {
		return
	}
	res, err := client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = res.Body.Close() }()
	c.Result = fmt.Sprintf("HTTP %d", res.StatusCode)
	if res.StatusCode != http.StatusOK {
		return
	}
	if c.Path == "/readyz" {
		var reply struct {
			Status string `json:"status"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&reply) != nil || reply.Status != "ready" {
			c.Result = "unexpected readiness response"
			return
		}
		c.Result = "ready"
	}
	c.OK = true
}

func probeLocal(ctx context.Context, checks []liveCheck, wait time.Duration) error {
	if wait > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	for {
		var wg sync.WaitGroup
		for i := range checks {
			wg.Go(func() { checks[i].probe(ctx) })
		}
		wg.Wait()
		failed := 0
		for _, c := range checks {
			if !c.OK {
				failed++
			}
		}
		if failed == 0 {
			return nil
		}
		if wait == 0 || ctx.Err() != nil {
			return fmt.Errorf("%d of %d local checks failed, see hatch stack logs or hatch dev", failed, len(checks))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for local services: %w", ctx.Err())
		case <-time.After(400 * time.Millisecond):
		}
	}
}

func showLive(cmd *cobra.Command, dir string, p scaffold.Project, c *serviceconfig.Config, wait time.Duration, machine bool) error {
	checks, err := localChecks(p, publishedConfig(cmd.Context(), dir, c))
	if err != nil {
		return err
	}
	if checks == nil {
		checks = []liveCheck{}
	}
	spin := ui.NewSpinner("Checking local services")
	if ui.AutoLaunch() && !machine && !terminalOptions(cmd, false).NoMotion {
		spin.Start()
	}
	err = probeLocal(cmd.Context(), checks, wait)
	spin.Stop()
	if machine {
		return errors.Join(err, printJSON(cmd, checks))
	}
	if len(checks) == 0 {
		cmd.Println("No configured local listeners. Use hatch stack status for container health.")
		return nil
	}
	cmd.Println(ui.Heading("Local services"))
	for _, check := range checks {
		glyph := "✓"
		if !check.OK {
			glyph = "×"
		}
		cmd.Printf("  %s  %-18s %-31s %s\n", glyph, check.Name, check.Address+check.Path, check.Result)
	}
	return err
}

func statusCmd() *cobra.Command {
	var machine bool
	var wait time.Duration
	cmd := &cobra.Command{
		Use: "status", Short: "Check local HTTP readiness and published dependency ports", Args: cobra.NoArgs,
		Example: "  hatch status\n  hatch status --wait 30s --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if wait < 0 {
				return errors.New("--wait must not be negative")
			}
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			c, err := effectiveConfig(filepath.Join(dir, ".env"), false)
			if err != nil {
				return err
			}
			return showLive(cmd, dir, p, c, wait, machine)
		},
	}
	cmd.Flags().DurationVar(&wait, "wait", 0, "Wait up to this long for local services")
	cmd.Flags().BoolVar(&machine, "json", false, "Print checks as JSON")
	return cmd
}

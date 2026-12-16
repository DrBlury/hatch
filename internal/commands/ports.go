package commands

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

// Port choices are local client settings. Help the caller move an existing
// installation explicitly. Never stop containers or rewrite a busy project.
func busyPort(what, retry string) string {
	return what + " is already in use. If this service is already running, use hatch status.\n" +
		"To run it alongside another service, stop only this project's dev console and run these commands from its folder.\n" +
		"  hatch down\n  hatch setup --auto-ports\n  " + retry + "\n" +
		"Check the new addresses with hatch config. You can also use Find available ports in hatch studio."
}

// Restrict the hint to Docker's own publish errors. A service can report an
// address conflict inside its container, which host remapping cannot fix.
var publishedPort = regexp.MustCompile(`(?i)(?:bind for |failed to bind host port(?: for)? |listen tcp[46]? )(?:\[[a-f0-9:]+\]|[0-9.]*):([0-9]{1,5})\b`)

func composePortHint(op, out string) string {
	if op != "up" && op != "deps" {
		return ""
	}
	for line := range strings.SplitSeq(out, "\n") {
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "port is already allocated") && !strings.Contains(lower, "address already in use") && !strings.Contains(lower, "only one usage of each socket address") {
			continue
		}
		if !strings.Contains(lower, "bind for ") && !strings.Contains(lower, "failed to bind host port") && !strings.Contains(lower, "ports are not available") {
			continue
		}
		match := publishedPort.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		port, err := strconv.Atoi(match[1])
		if err != nil || port == 0 || port > 65535 {
			continue
		}
		return busyPort("Docker port "+strconv.Itoa(port), "hatch stack "+op)
	}
	return ""
}

// Check only saved, active loopback listeners before an initial native launch.
// A rebuild has to keep the current service alive until the new build succeeds.
// The launcher still checks the address again before offering a request.
func checkSavedPorts(ctx context.Context, dir string, p scaffold.Project, deps bool) error {
	path := filepath.Join(dir, ".env")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	c, err := serviceconfig.Load(path, p.Defaults(), true)
	if err != nil {
		return nil
	} // normal setup and build paths report config errors
	pf := c.Protoflow
	for _, b := range []struct {
		name, key, host string
		port            int
		enabled         bool
	}{
		{"API", "APP_SERVER_PORT", pf.HTTPBindHost, c.ServerPort, p.WithAPIWeaver},
		{"Dashboard", "WEBUI_PORT", pf.HTTPBindHost, pf.WebUIPort, pf.WebUIEnabled},
		{"Metrics", "METRICS_PORT", pf.MetricsBindHost, pf.MetricsPort, pf.MetricsEnabled},
	} {
		if !b.enabled || b.port <= 0 {
			continue
		}
		switch b.host {
		case "", "0.0.0.0", "127.0.0.1", "::", "::1":
		default:
			continue
		}
		var lc net.ListenConfig
		l, e := lc.Listen(ctx, "tcp", scaffold.LoopbackAddress(b.host, b.port))
		if e == nil {
			_ = l.Close()
			continue
		}
		if !scaffold.AddressBusy(e) {
			continue
		}
		label := fmt.Sprintf("%s port %d", b.name, b.port)
		if _, ok := os.LookupEnv(b.key); ok {
			return fmt.Errorf("%s is already in use. Your shell sets %s, which takes precedence over .env. Change or unset it and try again", label, b.key)
		}
		if !p.HasServices() {
			return fmt.Errorf("%s is already in use. If this service is already running, use hatch status. Otherwise run hatch setup --auto-ports in this folder, then hatch dev", label)
		}
		retry := "hatch dev"
		if deps {
			retry += " --deps"
		}
		return errors.New(busyPort(label, retry))
	}
	return nil
}

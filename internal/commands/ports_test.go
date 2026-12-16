package commands

import (
	"bytes"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestDockerPortGuidance(t *testing.T) {
	for _, tc := range []struct{ op, output, port string }{
		{"deps", "Error response from daemon: Bind for 127.0.0.1:5432 failed: port is already allocated", "5432"},
		{"up", "port binding failed: failed to bind host port 0.0.0.0:8080/tcp: address already in use", "8080"},
		{"up", "failed to bind host port for [::1]:11211: address already in use", "11211"},
		{"deps", "other output\nPorts are not available: exposing port TCP 127.0.0.1:4455: listen tcp4 127.0.0.1:4455: bind: Only one usage of each socket address is normally permitted. IGNORE-ME", "4455"},
		{"up", "Ports are not available: listen tcp :7000: bind: address already in use", "7000"},
		{"logs", "Bind for 127.0.0.1:5432 failed: port is already allocated", ""},
		{"up", "service: listen tcp :8080: bind: address already in use", ""},
		{"deps", "Bind for 127.0.0.1:8080 failed: permission denied", ""},
		{"up", "Bind for 127.0.0.1:65536 failed: port is already allocated", ""},
		{"up", "Bind for 127.0.0.1:0 failed: port is already allocated", ""},
		{"up", "Bind for 127.0.0.1:981010 failed: port is already allocated", ""},
		{"deps", "Bind for 127.0.0.1:8888\ncontainer logs: port is already allocated", ""},
	} {
		hint := composePortHint(tc.op, tc.output)
		if tc.port == "" {
			if hint != "" {
				t.Fatalf("unrelated error received port guidance for %s", tc.output)
			}
			continue
		}
		for _, want := range []string{"Docker port " + tc.port + " is already in use", "hatch down\n  hatch setup --auto-ports\n  hatch stack " + tc.op, "hatch config"} {
			if !strings.Contains(hint, want) || strings.Contains(hint, "IGNORE-ME") {
				t.Errorf("wrong recovery for %s", tc.output)
			}
		}
	}
}

func TestNewServicesChooseFreePorts(t *testing.T) {
	t.Chdir(t.TempDir())
	// One fixed port displaces a default without needing to bind a global
	// test port. Only the local environment may record the replacement.
	runCLI(t, "init", "beside", "--template", "catalog", "--port", "dashboard=8080", "--skip-tidy")
	data, err := serviceconfig.ReadEnv("beside/.env")
	if err != nil || data["WEBUI_PORT"] != "8080" || data["APP_SERVER_PORT"] == "8080" || data["APP_SERVER_PORT"] == "" {
		t.Fatal("expected a free API port and a fixed dashboard port")
	}
	project, err := scaffold.LoadProject("beside/hatch.yaml")
	if err != nil || !project.Runtime.AutoPorts || len(project.Runtime.Ports) != 1 || project.Runtime.Ports["dashboard"] != 8080 {
		t.Fatal("local port leaked into the recipe")
	}
	runCLI(t, "init", "fixed", "--template", "api", "--auto-ports=false", "--skip-tidy")
	runCLI(t, "init", "same", "--from", "fixed/hatch.yaml", "--skip-tidy")
	for _, dir := range []string{"fixed", "same"} {
		p, err := scaffold.LoadProject(dir + "/hatch.yaml")
		if err != nil || p.Runtime.AutoPorts {
			t.Fatal("disabled allocation was not preserved")
		}
	}
}

func TestDevBusyPort(t *testing.T) {
	t.Chdir(t.TempDir())
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	runCLI(t, "init", "busy", "--template", "api", "--skip-tidy", "--port", "api="+port)
	t.Chdir("busy")
	before, err := os.ReadFile(".env")
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		_, e := execute(t, "dev", "--plain", "--watch=false")
		if e == nil || !strings.Contains(e.Error(), "API port "+port+" is already in use") || !strings.Contains(e.Error(), want) {
			t.Fatalf("unexpected advice: %v", e)
		}
		if after, e := os.ReadFile(".env"); e != nil || !bytes.Equal(before, after) {
			t.Fatal("preflight modified the environment")
		}
	}
	check("hatch setup --auto-ports")
	t.Run("shell override", func(t *testing.T) {
		t.Setenv("APP_SERVER_PORT", port)
		check("Your shell sets APP_SERVER_PORT")
	})
	runCLI(t, "setup", "--auto-ports")
	after, e := serviceconfig.ReadEnv(".env")
	if e != nil || after["APP_SERVER_PORT"] == "" || after["APP_SERVER_PORT"] == port {
		t.Fatal("setup failed to move the API to a free port")
	}
	runCLI(t, "config")
}

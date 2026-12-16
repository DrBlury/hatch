package commands

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestReservedModuleInCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "log", "--template", "minimal", "--skip-tidy")
	runCLI(t, "init", "time", "--from", "log/hatch.yaml", "--skip-tidy")
	runCLI(t, "init", "vendor", "--from", "time/hatch.yaml", "--module", "example.org/billing", "--skip-tidy")
	for name, module := range map[string]string{"log": "example.com/log-service", "time": "example.com/time-service", "vendor": "example.org/billing"} {
		src, err := os.ReadFile(name + "/go.mod")
		if err != nil || !strings.HasPrefix(string(src), "module "+module+"\n") {
			t.Fatal("unexpected module for", name, err)
		}
	}
}

func TestAddRefreshesGeneratedGuide(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir()) // Even the GitHub preview stays offline.
	runCLI(t, "init", "flow", "--template", "minimal", "--with-api", "--with-probes", "--skip-tidy")
	t.Chdir("flow")
	// A later resource must still mount before this endpoint on replay.
	runCLI(t, "api", "add-endpoint", "Checkout", "--method", "post", "--path", "/orders", "--request-body", "--publish", "orders.web")
	read := func() string {
		t.Helper()
		data, err := os.ReadFile("README.md")
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "Route", "-t", "json", "-c", "orders.web,orders.shop", "-p", "stock.reserve,audit.orders"}, "hatch try orders.web"},
		{[]string{"api", "add-resource", "Ticket", "--path", "/tickets", "--properties", "title:string:required", "--publish", "tickets.changed"}, "hatch request /tickets"},
	} {
		before := read()
		dry := runCLI(t, append(step.args, "--dry-run")...)
		if !strings.Contains(dry, "README.md") || read() != before {
			t.Fatal("the preview must include the guide without writing it")
		}
		out := runCLI(t, step.args...)
		if !strings.Contains(out, "README.md") || !strings.Contains(read(), step.want) {
			t.Fatalf("guide did not pick up %q", step.want)
		}
		if report := readDiff(t); len(report.Changed)+len(report.Missing)+len(report.Skipped) != 0 {
			t.Fatalf("Hatch generated drift: %+v", report)
		}
		runCLI(t, "github", "acme/flow")
	}
	if out := runCLI(t, "add", "Observe", "-t", "json", "-c", "stock.reserve,audit.orders"); strings.Contains(out, "README.md") {
		t.Fatal("an unchanged example should not trigger a rewrite")
	}
	runCLI(t, "github", "acme/flow")
}

func TestPublisherUpdatesOnlyGeneratedDashboardGuide(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Chdir(t.TempDir())
		t.Setenv("PATH", t.TempDir())
		runCLI(t, "init", "flow", "--template", "minimal", "--with-api", "--with-probes", "--skip-tidy")
		t.Chdir("flow")
		const file = "internal/events/events_setup.go"
		read := func() string {
			t.Helper()
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			return string(src)
		}
		src := strings.ReplaceAll(strings.ReplaceAll(read(), "\r\n", "\n"), "\n", "\r\n")
		if custom {
			src += "// Custom tracing\r\n"
		}
		diffWrite(t, file, src)
		args := []string{"api", "add-endpoint", "Receive", "--method", "post", "--publish", "events.in"}
		out := runCLI(t, append(args, "--dry-run")...)
		if strings.Contains(out, file) == custom || read() != src {
			t.Fatal("wrong dashboard preview")
		}
		runCLI(t, args...)
		now := read()
		if custom {
			if now != src {
				t.Fatal("modified user-owned code")
			}
			continue
		}
		if !strings.Contains(now, "open the API explorer") || strings.Contains(strings.ReplaceAll(now, "\r\n", ""), "\n") {
			t.Fatal("dashboard instructions or line endings are wrong")
		}
		runCLI(t, "github", "acme/flow")
	}
}

func TestAddResourcePreservesCustomRoutes(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	runCLI(t, "init", "work", "--template", "minimal", "--with-api", "--skip-tidy")
	t.Chdir("work")
	runCLI(t, "api", "add-endpoint", "Status", "--path", "/status")
	const routes = "internal/server/handler/apihandler/api.go"
	before, err := os.ReadFile(routes)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "// Keep my custom middleware."
	diffWrite(t, routes, strings.Replace(string(before), "return mux", marker+"\n\treturn mux", 1))
	runCLI(t, "api", "add-resource", "Ticket", "--properties", "title:string:required")
	after, err := os.ReadFile(routes)
	if err != nil || !strings.Contains(string(after), marker) || !strings.Contains(string(after), "h.mountTicket(mux)") {
		t.Fatal("expected to keep both the handwritten changes and the new resource registration")
	}
	if _, err := execute(t, "github", "acme/work"); !errors.Is(err, errGitHubDrift) {
		t.Fatal("preview silently accepted a customized router")
	}
}

func TestAddPreservesLocalGuide(t *testing.T) {
	for _, mode := range []string{"custom", "missing", "linked", "crlf"} {
		t.Run(mode, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("PATH", t.TempDir())
			runCLI(t, "init", "flow", "--template", "minimal", "--skip-tidy")
			t.Chdir("flow")
			const name = "README.md"
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			guide := strings.ReplaceAll(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n", "\r\n")
			switch mode {
			case "custom":
				guide += "Our local guide\r\n"
				diffWrite(t, name, guide)
			case "missing", "linked":
				if err = os.Remove(name); err != nil {
					t.Fatal(err)
				}
				if mode == "linked" {
					diffWrite(t, "../original.md", guide)
					if err = os.Symlink("../original.md", name); err != nil {
						t.Skip(err)
					}
				}
			case "crlf":
				diffWrite(t, name, guide)
			}
			out := runCLI(t, "add", "Greet", "-t", "json", "-c", "events.in")
			now, err := os.ReadFile(name)
			if mode == "crlf" {
				if err != nil || !strings.Contains(string(now), "hatch try events.in") || strings.Contains(strings.ReplaceAll(string(now), "\r\n", ""), "\n") {
					t.Fatal("generated CRLF guide lost its example or line endings")
				}
				runCLI(t, "github", "acme/flow")
				return
			}
			if strings.Contains(out, name) {
				t.Fatal("included a local guide in the edit")
			}
			if mode == "missing" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("recreated a deleted guide")
				}
			} else if err != nil || string(now) != guide {
				t.Fatal("changed the local guide")
			}
			if _, err := execute(t, "github", "acme/flow"); !errors.Is(err, errGitHubDrift) {
				t.Fatal("the GitHub preview must still detect manual drift")
			}
		})
	}
}

package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestClusterInputs(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	runCLI(t, "init", "commerce", "--target", "k8s", "--operations", "replay", "--secret", "SESSION_KEY", "--skip-tidy")
	t.Chdir(filepath.Join(base, "commerce"))
	t.Setenv("HATCH_API_TOKEN", strings.Repeat("x", 40))
	t.Setenv("DATABASE_URL", "postgres://user:leak-me@wrong/test?sslmode=disable")
	file := filepath.Join(base, "commerce.env")
	verifyError := func(args ...string) {
		t.Helper()
		out, err := execute(t, append([]string{"cluster"}, args...)...)
		if err == nil || strings.Contains(out+err.Error(), "leak-me") {
			t.Fatalf("expected a safe failure: %s %v", out, err)
		}
	}
	verifyError("--init", "local.env")
	verifyError("--yaml")
	verifyError("--yaml", "--json", "--budget", "35")
	verifyError("--yaml", "--budget", "29")
	verifyError("--budget", "0")
	_, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{30, 35, 48, 56, 96} {
		snippet := runCLI(t, "cluster", "--budget", fmt.Sprint(n), "--yaml")
		if strings.Contains(snippet, "leak-me") {
			t.Fatal("secret in sizing output")
		}
		values := filepath.Join(base, "sizing.yaml")
		if err = os.WriteFile(values, []byte(snippet), 0600); err != nil {
			t.Fatal(err)
		}
		v, err := loadRollout(p, values)
		if err != nil || v.required(p) != p.SizeConnections(n).Required {
			t.Fatalf("cannot apply sizing %d %q: %v", n, snippet, err)
		}
	}
	verifyError("--budget", "-3")
	verifyError("--budget", "41", "--init", file)
	verifyError("--budget", "64", "--for", "scaler")
	var estimate scaffold.ConnectionBudget
	if err := json.Unmarshal([]byte(runCLI(t, "cluster", "--budget", "48", "--json")), &estimate); err != nil || !estimate.Fits || estimate.HelmSet != "worker.replicas=2" || estimate.Required != 48 {
		t.Fatal(err, estimate)
	}
	if out := runCLI(t, "cluster", "--budget", "29"); !strings.Contains(out, "at least 30") || strings.Contains(out, "--set") {
		t.Fatal(out)
	}
	if out := runCLI(t, "cluster", "--budget", "35"); !strings.Contains(out, "--set connections.application=2,connections.queue=3") || strings.Contains(out, "leak-me") {
		t.Fatal(out)
	}
	if _, err := os.Stat("local.env"); !os.IsNotExist(err) {
		t.Fatal("wrote a secret in the repository")
	}
	if os.Symlink(filepath.Join(base, "commerce"), filepath.Join(base, "link")) == nil {
		verifyError("--init", filepath.Join(base, "link", "nested.env"))
	}
	if summary := runCLI(t, "cluster"); !strings.Contains(summary, "2 API · 3 workers · up to 40") || !strings.Contains(summary, "Reserve 16 more") {
		t.Fatal(summary)
	}
	result := runCLI(t, "cluster", "--init", file, "--json")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("unprotected secret file")
	}
	verifyError("--init", file)
	verifyError("--check", file)
	verifyError("--check", file, "--init", file)
	keys, err := serviceconfig.ReadEnv(file)
	if err != nil || len(keys) != 5 || keys["DATABASE_URL"] != "" {
		t.Fatal("unexpected service secret")
	}
	seen := map[string]bool{}
	for _, name := range []string{"HATCH_API_TOKEN", "PROTOFLOW_OPERATIONS_TOKEN", "PROTOFLOW_OPERATIONS_READ_TOKEN", "SESSION_KEY"} {
		v := keys[name]
		if len(v) != 64 || v == os.Getenv("HATCH_API_TOKEN") || seen[v] || strings.Contains(result, v) {
			t.Fatal("missing, reused or leaked credential", name)
		}
		seen[v] = true
	}
	initial, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	good := bytes.Replace(initial, []byte("DATABASE_URL=\n"), []byte("DATABASE_URL=postgres://app:leak-me@db.example.org/test?sslmode=verify-full\n"), 1)
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(good)
	checked := runCLI(t, "k8s", "--check", file)
	if !strings.Contains(checked, "passed offline") || strings.Contains(checked, "leak-me") {
		t.Fatal("invalid summary")
	}
	for v := range seen {
		if strings.Contains(checked, v) {
			t.Fatal("leaked credential")
		}
	}
	for _, bad := range [][]byte{
		bytes.Replace(good, []byte("verify-full"), []byte("disable"), 1),
		bytes.Replace(good, []byte(keys["HATCH_API_TOKEN"]), []byte(keys["PROTOFLOW_OPERATIONS_TOKEN"]), 1),
		bytes.Replace(good, []byte("DATABASE_URL="), []byte("DATABASE_URL=\""), 1),
		bytes.Replace(good, []byte("DATABASE_URL="), []byte("export DATABASE_URL="), 1),
		append(bytes.Clone(good), []byte("DATABASE_URL=leak-me\n")...),
		append(bytes.Clone(good), []byte("surprise=leak-me\n")...),
		append(bytes.Clone(good), []byte("leak-me")...),
	} {
		write(bad)
		verifyError("--check", file)
	}
	write([]byte("KEDA_DATABASE_URL=postgres://app:leak-me@db.example.org/test?sslmode=verify-full\n"))
	runCLI(t, "cluster", "--for", "scaler", "--check", file)
	verifyError("--check", file)
	write([]byte("KEDA_DATABASE_URL=postgres://app:leak-me@db.example.org/test?sslmode=disable\n"))
	verifyError("--for", "scaler", "--check", file)
	write([]byte("HATCH_DELIVERY_URL=https://partner.example/v1\nHATCH_DELIVERY_TOKEN=leak-me\n"))
	runCLI(t, "cluster", "--for", "recipient", "--check", file)
	write([]byte("HATCH_DELIVERY_URL=http://partner.example/v1\nHATCH_DELIVERY_TOKEN=leak-me\n"))
	verifyError("--for", "recipient", "--check", file)
	for _, token := range []string{"leak-me invalid", "leak-me\x7f", "leak-me\x14", "leak-me\t", "Bearer leak-me"} {
		write([]byte("HATCH_DELIVERY_URL=https://partner.example/v1\nHATCH_DELIVERY_TOKEN=" + token + "\n"))
		verifyError("--for", "recipient", "--check", file)
	}
	for _, url := range []string{"https://partner.example?", "https://user:leak-me@partner.example", "https://partner.example:70000", "https://partner.example/#"} {
		write([]byte("HATCH_DELIVERY_URL=" + url + "\nHATCH_DELIVERY_TOKEN=leak-me\n"))
		verifyError("--for", "recipient", "--check", file)
	}
	verifyError("--for", "other")
}

func TestDeploymentRecipeConversions(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	runCLI(t, "init", "kiosk", "--from", "example:storefront", "--target", "kubernetes", "--skip-tidy")
	read := func(name string) scaffold.Project {
		t.Helper()
		p, err := scaffold.LoadProject(filepath.Join(name, "hatch.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if err = p.Validate(); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := read("kiosk")
	if !p.Kubernetes() || p.Setting("timeout") != "15s" || p.Port("api") != 8210 || strings.Contains(fmt.Sprint(p.Runtime.Settings), "nats-") {
		t.Fatal("did not preserve compatible settings")
	}
	runCLI(t, "init", "sample", "--target", "k8s", "--scaling", "idle", "--with-webui=false", "--auto-ports=false", "--skip-tidy")
	for _, target := range []string{"kubernetes", "shared"} {
		runCLI(t, "init", target, "--from", "sample/hatch.yaml", "--target", target, "--skip-tidy")
		next := read(target)
		if next.WebUIEnabled || next.Operations() != "off" || next.Runtime.AutoPorts || next.Kubernetes() != (next.Scaling == "idle") {
			t.Fatalf("target round trip changed an explicit selection: %+v", next.Runtime)
		}
	}
	for _, args := range [][]string{
		{"--set", "nats-ack-wait=30s"}, {"--port", "broker=4321"}, {"--with-simulator"},
	} {
		_, err := execute(t, append([]string{"init", "invalid", "--from", "example:storefront", "--target", "k8s", "--skip-tidy"}, args...)...)
		if err == nil {
			t.Fatal("incompatible explicit flag was ignored", args)
		}
	}
	runCLI(t, "init", "shipping", "--from", "example:fulfillment", "--target", "k8s", "--with-simulator=false", "--skip-tidy")
}

func TestDeliveryEdits(t *testing.T) {
	for _, target := range []string{"local", "shared", "kubernetes"} {
		t.Run(target, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			runCLI(t, "init", "consignment", "--module", "example.test/app/consignment", "--template", "minimal", "--with-api", "--target", target, "--skip-tidy")
			t.Chdir(filepath.Join(root, "consignment"))
			bad := func(args ...string) {
				t.Helper()
				if _, err := execute(t, args...); err == nil {
					t.Fatal("accepted", args)
				}
			}
			bad("add", "Notify", "--consume", "in", "--type", "proto", "--deliver-http")
			bad("add", "Notify", "--consume", "in", "--publish", "out", "--deliver-http")
			bad("add", "Notify", "--consume", "alpha,beta", "--deliver-http")
			if target == "local" {
				bad("add", "Notify", "--consume", "in", "--deliver-http")
				bad("cluster", "--init", filepath.Join(root, "should-not-exist"))
				return
			}
			runCLI(t, "add", "Notify", "--consume", "in", "--deliver-http")
			_, p, err := currentProject()
			if err != nil || !p.SendsHTTP() {
				t.Fatalf("delivery not recorded: %v", err)
			}
			src, err := os.ReadFile("handlers/notify.go")
			if err != nil || !bytes.Contains(src, []byte("delivery.Configured")) || !bytes.Contains(src, []byte("example.test/app/consignment/internal/delivery")) {
				t.Fatal("missing delivery adapter")
			}
			if target == "kubernetes" {
				inputs, err := os.ReadFile("deploy/helm/templates/_inputs.tpl")
				if err != nil || !bytes.Contains(inputs, []byte("hatch-recipient")) {
					t.Fatal("missing worker credential")
				}
				for _, file := range []string{"deploy/README.md", "README.md"} {
					body, err := os.ReadFile(file)
					if err != nil || !bytes.Contains(body, []byte("hatch cluster --for recipient")) || !bytes.Contains(body, []byte("`in`")) || bytes.Contains(body, []byte("no registered workers")) {
						t.Fatalf("stale guide after adding a worker: %s", file)
					}
				}
				runCLI(t, "cluster", "--init", filepath.Join(root, "keys.env"))
			}
		})
	}
}

package commands

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestClusterOIDCInputs(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	runCLI(t, "init", "shipping", "--target", "k8s", "--template", "orders", "--operations", "read", "--skip-tidy")
	t.Chdir("shipping")
	secret := rand.Text()
	t.Setenv(operatorClientKey, secret)
	inputs, login := filepath.Join(base, "service.env"), filepath.Join(base, "operators.env")
	rejected := func(args ...string) {
		t.Helper()
		out, err := execute(t, append([]string{"cluster"}, args...)...)
		if err == nil || strings.Contains(out+err.Error(), secret) {
			t.Fatalf("expected a safe rejection using %v", args)
		}
	}
	rejected("--for", "oidc", "--init", "inside.env")
	rejected("--for", "scaler", "--oidc")
	rejected("--for", "recipient", "--oidc")
	rejected("--budget", "8", "--oidc")
	servicePlan := runCLI(t, "cluster", "--oidc", "--init", inputs, "--json")
	service, err := os.ReadFile(inputs)
	if err != nil || bytes.Contains(service, []byte("PROTOFLOW_OPERATIONS_")) || strings.Contains(servicePlan, "PROTOFLOW_OPERATIONS_") || !bytes.Contains(service, []byte("HATCH_API_TOKEN=")) {
		t.Fatal("wrong service Secret for individual accounts")
	}
	service = bytes.Replace(service, []byte("DATABASE_URL=\n"), []byte("DATABASE_URL=postgres://db.example.org/orders?sslmode=verify-full\n"), 1)
	if err := os.WriteFile(inputs, service, 0600); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "cluster", "--for", "service", "--oidc", "--check", inputs)
	rejected("--check", inputs)
	plan := runCLI(t, "cluster", "--for", "oidc", "--init", login)
	if !strings.Contains(plan, "/api/auth/callback") || !strings.Contains(plan, "--check") || strings.Contains(plan, secret) {
		t.Fatal("missing or unsafe sign-in guidance")
	}
	rejected("--for", "oidc", "--init", login)
	rejected("--for", "oidc", "--check", login)
	keys, err := serviceconfig.ReadEnv(login)
	if err != nil || len(keys) != 2 || keys[operatorClientKey] != "" || !strings.Contains(keys[operatorPolicyKey], `"group":""`) {
		t.Fatal("expected a blank starting policy")
	}
	var policy serviceconfig.OperatorLogin
	if err := json.Unmarshal([]byte(keys[operatorPolicyKey]), &policy); err != nil {
		t.Fatal(err)
	}
	if policy.Service != "shipping" || len(policy.Grants) != 1 || policy.Grants[0].Role != "read" || policy.Grants[0].Topics[0] != "orders.created" {
		t.Fatal("initial access must be narrow")
	}
	policy.Origin, policy.Issuer, policy.ClientID = "https://operators.example.org", "https://id.example.org/org", "dashboard"
	policy.Grants[0].Group = "support"
	write := func(invalid string) {
		t.Helper()
		data, err := json.Marshal(policy)
		if err != nil {
			t.Fatal(err)
		}
		body := operatorPolicyKey + "=" + string(data) + "\n" + operatorClientKey + "=" + secret + "\n" + invalid
		if err := os.WriteFile(login, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	for _, args := range [][]string{{}, {"--json"}} {
		text := runCLI(t, append([]string{"cluster", "--for", "oidc", "--check", login}, args...)...)
		for _, private := range []string{secret, policy.Issuer, policy.Origin, policy.Grants[0].Group} {
			if strings.Contains(text, private) {
				t.Fatal("output contains a private value")
			}
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(login, 0644); err != nil {
			t.Fatal(err)
		}
		rejected("--for", "oidc", "--check", login)
		if err := os.Chmod(login, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("EXTRA=" + secret + "\n")
	rejected("--for", "oidc", "--check", login)
	policy.Grants[0].Role = "replay"
	write("")
	rejected("--for", "oidc", "--check", login)
	policy.Grants[0].Role = "read"
	policy.Grants[0].Service = "other"
	write("")
	rejected("--for", "oidc", "--check", login)
}

func TestOperatorCoverage(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	runCLI(t, "init", "dispatch", "--target", "kubernetes", "--template", "minimal", "--operations", "replay", "--set", "max-interruptions=3", "--skip-tidy")
	t.Chdir("dispatch")
	for _, name := range []string{"billing", "shipping"} {
		runCLI(t, "add", "Notify"+name, "--consume", "orders.in", "--subscription", name, "--recipient", name)
	}
	secret, who, extra := rand.Text(), rand.Text(), "sensitive.unknown"
	policy := serviceconfig.OperatorLogin{
		Service: "dispatch", Origin: "https://console.example.com", Issuer: "https://accounts.example.com", ClientID: "example",
		Grants: []serviceconfig.OperatorGrant{
			{Service: "dispatch", Subject: who, Role: "read", Topics: []string{"orders.in.pfsub.shipping"}},
			{Service: "dispatch", Group: rand.Text(), Role: "replay", Topics: []string{"orders.in", extra, "orders.in.pfsub.billing"}},
		},
	}
	file := filepath.Join(base, "oidc.env")
	check := func(want ...string) {
		t.Helper()
		raw, err := json.Marshal(policy)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, []byte(operatorPolicyKey+"="+string(raw)+"\n"+operatorClientKey+"="+secret+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		args := []string{"cluster", "--for", "oidc", "--check", file}
		human := runCLI(t, args...)
		data := runCLI(t, append(args, "--json")...)
		for _, private := range []string{secret, who, extra, policy.Grants[1].Group, policy.Issuer, policy.Origin} {
			if strings.Contains(human+data, private) {
				t.Fatal("exposed private policy details")
			}
		}
		var report struct {
			Missing []string `json:"topics_without_replay_grant"`
		}
		if err = json.Unmarshal([]byte(data), &report); err != nil || report.Missing == nil || !slices.Equal(report.Missing, want) {
			t.Fatalf("missing replay coverage %v, want %v", report.Missing, want)
		}
		if (len(want) > 0) != strings.Contains(human, "No replay grant for") {
			t.Fatal("missing or incorrect warning")
		}
		for _, name := range want {
			if !strings.Contains(human, name) {
				t.Fatal("missing topic", name)
			}
		}
	}
	check("orders.in.pfsub.shipping")
	policy.Grants[0].Role = "replay"
	check()
	policy.Grants[0].Role = "read"
	policy.Grants[1].Topics = []string{"*"}
	check()
	_, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	p.WithAPIWeaver = false
	if len(recoveryNotes(p, "idle")) != 1 || len(recoveryNotes(p, "queue")) != 0 {
		t.Fatal("zero-worker console advice")
	}
	p.WithAPIWeaver = true
	if len(recoveryNotes(p, "idle")) != 0 {
		t.Fatal("API keeps console up")
	}
	p.Runtime.Operations = "read"
	if len(recoveryNotes(p, "fixed")) != 1 {
		t.Fatal("missing recipient review advice")
	}
}

func TestOperatorChart(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("install Helm for rendered Kubernetes policy checks")
	}
	root := t.TempDir()
	t.Chdir(root)
	runCLI(t, "init", "shipping", "--target", "kubernetes", "--template", "orders", "--operations", "replay", "--skip-tidy")
	runCLI(t, "init", "jobs", "--target", "kubernetes", "--template", "worker", "--operations", "read", "--skip-tidy")
	runCLI(t, "init", "none", "--target", "kubernetes", "--template", "orders", "--with-webui=false", "--skip-tidy")
	render := func(project string, ok bool, settings ...string) string {
		t.Helper()
		args := []string{"template", project, filepath.Join(project, "deploy", "helm"), "--set", "image.repository=registry.example/team,image.tag=v1"}
		for _, s := range settings {
			args = append(args, "--set", s)
		}
		out, err := exec.CommandContext(t.Context(), "helm", args...).CombinedOutput()
		if (err == nil) != ok {
			t.Fatalf("wrong Helm result for %q: %v\n%s", settings, err, out)
		}
		return string(out)
	}
	workload := func(chart, name string) string {
		t.Helper()
		for _, doc := range strings.Split(chart, "\n---") {
			if strings.Contains(doc, "kind: Deployment\n") && strings.Contains(doc, "name: "+name+"\n") {
				return doc
			}
		}
		t.Fatal("deployment missing", name)
		return ""
	}
	require := func(chart string, want bool, fields ...string) {
		t.Helper()
		for _, f := range fields {
			if strings.Contains(chart, f) != want {
				t.Errorf("wanted %s present=%v", f, want)
			}
		}
	}
	defaults := render("shipping", true)
	require(workload(defaults, "shipping-api"), true, "HATCH_API_TOKEN", traceReader, traceOperator)
	require(workload(defaults, "shipping-worker"), false, "HATCH_API_TOKEN", traceReader, traceOperator)
	require(defaults, false, "-operators", "HATCH_OIDC_", "8081")
	const enabled = "operations.oidc.enabled=true"
	oidc := render("shipping", true, enabled, "operations.oidc.ca=operator-roots")
	require(oidc, false, traceReader, traceOperator, "8081", "HATCH_OIDC_PROXY")
	require(workload(oidc, "shipping-api"), true, "HATCH_API_TOKEN", "fsGroup: 65532", "name: operator-login", "defaultMode: 0440", "hatch-oidc", "operator-roots", "HATCH_OIDC_CONFIG_FILE", "HATCH_OIDC_CA_FILE", "HATCH_OIDC_CLIENT_SECRET_FILE")
	require(workload(oidc, "shipping-worker"), true, "WEBUI_ENABLED")
	require(workload(oidc, "shipping-worker"), false, "HATCH_OIDC", "operator-login", "hatch-oidc", "operator-roots", "HATCH_API_TOKEN")
	worker := render("jobs", true, enabled, "operations.oidc.existingSecret=team-operators")
	require(workload(worker, "jobs-worker"), true, "HATCH_OIDC_CLIENT_SECRET_FILE", "team-operators")
	require(worker, false, "jobs-api", "HATCH_API_TOKEN", traceReader, traceOperator, "HATCH_OIDC_CA_FILE")
	const proxy = "operations.oidc.proxyNamespace=edge,operations.oidc.proxyName=trusted"
	routed := render("shipping", true, enabled, proxy)
	require(routed, true, "name: shipping-operators", "targetPort: operations", `kubernetes.io/metadata.name: "edge"`, `app.kubernetes.io/name: "trusted"`)
	require(workload(routed, "shipping-api"), true, "containerPort: 8081", "HATCH_OIDC_PROXY")
	require(workload(routed, "shipping-worker"), false, "containerPort: 8081", "HATCH_OIDC_")
	routed = render("jobs", true, enabled, "operations.oidc.proxyNamespace=edge,operations.oidc.proxyName=Gateway.v1_ops")
	require(routed, true, "name: jobs-operators", "targetPort: operations", `app.kubernetes.io/name: "Gateway.v1_ops"`)
	require(workload(routed, "jobs-worker"), true, "containerPort: 8081", "HATCH_OIDC_PROXY")
	for _, bad := range []string{"operations.oidc.proxyNamespace=edge", "operations.oidc.proxyName=proxy", proxy + ",operations.oidc.proxyName=bad/path", "operations.oidc.existingSecret=hatch-service", "operations.oidc.secret=forbidden", "operations.oidc.ca=bad/path", proxy + ",networkPolicy.enabled=false"} {
		render("shipping", false, enabled, bad)
	}
	render("shipping", false, proxy)
	render("none", false, enabled)
}

package commands

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestPreflightInputsStayLocal(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "payments", "--template", "minimal", "--with-api", "--with-workflows", "--target", "kubernetes", "--operations", "read", "--skip-tidy")
	t.Chdir("payments")
	runCLI(t, "add", "Notify", "--consume", "orders", "--recipient", "billing")
	_, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	overlay := "../limits.yaml"
	load := func(contents string) (deployValues, error) {
		t.Helper()
		if err := os.WriteFile(overlay, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		return loadRollout(p, overlay)
	}
	cfg, err := load(`worker:
  scaling:
    mode: queue
    maxReplicas: 5
  recipients:
    billing: {secret: accounts, ca: accounts-ca}
operations:
  oidc:
    enabled: true
    proxyNamespace: access
    proxyName: proxy
api:
  replicas: 4
connections:
  application: 2
`)
	if err != nil || cfg.required(p) != 77 || cfg.Worker.Recipients["billing"].CA != "accounts-ca" || cfg.Worker.Scaling.ExistingSecret != "hatch-scaler" {
		t.Fatal(cfg, err)
	}
	o := rolloutOptions{databaseOnly: true, scaler: "../scaler.env"}
	if err = o.validate(p, cfg); err != nil || !o.oidc {
		t.Fatal(err, "missing OIDC service key selection")
	}
	for _, invalid := range []string{
		"", "[]", "api: null", "---\napi: {}\n---\napi: {replicas: 90}", "api: {replicas: 9, replicas: 2}",
		"api: {replicas: 0}", "api: {replicas: 101}", "api: {replicas: 1.5}", "api: {replicas: '3'}",
		"api: &replicas {replicas: 4}\nworker: *replicas", "worker: {replica: 10}",
		"connections: {queue: 2}", "connections: {application: 9999}", "api: {replicas: cannot-leak}",
		"operations: {oidc: {enabled: true, proxyName: proxy}}", "operations: {oidc: {ca: private}}",
		"operations: {oidc: {enabled: true, existingSecret: hatch-service}}",
		"operations: {oidc: {enabled: true, proxyName: proxy, proxyNamespace: ingress}}\nnetworkPolicy: {enabled: false}",
		"worker: {maxInterruptions: 1}", "worker: {recipients: {billing: {secret: hatch-service}}}",
		"worker: {recipients: {unknown: {ca: db}}}", "worker: {deliveryCA: unused}",
		"worker: {scaling: {mode: idle, maxReplicas: 1}}", "worker: {scaling: {mode: fast}}",
		"worker: {scaling: {mode: idle, existingSecret: hatch-service}}",
	} {
		if _, err := load(invalid); err == nil || strings.Contains(err.Error(), "cannot-leak") {
			t.Fatalf("invalid chart accepted or echoed %q: %v", invalid, err)
		}
	}
	if err := os.WriteFile("deploy/helm/templates/_inputs.tpl", []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := load("{}"); err == nil || !strings.Contains(err.Error(), "_inputs.tpl") {
		t.Fatal("unreviewed chart", err)
	}
}

func TestDeploymentReferenceMatchesHelm(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "payments", "--target", "kubernetes", "--operations", "replay", "--skip-tidy")
	t.Chdir("payments")
	_, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	_, helmErr := exec.LookPath("helm")
	const ref = "image: {repository: registry.example/team/service, tag: v1}\n"
	for _, tc := range []struct {
		values string
		good   bool
	}{
		{ref, true},
		{ref + "imagePullSecrets: [{name: regcred}]\napi: {tlsSecret: web-tls}", true},
		{"image: {repository: team/service, digest: 'sha256:" + strings.Repeat("a", 64) + "'}", true},
		{"{}", false}, {"image: {repository: team/service}", false},
		{"image: {repository: team/service, tag: Latest}", false},
		{"image: {repository: team/service, tag: v1, digest: 'sha256:" + strings.Repeat("a", 64) + "'}", false},
		{ref + "imagePullSecrets: [{name: hatch-service}]", false},
		{ref + "imagePullSecrets: [{name: duplicate}, {name: duplicate}]", false},
		{ref + "imagePullSecrets: [{name: operator-secret}]\noperations: {oidc: {enabled: true, existingSecret: operator-secret}}", false},
		{ref + "api: {tlsSecret: hatch-service}", false},
		{ref + "worker: {deliverySecret: hatch-service}", false},
		{ref + "worker: {deliverySecret: hatch-scaler}", false},
		{ref + "api: {tlsSecret: local-tls}\nworker: {deliverySecret: local-tls}", false},
	} {
		const values = "../settings.yaml"
		if err = os.WriteFile(values, []byte(tc.values), 0600); err != nil {
			t.Fatal(err)
		}
		v, err := loadRollout(p, values)
		if err == nil {
			opts := rolloutOptions{cluster: "qa", namespace: "payments"}
			err = opts.validate(p, v)
		}
		if (err == nil) != tc.good {
			t.Fatalf("preflight verdict for %s: %v", tc.values, err)
		}
		if helmErr != nil {
			continue
		}
		out, err := exec.CommandContext(t.Context(), "helm", "template", "test", "deploy/helm", "-f", values).CombinedOutput()
		if (err == nil) != tc.good {
			t.Fatalf("Helm verdict for %s: %v %s", tc.values, err, out)
		}
	}
}

func TestExplicitLiveDatabaseSelection(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "notify", "--target", "shared", "--template", "worker", "--skip-tidy")
	t.Chdir("notify")
	_, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = loadRollout(p, "other.yaml"); err == nil {
		t.Fatal("applied Helm settings to a shared service")
	}
	if cfg, err := loadRollout(p, ""); err != nil || cfg.required(p) != 8 {
		t.Fatal(cfg, err)
	}
	const base = "postgres://app:never-echo@db.example.org:5432/ledger?sslmode=verify-full"
	for _, input := range []string{
		"postgres://db", "postgres://user@db/a?sslmode=verify-full", "mysql://user:never-echo@db/a?sslmode=verify-full",
		"postgres://a:never-echo@db/?sslmode=verify-full", "postgres://a:never-echo@db/a?sslmode=require",
		"postgres://a:never-echo@db,other/a?sslmode=verify-full", base + "#fragment", base + "&sslmode=disable", base + "&url=x",
		base + "&host=local", base + "&options=-c", base + "&sslkey=/tmp/key", base + "&connect_timeout=0", base + "&sslrootcert=", base + "&dbname=other",
	} {
		if _, e := endpointURL(input); e == nil || strings.Contains(e.Error(), "never-echo") {
			t.Errorf("accepted or echoed invalid endpoint %q: %v", input, e)
		}
	}
	if got, e := endpointURL(base); e != nil || got.Query().Get("connect_timeout") != "5" {
		t.Fatal("valid PostgreSQL URL refused", e)
	}
	for _, v := range []string{"localhost:1", "192.0.2.1:42", "127.0.0.1:65536", "127.0.0.1:0", "foo", "::1"} {
		if validTunnel(v) {
			t.Fatal(v)
		}
	}
	if !validTunnel("[::1]:5432") || !validTunnel("127.0.0.1:3312") {
		t.Fatal("explicit loopback failed")
	}
	dbfile := filepath.Join("..", "owner.env")
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(dbfile, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("DATABASE_URL=" + base + "\n")
	opts := liveDatabase{file: dbfile}
	if _, err := opts.address(scaffold.Project{}, ""); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err = os.Chmod(dbfile, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := opts.address(p, ""); err == nil {
			t.Fatal("permitted world-readable input")
		}
		if err = os.Chmod(dbfile, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.Symlink(dbfile, "link"); err != nil {
			t.Fatal(err)
		}
		if livePrivateFile("link") == nil {
			t.Fatal("permitted symlink input")
		}
	}
	write("DATABASE_URL=" + base + "\nEXTRA=never-echo\n")
	for _, args := range [][]string{
		{"migrate"}, {"migrate", "--database-file", dbfile}, {"migrate", "--database-file", dbfile, "--apply", "ab"},
		{"migrate", "--database-file", dbfile, "--oidc"}, {"preflight", "--service-file", dbfile},
		{"preflight", "--database-only", "--context", "test", "--service-file", dbfile},
		{"preflight", "--database-only", "--reserve", "-1", "--service-file", dbfile},
		{"retention", "--database-file", dbfile, "--older-than", "0s"},
	} {
		out, e := execute(t, append([]string{"cluster"}, args...)...)
		if e == nil || strings.Contains(out+e.Error(), "never-echo") {
			t.Errorf("bad command %v", args)
		}
	}
	t.Setenv("PGOPTIONS", "never-echo")
	if _, e := liveConnector(base); e == nil || strings.Contains(e.Error(), "never-echo") {
		t.Fatal("accepted inherited PGOPTIONS")
	}
}

func TestPreflightNamespaceGuards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX stub")
	}
	t.Chdir(t.TempDir())
	runCLI(t, "init", "accounts", "--target", "kubernetes", "--operations", "replay", "--skip-tidy")
	t.Chdir("accounts")
	_, p, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	v, err := loadRollout(p, "")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	// Check the context and namespace are explicit on every request. kubectl
	// emits names only. Its errors may contain sensitive or external text.
	stub := `#!/bin/sh
[ "$1" = "--context=staging" ] && [ "$2" = "--namespace=trial" ] && [ "$3" = "--request-timeout=8s" ] || exit 3
shift 3
case "$1 $2" in
 "get namespace") echo Active ;;
 "auth can-i") if [ "$3" = create ]; then echo yes; else exit 1; fi ;;
 "get secret") if [ "$3" = registry ]; then echo "$REGISTRY_KEYS"; exit; fi
 case "$5" in go-template=*) echo "$INPUT_KEYS";; *) exit 2;; esac ;;
 *) echo never-echo >&2; exit 1 ;;
esac
`
	if err = os.WriteFile(filepath.Join(bin, "kubectl"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	o := rolloutOptions{cluster: "staging", namespace: "trial"}
	spec, err := clusterInputs(p, "service")
	if err != nil {
		t.Fatal(err)
	}
	for i, keys := range [][]string{spec.Keys, spec.Keys[1:]} {
		t.Setenv("INPUT_KEYS", strings.Join(keys, "\n"))
		r := rolloutReport{Ready: true}
		o.namespaceChecks(context.Background(), p, v, &r)
		if r.Ready != (i == 0) {
			t.Fatal("required keys", r)
		}
	}
	t.Setenv("INPUT_KEYS", strings.Join(spec.Keys, "\n"))
	v.ImagePullSecrets = []struct{ Name string }{{Name: "registry"}}
	for _, check := range []struct {
		data  string
		ready bool
	}{
		{"kubernetes.io/dockerconfigjson .dockerconfigjson", true},
		{"kubernetes.io/dockercfg .dockercfg", true},
		{"kubernetes.io/dockerconfigjson", false},
		{"Opaque .dockerconfigjson", false},
		{"kubernetes.io/dockerconfigjson .dockercfg", false},
	} {
		t.Setenv("REGISTRY_KEYS", check.data)
		r := rolloutReport{Ready: true}
		o.namespaceChecks(t.Context(), p, v, &r)
		if r.Ready != check.ready {
			t.Fatal("registry secret", r)
		}
	}
}

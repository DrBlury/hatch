package scaffold

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func deployed(t *testing.T, name string) Project {
	t.Helper()
	p := project(t, name)
	if err := p.ApplyTarget("k8s"); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDeploymentProfiles(t *testing.T) {
	for _, name := range StarterNames() {
		t.Run(name, func(t *testing.T) {
			p := deployed(t, name)
			if name == "pipeline" {
				if _, err := p.Render(); err == nil || !strings.Contains(err.Error(), "simulator") {
					t.Fatalf("simulator on every replica: %v", err)
				}
				return
			}
			if !p.Kubernetes() || !p.Distributed() || p.ScaleMode() != "fixed" || p.Operations() != "read" || !p.Runtime.AutoPorts ||
				p.Transport != "postgres" || p.DB() != "postgres" || p.Broker() || p.Setting("retries") != "0" ||
				p.Setting("poison-queue") != "" || p.Setting("sql-max-deliver") != "4" || !p.MetricsEnabled ||
				p.WithAPIWeaver && (!p.WithInfraEndpoints || !p.Bearer()) {
				t.Fatalf("unsafe defaults: %+v", p)
			}
			f, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"deploy/README.md", "deploy/helm/Chart.yaml", "deploy/helm/values.yaml", "deploy/helm/values.schema.json", helmInputs, "deploy/helm/templates/network.yaml", "internal/app/replicas.go"} {
				if len(f[name]) == 0 || !SourcePath(name) {
					t.Errorf("missing from export: %s", name)
				}
			}
			checkGeneratedGuides(t, f)
			workload := string(f["deploy/helm/templates/workloads.yaml"])
			for _, token := range []string{"readOnlyRootFilesystem: true", "automountServiceAccountToken: false", "allowPrivilegeEscalation: false", "runAsNonRoot: true", "type: RuntimeDefault", "terminationGracePeriodSeconds: 60", "HATCH_ROLE", "HATCH_IN_CLUSTER", "PROTOFLOW_POSTGRES_STATEMENT_SECONDS", "PROTOFLOW_POSTGRES_IDLE_SECONDS", "PROTOFLOW_OPERATIONS_READ_TOKEN", "DATABASE_URL", "startupProbe:", "readinessProbe:", "livenessProbe:", "topologySpreadConstraints:", "PodDisruptionBudget", "maxUnavailable: 0"} {
				if !strings.Contains(workload, token) {
					t.Errorf("missing %s", token)
				}
			}
			if strings.Contains(workload, "HATCH_API_TOKEN") != p.WithAPIWeaver || strings.Contains(workload, "PROTOFLOW_OPERATIONS_TOKEN") || strings.Contains(workload, "hostPath") || strings.Contains(workload, "POSTGRES_URL") {
				t.Error("wrong role, persistence or credential boundary")
			}
			if !bytes.Contains(f["internal/events/events_setup.go"], []byte("PostgresTransactions: true")) {
				t.Fatal("missing transactional event wiring")
			}
			if !bytes.Contains(f[helmInputs], []byte(p.QueueQuery())) {
				t.Fatal("scaler does not match handlers")
			}
			if p.WithAPIWeaver && len(f["internal/server/idempotency.go"]) == 0 {
				t.Fatal("missing admission handler")
			}
			decoded, err := DecodeProject(f[Manifest])
			if err != nil || decoded.Validate() != nil || decoded.Kubernetes() != p.Kubernetes() || decoded.Operations() != p.Operations() || decoded.QueueQuery() != p.QueueQuery() {
				t.Fatalf("recipe drift %v %+v", err, decoded)
			}
			if err = p.ApplyTarget("shared"); err != nil {
				t.Fatal(err)
			}
			local, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			if len(local[helmInputs]) != 0 || len(local["internal/app/replicas.go"]) == 0 {
				t.Error("shared target needs transactions without a chart")
			}
		})
	}
}

func TestKubernetesScenarios(t *testing.T) {
	for _, name := range ScenarioNames() {
		t.Run(name, func(t *testing.T) {
			p, err := ScenarioProject(name, "")
			if err != nil {
				t.Fatal(err)
			}
			p.ProjectName, p.Module = "shop", "example.org/shop"
			if err = p.ApplyTarget("kubernetes"); err != nil {
				t.Fatal(err)
			}
			if p.HasKV() {
				t.Fatalf("scenario added unused KV: %s", p.KVName())
			}
			p.Scaling = "idle"
			f, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(p.ConsumerTopics(), []string{p.ScenarioTopic()}) || !bytes.Contains(f["internal/app/app.go"], []byte("PostgresTransactions: true")) || !bytes.Contains(f["internal/app/app.go"], []byte("logic.Commands.Run(ctx, service)")) {
				t.Fatal("missing transactional ordered relay")
			}
			if !bytes.Contains(f["deploy/helm/values.yaml"], []byte("mode: idle")) {
				t.Fatal("scaling preference lost")
			}
		})
	}
}

func TestInvalidDeploymentChoices(t *testing.T) {
	for name, edit := range map[string]func(*Project){
		"unsupported target": func(p *Project) { p.Target = "cluster" },
		"unknown scaler":     func(p *Project) { p.Scaling = "yes" },
		"shared KEDA":        func(p *Project) { p.Target = "shared"; p.Scaling = "idle" },
		"split broker":       func(p *Project) { p.Transport = "kafka" },
		"split database":     func(p *Project) { p.SelectDatabase("mysql") },
		"no auth":            func(p *Project) { p.Runtime.Auth = "none" },
		"unready":            func(p *Project) { p.WithInfraEndpoints = false },
		"missing probes":     func(p *Project) { p.MetricsEnabled = false },
		"file":               func(p *Project) { p.KV = "bbolt" },
		"local memory":       func(p *Project) { p.KV = "memory" },
		"simulator":          func(p *Project) { p.WithSimulator = true },
		"poison":             func(p *Project) { p.Runtime.Settings = map[string]string{"poison-queue": "failed"} },
		"missing subscriber": func(p *Project) { *p = deployed(t, "minimal"); p.Scaling = "queue" },
	} {
		t.Run(name, func(t *testing.T) {
			p := deployed(t, "orders")
			edit(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("accepted incompatible settings")
			}
		})
	}
}

func TestClusterExportAndScaling(t *testing.T) {
	p := deployed(t, "orders")
	p.Runtime.Operations = "replay"
	p.Runtime.Secrets = []string{"SESSION_KEY"}
	p.KV = "redis"
	p.Tools = []string{"mailpit", "s3"}
	p.Scaling = "queue"
	if got := p.ClusterSecretKeys(); !slices.Equal(got, []string{"DATABASE_URL", "PROTOFLOW_OPERATIONS_READ_TOKEN", "SESSION_KEY", "KV_URL", "SMTP_ADDRESS", "S3_ENDPOINT", "S3_BUCKET", "S3_REGION", "S3_ACCESS_KEY", "S3_SECRET_KEY"}) {
		t.Fatalf("unnecessary cluster credentials: %v", got)
	}
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	f[".env"] = []byte("SESSION_KEY=do-not-export-this-value")
	src, err := p.SourceFiles(f)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range src {
		if name == ".env" || bytes.Contains(data, []byte("do-not-export-this-value")) {
			t.Fatal("secret in source")
		}
	}
	for _, file := range []string{"ops/queue-alerts.yml", "ops/queue-alerts.test.yml"} {
		if len(src[file]) == 0 || !bytes.Equal(f[file], src[file]) {
			t.Errorf("missing queue rule or fixture %s", file)
		}
	}
	for _, file := range []string{"ops/queue-alerts.yml.bak", "ops/private.yml", "deploy/helm/private.yaml", "deploy/helm/templates/.env", "deploy/helm/templates/../values.yaml", "deploy/service.env", "deploy/helm/templates", "deploy/helm/templates/workloads.yaml.bak"} {
		if SourcePath(file) {
			t.Errorf("allowed private path %s", file)
		}
	}
	if !bytes.Contains(src[helmInputs], []byte("'orders.created', 'orders.priced'")) {
		t.Fatal("missing order inputs")
	}
	for _, custom := range []bool{false, true} {
		f, err = p.Render()
		if err != nil {
			t.Fatal(err)
		}
		if custom {
			f[helmInputs] = []byte("operator query")
		}
		h := Handler{Name: "Monitor", Type: "json", Consume: "changed,received", Publish: "warehouse,audit"}
		if err = h.Add(f); err != nil {
			t.Fatal(err)
		}
		q := string(f[helmInputs])
		if custom {
			if q != "operator query" {
				t.Fatal("overwrote a custom scaler")
			}
		} else if !strings.Contains(q, "'changed', 'orders.created', 'orders.priced', 'received'") || strings.Contains(q, "warehouse") || strings.Contains(q, "audit") {
			t.Fatalf("input query drift: %s", q)
		}
	}
}

func TestDeploymentChecksFollowFirstConsumer(t *testing.T) {
	p := deployed(t, "minimal")
	for _, custom := range []bool{false, true} {
		f, err := p.Render()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(f[serviceCI], []byte("Explain the empty starter")) || bytes.Contains(f[serviceCI], []byte("helm template")) {
			t.Fatal("empty worker chart cannot deploy")
		}
		if custom {
			f[serviceCI] = []byte("custom workflow")
		}
		h := Handler{Name: "First", Type: "json", Consume: "events.in"}
		if err = h.Add(f); err != nil {
			t.Fatal(err)
		}
		if custom {
			if string(f[serviceCI]) != "custom workflow" {
				t.Fatal("overwrote a custom workflow")
			}
		} else if !bytes.Contains(f[serviceCI], []byte("helm template")) || bytes.Contains(f[serviceCI], []byte("Explain the empty starter")) {
			t.Fatal("no workflow for the first handler")
		}
	}
}

func TestDeploymentRecipeDefaults(t *testing.T) {
	p := deployed(t, "orders")
	p.Runtime.AutoPorts = false
	p.WebUIEnabled = false
	p.Runtime.Operations = ""
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeProject(f[Manifest])
	if err != nil || saved.Validate() != nil || saved.Runtime.AutoPorts || saved.Operations() != "off" || saved.WebUIEnabled {
		t.Fatalf("edited defaults lost: %v %+v", err, saved)
	}
	short, err := DecodeProject([]byte("name: shop\ntemplate: minimal\ntarget: k8s\nfeatures:\n  api: true\n"))
	if err != nil || short.Validate() != nil || !short.Kubernetes() || !short.Bearer() || !short.WithInfraEndpoints {
		t.Fatalf("short recipe: %v %+v", err, short)
	}
}

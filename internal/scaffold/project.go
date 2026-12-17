package scaffold

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/drblury/hatch/internal/apicontract"
	"github.com/drblury/hatch/internal/dbplan"
	"github.com/drblury/hatch/internal/serviceconfig"
)

//go:embed all:templates
var templates embed.FS

func (p Project) Defaults() serviceconfig.Defaults {
	return serviceconfig.Defaults{Distributed: p.Distributed(), Auth: p.Bearer(), Operations: p.Operations(), Secrets: p.Runtime.Secrets, Name: p.ProjectName, Transport: p.Transport, API: p.WithAPIWeaver, Database: p.Mongo(), DB: p.DB(), KV: p.KVName(), Mail: p.Tool("mailpit"), S3: p.Tool("s3"),
		CommandTopic: p.ScenarioTopic(), MinHTTPMessageBytes: p.MinHTTPMessageBytes(),
		Metrics: p.MetricsEnabled, Dashboard: p.WebUIEnabled, Telemetry: p.WithOTEL, Simulator: p.WithSimulator}
}

// Render is deliberately free of filesystem writes and network calls. Replaying a
// manifest takes the same code paths as adding a handler or endpoint at the CLI.
func (p Project) Render() (Files, error) {
	p.Resolve()
	if err := p.Validate(); err != nil {
		return nil, err
	}
	out := Files{
		"internal/serviceconfig/config.go": serviceconfig.Source,
		"internal/serviceconfig/rules.go":  serviceconfig.Rules,
	}
	if p.WithAPIWeaver {
		out["internal/apicontract/load.go"] = apicontract.Source
	}
	if p.Distributed() {
		out["internal/serviceconfig/delivery.go"] = serviceconfig.Delivery
		out["internal/dbplan/plan.go"] = dbplan.Source
		if p.Operations() != "off" {
			out["internal/serviceconfig/oidc.go"] = serviceconfig.OIDC
		}
	}
	const prefix = "templates/project/"
	err := fs.WalkDir(templates, "templates/project", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := strings.TrimSuffix(strings.TrimPrefix(file, prefix), ".tmpl")
		if !p.include(name) {
			return nil
		}
		src, err := templates.ReadFile(file)
		if err != nil {
			return err
		}
		return out.render(name, src, p)
	})
	if err != nil {
		return nil, err
	}
	if p.Scenario != "" {
		if err = p.scenarioFiles(out); err != nil {
			return nil, err
		}
	}
	out[".env"] = out[".env.example"]
	for _, h := range p.Handlers {
		if err = h.add(out, p.WithWorkflows); err != nil {
			return nil, fmt.Errorf("handler %q: %w", h.Name, err)
		}
	}
	for _, s := range p.Schemas {
		if err = s.Add(out); err != nil {
			return nil, fmt.Errorf("schema %q: %w", s.Name, err)
		}
	}
	for _, r := range p.Resources {
		if err = r.generate(out, p); err != nil {
			return nil, fmt.Errorf("resource %q: %w", r.Name, err)
		}
	}
	for _, e := range p.Endpoints {
		if err = e.Add(out); err != nil {
			return nil, fmt.Errorf("endpoint %q: %w", e.Name, err)
		}
	}
	if p.WithAPIWeaver {
		if err = Reindex(out); err != nil {
			return nil, err
		}
		if err = p.checkRouteExamples(out); err != nil {
			return nil, err
		}
	}
	out[AsyncAPIFile], err = p.renderEvents(out)
	if err != nil {
		return nil, fmt.Errorf("event contract: %w", err)
	}
	if p.Kubernetes() {
		if err = p.helmFiles(out); err != nil {
			return nil, fmt.Errorf("render Helm chart: %w", err)
		}
	}
	out[Manifest], err = p.Encode()
	return out, err
}

func (p Project) include(name string) bool {
	switch {
	case name == "deploy/README.md":
		return p.Kubernetes()
	case name == "internal/app/replicas.go", strings.HasPrefix(name, "internal/delivery/"):
		return p.Distributed()
	case name == apiHandlers+"/contract.go" || name == apiHandlers+"/contract_test.go":
		return p.HasContracts()
	case name == "internal/server/contract_test.go":
		return p.Distributed() && len(p.ContractHeaders()) > 0
	case name == "internal/server/idempotency.go" || name == "internal/server/idempotency_test.go":
		return p.Distributed() && p.WithAPIWeaver
	case strings.HasPrefix(name, "api/resources/scenario/"), name == "api/schemas/types/Operation.yml", name == "api/schemas/types/Projection.yml", name == "handlers/scenario.go", name == "internal/usecase/scenario.go", name == "internal/usecase/scenario_test.go", name == apiHandlers+"/scenario.go", name == "internal/domain/exercise_test.go":
		return p.Scenario != ""
	case name == "api/schemas/requests/OrderRequest.yml":
		return p.Orders()
	case name == "api/schemas/requests/ExampleRequest.yml":
		return p.Submissions() && !p.Orders()
	case strings.HasPrefix(name, "api/resources/examples/"):
		return p.Submissions()
	case name == "internal/database/sql.go" || name == "internal/database/sql_test.go":
		return p.SQL()
	case strings.HasPrefix(name, "internal/database/"):
		return p.Mongo()
	case name == "internal/kv/redis.go":
		return p.Redis()
	case name == "internal/kv/bbolt.go" || name == "internal/kv/bbolt_test.go":
		return p.KV == "bbolt"
	case name == "internal/kv/nats.go":
		return p.KV == "nats"
	case name == "internal/kv/memcached.go":
		return p.KV == "memcached"
	case strings.HasPrefix(name, "internal/kv/"):
		return p.HasKV()
	case name == apiHandlers+"/kv.go" || strings.HasPrefix(name, "api/resources/kv/"):
		return p.WithKVAPI
	case name == "internal/devtools/mail.go":
		return p.Tool("mailpit")
	case name == "internal/devtools/objects.go":
		return p.Tool("s3")
	case name == "cmd/demo/main.go":
		return p.Tool("s3") || p.Tool("mailpit")
	case strings.HasPrefix(name, "ops/grafana/"):
		return p.Tool("grafana")
	case name == "ops/nats.conf":
		return p.KV == "nats" || p.Transport == "nats" || p.Transport == "nats-jetstream"
	case name == "internal/server/auth_test.go":
		return p.Bearer()
	case name == "ops/queue-alerts.yml" || name == "ops/queue-alerts.test.yml":
		return p.Distributed()
	case name == "ops/prometheus.yml":
		return p.Tool("prometheus")
	case strings.HasPrefix(name, "pkg/logging/"):
		return p.WithOTEL
	case strings.HasPrefix(name, "api/resources/info/"), strings.HasPrefix(name, "api/resources/probes/"), strings.HasPrefix(name, "api/schemas/types/"):
		return p.WithInfraEndpoints
	case strings.HasPrefix(name, "api/"), strings.HasPrefix(name, "internal/server/"), name == "internal/app/http_server.go", name == "internal/app/http_server_test.go":
		return p.WithAPIWeaver
	case strings.HasPrefix(name, "internal/simulator/"), name == "handlers/simulator_handler.go":
		return p.WithSimulator
	case name == "handlers/example.go":
		return p.Examples()
	case name == "handlers/cache.go":
		return p.Template == "cache"
	case name == "handlers/worker.go":
		return p.Worker()
	case strings.HasPrefix(name, "handlers/orders"), strings.HasPrefix(name, "internal/usecase/orders"):
		return p.Orders()

	default:
		return true
	}
}

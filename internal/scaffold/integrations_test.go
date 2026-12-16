package scaffold

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/serviceconfig"
	"gopkg.in/yaml.v3"
)

func TestRabbitMQStartupWaitsForAMQP(t *testing.T) {
	p := project(t, "orders")
	p.Transport = "rabbitmq"
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	var stack struct {
		Services map[string]struct {
			Healthcheck struct{ Test []string }
			DependsOn   map[string]struct{ Condition string } `yaml:"depends_on"`
		}
	}
	if err := yaml.Unmarshal(files["docker-compose.yml"], &stack); err != nil {
		t.Fatal(err)
	}
	if got := stack.Services["service"].DependsOn["broker"].Condition; got != "service_healthy" {
		t.Fatalf("service starts before the broker is ready: %q", got)
	}
	want := []string{"CMD", "rabbitmq-diagnostics", "-q", "check_port_listener", "5672"}
	if got := stack.Services["broker"].Healthcheck.Test; !slices.Equal(got, want) {
		t.Fatalf("expected a check of the internal AMQP port, got %q", got)
	}
}

func TestDatabaseAndKeyValueCombinations(t *testing.T) {
	for _, database := range Databases {
		for _, kv := range KeyValues {
			t.Run(database.ID+"/"+kv.ID, func(t *testing.T) {
				p := project(t, "catalog")
				p.SelectDatabase(database.ID)
				p.KV = kv.ID
				p.WithKVAPI = p.HasKV()
				if p.PQ() {
					p.Transport = "postgres"
				}
				if kv.ID == "nats" {
					p.Transport = "nats-jetstream"
				}
				if database.ID == "sqlite" {
					p.Transport = "sqlite"
				}
				checkIntegrations(t, p)
			})
		}
	}
}

func checkIntegrations(t *testing.T, p Project) {
	t.Helper()
	p.Resolve()
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	replay, err := DecodeProject(files[Manifest])
	if err != nil || !reflect.DeepEqual(replay, p) {
		t.Fatalf("round trip: %+v %v", replay, err)
	}
	for path, need := range map[string]bool{
		"internal/database/sql.go": p.SQL(), "internal/database/db.go": p.Mongo(),
		"internal/resource/sql.go":   p.SQL() && len(p.Resources) > 0,
		"internal/resource/mongo.go": p.Mongo() && len(p.Resources) > 0,
		"internal/kv/store.go":       p.HasKV(), "internal/kv/redis.go": p.Redis(),
		"internal/kv/bbolt_test.go": p.KV == "bbolt", "internal/kv/bbolt.go": p.KV == "bbolt", "internal/kv/nats.go": p.KV == "nats",
		"internal/kv/memcached.go":                 p.KV == "memcached",
		"internal/server/handler/apihandler/kv.go": p.WithKVAPI,
		"internal/devtools/mail.go":                p.Tool("mailpit"), "internal/devtools/objects.go": p.Tool("s3"),
		"cmd/demo/main.go": p.Tool("mailpit") || p.Tool("s3"), "ops/prometheus.yml": p.Tool("prometheus"),
	} {
		if _, ok := files[path]; need != ok {
			t.Errorf("%s present=%t", path, ok)
		}
	}
	if bytes.Contains(files["Dockerfile"], []byte("CGO_ENABLED=1")) != p.CGO() {
		t.Fatal("unexpected build mode")
	}
	var stack struct {
		Services map[string]struct{ Ports []string }
	}
	if err := yaml.Unmarshal(files["docker-compose.yml"], &stack); err != nil {
		t.Fatal(err)
	}
	for _, dep := range p.Dependencies() {
		if _, ok := stack.Services[dep]; !ok {
			t.Fatalf("missing dependency %q", dep)
		}
	}
	for name, svc := range stack.Services {
		if name != "service" && !slices.Contains(p.Dependencies(), name) && (name != "mongo" || p.DB() != "optional") {
			t.Errorf("unselected service %q", name)
		}
		for _, port := range svc.Ports {
			if !strings.HasPrefix(port, "127.0.0.1:") {
				t.Errorf("%s publishes a non-local port: %q", name, port)
			}
		}
	}
	for path, data := range files {
		switch filepath.Ext(path) {
		case ".yml", ".yaml":
			var tree any
			if err := yaml.Unmarshal(data, &tree); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		case ".json":
			if !json.Valid(data) {
				t.Errorf("invalid JSON in %s", path)
			}
		}
	}
	dir := t.TempDir()
	if err := files.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	c, err := serviceconfig.Load(filepath.Join(dir, ".env"), p.Defaults(), false)
	if err != nil {
		t.Fatal(err)
	}
	withPassword := func(raw, key string, managed bool) string {
		if !managed {
			return raw
		}
		u, e := url.Parse(raw)
		pass := c.Value(key, "")
		if e != nil || len(pass) != 64 {
			t.Fatal("missing local password or invalid address")
		}
		if _, ok := u.User.Password(); ok {
			t.Fatal("credentials in example URL")
		}
		u.User = url.UserPassword(u.User.Username(), pass)
		return u.String()
	}
	wantDB := withPassword(p.SQLURL(false), "HATCH_DB_PASSWORD", p.MySQL() || p.DB() == "postgres")
	wantKV := withPassword(p.KVURL(false), "HATCH_KV_PASSWORD", p.Redis() || p.KV == "nats")
	if c.KV != p.KVName() || c.DB != p.DB() || c.DatabaseURL != wantDB || c.KVURL != wantKV {
		t.Error("wrong generated defaults")
	}
	if c.DB == "postgres" && c.Protoflow.PubSubSystem == "postgres" && !strings.Contains(c.DatabaseURL, ":5433/") {
		t.Error("shared postgres port")
	}
	if c.KV == "nats" && strings.HasPrefix(c.Protoflow.PubSubSystem, "nats") && !strings.HasSuffix(c.KVURL, ":4223") {
		t.Error("shared NATS port")
	}
}

func TestToolsAndImplicitFeatures(t *testing.T) {
	for _, tool := range DeveloperTools {
		t.Run(tool.ID, func(t *testing.T) {
			p := project(t, "minimal")
			if tool.ID == "adminer" {
				p.SelectDatabase("mysql")
			}
			if tool.ID == "redis-commander" {
				p.KV = "valkey"
			}
			p.Tools = []string{tool.ID}
			checkIntegrations(t, p)
		})
	}
	p, err := DecodeProject([]byte("name: shop\ntemplate: minimal\ndatabase: postgres\nkv: redis\ntools: [mailpit,s3,adminer,redis-commander,jaeger,grafana]\nfeatures:\n  kv_api: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !p.WithDatabase || !p.WithAPIWeaver || !p.WithKVAPI || !p.MetricsEnabled || !p.WithOTEL || !p.Tool("prometheus") || len(p.Dependencies()) != 9 {
		t.Fatalf("missing dependency: %+v", p)
	}
	checkIntegrations(t, p)
}

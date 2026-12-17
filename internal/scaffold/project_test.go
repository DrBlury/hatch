package scaffold

import (
	"bytes"
	"go/format"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/serviceconfig"
	"gopkg.in/yaml.v3"
)

func project(t *testing.T, name string) Project {
	t.Helper()
	p, err := Preset(name)
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName = "shop"
	p.Module = "example.com/team/shop"
	return p
}
func render(t *testing.T, name string) Files {
	t.Helper()
	files, err := project(t, name).Render()
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestTemplatesAndTransports(t *testing.T) {
	versions := hatchLibraryVersions(t)
	for _, s := range Starters {
		for _, transport := range serviceconfig.Transports {
			t.Run(s.Name+"/"+transport, func(t *testing.T) {
				p := project(t, s.Name)
				p.Transport = transport
				f, err := p.Render()
				if err != nil {
					t.Fatal(err)
				}
				checkLibraryVersions(t, p, f, versions)
				checkGeneratedGuides(t, f)
				for _, name := range []string{"main.go", "go.mod", "internal/eventcontract/contract_test.go", AsyncAPIFile, ".gitignore", ".dockerignore", "taskfile.yml", ".pre-commit-config.yaml", "Dockerfile", "docker-compose.yml", ".github/workflows/ci.yml", Manifest, ".env", ".env.example", registry, "internal/app/app.go", "internal/app/bootstrap.go", "internal/app/config.go", "internal/usecase/usecase.go", "internal/events/events_setup.go", "internal/events/config.go", "internal/events/validator.go", "cmd/try/main.go", "internal/tryflow/try_test.go"} {
					if len(f[name]) == 0 {
						t.Errorf("%s missing or empty", name)
					}
				}
				for name, want := range map[string]bool{
					"api/spec.go": p.WithAPIWeaver, "internal/server/server.go": p.WithAPIWeaver,
					"api/resources/probes/readyz.yml": p.WithInfraEndpoints, "handlers/worker.go": p.Worker(),
					"handlers/example.go": p.Examples(), "internal/simulator/simulator.go": p.WithSimulator,
					"handlers/orders.go": p.Orders(), "internal/database/db.go": p.WithDatabase,
					"pkg/logging/logging.go": p.WithOTEL, "pkg/logging/metrics/metrics.go": p.WithOTEL, "pkg/logging/tracing/tracing.go": p.WithOTEL,
				} {
					if _, ok := f[name]; ok != want {
						t.Errorf("%s present=%v, want %v", name, ok, want)
					}
				}
				for _, file := range f.Names() {
					data := f[file]
					switch filepath.Ext(file) {
					case ".go":
						formatted, err := format.Source(data)
						if err != nil || !bytes.Equal(formatted, data) {
							t.Errorf("format %s: %v", file, err)
						}
					case ".yml", ".yaml":
						var y any
						if err := yaml.Unmarshal(data, &y); err != nil {
							t.Errorf("invalid %s: %v", file, err)
						}
					}
				}
				if !bytes.Contains(f["go.mod"], []byte("module "+p.Module)) || !bytes.Contains(f["main.go"], []byte(p.Module+"/internal/app")) {
					t.Fatal("module path was ignored")
				}
				if !bytes.Contains(f["main.go"], []byte("app.LoadConfig")) || !bytes.Contains(f["main.go"], []byte("app.Run")) {
					t.Fatal("missing startup")
				}
				if !bytes.Contains(f[".env"], []byte("PUB_SUB_SYSTEM="+transport+"\n")) || !bytes.Equal(f[".env"], f[".env.example"]) {
					t.Fatal("environment mismatch")
				}
				if !bytes.Contains(f["README.md"], []byte("# shop")) || !bytes.Contains(f["README.md"], []byte(transport)) {
					t.Fatal("README omits project or transport")
				}
				if bytes.Contains(f["docker-compose.yml"], []byte("\n  broker:")) != p.Broker() {
					t.Fatal("wrong broker selection")
				}
				if bytes.Contains(f["Dockerfile"], []byte("CGO_ENABLED=1")) != (transport == "sqlite") {
					t.Fatal("wrong sqlite build settings")
				}
				decoded, err := DecodeProject(f[Manifest])
				if err != nil || !reflect.DeepEqual(decoded, p) {
					t.Fatalf("round trip: %+v %v", decoded, err)
				}
				dir := t.TempDir()
				if err = f.WriteNew(dir); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PUB_SUB_SYSTEM", p.Transport)
				cfg, err := serviceconfig.Load(filepath.Join(dir, ".env"), p.Defaults(), false)
				if err != nil {
					t.Fatal(err)
				}
				if cfg.Protoflow.PubSubSystem != p.Transport {
					t.Fatal("transport mismatch")
				}
			})
		}
	}
}

func TestProjectBoundaries(t *testing.T) {
	for _, name := range []string{"", ".", "..", "a.b", "-opt", "/app", "my/service", "bad name", `bad\path`, "a;touch", "a|b", "*", "\"", "a\nb", "<x>", "NUL", "COM1", strings.Repeat("x", 64)} {
		if err := ValidateName(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, name := range []string{"app", "my-app", "orders", "my_app", "service123"} {
		if err := ValidateName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, module := range []string{"../other", "a\nrequire example.com/other v0.1.0", "go/../bad", "bad module", "example.com/Bad@v1", "a\";"} {
		p := project(t, "minimal")
		p.Module = module
		if _, err := p.Render(); err == nil {
			t.Errorf("accepted invalid module %q", module)
		}
	}
	for _, in := range []string{"template: unknown", "template: orders\nunknown: 1", "template: api\nfeatures:\n  foobar: true", "template: api\n---\nname: hidden", "template: api\ntemplate: worker"} {
		if _, err := DecodeProject([]byte(in)); err == nil {
			t.Errorf("bad manifest: %q", in)
		}
	}
	if _, err := LoadProject(filepath.Join(t.TempDir(), "absent")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

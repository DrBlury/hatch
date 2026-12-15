package scaffold

import (
	"bytes"
	"reflect"
	"testing"
)

func TestRecipeReplay(t *testing.T) {
	f := render(t, "orders")
	for _, change := range []Change{
		Handler{Name: "Payment", Type: "json", Consume: "payment.in", Publish: "payment.out"}.Add,
		Handler{Name: "Archive", Type: "raw", Consume: "payment.out"}.Add,
		Schema{Name: "Ticket", Properties: "id:string:required,count:integer"}.Add,
		Endpoint{Name: "Tickets", Method: "post", Request: "Ticket", Path: "/tickets", Publish: "payment.in"}.Add,
		Endpoint{Name: "Tickets", Method: "get", Path: "/tickets/{id}"}.Add,
	} {
		if err := change(f); err != nil {
			t.Fatal(err)
		}
	}
	p, err := DecodeProject(f[Manifest])
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f, replayed) {
		for name, data := range f {
			if !bytes.Equal(data, replayed[name]) {
				t.Errorf("different after replay: %s", name)
			}
		}
	}
}

func TestOptionalFeatures(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.WithExamples = true
	p.WithSimulator = true
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"handlers/example.go", "handlers/simulator_handler.go", "api/spec.go"} {
		if len(f[name]) == 0 {
			t.Errorf("missing %s", name)
		}
	}
	for _, key := range []string{"MONGO_URL", "TRACING_ENABLED", "WEBUI_ENABLED=true", "METRICS_ENABLED=true"} {
		if bytes.Contains(f[".env"], []byte(key)) {
			t.Errorf("unexpected setting %s", key)
		}
	}
	if bytes.Contains(f["go.mod"], []byte("mongo-driver")) || bytes.Contains(f["go.mod"], []byte("otlp")) {
		t.Fatal("optional dependencies included")
	}
	if bytes.Contains(f["api/resources/_index.yml"], []byte("/readyz")) {
		t.Fatal("probes requested implicitly")
	}
	p.WithAPIWeaver = false
	p.WithInfraEndpoints = true
	if err = p.Validate(); err == nil {
		t.Fatal("accepted probes without API")
	}
}

func TestRenderErrors(t *testing.T) {
	for _, src := range []string{"{{.Missing}}", "{{.Bad", "package bad !"} {
		if err := (Files{}).render("test.go", []byte(src), Project{}); err == nil {
			t.Errorf("accepted bad template %q", src)
		}
	}
	for _, file := range []string{"../escaped.go", "/absolute.txt", "C:/temp/file", "templates/../../x"} {
		if err := (Files{}).set(file, nil); err == nil {
			t.Errorf("accepted %s", file)
		}
	}
}

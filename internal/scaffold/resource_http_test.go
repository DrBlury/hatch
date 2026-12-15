package scaffold

import (
	_ "embed"
	"os"
	"os/exec"
	"testing"

	"github.com/drblury/hatch/internal/gomodule"
	"gopkg.in/yaml.v3"
)

type resourceResponse struct {
	Headers map[string]any
	Content map[string]struct {
		Schema struct {
			Ref string `yaml:"$ref"`
		}
	}
}

type resourceOperation struct {
	Publish   *string `yaml:"x-hatch-publish"`
	Responses map[string]resourceResponse
}

func TestResourceProblemContracts(t *testing.T) {
	for _, topic := range []string{"", "tickets.changed"} {
		p := project(t, "minimal")
		p.WithAPIWeaver = true
		p.Resources = []Resource{{Name: "Ticket", Properties: "title:string:required", Publish: topic}}
		plan, err := p.Render()
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"collection", "item"} {
			var operations struct {
				Get, Post, Put, Delete *resourceOperation
			}
			if err := yaml.Unmarshal(plan[resources+"custom/ticket_"+kind+".yml"], &operations); err != nil {
				t.Fatal(err)
			}
			checkResourceOperation(t, "get", operations.Get, "")
			if kind == "collection" {
				checkResourceOperation(t, "post", operations.Post, topic)
			} else {
				checkResourceOperation(t, "put", operations.Put, topic)
				checkResourceOperation(t, "delete", operations.Delete, topic)
			}
		}
	}
}

func checkResourceOperation(t *testing.T, method string, op *resourceOperation, topic string) {
	t.Helper()
	if op == nil {
		t.Fatalf("missing %s operation", method)
	}
	if (op.Publish != nil) != (topic != "") || op.Publish != nil && *op.Publish != topic {
		t.Errorf("%s should publish to %q", method, topic)
	}
	responses := op.Responses
	if responses["503"].Content == nil || (method == "post" || method == "put") && (responses["413"].Content == nil || responses["415"].Content == nil) {
		t.Errorf("%s is missing failure responses", method)
	}
	for status, response := range responses {
		if response.Headers["X-Request-ID"] == nil {
			t.Errorf("%s %s has no request ID", method, status)
		}
		if status < "400" {
			continue
		}
		problem := response.Content["application/problem+json"]
		if problem.Schema.Ref != "../../schemas/_index.yml#/ProblemDetails" {
			t.Errorf("%s %s lacks the shared problem schema", method, status)
		}
	}
}

//go:embed testdata/resource_service_test.go
var resourceServiceTest []byte

// Build the real generated app with an in-process producer. This exercises
// both the OpenAPI middleware and handler failures without starting a broker.
func TestGeneratedResourceHTTP(t *testing.T) {
	if testing.Short() {
		t.Skip("requires the Go toolchain and generated service dependencies")
	}
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Resources = []Resource{{Name: "Ticket", Properties: "title:string:required", Publish: "tickets.changed"}}
	p.Endpoints = []Endpoint{{Name: "Import", Path: "/intake", Method: "post", RequestBody: true, Publish: "intake.submitted"}}
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	plan["internal/app/resource_service_test.go"] = resourceServiceTest
	dir := t.TempDir()
	if err = plan.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	if err := gomodule.Tidy(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-mod=readonly", "-count=1", "-timeout=90s", "./api", "./internal/resource", "./internal/app")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated HTTP tests failed: %v\n%s", err, output)
	}
}

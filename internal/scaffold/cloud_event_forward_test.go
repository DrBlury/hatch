package scaffold

import (
	_ "embed"
	"os"
	"os/exec"
	"testing"

	"github.com/drblury/hatch/internal/gomodule"
)

//go:embed testdata/cloud_event_forward_test.go
var cloudEventForwardTest []byte

// Exercise the generated relay with the pinned Protoflow library. Checking
// the declared output alone cannot catch leaked delivery state.
func TestGeneratedCloudEventForwarding(t *testing.T) {
	if testing.Short() {
		t.Skip("requires the Go toolchain and generated service dependencies")
	}
	p := project(t, "minimal")
	p.Handlers = []Handler{{Name: "Forward", Type: "cloudevents", Consume: "incoming", Publish: "outgoing"}}
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	plan["handlers/forward_test.go"] = cloudEventForwardTest
	dir := t.TempDir()
	if err = plan.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	if err := gomodule.Tidy(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-mod=readonly", "-count=1", "-timeout=90s", "./handlers")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated CloudEvent tests failed: %v\n%s", err, output)
	}
}

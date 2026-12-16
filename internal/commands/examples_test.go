package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestPublishedRecipes(t *testing.T) {
	dir, err := filepath.Abs("../../examples")
	if err != nil {
		t.Fatal(err)
	}
	recipes, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil || len(recipes) < 3 {
		t.Fatalf("missing examples: %v", err)
	}
	for _, path := range recipes {
		t.Run(filepath.Base(path), func(t *testing.T) {
			p, err := scaffold.LoadProject(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Chdir(t.TempDir())
			planned := runCLI(t, "contracts", "--from", path, "--json")
			args := []string{"init", "--from", path}
			if testing.Short() {
				args = append(args, "--skip-tidy")
			}
			runCLI(t, args...)
			t.Chdir(p.ProjectName)
			if actual := runCLI(t, "contracts", "--json"); actual != planned {
				t.Fatalf("installed contracts differ from the recipe: %s vs %s", actual, planned)
			}
			runCLI(t, "doctor", "--skip-tests")
			if testing.Short() {
				return
			}
			runCLI(t, "doctor")
			sample := strings.TrimPrefix(p.SampleMessage(), "hatch try ")
			topic, value, found := strings.Cut(sample, " --data ")
			if p.Scenario != "" {
				if sample != p.ScenarioTopic()+" --example" {
					t.Fatal("missing scenario sample")
				}
				out := runCLI(t, "try", p.ScenarioTopic(), "--example")
				if !strings.Contains(out, "Handled locally") {
					t.Fatal(out)
				}
				return
			}
			if !found {
				t.Fatal("missing example command")
			}
			out := runCLI(t, "try", topic, "--data", strings.Trim(value, "'"))
			if !strings.Contains(out, "Handled locally") {
				t.Fatal(out)
			}
			if p.ParcelContract() {
				if _, err := execute(t, "try", "scans.drop", "--data", `{"trackingId":"CX-1050","depot":"CGN","pieces":-1}`); err == nil {
					t.Error("broker-only delivery accepted negative pieces")
				}
				for _, input := range []string{"scans.drop", "scans.pickup"} {
					trace := runCLI(t, "try", input, "--example")
					for _, want := range []string{"scans.tracking", "scans.audit", "trackingId"} {
						if !strings.Contains(trace, want) {
							t.Fatalf("missing %s: %s", want, trace)
						}
					}
				}
			}
			if p.ProjectName == "relay" && !strings.Contains(out, "outbound.events") {
				t.Fatal(out)
			}
			if p.ProjectName == "support" && !strings.Contains(out, "audit.in") {
				t.Fatal(out)
			}
			if p.ProjectName == "fulfillment" {
				if !strings.Contains(out, "3897") {
					t.Fatal(out)
				}
				out = runCLI(t, "try", "shipments.in", "--data", `{"order_id":"1","tracking_number":"abc"}`)
				if !strings.Contains(out, "shipments.dispatched") {
					t.Fatal(out)
				}
			}
			if _, err := os.Stat("go.sum"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

package scaffold

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestHandlerRouteVersion(t *testing.T) {
	const oldMod = "module relay\nrequire github.com/drblury/protoflow v0.5.1\n"
	for _, tt := range []struct {
		mod string
		ok  bool
	}{
		{strings.Replace(oldMod, "v0.5.1", routeVersion, 1), true},
		{strings.Replace(oldMod, "v0.5.1", routeUpgrade, 1), true},
		{strings.Replace(oldMod, "v0.5.1", "v0.6.0", 1), true},
		{oldMod + "replace github.com/drblury/protoflow => ../protoflow\n", true},
		{oldMod + "replace github.com/drblury/protoflow v0.4.0 => ../protoflow\n", false},
		{oldMod + "replace github.com/drblury/protoflow => github.com/drblury/protoflow v0.4.0\n", false},
	} {
		if err := checkRouteVersion([]byte(tt.mod)); (err == nil) != tt.ok {
			t.Errorf("version check for %s: %v", tt.mod, err)
		}
	}
}

func TestHandlerTopicValidation(t *testing.T) {
	for _, tt := range []struct{ consume, publish, message string }{
		{"", "out", "--consume"},
		{"in, ", "", "--consume topic 2"},
		{"in", "first,,last", "--publish topic 2"},
		{"in,in", "", "duplicate --consume"},
		{"in", "b, b", "duplicate --publish"},
		{"in,other", "out,other", "loop"},
		{"in,orders.*", "out", "--consume topic 2"},
	} {
		h := Handler{Name: "Route", Type: "json", Consume: tt.consume, Publish: tt.publish}
		if err := h.Validate(); err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%+v: got %v, want %q", h, err, tt.message)
		}
	}
}

func TestHandlerRouteGraph(t *testing.T) {
	f := render(t, "minimal")
	// Both sides of the fan-out can converge on a shared destination.
	for _, h := range []Handler{
		{Name: "Route", Type: "json", Consume: "web,store", Publish: "left,right"},
		{Name: "Left", Type: "raw", Consume: "left", Publish: "merged"},
		{Name: "Right", Type: "json", Consume: "right,extra", Publish: "audit,merged"},
	} {
		if err := h.Add(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ consume, publish, message string }{
		{"unused,store", "", "already has a consumer"},
		{"unused,merged", "archive,store", "loop"},
		{"audit", "store", "loop"},
	} {
		h := Handler{Name: "Next", Type: "json", Consume: tt.consume, Publish: tt.publish}
		if err := h.Add(f); err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("got %v, want %q", err, tt.message)
		}
	}
	if err := (Handler{Name: "Next", Type: "json", Consume: "merged,audit"}).Add(f); err != nil {
		t.Fatal(err)
	}
}

func TestHandlerRoutesRespectScenarioJournal(t *testing.T) {
	p, err := ScenarioProject("inventory", "local")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "stock", "stock"
	for _, h := range []Handler{
		{Name: "Audit", Type: "json", Consume: "incoming, " + p.ScenarioTopic()},
		{Name: "Audit", Type: "json", Consume: "incoming", Publish: "outgoing," + p.ScenarioTopic()},
	} {
		p.Handlers = []Handler{h}
		if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "command journal") {
			t.Fatalf("journal accepted %+v: %v", h, err)
		}
	}
}

func TestHandlerRouteContracts(t *testing.T) {
	for _, kind := range HandlerKinds {
		t.Run(kind, func(t *testing.T) {
			p := project(t, "minimal")
			p.Handlers = []Handler{
				{Name: "Merge", Type: kind, Consume: "web, shop", Publish: "stock, audit"},
				{Name: "Observe", Type: kind, Consume: "stock,audit"},
			}
			plan, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(plan[registry], []byte(`Expect("web", "shop")`)) || !strings.HasPrefix(p.SampleMessage(), "hatch try web ") {
				t.Fatalf("expected two subscriptions and a runnable example: %s\n%s", plan[registry], p.SampleMessage())
			}
			report, err := p.EventReport()
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Channels) != 4 || len(report.Operations) != 6 {
				t.Fatalf("got %d topics, %d operations", len(report.Channels), len(report.Operations))
			}
			for _, name := range []string{"web", "shop"} {
				if got := report.Destinations(name); !slices.Equal(got, []string{"stock", "audit"}) {
					t.Errorf("destinations of %s: %v", name, got)
				}
				sample, err := report.TryInput(name)
				if err != nil || sample.Data == "" || sample.Cloud != (kind == "cloudevents") {
					t.Errorf("example for %s: %+v, %v", name, sample, err)
				}
			}
			for _, name := range []string{"stock", "audit"} {
				if got := report.Upstream(name); !slices.Equal(got, []string{"shop", "web"}) {
					t.Errorf("inputs of %s: %v", name, got)
				}
			}
			dir := t.TempDir()
			if err := plan.WriteNew(dir); err != nil {
				t.Fatal(err)
			}
			if err := CheckEvents(dir, plan); err != nil {
				t.Fatal(err)
			}
			for _, tt := range []struct{ file, from, to string }{
				{"handlers/merge.go", `"shop"`, `"kiosk"`},
				{"handlers/merge.go", `"stock", "audit"`, `"audit", "stock"`},
				{"handlers/observe.go", `"audit"`, `"elsewhere"`},
				{"handlers/observe.go", `Inputs:`, `Outputs: destinations(), Inputs:`},
				{registry, `"shop"`, `"elsewhere"`},
			} {
				f := maps.Clone(plan)
				f[tt.file] = bytes.Replace(f[tt.file], []byte(tt.from), []byte(tt.to), 1)
				dir := t.TempDir()
				if err := f.WriteNew(dir); err != nil {
					t.Fatal(err)
				}
				if err := CheckEvents(dir, plan); err == nil {
					t.Errorf("missed drift in %s from %s to %s", tt.file, tt.from, tt.to)
				}
			}
		})
	}
}

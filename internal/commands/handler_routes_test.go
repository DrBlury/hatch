package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/ui"
)

func TestMultiTopicUpgradeGuidance(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "relay", "--template", "minimal", "--skip-tidy")
	t.Chdir("relay")
	const oldMod = "module relay\nrequire github.com/drblury/protoflow v0.5.1\n"
	if err := os.WriteFile("go.mod", []byte(oldMod), 0600); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "add", "Old", "-c", "one")
	request := ui.Request{Action: "add", Handler: scaffold.Handler{Name: "Route", Type: "json", Consume: "two,three"}}
	_, previewErr := preview(request)
	_, cliErr := execute(t, "add", "Route", "-t", "json", "-c", "two,three")
	for _, err := range []error{previewErr, cliErr} {
		if err == nil || !strings.Contains(err.Error(), "go get github.com/drblury/protoflow@v1.0.0") {
			t.Errorf("no migration guidance: %v", err)
		}
	}
	if _, err := os.Stat("handlers/route.go"); !os.IsNotExist(err) {
		t.Fatal("added an incompatible handler")
	}
	runCLI(t, "contracts")
}

func TestAddMultipleHandlerTopics(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "relay", "--template", "minimal", "--skip-tidy")
	t.Chdir("relay")
	runCLI(t, "add", "Route", "--type", "json", "--consume", "orders.web, orders.shop", "--publish", "stock.reserve", "--publish", "audit.orders")
	runCLI(t, "handler", "add", "Observe", "-t", "json", "-c", "stock.reserve", "-c", "audit.orders", "-p", "one,two")
	var p scaffold.Project
	if err := json.Unmarshal([]byte(runCLI(t, "inspect", "--json")), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Handlers) != 2 || p.Handlers[0].Consume != "orders.web,orders.shop" || p.Handlers[0].Publish != "stock.reserve,audit.orders" ||
		p.Handlers[1].Consume != p.Handlers[0].Publish || p.Handlers[1].Publish != "one,two" {
		t.Fatalf("unexpected recipe: %+v", p.Handlers)
	}
	output := runCLI(t, "events")
	for _, line := range []string{"forward   stock.reserve, audit.orders", "from      orders.shop, orders.web", "forward   one, two"} {
		if !strings.Contains(output, line) {
			t.Errorf("missing %q in %s", line, output)
		}
	}
	runCLI(t, "events", "--check")
	runCLI(t, "contracts")
	snapshot := func() string {
		t.Helper()
		var files strings.Builder
		for _, path := range []string{scaffold.Manifest, scaffold.AsyncAPIFile, "handlers/registry.go"} {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			files.Write(data)
		}
		return files.String()
	}
	before := snapshot()
	runCLI(t, "add", "Next", "-c", "one,two", "-p", "a,b", "--dry-run")
	for _, tt := range []struct{ consume, publish, message string }{
		{"one,two", "three,orders.shop", "loop"},
		{"unused,orders.shop", "three", "already has a consumer"},
	} {
		if _, err := execute(t, "add", "Next", "-c", tt.consume, "-p", tt.publish); err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("got %v, want %q", err, tt.message)
		}
	}
	if _, err := os.Stat("handlers/next.go"); !os.IsNotExist(err) || snapshot() != before {
		t.Fatal("dry run or rejected handler changed the service")
	}
}

func TestGeneratedMultiTopicService(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated Go project and runs its handlers")
	}
	t.Setenv("GOWORK", "off")
	t.Chdir(t.TempDir())
	runCLI(t, "init", "relay", "--template", "minimal", "--with-api", "--with-probes", "--skip-tidy")
	t.Chdir("relay")
	// Link the JSON inputs to real HTTP schemas. Both sources must offer
	// the same usable sample, even after adding a multi-topic consumer.
	runCLI(t, "api", "generate-schema", "Purchase", "--type", "requests", "--properties", "id:string:required,quantity:integer:required")
	for _, origin := range []string{"web", "shop"} {
		runCLI(t, "api", "add-endpoint", "Submit"+origin, "--method", "post", "--path", "/"+origin, "--request", "Purchase", "--publish", "json."+origin)
	}
	for _, kind := range scaffold.HandlerKinds {
		outputs := kind + ".stock," + kind + ".audit"
		if kind == "json" {
			// Exercise independent fan-in and fan-out registrations as well as
			// the combined form used by the other message formats.
			runCLI(t, "add", "Broadcast", "-t", "json", "-c", "json.normalized", "-p", outputs)
			outputs = "json.normalized"
		}
		runCLI(t, "add", "Merge"+kind, "--type", kind, "-c", kind+".web,"+kind+".shop", "-p", outputs)
		runCLI(t, "add", "Observe"+kind, "--type", kind, "-c", kind+".stock,"+kind+".audit")
	}
	runCLI(t, "contracts")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	if err := gomodule.Tidy(ctx, "."); err != nil {
		t.Fatal(err)
	}
	check := exec.CommandContext(ctx, "go", "test", "-mod=readonly", "./internal/eventcontract")
	if output, err := check.CombinedOutput(); err != nil {
		t.Fatalf("embedded contract test: %v\n%s", err, output)
	}
	checkLiveHandlerRoutes(t, ctx, buildGeneratedService(t))
	for _, kind := range scaffold.HandlerKinds {
		for _, origin := range []string{"web", "shop"} {
			input := kind + "." + origin
			trace := runCLI(t, "try", input, "--example")
			topics := []string{input}
			if kind == "json" {
				topics = append(topics, "json.normalized")
				if strings.Count(trace, `"quantity"`) != 4 {
					t.Fatalf("expected the HTTP sample at each stage:\n%s", trace)
				}
			}
			prev := -1
			for _, name := range append(topics, kind+".stock", kind+".audit") {
				mark := "→ " + name + " "
				idx := strings.Index(trace, mark)
				if idx <= prev || strings.Count(trace, mark) != 1 {
					t.Fatalf("expected a single ordered publication for %s:\n%s", name, trace)
				}
				prev = idx
			}
			if !strings.Contains(trace, "Handled locally") {
				t.Errorf("did not finish processing %s: %s", input, trace)
			}
		}
	}
}

// Inspect the unmodified generated handlers' structured logs locally. A 202
// alone only proves that the endpoint published to the first topic.
func checkLiveHandlerRoutes(t *testing.T, ctx context.Context, binary string) {
	t.Helper()
	log, err := os.CreateTemp(t.TempDir(), "deliveries")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	port, stop := startGeneratedService(t, ctx, ".", binary, log)
	defer stop()
	api := &localAPI{address: "127.0.0.1:" + port, client: http.Client{
		Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
	}}
	want := map[string]int{}
	for _, origin := range []string{"web", "shop"} {
		data := `{"id":"` + origin + `","quantity":2}`
		reply, err := api.expect(ctx, "POST", "/"+origin, data, "", http.StatusAccepted)
		if err != nil || reply.header.Get("Hatch-Event") != "published" || !sameDocument(reply.body, []byte(data)) {
			t.Fatalf("expected a published order from %s: %v", origin, err)
		}
		for _, topic := range []string{origin, "normalized", "stock", "audit"} {
			want["json."+topic]++
		}
		deadline := time.Now().Add(8 * time.Second)
		for {
			raw, err := os.ReadFile(log.Name())
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]int{}
			for line := range bytes.Lines(raw) {
				var record struct{ Msg, Topic string }
				if json.Unmarshal(line, &record) == nil && strings.HasPrefix(record.Msg, "Processed ") {
					got[record.Topic]++
				}
			}
			if maps.Equal(got, want) {
				break
			}
			if ctx.Err() != nil || time.Now().After(deadline) {
				t.Fatalf("after %s, processed counts %v, want %v", origin, got, want)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
}

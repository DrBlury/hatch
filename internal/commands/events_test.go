package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestStarterEventExamplesAndDrift(t *testing.T) {
	examples := map[string][]string{
		"minimal":  nil,
		"worker":   {"jobs.in"},
		"api":      {"example.input", "example.output"},
		"orders":   {"orders.created", "orders.priced"},
		"pipeline": {"simulator.input", "simulator.output"},
		"catalog":  {"products.changed"},
		"cache":    {"cache.put", "cache.stored"},
	}
	for _, starter := range scaffold.StarterNames() {
		t.Run(starter, func(t *testing.T) {
			t.Chdir(t.TempDir())
			runCLI(t, "init", "service", "--template", starter, "--skip-tidy")
			t.Chdir("service")
			original := runCLI(t, "events", "--check", "--json")
			topics, known := examples[starter]
			if !known {
				t.Fatal("add this starter to the example coverage table")
			}
			if len(topics) == 0 {
				if _, err := execute(t, "events", "--example", "jobs.in"); err == nil {
					t.Fatal("empty service returned an example")
				}
			}
			for _, name := range topics {
				var payload map[string]any
				body := runCLI(t, "events", "--example", name)
				if err := json.Unmarshal([]byte(body), &payload); err != nil || len(payload) == 0 {
					t.Fatalf("%s example: %q, %v", name, body, err)
				}
				if name == "cache.stored" && (len(payload) != 1 || payload["key"] == nil) {
					t.Errorf("cache notification must include only the key: %s", body)
				}
			}
			if err := os.WriteFile(scaffold.AsyncAPIFile, []byte("{}"), 0644); err != nil {
				t.Fatal(err)
			}
			if out, err := execute(t, "events", "--check", "--json"); err == nil || out != "" {
				t.Fatalf("drift must fail without exporting stale JSON: %q, %v", out, err)
			}
			runCLI(t, "events", "--write")
			if got := runCLI(t, "events", "--check", "--json"); got != original {
				t.Fatal("regeneration changed a stable contract")
			}
		})
	}
}

func TestEventExportAndServiceEdits(t *testing.T) {
	recipe, err := filepath.Abs("../../examples/fulfillment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	export := runCLI(t, "events", "--from", recipe, "--json")
	if !json.Valid([]byte(export)) || !strings.Contains(export, "tracking_number") {
		t.Fatal("recipe export did not include the shipment contract")
	}
	if files, err := os.ReadDir("."); err != nil || len(files) > 0 {
		t.Fatalf("export wrote files: %v %v", files, err)
	}
	runCLI(t, "init", "--from", recipe, "--skip-tidy")
	t.Chdir("fulfillment")
	if err := os.Remove(".env"); err != nil {
		t.Fatal(err)
	}
	if got := runCLI(t, "events", "--check", "--json"); got != export {
		t.Fatal("recipe export and embedded events differ")
	}
	var shipment map[string]string
	sample := runCLI(t, "events", "--check", "--example", "shipments.in")
	if err := json.Unmarshal([]byte(sample), &shipment); err != nil || shipment["tracking_number"] == "" || shipment["order_id"] == "" {
		t.Fatalf("invalid example: %s (%v)", sample, err)
	}
	for _, topic := range []string{"shipments.dispatched", "unregistered"} {
		if _, err := execute(t, "events", "--example", topic); err == nil {
			t.Fatalf("invented a sample for %q", topic)
		}
	}
	report := runCLI(t, "events")
	for _, s := range []string{"send", "receive", "POST /shipments", "handler dispatch", "handler shipmentlog"} {
		if !strings.Contains(report, s) {
			t.Errorf("missing %q in %s", s, report)
		}
	}
	runCLI(t, "api", "add-resource", "Ticket", "--properties", "title:string:required", "--publish", "tickets.changed")
	runCLI(t, "add", "Notify", "--consume", "tickets.changed", "--publish", "notifications.out", "--type", "json")
	runCLI(t, "api", "generate-schema", "Delivery", "--properties", "carrier:string:required")
	runCLI(t, "api", "add-endpoint", "Deliver", "--method", "post", "--request", "Delivery", "--publish", "delivery.in")
	t.Chdir(filepath.Join("internal", "app"))
	current := runCLI(t, "events", "--check", "--json")
	for _, s := range []string{"send.tickets.changed", "receive.tickets.changed", "send.notifications.out", "send.delivery.in", "POST /deliver", "carrier"} {
		if !strings.Contains(current, s) {
			t.Errorf("service edits did not update %q", s)
		}
	}
	if got := runCLI(t, "events", "--write"); !strings.Contains(got, "Already up to date") {
		t.Fatal(got)
	}
}

func TestEventsDriftAndRegeneration(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "service", "--template", "worker", "--skip-tidy")
	t.Chdir("service")
	read := func(file string) string {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	original, recipe := read(scaffold.AsyncAPIFile), read(scaffold.Manifest)
	const edited = `{"manual": true}`
	write(scaffold.AsyncAPIFile, edited)
	for _, args := range [][]string{
		{"events", "--check"}, {"doctor", "--skip-tests"},
		{"add", "Route", "--type", "json", "--consume", "other.in"},
	} {
		if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), "hatch events --write") {
			t.Fatalf("missing repair instructions for %v: %v", args, err)
		}
	}
	if preview := runCLI(t, "events", "--write", "--dry-run"); !strings.Contains(preview, scaffold.AsyncAPIFile) {
		t.Fatal(preview)
	}
	if read(scaffold.AsyncAPIFile) != edited || read(scaffold.Manifest) != recipe {
		t.Fatal("a stale contract was silently overwritten")
	}
	runCLI(t, "events", "--write")
	if read(scaffold.AsyncAPIFile) != original {
		t.Fatal("repair did not restore the embedded document")
	}
	runCLI(t, "events", "--check")
	handler := "handlers/worker.go"
	code := read(handler)
	write(handler, strings.ReplaceAll(code, "jobs.in", "wrong.in"))
	if _, err := execute(t, "events", "--check"); err == nil || !strings.Contains(err.Error(), "jobs.in") {
		t.Fatalf("missed changed subscription: %v", err)
	}
	write(handler, code)
	if err := os.RemoveAll(filepath.Dir(scaffold.AsyncAPIFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(t, "events", "--check"); err == nil {
		t.Fatal("missing files passed --check")
	}
	// Older projects can still run doctor and opt in without rewriting Go handlers.
	runCLI(t, "doctor", "--skip-tests")
	runCLI(t, "events", "--write")
	runCLI(t, "events", "--check")
	if read(handler) != code || read(scaffold.AsyncAPIFile) != original {
		t.Fatal("unexpected changes during migration")
	}
}

func TestEventsRejectAmbiguousFlagsAndSymlinks(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "service", "--template", "minimal", "--skip-tidy")
	t.Chdir("service")
	for _, flags := range [][]string{{"--check", "--write"}, {"--write", "--json"}, {"--dry-run"}, {"--from", "hatch.yaml", "--write"}} {
		if _, err := execute(t, append([]string{"events"}, flags...)...); err == nil {
			t.Errorf("accepted %v", flags)
		}
	}
	if err := os.Remove(scaffold.AsyncAPIFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../hatch.yaml", scaffold.AsyncAPIFile); err != nil {
		t.Skip(err)
	}
	if _, err := execute(t, "events", "--write"); err == nil || !strings.Contains(err.Error(), "non-regular") {
		t.Fatalf("followed a linked contract: %v", err)
	}
}

func TestTryExampleSuppliesPayloadAndCloudFlag(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GOPROXY", "off")
	p, _ := scaffold.Preset("orders")
	p.ProjectName, p.Module = "shop", "shop"
	p.Handlers = []scaffold.Handler{
		{Name: "Forward", Type: "cloudevents", Consume: "cloud.in"},
		{Name: "Relay", Type: "proto", Consume: "relay.in"},
		{Name: "Capture", Type: "raw", Consume: "capture.in", Publish: "invoice.in"},
		{Name: "Invoice", Type: "json", Consume: "invoice.in"},
		{Name: "Ledger", Type: "proto", Consume: "ledger.in", ProtoType: "example.com/accounts/pb.Entry"},
	}
	recipe, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	// Observe exactly what the command sends to the runner without loading
	// user code or fetching the generated module's dependencies.
	files := scaffold.Files{
		scaffold.Manifest:      recipe,
		"go.mod":               []byte("module shop\n\ngo 1.26.0\n"),
		"handlers/registry.go": []byte("package handlers\n"),
		"cmd/try/main.go": []byte(`package main
import ("fmt"; "io"; "os")
func main() {
 b, err := io.ReadAll(os.Stdin)
 if err != nil { panic(err) }
 fmt.Printf("%v %s", os.Args[1:], b)
}`),
	}
	if err := files.WriteNew("."); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ topic, prefix, field string }{
		{"orders.created", "[-- orders.created] ", "unit_price_cents"},
		{"cloud.in", "[-cloudevent -- cloud.in] ", "id"},
		{"relay.in", "[-- relay.in] ", "message"},
		{"capture.in", "[-- capture.in] ", "id"},
	} {
		run := runCLI(t, "try", tt.topic, "--example")
		data, found := strings.CutPrefix(run, tt.prefix)
		var payload map[string]any
		if !found || json.Unmarshal([]byte(data), &payload) != nil || payload[tt.field] == nil {
			t.Errorf("%s unexpected runner arguments or payload: %s", tt.topic, run)
		}
	}
	for _, args := range [][]string{
		{"orders.created", "--example", "--data", "{}"},
		{"cloud.in", "--example", "--cloudevent"},
		{"ledger.in", "--example"}, {"unknown", "--example"},
	} {
		if _, err := execute(t, append([]string{"try"}, args...)...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

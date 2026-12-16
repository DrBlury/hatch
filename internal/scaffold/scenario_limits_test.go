package scaffold

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/protoflow"
	"github.com/drblury/protoflow/journal"
	"github.com/getkin/kin-openapi/openapi3"
)

// Use the bounds published in each generated schema. Keep the command
// variants here in sync with the fields allowed by Command.Validate.
func largestCommand(t *testing.T, name string, raw []byte) map[string]any {
	t.Helper()
	var schema openapi3.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	fields := schema.Properties
	text := func(field, char string) string {
		return strings.Repeat(char, int(*fields[field].Value.MaxLength))
	}
	var cmd map[string]any
	switch name {
	case "inventory":
		lines := fields["items"].Value
		item := lines.Items.Value.Properties
		var items []any
		for i := range *lines.MaxItems {
			sku := fmt.Sprintf("%0*d", int(*item["sku"].Value.MaxLength), i)
			items = append(items, map[string]any{"sku": sku, "quantity": *item["quantity"].Value.Max})
		}
		cmd = map[string]any{"action": "hold", "reservation_id": text("reservation_id", "x"), "items": items}
	case "reconciliation":
		cmd = map[string]any{
			"action": "reverse_receipt", "currency": "EUR", "amount_cents": *fields["amount_cents"].Value.Max,
			"invoice_ref": text("invoice_ref", "i"), "receipt_ref": text("receipt_ref", "r"), "reversal_ref": text("reversal_ref", "v"),
		}
	case "rollout":
		cmd = map[string]any{
			"action": "plan", "baseline": text("baseline", "a"), "release": text("release", "b"), "actor": text("actor", "c"),
		}
	default:
		t.Fatalf("add a maximum-size command for %s", name)
	}
	if err := schema.VisitJSON(cmd); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func TestScenarioMessageLimits(t *testing.T) {
	for _, name := range ScenarioNames() {
		t.Run(name, func(t *testing.T) {
			p, err := ScenarioProject(name, "local")
			if err != nil {
				t.Fatal(err)
			}
			p.ProjectName, p.Module, p.Transport = "sample", "example.org/sample", "http"
			minimum := p.MinHTTPMessageBytes()
			p.Runtime.Settings = map[string]string{"message-limit": strconv.Itoa(minimum)}
			files := renderProfile(t, p)
			event := journal.Message[map[string]any]{
				ID: protoflow.NewEventID(), Scope: strings.Repeat("s", 64), Sequence: math.MaxInt64,
				Command: largestCommand(t, name, files["api/schemas/requests/Command.yml"]),
			}
			msg, err := protoflow.NewMessageFromJSON(&event, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(msg.Payload); got != minimum {
				t.Fatalf("largest event takes %d bytes, configured minimum is %d", got, minimum)
			}
			// Materialize the profile's private settings as hatch init does.
			// The rendered preview intentionally contains empty credentials.
			dir := t.TempDir()
			if err := files.WriteNew(dir); err != nil {
				t.Fatal(err)
			}
			env := readLocal(t, dir)
			if err = serviceconfig.ValidateFile(env, p.Defaults()); err != nil {
				t.Fatal(err)
			}
			tooSmall := strconv.Itoa(minimum - 1)
			p.Runtime.Settings["message-limit"] = tooSmall
			if err = p.Validate(); err == nil || !strings.Contains(err.Error(), "message-limit") || !strings.Contains(err.Error(), strconv.Itoa(minimum)) {
				t.Fatalf("recipe should explain the minimum: %v", err)
			}
			env["HTTP_MAX_MESSAGE_BYTES"] = tooSmall
			if err = serviceconfig.ValidateFile(env, p.Defaults()); err == nil || !strings.Contains(err.Error(), "HTTP_MAX_MESSAGE_BYTES") {
				t.Fatalf("runtime accepted an undersized transport: %v", err)
			}
			// A process override can select HTTP even in a service generated
			// for a different transport. Derive the bound from the scenario.
			p.Transport = "channel"
			env["PUB_SUB_SYSTEM"] = "channel"
			if err = serviceconfig.ValidateFile(env, p.Defaults()); err != nil {
				t.Fatal(err)
			}
			env["PUB_SUB_SYSTEM"] = "http"
			if err = serviceconfig.ValidateFile(env, p.Defaults()); err == nil || !strings.Contains(err.Error(), "HTTP_MAX_MESSAGE_BYTES") {
				t.Fatalf("HTTP override bypassed the minimum: %v", err)
			}
			env["HTTP_MAX_MESSAGE_BYTES"] = strconv.Itoa(minimum)
			env["POISON_QUEUE"] = p.ScenarioTopic()
			if err = serviceconfig.ValidateFile(env, p.Defaults()); err == nil || !strings.Contains(err.Error(), "POISON_QUEUE") {
				t.Fatalf("runtime accepted command topic for failed deliveries: %v", err)
			}
		})
	}
}

func TestPlainHTTPMessageLimit(t *testing.T) {
	p, err := Preset("minimal")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module, p.Transport = "sample", "example.org/sample", "http"
	p.Runtime.Settings = map[string]string{"message-limit": "1"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := serviceconfig.ValidateFile(map[string]string{
		"HTTP_MAX_MESSAGE_BYTES": "1", "POISON_QUEUE": "inventory.commands",
	}, p.Defaults()); err != nil {
		t.Fatal(err)
	}
}

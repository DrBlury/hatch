package scaffold

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestSubscriptionRouting(t *testing.T) {
	p := deployed(t, "minimal")
	p.Scaling = "idle"
	p.Handlers = []Handler{
		{Name: "Invoice", Type: "json", Consume: "orders.paid,returns", Publish: "billing.tasks", Subscription: "billing"},
		{Name: "Record", Type: "json", Consume: "orders.paid", Subscription: "audit"},
	}
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	queues := []string{"orders.paid.pfsub.audit", "orders.paid.pfsub.billing", "returns.pfsub.billing"}
	if !slices.Equal(p.ConsumerTopics(), queues) {
		t.Fatal(p.ConsumerTopics())
	}
	for _, q := range queues {
		if !bytes.Contains(plan[helmInputs], []byte(q)) || !bytes.Contains(plan[registry], []byte(q)) {
			t.Errorf("scaler or worker missing %q", q)
		}
	}
	doc, err := p.EventReport()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(doc.Destinations("orders.paid"), queues[:2]) || !slices.Equal(doc.Upstream(queues[0]), []string{"orders.paid"}) {
		t.Fatal(doc.Subscriptions)
	}
	in, err := doc.TryInput("orders.paid")
	if in.Data == "" || err != nil {
		t.Fatal(in, err)
	}
	if err = checkSubscriptions(plan[registry], plan[registry]); err != nil {
		t.Fatal(err)
	}
	modified := bytes.Replace(plan[registry], []byte(`"billing"`), []byte(`"renamed"`), 1)
	if err = checkSubscriptions(plan[registry], modified); err == nil {
		t.Fatal("subscription drift passed checks")
	}
	for _, handler := range []Handler{
		{Name: "Other", Type: "raw", Consume: "returns"},
		{Name: "Again", Type: "json", Consume: "orders.paid", Subscription: "audit"},
		{Name: "Circular", Type: "raw", Consume: "billing.tasks", Publish: "orders.paid"},
	} {
		dup := p
		dup.Handlers = append(slices.Clone(p.Handlers), handler)
		if _, err := dup.Render(); err == nil {
			t.Errorf("accepted conflict %+v", handler)
		}
	}
}

func TestSubscriptionExampleAcrossEncodings(t *testing.T) {
	p := deployed(t, "minimal")
	p.Handlers = []Handler{
		{Name: "Invoice", Type: "json", Consume: "orders.paid", Subscription: "billing"},
		{Name: "Record", Type: "proto", Consume: "orders.paid", Subscription: "audit"},
		{Name: "CopyRaw", Type: "raw", Consume: "orders.paid", Subscription: "copy"},
	}
	doc, err := p.EventReport()
	if err != nil {
		t.Fatal(err)
	}
	input, err := doc.TryInput("orders.paid")
	if err != nil || !strings.Contains(input.Data, `"id"`) || input.Cloud {
		t.Fatalf("expected a shared JSON example, got %+v %v", input, err)
	}
	for _, kind := range []string{"proto", "cloudevents"} {
		extra := Handler{Name: "Custom", Type: kind, Subscription: "custom", Consume: "orders.paid"}
		if kind == "proto" {
			extra.ProtoType = ParcelType
		}
		p.Handlers = append(p.Handlers[:3], extra)
		doc, err = p.EventReport()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = doc.TryInput("orders.paid"); err == nil {
			t.Errorf("%s input needs a deliberate choice", kind)
		}
	}
}

func TestSubscriptionSafety(t *testing.T) {
	base := Handler{Name: "Billing", Type: "json", Consume: "order.paid", Subscription: "billing"}
	for _, name := range []string{"pfsub", "9", "x.y", "Team", strings.Repeat("x", 64)} {
		h := base
		h.Subscription = name
		if h.Validate() == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, input := range []string{"a.pfsub.b", "b.pfsub", strings.Repeat("x", 250)} {
		h := base
		h.Consume = input
		if h.Validate() == nil {
			t.Errorf("accepted %q", input)
		}
	}
	p := project(t, "minimal")
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if err = base.Add(f); err == nil || !strings.Contains(err.Error(), "shared") {
		t.Fatal(err)
	}
	p.Handlers = []Handler{base}
	if _, err = p.Render(); err == nil {
		t.Fatal("local subscriptions would drop copies")
	}
	p = deployed(t, "orders")
	base.Consume = "orders.created"
	p.Handlers = []Handler{base}
	if _, err = p.Render(); err == nil {
		t.Fatal("built-in and grouped consumer conflict")
	}
}

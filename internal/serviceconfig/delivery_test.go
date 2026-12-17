package serviceconfig

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDeliveryRouteDefaultsAndLimits(t *testing.T) {
	r, err := (DeliveryRoute{Recipient: "north-us"}).Resolve()
	if err != nil || r.Policy != "review" || r.Attempts != 1 || r.Timeout != "5s" || r.Action != "post" || RecipientPrefix(r.Recipient) != "HATCH_DELIVERY_NORTH_US" {
		t.Fatalf("defaults: %+v %v", r, err)
	}
	safe, err := (DeliveryRoute{Recipient: "carrier", Policy: "idempotent", Timeout: "500ms"}).Resolve()
	if err != nil || safe.Attempts != 4 || safe.Timeout != "500ms" {
		t.Fatalf("idempotent defaults: %+v %v", safe, err)
	}
	for _, bad := range []DeliveryRoute{
		{}, {Recipient: "Billing"}, {Recipient: "first_two"}, {Recipient: "name-"}, {Recipient: strings.Repeat("a", 33)}, {Recipient: "https://url"},
		{Recipient: "x", Policy: "trust"}, {Recipient: "x", Policy: "review", Attempts: 2}, {Recipient: "x", Policy: "idempotent", Attempts: 17},
		{Recipient: "x", Action: "../billing"}, {Recipient: "x", Timeout: "10"}, {Recipient: "x", Timeout: "90ms"}, {Recipient: "x", Timeout: "6s"},
		{Recipient: "x", Fields: "amount"}, {Recipient: "x", Fields: "a=one,a=two"}, {Recipient: "x", Fields: "x=a..b"},
		{Recipient: "x", Fields: "x=foo,"}, {Recipient: "x", Fields: "x=bar,*=secret"}, {Recipient: "x", Fields: "=foo"},
		{Recipient: "x", Fields: "amount=" + strings.Repeat("nested.", 16) + "cents"},
	} {
		if _, err := bad.Resolve(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestDeliveryProjection(t *testing.T) {
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`{"customer":{"id":9007199254740997,"name":"private"},"price":{"cents":7,"currency":"EUR"},"other":"secret","items":[1,2]}`), &input); err != nil {
		t.Fatal(err)
	}
	r := DeliveryRoute{Recipient: "billing", Fields: "id=customer.id, lines=items,amount=price.cents"}
	for range 4 {
		out, err := r.Project(input)
		if err != nil || string(out) != `{"amount":7,"id":9007199254740997,"lines":[1,2]}` {
			t.Fatalf("projection changed: %s %v", out, err)
		}
	}
	for _, fields := range []string{"id=missing", "amount=price.value", "item=items.price", "amount=price.cents.missing"} {
		r.Fields = fields
		if data, err := r.Project(input); len(data) != 0 || err == nil || strings.Contains(err.Error(), "private") {
			t.Error("invalid mapping leaked data")
		}
	}
	r.Fields = ""
	if out, err := r.Project(input); err != nil || !strings.Contains(string(out), "private") {
		t.Error("full object option must be explicit in output")
	}
	input["other"] = json.RawMessage(`"` + strings.Repeat("x", 1<<20) + `"`)
	if _, err := r.Project(input); err == nil {
		t.Error("accepted oversized projection")
	}
	input["other"] = json.RawMessage(`"` + strings.Repeat("x", 600<<10) + `"`)
	r.Fields = "first=other,second=other"
	if _, err := r.Project(input); err == nil {
		t.Error("one input value expanded beyond the output limit")
	}
	if _, err := r.Project(nil); err == nil {
		t.Error("accepted null body")
	}
}

func TestDeliveryReviewsAreExplicit(t *testing.T) {
	rev := strings.Repeat("a", 64)
	if !(DeliveryReview{Action: "confirm", Revision: rev, Ticket: "OPS-8"}).Valid() {
		t.Fatal("valid review rejected")
	}
	for _, bad := range []DeliveryReview{
		{Action: "resolve", Revision: rev, Ticket: "OPS-8"},
		{Action: "retry", Revision: rev, Ticket: "private notes"},
		{Action: "retry", Revision: rev, Ticket: "\u001b[0m"},
		{Action: "confirm", Revision: rev[:32], Ticket: "OPS-8"},
		{Action: "retry", Revision: rev},
	} {
		if bad.Valid() {
			t.Error("accepted invalid review")
		}
	}
}

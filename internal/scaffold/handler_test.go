package scaffold

import (
	"bytes"
	"strings"
	"testing"
)

func TestGeneratedHandlers(t *testing.T) {
	for kind, call := range map[string]string{"json": "RegisterJSONHandler", "proto": "RegisterProtoHandler", "raw": "RegisterMessageHandler", "cloudevents": "RegisterCloudEventsHandler"} {
		for _, out := range []string{"", "target.events"} {
			f := render(t, "minimal")
			h := Handler{Name: "OrderCreated", Type: kind, Consume: "orders.created", Publish: out}
			if err := h.Add(f); err != nil {
				t.Fatal(err)
			}
			src := string(f["handlers/ordercreated.go"])
			for _, token := range []string{"RegisterOrderCreated", call, "orders.created", out} {
				if !strings.Contains(src, token) {
					t.Errorf("missing %s in %s", token, kind)
				}
			}
			if strings.Contains(src, "TODO") || strings.Contains(src, "RegisterRawHandler") {
				t.Error("unimplemented handler")
			}
			if !bytes.Contains(f[registry], []byte("RegisterOrderCreated(svc)")) {
				t.Fatal("unregistered handler")
			}
		}
	}
}

func TestReservedHandlerNamesAndCloudLoops(t *testing.T) {
	for _, test := range []struct{ template, name string }{{"orders", "Price"}, {"orders", "Receipts"}, {"pipeline", "Simulator"}, {"pipeline", "Audit"}, {"api", "Example"}} {
		if err := (Handler{Name: test.name, Consume: "unrelated", Type: "json"}).Add(render(t, test.template)); err == nil {
			t.Errorf("accepted reserved name %s", test.name)
		}
	}
	f := render(t, "minimal")
	if err := (Handler{Name: "Receiver_test", Type: "cloudevents", Consume: "cloud.a", Publish: "cloud.b"}).Add(f); err != nil {
		t.Fatal(err)
	}
	if f["handlers/receiver_test_handler.go"] == nil {
		t.Fatal("handler would be ignored outside tests")
	}
	if err := (Handler{Name: "Back", Type: "raw", Consume: "cloud.b", Publish: "cloud.a"}).Add(f); err == nil {
		t.Fatal("accepted a CloudEvents cycle")
	}
}

func TestHandlerConflicts(t *testing.T) {
	f := render(t, "minimal")
	first := Handler{Name: "Pay", Type: "json", Consume: "a", Publish: "b"}
	if err := first.Add(f); err != nil {
		t.Fatal(err)
	}
	original := f["handlers/pay.go"]
	for _, h := range []Handler{
		first, {Name: "pay", Type: "json", Consume: "other"}, {Name: "X", Type: "raw", Consume: "a"}, {Name: "X", Type: "proto", Consume: "b", Publish: "a"},
		{Name: "X", Type: "proto", Consume: "b", Publish: "b"}, {Name: "X", Type: "other", Consume: "b"},
		{Name: "X", Type: "json", Consume: "x\nbad"}, {Name: "X", Type: "json", Consume: ""}, {Name: "X", Type: "proto", Consume: "b", ProtoType: "bad"},
	} {
		if err := h.Add(f); err == nil {
			t.Errorf("expected error for %+v", h)
		}
	}
	if !bytes.Equal(f["handlers/pay.go"], original) {
		t.Fatal("edited existing handler")
	}
}

func TestHandlerRegistrationPreservesCustomCode(t *testing.T) {
	f := Files{registry: []byte("package handlers\n// RegisterJob is a comment.\nfunc RegisterAll(server *protoflow.Service) error { custom(server); return nil }")}
	h := Handler{Name: "Job", Type: "proto", ProtoType: "example.com/demo/pb.Job", Consume: "in"}
	if err := h.Add(f); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"// RegisterJob is a comment.", "custom(server)", "RegisterJob(server)"} {
		if !bytes.Contains(f[registry], []byte(want)) {
			t.Fatalf("lost code: %s", f[registry])
		}
	}
	if !bytes.Contains(f["handlers/job.go"], []byte("*pb.Job")) {
		t.Fatal("ignored custom protobuf type")
	}
	for _, bad := range []Files{{}, {registry: []byte("package handlers")}, {registry: []byte("package handlers; func RegisterAll(s *S) error {panic(1)}")}} {
		if err := h.Add(bad); err == nil {
			t.Fatal("expected registry error")
		}
	}
}

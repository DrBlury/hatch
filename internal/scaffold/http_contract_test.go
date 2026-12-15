package scaffold

import (
	"go/parser"
	"testing"
)

func TestCloudEventLegacyAndNewOutputs(t *testing.T) {
	for body, want := range map[string]string{
		`evt.Type="orders.legacy"; return svc.PublishEvent(ctx,evt)`:                                              "orders.legacy",
		`next:=protoflow.NewCloudEvent("orders.new","urn:hatch:test",evt.Data);return svc.PublishEvent(ctx,next)`: "orders.new",
		`svc.Logger.Info("done",evt.Type);return nil`:                                                             "",
	} {
		expr, err := parser.ParseExpr("func()error{" + body + "}")
		if err != nil {
			t.Fatal(err)
		}
		if got := cloudOutput(expr); got != want {
			t.Errorf("%s => %q, want %q", body, got, want)
		}
	}
}

func TestHTTPAndEventAgreement(t *testing.T) {
	f := render(t, "orders")
	spec, err := f.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	routes := HTTPRoutes(spec)
	raw := f[AsyncAPIFile]
	if err = CheckLinks(routes, raw); err != nil {
		t.Fatal(err)
	}
	if err = CheckLinks(nil, raw); err == nil {
		t.Fatal("missed deleted publisher")
	}
	for i, r := range routes {
		if r.Publishes == "" {
			continue
		}
		for _, field := range []string{"Path", "Auth", "OperationID", "Publishes"} {
			changed := append([]HTTPRoute{}, routes...)
			value := &changed[i]
			switch field {
			case "Path":
				value.Path = "/new"
			case "Auth":
				value.Auth = "other"
			case "OperationID":
				value.OperationID = "other"
			case "Publishes":
				value.Publishes = "other.topic"
			}
			if field == "Publishes" {
				err = CheckLinks(changed, raw)
			} else {
				err = CheckHTTPRoutes(routes, changed)
			}
			if err == nil {
				t.Errorf("missed change to %s", field)
			}
		}
	}
}

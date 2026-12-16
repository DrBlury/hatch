package bundle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/drblury/hatch/internal/scaffold"
)

func checkedPairMember(t *testing.T, p scaffold.Project, api, events []byte) Document {
	t.Helper()
	raw, meta, err := Encode(t.Context(), p, api, events)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Decode(t.Context(), raw, meta.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	doc.Summary.Path = "/private/DO_NOT_SHARE/service.zip"
	return doc
}

func editedContract(t *testing.T, data []byte, edit func(object)) []byte {
	t.Helper()
	doc, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	edit(doc)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkReport(t *testing.T, base, candidate Document, block bool, expected ...string) Comparison {
	t.Helper()
	report, err := Compare(t.Context(), base, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if report.NeedsReview != block {
		t.Fatalf("needs review=%v, expected %v: %+v", report.NeedsReview, block, report.Changes)
	}
	if report.Baseline.SHA256 != base.Summary.SHA256 || report.Candidate.SHA256 != candidate.Summary.SHA256 {
		t.Fatal("wrong direction")
	}
	data, err := json.Marshal(report)
	if err != nil || strings.Contains(string(data), "DO_NOT_SHARE") {
		t.Fatal("included paths, examples or unknown values in a report", err)
	}
	for _, name := range expected {
		if !slices.ContainsFunc(report.Changes, func(c Change) bool { return c.Level+" "+c.Code == name }) {
			t.Errorf("want %s, got %+v", name, report.Changes)
		}
	}
	again, err := Compare(t.Context(), base, candidate)
	if err != nil || !reflect.DeepEqual(again, report) {
		t.Error("unstable report", err)
	}
	return report
}

// Keep the exact same recipe and use the real packed contracts. A comparison
// against the generator's defaults would miss every one of these changes.
func TestCompareContractsEditedAfterGeneration(t *testing.T) {
	p, api, events := documents(t, "orders")
	addRoute := func(d object) {
		asObject(d["paths"])["/check"] = object{"post": object{
			"operationId": "checkDelivery",
			"requestBody": object{"content": object{"application/json": object{"schema": object{"type": "string", "maxLength": 80}}}},
			"responses":   object{"202": object{"description": "DO_NOT_SHARE"}},
		}}
	}
	left := editedContract(t, api, addRoute)
	before := checkedPairMember(t, p, left, events)
	pristine := checkedPairMember(t, p, api, events)
	add := checkReport(t, pristine, before, false, "added route.added")
	if add.Counts != (ChangeCounts{Added: 1}) {
		t.Fatal(add)
	}
	checkReport(t, before, pristine, true, "risk route.removed")
	same := checkReport(t, before, before, false)
	if !same.Identical || len(same.Changes) != 0 {
		t.Fatal(same)
	}
	right := editedContract(t, left, func(d object) {
		op := asObject(asObject(asObject(d["paths"])["/check"])["post"])
		op["operationId"] = "inspectDelivery"
		op["security"] = []any{}
		op["responses"] = object{"200": object{"description": "Accepted"}}
		op["parameters"] = []any{object{"in": "header", "name": "X-Tenant", "required": true, "schema": object{"type": "string"}}}
		op["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": object{"type": "string", "maxLength": 16}}}}
		op["x-unknown-policy"] = "DO_NOT_SHARE"
	})
	checkReport(t, before, checkedPairMember(t, p, right, events), true,
		"risk security.operation", "review operation.id", "risk response.removed", "review response.added",
		"risk body.required", "risk limit.maxLength", "risk parameter.required", "review definition.changed")
	notes := editedContract(t, left, func(d object) {
		asObject(asObject(asObject(d["paths"])["/check"])["post"])["description"] = "DO_NOT_SHARE"
	})
	checkReport(t, before, checkedPairMember(t, p, notes, events), false, "info documentation.changed")
}

func TestCompareNestedSchemas(t *testing.T) {
	p, api, events := documents(t, "orders")
	build := func(fields object, required ...string) Document {
		doc := editedContract(t, api, func(d object) {
			models := asObject(asObject(d["components"])["schemas"])
			models["TrackingUpdates"] = object{"type": "array", "items": object{"type": "object", "properties": fields, "required": required}}
		})
		return checkedPairMember(t, p, doc, events)
	}
	orig := build(object{"external": object{"type": "string"}, "cost": object{"type": "integer", "minimum": -2}, "discard": object{"type": "string"}}, "cost", "discard")
	next := build(object{"external": object{"type": "string"}, "cost": object{"type": "integer", "minimum": 0}, "parcel": object{"type": "string"}}, "external", "parcel")
	r := checkReport(t, orig, next, true, "risk field.required", "review field.optional", "risk field.removed", "review field.added", "risk limit.minimum")
	if !slices.ContainsFunc(r.Changes, func(c Change) bool { return c.Target == "TrackingUpdates[].cost" && c.Code == "limit.minimum" }) {
		t.Fatal(r)
	}
	checkReport(t, next, orig, true, "review limit.minimum")
}

func TestCompareRoutingAndRuntime(t *testing.T) {
	newService := func(consume, publish, kind, transport string, edit func(*scaffold.Project)) Document {
		p, err := scaffold.Preset("minimal")
		if err != nil {
			t.Fatal(err)
		}
		p.ProjectName, p.Module = "sample", "example.com/sample"
		p.Transport = transport
		p.Handlers = []scaffold.Handler{{Name: "Route", Type: kind, Consume: consume, Publish: publish}}
		if edit != nil {
			edit(&p)
		}
		plan, err := p.Render()
		if err != nil {
			t.Fatal(err)
		}
		return checkedPairMember(t, p, nil, plan[scaffold.AsyncAPIFile])
	}
	before := newService("in.web, in.app", "out.stock, out.audit", "json", "sqlite", nil)
	reordered := newService("in.web, in.app", "out.audit, out.stock", "json", "sqlite", nil)
	report := checkReport(t, before, reordered, true, "review forward.order")
	if report.Counts.Risk != 0 {
		t.Fatal(report)
	}
	moved := newService("in.web, in.branch", "out.audit, out.returns", "json", "sqlite", nil)
	checkReport(t, before, moved, true, "risk channel.removed", "added channel.added", "risk forward.removed", "review forward.added", "risk event.removed", "added event.added", "risk input.removed", "review input.added")
	typed := newService("in.web, in.app", "out.stock, out.audit", "proto", "sqlite", func(p *scaffold.Project) {
		p.Handlers[0].ProtoType = scaffold.ParcelType
	})
	checkReport(t, before, typed, true, "risk encoding.changed", "added protobuf.added")
	checkReport(t, typed, before, true, "risk protobuf.removed")
	runtime := newService("in.web, in.app", "out.stock, out.audit", "json", "channel", func(p *scaffold.Project) {
		p.Runtime.Secrets = []string{"DO_NOT_SHARE_KEY"}
	})
	checkReport(t, before, runtime, true, "risk transport.changed", "review runtime.changed")
}

// HTML is a portable artifact. It should need no script, local session or
// network and must escape text coming from contract authors.
func TestComparisonHTMLIsStandalone(t *testing.T) {
	r := Comparison{
		Baseline:  Summary{Project: "example", Path: "DO_NOT_SHARE"},
		Candidate: Summary{Project: "shipping & returns", Path: "DO_NOT_SHARE"},
		Changes:   []Change{{Level: "review", Target: "<note> & \"text\"", Detail: "Reserve < 10", Area: "service", Code: "recipe.changed"}},
		Counts:    ChangeCounts{Review: 3}, NeedsReview: true, Omitted: 2,
	}
	page, err := r.HTML()
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"Review required", "shipping &amp; returns", "&lt;note&gt;", "Reserve &lt; 10", "2 more findings", "default-src 'none'", "@media print"} {
		if !strings.Contains(page, expected) {
			t.Errorf("missing %q", expected)
		}
	}
	for _, forbidden := range []string{"<script", " src=", " href=", "<note>", "DO_NOT_SHARE", "ZgotmplZ"} {
		if strings.Contains(page, forbidden) {
			t.Errorf("unexpected %q", forbidden)
		}
	}
}

func TestCompareLimitsAndCancellation(t *testing.T) {
	p, api, events := documents(t, "orders")
	base := checkedPairMember(t, p, api, events)
	lots := editedContract(t, api, func(d object) {
		models := asObject(asObject(d["components"])["schemas"])
		for i := range maxChanges + 3 {
			models[fmt.Sprintf("NewModel%03d", i)] = object{"type": "string"}
		}
	})
	// This removal is found after all of the new schemas.
	revised := editedContract(t, events, func(d object) {
		asObject(d["channels"])["late"] = object{"address": "late", "messages": object{}}
	})
	old := checkedPairMember(t, p, api, revised)
	next := checkedPairMember(t, p, lots, events)
	capped := checkReport(t, old, next, true, "risk channel.removed", "added schema.added")
	if len(capped.Changes) != maxChanges || capped.Omitted != 4 || capped.Counts.Added != maxChanges+3 || capped.Changes[0].Code != "channel.removed" {
		t.Fatalf("wrong prioritization: %d items, %d omitted, %+v", len(capped.Changes), capped.Omitted, capped.Counts)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Compare(ctx, base, base); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s := label("safe\n\x1b\u202e" + strings.Repeat("運", 1000))
	if !utf8.ValidString(s) || len(s) > 200 || strings.ContainsAny(s, "\n\x1b\u202e") || !strings.HasSuffix(s, "…") {
		t.Fatal(s)
	}
}

package scaffold

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBoundedExamplesFitContracts(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Schemas = []Schema{{Name: "Entry", Type: "requests", Properties: "sku:string:required:min=12:max=16,zone:string:max=2,count:int32:min=8,offset:integer:max=-4,ratio:number:min=0.1:max=0.75,labels:array:min=2:max=3,empty:array:max=0,limit:uint32:min=4294967295,code:string:min=3:max=3"}}
	p.Endpoints = []Endpoint{{Name: "Create", Path: "/entries", Method: "post", Request: "Entry", Publish: "entries.new"}}
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := files.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	input := doc.Paths.Value("/entries").Post.RequestBody.Value.Content["application/json"].Schema.Value
	var report EventReport
	if err := json.Unmarshal(files[AsyncAPIFile], &report); err != nil {
		t.Fatal(err)
	}
	body, err := report.Example("entries.new")
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if err := input.VisitJSON(payload); err != nil {
		t.Fatalf("invalid example %s: %v", body, err)
	}
	for name, want := range map[string]any{"sku": "examplexxxxx", "zone": "ex", "count": 8, "offset": -4, "ratio": 0.75, "labels": []string{"example", "example"}, "empty": []string{}, "code": "exa", "limit": int64(4294967295)} {
		a, _ := json.Marshal(payload[name])
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Errorf("%s = %s want %s", name, a, b)
		}
	}
	for name, invalid := range map[string]any{"sku": "short", "zone": "abc", "count": float64(7), "offset": float64(-3), "ratio": 0.01, "labels": []any{"one"}, "empty": []any{"surprise"}, "code": "ab", "limit": float64(4294967294)} {
		if input.Properties[name].Value.VisitJSON(invalid) == nil {
			t.Errorf("accepted out-of-range value for %s", name)
		}
	}
	if input.Properties["code"].Value.VisitJSON("äΩa") != nil {
		t.Fatal("length counted bytes instead of Unicode code points")
	}
	for _, token := range []string{`"minLength": 12`, `"maxLength": 2`, `"minItems": 2`, `"maxItems": 3`, `"minimum": 8`, `"maximum": 0.75`} {
		if !strings.Contains(string(files[AsyncAPIFile]), token) {
			t.Error("AsyncAPI omitted", token)
		}
	}
}

func TestNonBlankTextMatchesClientContract(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Schemas = []Schema{{Name: "Order", Type: "requests", Properties: "id:string:required:nonblank,note:string:nonblank:max=1,other:string:min=1"}}
	p.Endpoints = []Endpoint{{Name: "Receive", Path: "/orders", Method: "post", Request: "Order", Publish: "orders.created"}}
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := files.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	input := doc.Paths.Value("/orders").Post.RequestBody.Value.Content["application/json"].Schema.Value
	for _, id := range []string{"", " ", "\r\n", "\t\v\f", "\u0085", "\u00A0", "\u1680", "\u2007", "\u2028", "\u2029", "\u202F", "\u205F", "\u3000", " \t\u3000 x \u2002\n", "一", "0", "\u200B", "\uFEFF"} {
		valid := input.VisitJSON(map[string]any{"id": id}) == nil
		if valid != (strings.TrimSpace(id) != "") {
			t.Errorf("id %q, valid = %t", id, valid)
		}
	}
	for _, data := range []map[string]any{{}, {"id": "A", "note": ""}, {"id": "A", "note": "abc"}} {
		if input.VisitJSON(data) == nil {
			t.Errorf("accepted %#v", data)
		}
	}
	if err := input.VisitJSON(map[string]any{"id": "A", "other": " "}); err != nil {
		t.Fatalf("ordinary min=1 or optional nonblank changed: %v", err)
	}
	var report EventReport
	if err := json.Unmarshal(files[AsyncAPIFile], &report); err != nil {
		t.Fatal(err)
	}
	body, err := report.Example("orders.created")
	if err != nil {
		t.Fatal(err)
	}
	var message map[string]any
	if err := json.Unmarshal(body, &message); err != nil {
		t.Fatal(err)
	}
	if err := input.VisitJSON(message); err != nil {
		t.Fatalf("generated message %s is invalid: %v", body, err)
	}
	encoded, _ := json.Marshal(nonBlankPattern)
	if !strings.Contains(string(files[AsyncAPIFile]), string(encoded)) {
		t.Fatal("event schema lost the string constraint")
	}
}

func TestBoundedPropertiesRejectInvalidRules(t *testing.T) {
	for _, spec := range []string{
		"string:nonblank:nonblank", "integer:nonblank", "boolean:nonblank", "string:nonblank:max=0", "array:nonblank",
		"string:min=-1", "string:min=1025", "array:min=65", "array:max=-1", "array:min=3:max=1", "integer:min=9007199254740992",
		"integer:min=1.5", "int32:max=2147483648", "int32:min=-2147483649", "uint32:min=-1", "uint32:max=4294967296",
		"number:max=NaN", "number:max=0x1p2", "number:max=1e500", "number:min=1.01:max=1", "object:max=1", "boolean:min=1",
		"string:required:false", "string:min=0:min=1", "array:max=", "array:min=1:", "integer:minimum=1", "uint32:max=05", "int32:required:required",
	} {
		t.Run(spec, func(t *testing.T) {
			files := Files{}
			if _, err := (Schema{Name: "Bounded", Properties: "field:" + spec}).generate(files); err == nil || len(files) != 0 {
				t.Fatal("accepted", spec)
			}
		})
	}
}

func TestGeneratedResourceUsesBoundedExample(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Resources = []Resource{{Name: "Crate", Properties: "slots:integer:required:min=3,label:string:required:max=2", Publish: "crate.changed"}}
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plan[AsyncAPIFile]), `"slots": 3`) {
		t.Fatalf("bounded sample omitted from %s", AsyncAPIFile)
	}
}

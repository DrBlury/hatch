package scaffold

import (
	"encoding/json"
	"testing"
)

func TestBoundedIntegersReachBothContracts(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	p.Schemas = []Schema{{Name: "ParcelScan", Type: "requests", Properties: "trackingId:string:required,offset:int32,sequence:uint32:required,count:integer"}}
	p.Endpoints = []Endpoint{{Name: "Scan", Method: "post", Path: "/scan", Request: "ParcelScan", Publish: "scans.in"}}
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := files.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	scan := spec.Paths.Value("/scan").Post.RequestBody.Value.Content["application/json"].Schema.Value
	if f := scan.Properties["count"].Value; f.Min != nil || f.Max != nil || f.Format != "" {
		t.Fatal("unbounded integer changed")
	}
	var async struct {
		Channels map[string]struct {
			Messages map[string]struct {
				Payload struct{ Properties map[string]object }
			}
		}
	}
	if err = json.Unmarshal(files[AsyncAPIFile], &async); err != nil {
		t.Fatal(err)
	}
	messages := async.Channels["scans.in"].Messages
	if len(messages) != 1 {
		t.Fatal("missing scan payload")
	}
	for _, tc := range []struct {
		name, format string
		low, high    float64
	}{
		{"offset", "int32", -2147483648, 2147483647}, {"sequence", "", 0, 4294967295},
	} {
		f := scan.Properties[tc.name].Value
		if !f.Type.Is("integer") || f.Format != tc.format || f.Min == nil || f.Max == nil || *f.Min != tc.low || *f.Max != tc.high {
			t.Errorf("wrong OpenAPI for %s", tc.name)
		}
		for _, x := range []float64{tc.low - 1, tc.low, tc.high, tc.high + 1, .5} {
			want := x == tc.low || x == tc.high
			if ok := f.VisitJSON(x) == nil; ok != want {
				t.Errorf("%s = %v accepted = %t", tc.name, x, ok)
			}
		}
		for _, msg := range messages {
			field := msg.Payload.Properties[tc.name]
			if field["type"] != "integer" || field["minimum"] != tc.low || field["maximum"] != tc.high {
				t.Errorf("wrong AsyncAPI for %s: %v", tc.name, field)
			}
		}
	}
}

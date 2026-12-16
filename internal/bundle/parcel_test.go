package bundle

import (
	"bytes"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestParcelSchemaIsBoundToRecipe(t *testing.T) {
	for _, api := range []bool{false, true} {
		p, err := scaffold.Preset("minimal")
		if err != nil {
			t.Fatal(err)
		}
		p.ProjectName, p.Module = "scans", "example.org/scans"
		p.WithAPIWeaver, p.WithInfraEndpoints = api, api
		p.Handlers = []scaffold.Handler{{Name: "Accept", Consume: "scan", Type: "proto", ProtoType: scaffold.ParcelType}}
		plan, err := p.Render()
		if err != nil {
			t.Fatal(err)
		}
		var spec []byte
		if api {
			doc, err := plan.OpenAPI(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			spec, err = doc.MarshalJSON()
			if err != nil {
				t.Fatal(err)
			}
		}
		raw, summary, err := Encode(t.Context(), p, spec, plan[scaffold.AsyncAPIFile])
		if err != nil {
			t.Fatal(err)
		}
		count := 4
		if api {
			count = 6
		}
		if summary.Files != count {
			t.Fatal("wrong number of entries", summary)
		}
		content, err := unpack(raw)
		if err != nil || !bytes.Equal(content[scaffold.ParcelProtoFile], plan[scaffold.ParcelProtoFile]) || content[scaffold.ParcelGoFile] != nil {
			t.Fatal("bad contract", err)
		}
		if _, err = Decode(t.Context(), raw, summary.SHA256); err != nil {
			t.Fatal(err)
		}
		for _, change := range []string{"alter", "remove"} {
			if change == "alter" {
				content[scaffold.ParcelProtoFile] = []byte("message Other {}")
			} else {
				delete(content, scaffold.ParcelProtoFile)
			}
			modified, err := pack(content)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode(t.Context(), modified, ""); err == nil {
				t.Errorf("accepted %s", change)
			}
		}
	}
}

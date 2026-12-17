package bundle

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestImportedCollection(t *testing.T) {
	source, err := os.ReadFile("../../tests/browser/testdata/versioned-inventory.yaml")
	if err != nil {
		t.Fatal(err)
	}
	routes, err := scaffold.ReadAPIRoutes(source)
	if err != nil {
		t.Fatal(err)
	}
	p, err := scaffold.Preset("minimal")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "inventory", "example.org/inventory"
	p.WithAPIWeaver, p.WithInfraEndpoints, p.Runtime.Auth = true, true, "bearer"
	for _, r := range routes {
		if r.Endpoint == nil {
			t.Fatalf("%s: %s", r.Key(), r.Reason)
		}
		p.Endpoints = append(p.Endpoints, *r.Endpoint)
	}
	if err = p.ApplyTarget("shared"); err != nil {
		t.Fatal(err)
	}
	files, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := files.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	api, err := spec.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	archive, _, err := Encode(t.Context(), p, api, files[scaffold.AsyncAPIFile])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Decode(t.Context(), archive, ""); err != nil {
		t.Fatal(err)
	}
	contents, err := unpack(archive)
	if err != nil {
		t.Fatal(err)
	}
	checkCollection(t, p, contents)
	for name, raw := range contents {
		if bytes.Contains(bytes.ToLower(raw), []byte("private-sentinel")) {
			t.Fatalf("copied sample to %s", name)
		}
	}
	var list struct {
		Item []struct{ Request struct{ URL string } }
	}
	if err = json.Unmarshal(contents[collectionName], &list); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range list.Item {
		if item.Request.URL == "{{base_url}}/v2/example/inventory?limit=1&tags=example" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing synthetic query parameters")
	}
	for _, part := range []string{"X-Site", "idempotency_key_acceptScan", "/v2/example/scans?notify=true"} {
		if !bytes.Contains(contents[collectionName], []byte(part)) {
			t.Errorf("missing %s from collection", part)
		}
	}
}

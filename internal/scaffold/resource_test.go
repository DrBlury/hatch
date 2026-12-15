package scaffold

import (
	"bytes"
	"maps"
	"strings"
	"testing"
)

func TestResourceGeneration(t *testing.T) {
	f := render(t, "catalog")
	helpers := []string{"internal/resource/store.go", "internal/resource/http.go", "internal/resource/http_test.go", "internal/resource/mongo.go"}
	for _, name := range append(helpers, apiHandlers+"/product_resource.go", resources+"custom/product_item.yml", resources+"custom/product_collection.yml", schemas+"requests/ProductInput.yml", schemas+"responses/Product.yml") {
		if len(f[name]) == 0 {
			t.Errorf("missing %s", name)
		}
	}
	for _, r := range []Resource{
		{Name: "Product", Properties: "count:integer"},
		{Name: "Ticket", Properties: "x:integer", Path: "/products"},
		{Name: "Ticket", Properties: "x:integer", Path: "/team/{id}"},
		{Name: "Ticket", Properties: "x:integer", Publish: "../"},
		{Name: "../bad", Properties: "x:integer"}, {Name: "Ticket"},
	} {
		if err := r.Add(maps.Clone(f)); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	f["internal/resource/store.go"] = append(f["internal/resource/store.go"], []byte("// My custom store.\n")...)
	if err := (Resource{Name: "Ticket", Properties: "total:integer:required"}).Add(f); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(f["internal/resource/store.go"], []byte("// My custom store.")) {
		t.Error("replaced existing store")
	}
	if !bytes.Contains(f[resources+"_index.yml"], []byte("/tickets/{id}")) {
		t.Error("missing item route")
	}
	p, err := DecodeProject(f[Manifest])
	if err != nil || len(p.Resources) != 2 || len(p.Endpoints) > 0 || len(p.Schemas) > 0 {
		t.Fatalf("invalid recipe: %v %+v", err, p)
	}
	if _, err = p.Render(); err != nil {
		t.Fatal(err)
	}
}

func TestCleanAPI(t *testing.T) {
	p := project(t, "minimal")
	p.WithAPIWeaver = true
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	if f["handlers/example.go"] != nil || strings.Contains(string(f[resources+"_index.yml"]), "/examples") {
		t.Fatal("included demo routes in empty server")
	}
	if err := (Resource{Name: "Book", Properties: "title:string:required"}).Add(f); err != nil {
		t.Fatal(err)
	}
	if f["internal/resource/mongo.go"] != nil {
		t.Fatal("included MongoDB in standalone resource")
	}
}

func TestPreserveRecipeAndPathNotes(t *testing.T) {
	f := render(t, "orders")
	f[Manifest] = append([]byte("# Operations team\n"), f[Manifest]...)
	file := resources + "examples/create.yml"
	f[file] = append([]byte("# Public API\n"), f[file]...)
	if err := (Endpoint{Name: "History", Method: "get", Path: "/orders"}).Add(f); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(f[Manifest], []byte("# Operations team")) || !bytes.Contains(f[file], []byte("# Public API")) {
		t.Error("dropped comments")
	}
}

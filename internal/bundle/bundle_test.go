package bundle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/getkin/kin-openapi/openapi3"
)

func documents(t *testing.T, name string) (scaffold.Project, []byte, []byte) {
	t.Helper()
	p, err := scaffold.Preset(name)
	if slices.Contains(scaffold.ScenarioNames(), name) {
		p, err = scaffold.ScenarioProject(name, "local")
	}
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "sample", "example.com/sample"
	p.Resolve()
	plan, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	var api []byte
	if p.WithAPIWeaver {
		spec, err := plan.OpenAPI(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		api, err = spec.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
	}
	return p, api, plan[scaffold.AsyncAPIFile]
}

func TestPostmanNativeLoopback(t *testing.T) {
	p, api, events := documents(t, "orders")
	for bind, host := range map[string]string{"127.0.0.1": "127.0.0.1", "0.0.0.0": "127.0.0.1", "::1": "[::1]", "::": "[::1]"} {
		t.Run(bind, func(t *testing.T) {
			p.Runtime.Settings = map[string]string{"bind": bind}
			p.Runtime.Ports = map[string]int{"api": 52495}
			path := filepath.Join(t.TempDir(), "service.zip")
			meta, err := Write(t.Context(), path, p, api, events)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Verify(t.Context(), path, meta.SHA256); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			entries, err := unpack(raw)
			if err != nil {
				t.Fatal(err)
			}
			var result struct{ Variable []struct{ Key, Value string } }
			if err := json.Unmarshal(entries[collectionName], &result); err != nil {
				t.Fatal(err)
			}
			for _, v := range result.Variable {
				if v.Key == "base_url" {
					if v.Value != "http://"+host+":52495" {
						t.Fatalf("base_url for %s: %q", bind, v.Value)
					}
					return
				}
			}
			t.Fatal("missing base URL")
		})
	}
}

func TestRoundTripAllStartersAndScenarios(t *testing.T) {
	for _, name := range slices.Concat(scaffold.StarterNames(), scaffold.ScenarioNames()) {
		t.Run(name, func(t *testing.T) {
			p, api, events := documents(t, name)
			dst := filepath.Join(t.TempDir(), "sample.zip")
			summary, err := Write(t.Context(), dst, p, api, events)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Verify(t.Context(), dst, strings.ToUpper(summary.SHA256))
			if err != nil || summary != got {
				t.Fatalf("summary mismatch: %+v %+v %v", summary, got, err)
			}
			raw, err := os.ReadFile(dst)
			if err != nil {
				t.Fatal(err)
			}
			content, err := unpack(raw)
			if err != nil {
				t.Fatal(err)
			}
			if !p.WithAPIWeaver {
				if len(content) != 3 || content[httpName] != nil || content[collectionName] != nil || got.Routes != 0 {
					t.Fatal("event-only service included an HTTP API")
				}
				return
			}
			if len(content) != 5 || !bytes.Equal(api, content[httpName]) {
				t.Fatal("missing HTTP contracts")
			}
			checkCollection(t, p, content)
		})
	}
}

func checkCollection(t *testing.T, p scaffold.Project, content files) {
	t.Helper()
	var collection struct {
		Info struct{ Name, Schema string }
		Item []struct {
			Name    string
			Request struct {
				Method, URL string
				Auth        struct{ Type string }
				Body        *struct{ Mode, Raw string }
			}
		}
	}
	if err := json.Unmarshal(content[collectionName], &collection); err != nil || collection.Info.Schema != collectionSchema || collection.Info.Name != p.ProjectName {
		t.Fatalf("bad collection: %v", err)
	}
	spec, err := loadAPI(t.Context(), content[httpName])
	if err != nil {
		t.Fatal(err)
	}
	routes := scaffold.HTTPRoutes(spec)
	if len(collection.Item) != len(routes) {
		t.Fatal("missing request")
	}
	for i, route := range routes {
		item := collection.Item[i]
		r := item.Request
		if item.Name != route.Method+" "+route.Path || r.Method != route.Method || !strings.HasPrefix(r.URL, "{{base_url}}/") || (r.Auth.Type == "bearer") != (route.Auth == "bearer") {
			t.Fatalf("bad request for %s: %+v", item.Name, r)
		}
		body := spec.Paths.Value(route.Path).GetOperation(route.Method).RequestBody
		if body == nil || body.Value.Content["application/json"] == nil {
			continue
		}
		var payload any
		if r.Body == nil || r.Body.Mode != "raw" || json.Unmarshal([]byte(r.Body.Raw), &payload) != nil {
			t.Fatalf("invalid JSON body for %s", item.Name)
		}
		ref := body.Value.Content["application/json"].Schema
		if ref != nil {
			if err := ref.Value.VisitJSON(payload, openapi3.VisitAsRequest()); err != nil {
				t.Fatalf("%s sample failed schema validation: %v", item.Name, err)
			}
		}
	}
}

func TestPostmanDoesNotInterpolateExamplesOrServerURLs(t *testing.T) {
	p, api, events := documents(t, "cache")
	spec, err := loadAPI(t.Context(), api)
	if err != nil {
		t.Fatal(err)
	}
	const token = "{{HATCH_API_TOKEN}}"
	spec.Servers = openapi3.Servers{&openapi3.Server{URL: "https://example.invalid/ignore"}}
	op := spec.Paths.Value("/kv/{key}").Put
	op.RequestBody.Value.Content["application/json"].Example = map[string]string{"value": token}
	op.Parameters = append(op.Parameters, &openapi3.ParameterRef{Value: &openapi3.Parameter{
		In: "query", Name: "name", Required: true, Schema: openapi3.NewStringSchema().NewRef(),
	}})
	api, err = spec.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := assemble(t.Context(), p, api, events)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(content[collectionName])
	if strings.Contains(raw, "example.invalid") || !strings.Contains(raw, `\\u007b\\u007bHATCH_API_TOKEN}}`) || !strings.Contains(raw, "?name={{query_name}}") {
		t.Fatal("request contains an authored URL, active expression or missing parameter")
	}
	checkCollection(t, p, content)
}

func TestRequestExampleExpansionBound(t *testing.T) {
	shared := openapi3.NewStringSchema()
	shared.Example = strings.Repeat("x", maxFile/8)
	schema := openapi3.NewObjectSchema()
	for i := range 9 {
		schema.Properties[fmt.Sprintf("field%d", i)] = shared.NewRef()
	}
	if _, err := jsonExample(&openapi3.MediaType{Schema: schema.NewRef()}); err == nil {
		t.Fatal("accepted oversized collection example from repeated fields")
	}
}

func TestInvalidDocumentsAndDigest(t *testing.T) {
	p, api, events := documents(t, "api")
	dir := t.TempDir()
	for i, input := range []struct{ api, events []byte }{
		{nil, events}, {api, nil}, {api, []byte(`{"channels":{},"channels":{}}`)},
		{bytes.Repeat([]byte(" "), maxFile+1), events},
		{[]byte(`{"openapi":"3.0.3","info":{"title":"Bad","version":"1"},"paths":{"/test":{"$ref":"file:///never/read.yml"}}}`), events},
	} {
		dst := filepath.Join(dir, fmt.Sprintf("invalid-%d.zip", i))
		if _, err := Write(t.Context(), dst, p, input.api, input.events); err == nil {
			t.Errorf("accepted invalid document %d", i)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("invalid inputs should not publish files")
	}
	dst := filepath.Join(dir, "service.zip")
	if _, err := Write(t.Context(), dst, p, api, events); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"abc", strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		if _, err := Verify(t.Context(), dst, bad); err == nil {
			t.Fatalf("accepted invalid digest %q", bad)
		}
	}
}

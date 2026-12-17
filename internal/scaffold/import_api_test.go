package scaffold

import (
	"bytes"
	"context"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func inventoryAPI(t *testing.T) Project {
	t.Helper()
	data, err := os.ReadFile("../../tests/browser/testdata/versioned-inventory.yaml")
	if err != nil {
		t.Fatal(err)
	}
	routes, err := ReadAPIRoutes(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 5 {
		t.Fatalf("%d operations", len(routes))
	}
	p, err := Preset("minimal")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName = "inventory"
	p.Module = DefaultModule(p.ProjectName)
	p.WithAPIWeaver, p.WithInfraEndpoints, p.Runtime.Auth = true, true, "bearer"
	for _, route := range routes {
		if route.Endpoint == nil {
			t.Fatalf("%s: %s", route.Key(), route.Reason)
		}
		if len(route.Notes) == 0 {
			t.Fatal("missing authorization review")
		}
		p.Endpoints = append(p.Endpoints, *route.Endpoint)
	}
	p.Endpoints[4].Publish = "inventory.scans"
	p.AddRouteHandlers(p.Endpoints)
	return p
}

func TestImportVersionedAPI(t *testing.T) {
	for _, target := range []string{"local", "kubernetes"} {
		t.Run(target, func(t *testing.T) {
			p := inventoryAPI(t)
			if err := p.ApplyTarget(target); err != nil {
				t.Fatal(err)
			}
			f, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			for path, data := range f {
				if bytes.Contains(bytes.ToLower(data), []byte("private-sentinel")) {
					t.Fatalf("copied source data to %s", path)
				}
			}
			restored, err := DecodeProject(f[Manifest])
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.Endpoints, restored.Endpoints) {
				t.Fatal("contract changed in handoff")
			}
			spec, err := f.OpenAPI(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if err = CheckLinks(HTTPRoutes(spec), f[AsyncAPIFile]); err != nil {
				t.Fatal(err)
			}
			get := spec.Paths.Value("/v2/{tenant}/inventory").Get
			if get.OperationID != "findInventory" || len(get.Parameters) != 4 || get.Responses.Value("404").Value.Content["application/problem+json"] == nil || get.Responses.Value("200").Value.Headers["X-Page"] == nil {
				t.Fatal("missing response or request contracts")
			}
			if status := p.Endpoints[1].Contract.Status; status != 201 {
				t.Fatalf("defaulted to %d", status)
			}
			req, err := restored.OperationRequest("findInventory")
			if err != nil || req.Path != "/v2/example/inventory?limit=1&tags=example" || req.Headers["X-Site"] != "example" {
				t.Fatalf("request: %+v, %v", req, err)
			}
			if !slices.Contains(p.ContractHeaders(), "X-Site") {
				t.Fatal("missing X-Site")
			}
			if !bytes.Contains(f[AsyncAPIFile], []byte("X-Site")) {
				t.Fatal("missing business headers in event schema")
			}
			changed, err := f.OpenAPI(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			selected := changed.Paths.Value("/v2/{tenant}/inventory").Get
			selected.Parameters[1].Value.Required = false
			if err = CheckPayloads(spec, changed); err == nil || !strings.Contains(err.Error(), "parameters.header.X-Site") {
				t.Fatalf("missed request drift: %v", err)
			}
			selected.Parameters[1].Value.Required = true
			selected.Responses.Value("200").Value.Content["application/json"].Schema.Value.Required = []string{"limit"}
			if err = CheckPayloads(spec, changed); err == nil || !strings.Contains(err.Error(), "responses.200") {
				t.Fatalf("missed response drift: %v", err)
			}
		})
	}
}

func TestImportExistingService(t *testing.T) {
	p := inventoryAPI(t)
	routes := p.Endpoints
	p.Endpoints, p.Handlers = nil, nil
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	custom := maps.Clone(f)
	custom["internal/server/config.go"] = append(slices.Clone(custom["internal/server/config.go"]), []byte("\n// Locally maintained settings.\n")...)
	prior := maps.Clone(custom)
	if err = AddAPIRoutes(routes[:1])(custom); err == nil || !strings.Contains(err.Error(), "internal/server/config.go") || !maps.EqualFunc(prior, custom, bytes.Equal) {
		t.Fatalf("did not preserve customized server source: %v", err)
	}
	if err = AddAPIRoutes(routes[:1])(f); err != nil {
		t.Fatal(err)
	}
	if err = AddAPIRoutes(routes[1:])(f); err != nil {
		t.Fatal(err)
	}
	restored, err := DecodeProject(f[Manifest])
	if err != nil || len(restored.Endpoints) != 5 {
		t.Fatalf("import: %v, %d operations", err, len(restored.Endpoints))
	}
	if len(restored.Handlers) != 1 || restored.Handlers[0].Consume != "inventory.scans" {
		t.Fatal("missing local consumer")
	}
	before := maps.Clone(f)
	if err = AddAPIRoutes(routes[:1])(f); err == nil {
		t.Fatal("duplicate operation accepted")
	}
	if !maps.EqualFunc(before, f, bytes.Equal) {
		t.Fatal("changed service on failed import")
	}
}

func TestImportedOperationNamesAndAmbiguousValues(t *testing.T) {
	const source = `openapi: 3.1.0
paths:
  /lots/{id}:
    delete:
      operationId: inventory.drop-lot
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      responses:
        '204': {description: OK}
  /lots/all:
    delete:
      operationId: inventory.drop-all
      responses:
        '204': {description: OK}
`
	rows, err := ReadAPIRoutes([]byte(source))
	if err != nil || len(rows) != 2 || rows[0].Endpoint == nil || rows[1].Endpoint == nil {
		t.Fatalf("import inventory: %+v, %v", rows, err)
	}
	p := inventoryAPI(t)
	p.Endpoints = []Endpoint{*rows[0].Endpoint, *rows[1].Endpoint}
	p.Handlers = nil
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := f.OpenAPI(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	id := "inventory.drop-lot"
	if spec.Paths.Value("/lots/{id}").Delete.OperationID != id {
		t.Fatal("did not preserve operationId")
	}
	sample, err := p.OperationWithParams(id, []string{"path.id=all"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = CheckOperationTargets(HTTPRoutes(spec), sample); err == nil {
		t.Fatal("would have sent the request to another operation")
	}
	bad := strings.Replace(source, "/lots/all", "/lots/example", 1)
	rows, err = ReadAPIRoutes([]byte(bad))
	if err != nil {
		t.Fatal(err)
	}
	p.Endpoints = []Endpoint{*rows[0].Endpoint, *rows[1].Endpoint}
	if _, err = p.Render(); err == nil || !strings.Contains(err.Error(), "more specific route") {
		t.Fatalf("published an example for the wrong route: %v", err)
	}
	for _, value := range []string{"../bad", "bad..id", "bad:handler", "bad\nname", "---"} {
		if routeOperationName(value) != "" {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestImportedRequestOverrides(t *testing.T) {
	p := inventoryAPI(t)
	req, err := p.OperationWithParams("findInventory", []string{"path.tenant=a b", "header.x-site=BER-2", "query.tags=glass & clay", "query.tags=green"}, []string{"query.limit"})
	if err != nil || req.Path != "/v2/a%20b/inventory?tags=glass+%26+clay&tags=green" || req.Headers["X-Site"] != "BER-2" {
		t.Fatalf("request: %+v, %v", req, err)
	}
	for _, args := range [][]string{{"path.tenant=../other"}, {"path.tenant=."}, {"path.tenant=.."}, {"header.Authorization=private-sentinel"}, {"header.X-Site=BER-2\r\nHost: example.invalid"}, {"query.limit=4", "query.limit=5"}, {"query.other=bad"}} {
		if _, err = p.OperationWithParams("findInventory", args, nil); err == nil || strings.Contains(err.Error(), "private-sentinel") {
			t.Errorf("accepted invalid request or exposed data: %v", err)
		}
	}
	for _, args := range [][]string{{"path.tenant"}, {"header.X-Site"}, {"body"}, {"query.hidden"}} {
		if _, err = p.OperationWithParams("findInventory", nil, args); err == nil {
			t.Error("allowed missing required input")
		}
	}
	if req, err = p.OperationWithParams("editInventory", nil, []string{"body"}); err != nil || req.Body != "" {
		t.Fatal("optional body was sent")
	}
	if _, err = p.OperationWithParams("findInventory", []string{"query.limit=2"}, []string{"query.limit"}); err == nil {
		t.Error("accepted conflicting instructions")
	}
}

func TestAPIRoutesRejectLossyContracts(t *testing.T) {
	const base = `openapi: 3.0.3
paths:
  /tasks:
    post:
      responses: { '202': {description: OK} }
      `
	for label, snippet := range map[string]string{
		"remote body":               "requestBody: { $ref: 'https://private-sentinel.invalid/contracts#/body' }",
		"file reference":            "requestBody: { $ref: 'file:///private-sentinel' }",
		"cookie":                    "parameters: [{name: sid, in: cookie, schema: {type: string}}]",
		"credential":                "parameters: [{name: X-API-Key, in: header, schema: {type: string, example: private-sentinel}}]",
		"reserved":                  "parameters: [{name: X-Forwarded-Host, in: header, schema: {type: string}}]",
		"duplicate":                 "parameters: [{name: x-note, in: header, schema: {type: string}}, {name: X-Note, in: header, schema: {type: string}}]",
		"array style":               "parameters: [{name: tags, in: query, explode: false, schema: {type: array, items: {type: string}}}]",
		"path mismatch":             "parameters: [{name: store, in: path, required: true, schema: {type: integer}}]",
		"response projections":      "callbacks: {}",
		"bad operation":             "operationId: 99",
		"handler conflict":          "operationId: errors",
		"union":                     "requestBody: {content: {application/json: {schema: {oneOf: [{type: string}, {type: number}]}}}}",
		"secret field":              "requestBody: {content: {application/json: {schema: {type: object, properties: {password: {type: string}}}}}}",
		"missing required property": "requestBody: {content: {application/json: {schema: {type: object, required: [missing]}}}}",
		"oversized array":           "requestBody: {content: {application/json: {schema: {type: array, minItems: 64, items: {type: array, minItems: 64, items: {type: string, minLength: 1024}}}}}}",
		"pattern":                   "requestBody: {content: {application/json: {schema: {type: string, pattern: private-sentinel}}}}",
		"format":                    "requestBody: {content: {application/json: {schema: {type: string, format: password}}}}",
		"negative bound":            "requestBody: {content: {application/json: {schema: {type: string, minLength: -1}}}}",
		"nonfinite":                 "requestBody: {content: {application/json: {schema: {type: number, minimum: .nan}}}}",
		"unsafe integer":            "requestBody: {content: {application/json: {schema: {type: integer, minimum: 9007199254740992}}}}",
		"bad enum":                  "requestBody: {content: {application/json: {schema: {type: string, enum: [ok, 'Bearer private-sentinel']}}}}",
		"recursive schema":          "requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/Tree'}}}}\ncomponents: {schemas: {Tree: {type: array, items: {$ref: '#/components/schemas/Tree'}}}}",
	} {
		t.Run(label, func(t *testing.T) {
			routes, err := ReadAPIRoutes([]byte(base + snippet))
			if err != nil {
				t.Fatal(err)
			}
			if len(routes) != 1 || routes[0].Endpoint != nil || routes[0].Reason == "" || strings.Contains(routes[0].Reason, "private-sentinel") {
				t.Errorf("wrong disposition: %+v", routes)
			}
		})
	}
	for _, raw := range []string{
		"openapi: 3.0.3\npaths: {}\npaths: {}",
		"openapi: 3.1.0\npaths: &v {}\ncopy: *v",
		"openapi: 3.0.3\npaths: {}\n---\nprivate-sentinel",
		`{"openapi":"3.1.0","paths":{},"paths":{}}`,
		`{"openapi":"3.0.3","paths":{"$ref":"https://private-sentinel.invalid"}}`,
		strings.Repeat("x", MaxOpenAPIImport+1),
	} {
		if _, err := ReadAPIRoutes([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-sentinel") {
			t.Fatalf("invalid input handling: %v", err)
		}
	}
}

func TestImportAPIOverridesAndNullable(t *testing.T) {
	routes, err := ReadAPIRoutes([]byte(`openapi: 3.1.0
paths:
  /items/{item}:
    parameters:
      - {name: X-Site, in: header, required: true, schema: {type: string}}
      - {name: item, in: path, required: true, schema: {type: integer, minimum: 200}}
    put:
      parameters:
        - {name: x-site, in: header, required: false, schema: {type: integer}}
        - {name: Idempotency-Key, in: header, required: true, schema: {type: string}}
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              properties:
                arrival: {type: [string, "null"], format: date}
      responses:
        '202': {description: Accepted, content: {}}
    trace:
      responses:
        '200': {description: OK}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 2 || routes[0].Endpoint == nil || routes[1].Reason == "" {
		t.Fatalf("operations: %+v", routes)
	}
	e := routes[0].Endpoint
	c := e.Contract
	if e.OperationID != "putItemsItem" || !c.RequiresKey || len(c.Parameters) != 2 || c.Parameters[0].Required || c.Parameters[0].Schema.Type != "integer" || !c.Body.Schema.Properties["arrival"].Nullable || !c.CanAccept("put") {
		t.Fatal("did not preserve operation override or nullable date")
	}
	req, err := e.routeExample()
	if err != nil || req.Path != "/items/200" || req.Headers["X-Site"] != "1" {
		t.Fatalf("synthetic request: %+v, %v", req, err)
	}
	p := inventoryAPI(t)
	p.Endpoints = []Endpoint{*e}
	if err = p.Validate(); err == nil || !strings.Contains(err.Error(), "Idempotency-Key") {
		t.Errorf("caller lost required idempotency key: %v", err)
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
	op := spec.Paths.Value("/items/{item}").Put
	if op.Parameters.GetByInAndName("header", "Idempotency-Key") == nil {
		t.Fatal("shared operation lost the retry key")
	}
}

func TestReimportHatchAPIWeaverExport(t *testing.T) {
	for _, name := range []string{"orders", "api", "catalog"} {
		t.Run(name, func(t *testing.T) {
			original, err := Preset(name)
			if err != nil {
				t.Fatal(err)
			}
			original.ProjectName, original.Module = "legacy", "example.org/legacy"
			original.WithInfraEndpoints, original.Runtime.Auth = true, "bearer"
			files, err := original.Render()
			if err != nil {
				t.Fatal(err)
			}
			spec, err := files.OpenAPI(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			raw, err := spec.MarshalJSON()
			if err != nil {
				t.Fatal(err)
			}
			options, err := ReadAPIRoutes(raw)
			if err != nil {
				t.Fatal(err)
			}
			p := inventoryAPI(t)
			p.Endpoints, p.Handlers = nil, nil
			for _, r := range options {
				if r.Path == "/healthz" || r.Path == "/readyz" || strings.HasPrefix(r.Path, "/info/") {
					if r.Reason == "" {
						t.Errorf("imported infrastructure route %s", r.Key())
					}
					continue
				}
				if r.Endpoint == nil {
					t.Fatalf("%s: %s", r.Key(), r.Reason)
				}
				if r.Endpoint.Publish != "" {
					t.Fatal("inherited a side effect")
				}
				p.Endpoints = append(p.Endpoints, *r.Endpoint)
			}
			if len(p.Endpoints) < 2 {
				t.Fatal("lost original operations")
			}
			exported, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = exported.OpenAPI(t.Context()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

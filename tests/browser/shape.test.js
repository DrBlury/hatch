// The same parser runs in the tab in the six Studio browser journeys.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  readShape,
  boundError,
  checkBody,
  checkName,
} from "../../internal/studio/web/blueprint.js";
test("JSON checks explain the edited constraints without sharing pasted values", () => {
  const shape = [
    {
      name: "name",
      type: "string",
      required: true,
      nonblank: true,
      min: "1",
      max: "1",
    },
    { name: "count", type: "integer", required: true, min: "1", max: "3" },
    { name: "codes", type: "array", required: false, min: "", max: "2" },
    { name: "extra", type: "object", required: false, min: "", max: "" },
  ];
  const check = (v, limit = 1024) => checkBody(v, shape, limit).join(" ");
  const ok = '{"name":"🍊","count":1,"codes":["x","y"],"extra":{}}';
  assert.equal(check(ok), "");
  assert.match(check(ok, new TextEncoder().encode(ok).length - 1), /bytes/);
  assert.match(check('{"name":"\\u2002","count":3}'), /whitespace/);
  assert.match(check('{"name":"éa","count":0}'), /at most 1.*at least 1/);
  assert.match(check('{"count":3.4}'), /name is required.*count.*whole number/);
  assert.match(check('{"count":1,"name":"X","codes":null}'), /Omit this field/);
  assert.match(
    check('{"count":1,"name":"X","codes":["x","y","z"]}'),
    /at most 2/,
  );
  assert.match(check('{"name":"X","count":1,"extra":[]}'), /JSON object/i);
  assert.match(check('{"name":"X","count":1,"count":3}'), /twice/);
  assert.match(check('{"count":1} extra'), /JSON/);
  const mismatch = check(
    '{"key":"private-synthetic","api_token":"secret-value","<b>":"bad"}',
  );
  assert.match(mismatch, /3 unlisted/);
  assert.doesNotMatch(mismatch, /secret-value|private-synthetic|api_token|<b>/);
  assert.deepEqual(checkBody('{"reading":10}', null, 100), []);
  assert.equal(checkBody("{}", null, 1).length, 1);
});
test("JSON body checks honor numbers, booleans and both 32-bit limits", () => {
  const shape = ["number", "boolean", "int32", "uint32"].map((type) => ({
    name: type,
    type,
    required: true,
    min: "",
    max: "",
  }));
  const check = (source) => checkBody(source, shape, 1048576);
  assert.deepEqual(
    check(
      '{"number":0.4,"boolean":false,"int32":-2147483648,"uint32":4294967295}',
    ),
    [],
  );
  assert.equal(
    check('{"number":1e999,"boolean":0,"int32":2147483648,"uint32":-1}').length,
    4,
  );
  assert.match(check(" ".repeat(512 * 1024) + "{}")[0], /512/);
  assert.match(check("[]")[0], /object/);
});

const build = (property, overrides = {}) =>
  JSON.stringify({
    openapi: "3.1.0",
    paths: {
      "/telemetry/v2": {
        post: {
          requestBody: {
            content: {
              "application/json": {
                schema: {
                  type: "object",
                  properties: { qty: property },
                  ...overrides,
                },
              },
            },
          },
        },
      },
    },
  });
test("request bodies keep only editable top-level types", () => {
  const [s] = readShape(
    '{"name":"never transmit","unit":42,"temp":0.1,"active":false,"zones":["east"],"extra":{"free":"note"}}',
  );
  assert.deepEqual(
    s.fields.map((f) => f.type),
    ["string", "integer", "number", "boolean", "array", "object"],
  );
  assert.equal(
    s.fields.every((f) => f.required && !f.min && !f.max),
    true,
  );
  assert.equal(JSON.stringify(s).includes("never transmit"), false);
  assert.equal(JSON.stringify(s).includes("note"), false);
  for (const invalid of [
    '{"a":1,"\\u0061":2}',
    '{"data":{"a":"}","a":"{"}}',
    '{"n":1e450}',
    '{"x":9007199254740993}',
    '{"a":[]}',
    '{"name":null}',
    '{"a":[{}]}',
    '{"password":"x"}',
    '{"id":true,"__proto__":{}}',
    "[{}]",
    "{}",
    '{"name":true} trailing',
    '{"id":"' + "界".repeat(180000) + '"}',
  ])
    assert.throws(() => readShape(invalid));
  const [edge] = readShape(
    '{"title":"fake: [field] ","duplicate":"\u007b \\"a\\": 1}","more":[":",":"]}',
  );
  assert.equal(edge.fields.length, 3);
  assert.ok(checkName("constructor"));
  assert.ok(checkName("a".repeat(81)));
});
test("cURL imports a literal POST path and shape without contacting the source", () => {
  const [item] = readShape(`curl 'https://private.example.org/v2/sites' \\
   -H 'content-type: application/json' --request POST \\
   --data-raw '{"label":"never shared","open":true,"visits":33}'`);
  assert.equal(item.path, "/v2/sites");
  assert.deepEqual(
    item.fields.map(({ name, type }) => [name, type]),
    [
      ["label", "string"],
      ["open", "boolean"],
      ["visits", "integer"],
    ],
  );
  assert.ok(!JSON.stringify(item).includes("private.example.org"));
  assert.ok(!JSON.stringify(item).includes("never shared"));
  assert.equal(
    readShape('curl -fsS -XPOST /v1/notes --json "{\\"a\\":2}"')[0].path,
    "/v1/notes",
  );
  for (const bad of [
    "curl -X GET /path -d '{}'",
    "curl /path -d @request.json",
    "curl /path --json '{\"ok\":true}' --data '{\"extra\":1}'",
    "curl /path -H 'Authorization: private-value' --json '{\"ok\":true}'",
    "curl /path -H 'Cookie: private-value' --json '{\"ok\":true}'",
    "curl /path -H 'Content-Type: text/xml' --json '{\"ok\":true}'",
    "curl https://user:pass@example.org/run --json '{\"ok\":true}'",
    "curl /run?key=private-value --json '{\"ok\":true}'",
    "curl /run --json '$BODY' | head",
    'curl /run --json "$BODY"',
    "curl /run -d '{\"ok\":true}'\necho another",
    "curl /run -d '{\"ok\":true}' /second",
    'curl /run --data \'{"name":2,"name":true}\'',
    'curl /run --data \'{"name":"x"}',
    "curl /run -d '{\"ok\":true}' | true",
  ])
    assert.throws(() => readShape(bad));
});

test("nonblank imports the Hatch constraint without widening other rules", () => {
  const pattern = String.raw`[^\u0009-\u000D\u0020\u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]`;
  const source = JSON.parse(build({ type: "string", pattern }));
  source.paths["/telemetry/v2"].post.responses = {
    200: { description: "private example" },
    401: {},
    "2xx": {},
    "200 - custom": {},
  };
  const [picked] = readShape(JSON.stringify(source));
  assert.deepEqual(picked.success, ["200"]);
  assert(!JSON.stringify(picked).includes("private example"));
  assert.equal(picked.fields[0].nonblank, true);
  assert(!new RegExp(pattern).test("\u3000\n \r\u0085\u00A0"));
  assert(new RegExp(pattern).test("  A  "));
  for (const prop of [
    { type: "string", pattern: "^x" },
    { type: "number", pattern },
    { type: "string", pattern, maxLength: 0 },
    { type: "array", items: { type: "string", pattern } },
  ])
    assert.throws(() => readShape(build(prop)));
});

test("only fixed JSON POST shapes with representable rules are selectable", () => {
  const [shape] = readShape(
    build(
      { type: "integer", format: "int32", minimum: 0, maximum: 12, example: 3 },
      { required: ["qty"] },
    ),
  );
  assert.deepEqual(shape.fields, [
    { name: "qty", type: "int32", required: true, min: "0", max: "12" },
  ]);
  for (const property of [
    { type: "number", exclusiveMinimum: 0 },
    { type: "integer", minimum: 10, maximum: 8 },
    { type: "integer", maximum: 9007199254740992 },
    { type: "string", enum: ["a"] },
    { type: "string", format: "password" },
    { type: "string", minLength: 1025 },
    { type: "object", oneOf: [{}] },
    { type: "string", const: "" },
    { type: "array", items: { type: "string", maxLength: 0 } },
    { type: "array", items: { type: "string" }, minItems: 65 },
    { type: "integer", nullable: true },
    { type: "integer", readOnly: true },
    { $ref: "https://example.invalid/never" },
    { $ref: "#/missing" },
  ])
    assert.throws(() => readShape(build(property)));
  assert.throws(() =>
    readShape(build({ type: "number" }, { required: ["bad"] })),
  );
  assert.throws(() =>
    readShape(build({ type: "number" }, { required: ["qty", "qty"] })),
  );
  assert.throws(() =>
    readShape(
      build({ type: "number" }).replace("/telemetry/v2", "/fleet/{unit}"),
    ),
  );
  assert.throws(() =>
    readShape(build({ type: "number" }).replace('"post"', '"get"')),
  );
  assert.throws(() => readShape('{"swagger":"2.0","paths":{}}'));
});
test("OpenAPI YAML, local references and optional zero bounds", () => {
  const spec = `openapi: 3.0.3
paths:
  /reports:
    post:
      requestBody:
        $ref: '#/components/requestBodies/Report'
components:
  requestBodies:
    Report:
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Report~1Input'
  schemas:
    Report/Input:
      type: object
      properties:
        flag: {type: boolean}
        count: {type: integer, minimum: 0, maximum: 0}
        conditions: {type: array, items: {type: string}, minItems: 1}
      required: [flag]
`;
  const [s] = readShape(spec);
  assert.equal(s.path, "/reports");
  assert.deepEqual(
    s.fields.map((f) => [f.name, f.required, f.min, f.max]),
    [
      ["flag", true, "", ""],
      ["count", false, "0", "0"],
      ["conditions", false, "1", ""],
    ],
  );
  for (const suffix of [
    "\nopenapi: 3.1.0",
    "\nfoo: &a 1\nbar: *a",
    "\n---\nvalue: 1",
    "\nfoo: " + "[".repeat(70) + "]".repeat(70),
  ]) {
    assert.throws(() => readShape(spec + suffix), /Check the OpenAPI YAML/);
  }
  assert.throws(() =>
    readShape(
      spec.replace(
        "type: object\n      properties:",
        "$ref: '#/components/schemas/Report~1Input'\n      properties:",
      ),
    ),
  );
});
test("field editor explains bounds before requesting a preview", () => {
  for (const [type, good, bad] of [
    ["uint32", "4294967295", "-1"],
    ["int32", "-2147483648", "2147483648"],
    ["integer", "9", "03"],
    ["string", "1024", "1025"],
    ["array", "64", "65"],
    ["number", "2.1e-2", "Infinity"],
  ]) {
    assert.equal(boundError(type, "min", good), "");
    assert.ok(boundError(type, "min", bad));
  }
});

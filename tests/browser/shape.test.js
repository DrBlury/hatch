// The same parser runs in the tab in the six Studio browser journeys.
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { apiRoutes, canAccept } from "../../internal/studio/web/api-import.js";
import assert from "node:assert/strict";
import {
  readShape,
  isRequestPaste,
  EmptyLists,
  boundError,
  inspectBody,
  locateField,
  checkName,
  choiceError,
} from "../../internal/studio/web/blueprint.js";
test("Only checked JSON bodies contribute to the optional in-tab recheck", () => {
  const body = '{"title":"synthetic-private","items":[{"quantity":2}]}  ';
  const second = '{"title":"例","items":[{"quantity":9}]}';
  for (const raw of [
    body,
    "POST /in HTTP/1.1\r\nHost: host.invalid\r\n\r\n" + body,
    "curl https://host.invalid/in --json '" + body + "'",
  ]) {
    let check;
    const [shape] = readShape(raw, {
      second,
      onCheck: (fn) => {
        check = fn;
      },
    });
    assert.doesNotMatch(
      JSON.stringify(shape),
      /synthetic-private|host.invalid/,
    );
    const size = Buffer.byteLength(body);
    const rules = structuredClone(shape.fields);
    assert.deepEqual(check(rules, size), [undefined, undefined]);
    assert.equal(check(rules, size - 1)[0].rule, "size");
    rules[1].fields[0].max = "8";
    const results = check(rules, size);
    assert.equal(results[0], undefined);
    assert.equal(results[1].path, "items[0].quantity");
    assert.equal(results[1].rule, "max");
    assert.doesNotMatch(
      JSON.stringify(results),
      /synthetic-private|host.invalid/,
    );
    rules[1].fields[0].max = "9";
    assert.deepEqual(check(rules, size), [undefined, undefined]);
  }
  let registered = 0;
  const onCheck = () => registered++;
  for (const raw of ['{"a":1,"a":2}', '{"a":null}', '{"a":[]}']) {
    assert.throws(() => readShape(raw, { onCheck }));
  }
  assert.throws(() =>
    readShape(body, { onCheck, second: '{"token":"redacted"}' }),
  );
  assert.throws(() =>
    readShape("curl /in -H 'Cookie: x' --json '" + body + "'", { onCheck }),
  );
  readShape(
    '{"openapi":"3.1.0","paths":{"/in":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{"a":{"type":"integer"}}}}}}}}}}',
    { onCheck },
  );
  assert.equal(registered, 0);
});

test("Only a recognizable request paste opens the first-step editor", () => {
  for (const name of [
    "Repair desk",
    "Post office",
    "curl helper",
    "OpenAPI tools",
    "POST demo",
    "client.json",
    "https://example.test/",
  ]) {
    assert.equal(isRequestPaste(name), false, name);
  }
  for (const input of [
    ' {"shift":1}',
    "### Label\nPOST /sites HTTP/1.1\n\n{}",
    "POST https://example.test/path\n\n{}",
    "curl --json '{}' https://example.test/a",
    "curl 'https://example.test/a' -d '{}'",
    "# Header\nopenapi: 3.0.3",
    "---\r\nopenapi: 3.1.0",
  ]) {
    assert.equal(isRequestPaste(input), true, input);
  }
});
const checkBody = (...args) =>
  inspectBody(...args).map((issue) => issue.message);
test("The editor selects the actual value, preserving whitespace, escapes and other items", () => {
  const source = String.raw`  {"before": [null,{"quantity":0,"note":"📦 ] \" {"}],
    "items":[{"quantity":0},{"info":{"city":"Bonn"},"\u0071uantity":0, "title": "a\"b"}]}  `;
  const select = (path) => source.slice(...locateField(source, path));
  assert.equal(select("items[1].quantity"), "0");
  assert.equal(
    locateField(source, "items[1].quantity")[0],
    source.lastIndexOf("0"),
  );
  assert.equal(select("items[1].info"), '{"city":"Bonn"}');
  assert.equal(select("items[1].title"), String.raw`"a\"b"`);
  assert.equal(select("before[0]"), "null");
  const [caret, end] = locateField(source, "items[1].info.zip");
  assert.equal(caret, end);
  assert.equal(source[caret], "}");
  assert.equal(source[caret - 1], '"');
  assert.deepEqual(locateField('{"x":true}', "x"), [5, 9]);
  assert.equal(locateField('{"x":[]}', "x[0]"), undefined);
  const fields = readShape('{"units":1}')[0].fields;
  const [issue] = inspectBody('{"units":"private"}', fields, 1024);
  assert.equal(issue.path, "units");
  assert.equal(JSON.stringify(issue).includes("private"), false);
});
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
test("Empty lists need a decision or a second request with evidence", () => {
  const original = '{"extras":[],"form":{"roles":[]},"items":[{"labels":[]}]}';
  assert.throws(
    () => readShape(original),
    (e) => {
      assert.ok(e instanceof EmptyLists);
      assert.deepEqual(e.paths, ["extras", "form.roles", "items[].labels"]);
      return true;
    },
  );
  const [chosen] = readShape(original, { textLists: true });
  assert.equal(chosen.fields[0].type, "array");
  assert.equal(chosen.fields[1].fields[0].type, "array");
  assert.equal(chosen.fields[2].fields[0].type, "array");
  assert.deepEqual(checkBody(original, chosen.fields, 2048), []);
  assert.deepEqual(
    checkBody(
      '{"extras":["a"],"form":{"roles":["b"]},"items":[{"labels":["c"]}]}',
      chosen.fields,
      2048,
    ),
    [],
  );
  assert.ok(
    checkBody(
      '{"extras":[{}],"form":{"roles":[]},"items":[]}',
      chosen.fields,
      2048,
    ).length,
  );
  assert.throws(() => readShape(original), EmptyLists);
  // Confirming a list preference never turns off validation elsewhere.
  for (const data of [
    '{"a":[],"secret":"omit"}',
    '{"a":[],"b":[3]}',
    '{"a":[{}]}',
    '{"a":[],"b":null}',
  ])
    assert.throws(() => readShape(data, { textLists: true }));
});
test("Two requests reveal optional fields and the item shape without retaining input values", () => {
  const raw =
    '{"items":[],"count":3,"note":"synthetic-private","buyer":{"id":1,"vip":false}}';
  const second =
    '{"items":[{"sku":"SENTINEL","urgent":false},{"sku":"HIDDEN"}],"buyer":{"id":2},"count":3.5,"tags":["one"]}';
  const [inferred] = readShape(
    "curl https://example.invalid/v2/search --json '" + raw + "'",
    { second },
  );
  assert.equal(inferred.path, "/v2/search");
  assert.equal(inferred.compared, true);
  assert.deepEqual(
    inferred.fields.map((f) => [f.name, f.type, f.required]),
    [
      ["items", "objects", true],
      ["count", "number", true],
      ["note", "string", false],
      ["buyer", "object", true],
      ["tags", "array", false],
    ],
  );
  assert.deepEqual(
    inferred.fields[0].fields.map((f) => f.required),
    [true, false],
  );
  assert.deepEqual(
    inferred.fields[3].fields.map((f) => f.required),
    [true, false],
  );
  for (const body of [raw, second])
    assert.deepEqual(checkBody(body, inferred.fields, 2048), []);
  assert.doesNotMatch(
    JSON.stringify(inferred),
    /synthetic-private|SENTINEL|HIDDEN|example\.invalid/,
  );
});
test("Secondary inputs have the same limits and cannot hide conflicting types", () => {
  const a = '{"items":[],"id":2}';
  for (const [second, pattern] of [
    ['{"items":[{"token":"abc"}]}', /credentials/],
    ['{"id":"not numeric"}', /different types/],
    ['{"items":[{"code":4}, "x"]}', /list/],
    ['{"items":[{"sku":1,"sku":"x"}]}', /twice/],
    ['{"id":null}', /null/],
    ['{"id":1e300}', /identifiers/],
    ['{"openapi":"3.1.0","paths":{}}', /request body/],
    ["{}", /at least one field/],
    [
      JSON.stringify(
        Object.fromEntries(Array.from({ length: 31 }, (_, i) => ["f" + i, i])),
      ),
      /32 fields/,
    ],
    ['curl https://example.invalid -d "{}"', /Second request/],
    ['{"x":"' + "x".repeat(512 * 1024 - 12) + '"}', /512 KB/],
  ])
    assert.throws(() => readShape(a, { second, textLists: true }), pattern);
  assert.throws(
    () => readShape('{"openapi":"3.0.3","paths":{}}', { second: a }),
    /Remove the second/,
  );
  assert.throws(() => readShape('{"id":2}', { second: a }), EmptyLists);
});
test("request bodies keep only field names, types and structure", () => {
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
test("Only intentional, portable text choices can become API rules", () => {
  assert.equal(choiceError(["Next day", "GC_1.7", "ground", "2"]), "");
  assert.equal(choiceError(["x".repeat(64)]), "");
  assert.match(choiceError(["a", "a"]), /only once/);
  assert.match(
    choiceError(Array.from({ length: 33 }, (_, i) => String(i))),
    /1 to 32/,
  );
  for (const entry of ["", " a", "a ", "é", "drop/item", "a".repeat(65), 123])
    assert.ok(choiceError([entry]));
  const [sample] = readShape('{"service":"one"}', {
    second: '{"service":"two"}',
  });
  assert.equal(sample.fields[0].choices, undefined);
});

test("Browser headers change neither the route nor the suggested request", () => {
  const request = '{"title":"local example","hours":3}';
  const base = readShape("curl /v1/repairs --json '" + request + "'");
  const headers = [
    "Host: internal.invalid:8501",
    "Content-Type: application/json; charset=utf-8",
    "Content-Length: 35",
    "Origin: https://internal.invalid",
    "Connection: keep-alive",
    "Accept-Encoding: gzip, deflate",
    "accept-language: en",
    "sec-fetch-site: same-origin",
    "sec-ch-ua-platform: Linux",
    "Pragma: no-cache",
    "Cache-Control: no-cache",
    "priority: u=1, i",
  ];
  const copied = [
    "curl 'https://internal.invalid:8501/v1/repairs'",
    ...headers.map((h) => "-H '" + h + "'"),
    "--data-raw '" + request + "'",
  ].join(" \\\n");
  assert.deepEqual(readShape(copied), base);
  const input = ["POST /v1/repairs HTTP/1.1", ...headers, "", request];
  for (const sep of ["\n", "\r\n"])
    assert.deepEqual(readShape(input.join(sep)), base);
  const file =
    "### Repair\nPOST https://internal.invalid/v1/repairs\nContent-Type: application/json\n\n" +
    request;
  assert.deepEqual(readShape(file), base);
  const [merged] = readShape(file, { second: '{"hours":1}' });
  assert.equal(merged.fields[0].required, false);
  assert.equal(merged.path, "/v1/repairs");
  assert.doesNotMatch(JSON.stringify(merged), /internal|local example|8501/);
});

test("An HTTP import takes one fixed, credential-free JSON POST", () => {
  const data = '{"hours":3}';
  for (const h of [
    "Authorization: Bearer private-sentinel",
    "Cookie: private-sentinel",
    "Proxy-Authorization: private-sentinel",
    "X-Custom: private-sentinel",
    "X-API-Key: private-sentinel",
    "Content-Type: application/x-www-form-urlencoded",
    "Transfer-Encoding: chunked",
    "Referer: ok\rAuthorization: private-sentinel",
    "Host: another.invalid\n private-sentinel",
  ]) {
    for (const src of [
      "POST /work HTTP/1.1\n" + h + "\n\n" + data,
      "curl /work -H '" + h + "' --json '" + data + "'",
    ]) {
      assert.throws(
        () => readShape(src),
        (e) => !e.message.includes("private-sentinel"),
      );
    }
  }
  for (const bad of [
    "GET /jobs HTTP/1.1\n\n" + data,
    "PATCH /jobs HTTP/1.1\n\n" + data,
    "POST /jobs\n" + data,
    "POST /jobs HTTP/1.1\n\n< ./source.json",
    "POST /jobs\n\n" + data + "\n### next\nPOST /more\n\n" + data,
    "POST /jobs\n\n" + data + "\n" + data,
    "POST /work?x=private-sentinel\n\n" + data,
    "POST /teams/{{id}}\n\n" + data,
    "POST https://private-sentinel@host/work\n\n" + data,
    "POST /work\n\n" + '{"hours":2,"hours":4}',
    "POST /work\n\n" + '{"token":"private-sentinel"}',
  ])
    assert.throws(
      () => readShape(bad),
      (e) => !e.message.includes("private-sentinel"),
    );
  assert.throws(
    () =>
      readShape("POST /work\n\n" + '{"note":"' + "a".repeat(512 * 1024) + '"}'),
    /512/,
  );
  assert.throws(
    () => readShape("POST /work\n\n" + data + "\n###\nPOST /more\n\n" + data),
    /one POST/i,
  );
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

test("Read APIWeaver curl exports without keys, shell evaluation or template data", () => {
  const cmd =
    "curl -q -i --globoff --max-time 35 -X POST 'https://service.invalid/quotes' -H 'Content-Type: application/json' --data-raw ";
  const body = JSON.stringify(
    { company: "O'Connor · Köln", rush: false, quantity: 0 },
    null,
    2,
  );
  const post = cmd + "'" + body.replaceAll("'", "'\\''") + "'";
  const expected = readShape("POST /quotes\n\n" + body);
  for (const header of [
    "",
    ' -H "Authorization: Bearer $API_TOKEN"',
    ' -H "Authorization: Bearer $HATCH_API_TOKEN"',
  ]) {
    let checked;
    const parsed = readShape(post + header + "\n", {
      onCheck: (value) => {
        checked = value;
      },
    });
    assert.deepEqual(parsed, expected);
    assert.doesNotMatch(JSON.stringify(parsed), /TOKEN|Connor|service.invalid/);
    const size = Buffer.byteLength(body);
    assert.deepEqual(checked(parsed[0].fields, size), [undefined]);
    const issues = checked(parsed[0].fields, size - 1);
    assert.equal(issues[0].rule, "size");
    assert.doesNotMatch(JSON.stringify(issues), /TOKEN|Connor|service.invalid/);
    assert.throws(
      () => readShape(cmd + "'<JSON_BODY>'" + header),
      /Include request data/,
    );
  }
  for (const other of [
    post + ' -H "Authorization: Bearer private-sentinel"',
    post + ' -H "Authorization: Bearer $SOME_SECRET"',
    post + ' -H "Authorization: Bearer $API_TOKEN and more"',
    post + ' -H "Authorization: Bearer $API_TOKEN" --globoff',
    post +
      ' -H "Cookie: private-sentinel" -H "Authorization: Bearer $API_TOKEN"',
    post.replace("--max-time 35", "--max-time timeout"),
    post.replace("--max-time 35", "--max-time $TIME"),
    post.replace("--max-time 35", "--max-time 35\ncurl"),
    post + ' -H "Authorization: Bearer $API_TOKEN"\necho stop',
    cmd + '"new body $HATCH_API_TOKEN"',
  ])
    assert.throws(() => readShape(other));
});

test("Distinguish split OpenAPI files from an API that really has no POST", () => {
  const external = { $ref: "./resources/private-source.yml" };
  const root = (paths) => JSON.stringify({ openapi: "3.0.3", paths });
  for (const spec of [
    root(external),
    root({ "/quotes": external }),
    build(external),
  ]) {
    assert.throws(
      () => readShape(spec),
      (err) => {
        assert.match(err.message, /combined OpenAPI/);
        assert.doesNotMatch(err.message, /No POST|private-source/);
        return true;
      },
    );
  }
  const doc = JSON.parse(build({ type: "integer" }));
  const self = { ...doc, paths: { $ref: "#/x-paths" }, "x-paths": doc.paths };
  assert.deepEqual(
    readShape(JSON.stringify(self)),
    readShape(JSON.stringify(doc)),
  );
  doc.paths["/legacy"] = external;
  const mixed = readShape(JSON.stringify(doc));
  assert.equal(mixed.length, 1);
  assert.equal(mixed[0].path, "/telemetry/v2");
  assert.match(mixed[0].notes.join(" "), /Some routes could not be read/);
  assert.doesNotMatch(JSON.stringify(mixed), /private-source/);
  assert.throws(() => readShape(root({ "/status": { get: {} } })), /No POST/);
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
    { type: "integer", enum: [1] },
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

test("Only editable rules link to a control for a client comparison", () => {
  const shape = readShape(
    '{"order":"sample","units":3,"lines":[{"paid":true}]}',
  )[0].fields;
  shape[0].nonblank = true;
  shape[1].min = "1";
  shape[1].max = "4";
  const issue = (body, limit = 4096) => inspectBody(body, shape, limit)[0];
  const check = (patch) =>
    issue(
      JSON.stringify({
        order: "unit",
        units: 2,
        lines: [{ paid: true }],
        ...patch,
      }),
    );
  assert.equal(check({ order: " " }).rule, "nonblank");
  assert.equal(check({ units: 0 }).rule, "min");
  assert.equal(check({ units: 5 }).rule, "max");
  assert.equal(check({ units: 2.4 }).rule, "type");
  assert.equal(check({ lines: [{}] }).rule, "required");
  assert.equal(check({ memo: true }).rule, "add");
  assert.equal(check({ lines: [{ paid: true, memo: true }] }).rule, undefined);
  assert.equal(issue('{"valid":true}', 3).rule, "size");
  assert.equal(issue("[").rule, undefined);
  assert.equal(issue('{"pad":"' + "x".repeat(524288) + '"}').rule, undefined);
});
test("Shipping fields retain only the schema rules and choices", () => {
  const [shape] = readShape(
    readFileSync(new URL("./testdata/shipping.yaml", import.meta.url), "utf8"),
  );
  assert.equal(shape.path, "/v1/shipments");
  assert.deepEqual(shape.success, ["201"]);
  assert.deepEqual(
    shape.fields.map((f) => f.type),
    ["string", "object", "objects"],
  );
  assert.deepEqual(shape.fields[0].choices, [
    "ground",
    "priority",
    "overnight",
  ]);
  const good = {
      service: "priority",
      destination: { postalCode: "50667", city: "Köln" },
      items: [
        { sku: "BIN-18", quantity: 2, fragile: true },
        { sku: "LBL-76", quantity: 1 },
      ],
    },
    check = (body) =>
      checkBody(JSON.stringify(body), shape.fields, 65536).join(" ");
  assert.equal(check(good), "");
  assert.match(check({ ...good, service: "drone" }), /service must be one of/);
  assert.match(check({ ...good, items: [] }), /items needs at least 1 item/);
  assert.match(
    check({ ...good, items: [1] }),
    /items\[0\] expects a JSON object/,
  );
  assert.match(
    check({ ...good, items: [good.items[0], { sku: "x", quantity: 0 }] }),
    /items\[1\].quantity needs at least 1/,
  );
  assert.match(
    check({ ...good, destination: { postalCode: "506", country: "DE" } }),
    /destination.*unlisted.*country.*destination.postalCode.*destination.city/,
  );
  const [inferred] = readShape(JSON.stringify(good));
  const items = inferred.fields.find((f) => f.name === "items");
  assert.equal(items.type, "objects");
  assert.deepEqual(
    items.fields.map((f) => [f.name, f.required]),
    [
      ["sku", true],
      ["quantity", true],
      ["fragile", false],
    ],
  );
  assert.deepEqual(checkBody(JSON.stringify(good), inferred.fields, 65536), []);
  assert.doesNotMatch(
    JSON.stringify(inferred),
    /priority|BIN-18|Köln|50667|LBL-76/,
  );
  assert.match(
    check({ ...good, items: new Array(13).fill(good.items[0]) }),
    /at most 12/,
  );
});

test("Unrepresentable structures give a bounded correction", () => {
  for (const obj of [
    { rows: [{ code: 1 }, { code: "unrelated" }] },
    { rows: [{ password: "private" }] },
    { rows: [[]] },
    { rows: [{}, {}] },
    { a: { b: { c: { d: { e: { f: 1 } } } } } },
  ]) {
    assert.throws(() => readShape(JSON.stringify(obj)));
  }
  const [mixed] = readShape('{"lines":[{"weight":1},{"weight":1.5}]}');
  assert.equal(mixed.fields[0].fields[0].type, "number");
  for (const prop of [
    { type: "object", minProperties: 1 },
    { type: "object", additionalProperties: { type: "integer" } },
    { type: "string", enum: ["a", "a"] },
    { type: "string", enum: ["a", "bbb"], minLength: 2 },
    { type: "string", enum: [""] },
    { type: "string", enum: [1] },
    { type: "string", enum: ["<script>"] },
    { type: "string", enum: Array.from({ length: 33 }, (_, i) => String(i)) },
    {
      type: "array",
      items: {
        type: "object",
        properties: { p: { type: "string" } },
        required: ["q"],
      },
    },
    {
      type: "array",
      items: { type: "object", properties: { p: { type: "integer" } } },
      minItems: 65,
    },
  ])
    assert.throws(() => readShape(build(prop)));
  const spec = JSON.parse(build({ $ref: "#/components/schemas/Loop" }));
  spec.components = {
    schemas: {
      Loop: {
        type: "object",
        properties: { child: { $ref: "#/components/schemas/Loop" } },
      },
    },
  };
  assert.throws(() => readShape(JSON.stringify(spec)), /circular/);
});

test("Only client differences, never parameter values, enter the review", () => {
  const spec = JSON.parse(build({ type: "string", format: "date-time" }));
  spec.paths["/telemetry/v2"].parameters = [
    {
      name: "X-Demo",
      in: "header",
      required: true,
      example: "local-test-data",
    },
  ];
  const [shape] = readShape(JSON.stringify(spec));
  assert.match(shape.notes.join(" "), /header rules.*formats.*qty.*extra keys/);
  assert.doesNotMatch(JSON.stringify(shape), /local-test-data/);
});

test("OpenAPI keeps versioned client contracts without source data", () => {
  const text = readFileSync(
    new URL("./testdata/versioned-inventory.yaml", import.meta.url),
    "utf8",
  );
  let routes;
  // No fixed POST is eligible for the simple intake path.
  assert.throws(
    () => readShape(text, { onOpenAPI: (data) => (routes = apiRoutes(data)) }),
    /fixed path/,
  );
  assert.deepEqual(
    routes.map((r) => r.endpoint.operation_id),
    [
      "findInventory",
      "recordInventory",
      "editInventory",
      "clearInventory",
      "acceptScan",
    ],
  );
  assert.doesNotMatch(
    JSON.stringify(routes),
    /private-sentinel|warehouseCredentials/i,
  );
  const get = routes[0].endpoint.contract;
  assert.equal(get.parameters[1].name, "X-Site");
  assert.equal(get.parameters[2].schema.maximum, 100);
  assert.equal(get.parameters[3].schema.items.type, "string");
  assert.equal(get.responses[0].headers["X-Page"].required, true);
  assert.deepEqual(
    get.responses.map((r) => r.status),
    ["200", "404"],
  );
  assert.equal(routes[1].endpoint.contract.status, 201);
  assert.equal(routes[2].endpoint.contract.body.required, undefined);
  assert.equal(routes[3].endpoint.contract.status, 204);
  assert.ok(canAccept(routes[1].endpoint) && canAccept(routes[4].endpoint));
  assert.ok(!canAccept(routes[0].endpoint));
});

test("The route picker preserves local overrides and rejects partial migrations", () => {
  const response = { responses: { 200: { description: "OK" } } };
  const doc = {
    openapi: "3.1.0",
    paths: {
      "/items/{id}": {
        parameters: [
          {
            name: "id",
            in: "path",
            required: true,
            schema: { type: "integer" },
          },
          {
            name: "X-Site",
            in: "header",
            required: true,
            schema: { type: "integer" },
          },
        ],
        put: {
          ...response,
          parameters: [
            { name: "x-site", in: "header", schema: { type: "string" } },
            {
              name: "Idempotency-Key",
              in: "header",
              required: true,
              schema: { type: "string" },
            },
          ],
          requestBody: {
            content: {
              "application/json": {
                schema: { type: ["string", "null"], format: "date" },
              },
            },
          },
        },
      },
    },
  };
  const [route] = apiRoutes(doc);
  assert.equal(route.endpoint.operation_id, "putItemsId");
  assert.equal(route.endpoint.contract.parameters.length, 2);
  assert.equal(route.endpoint.contract.parameters[1].required, undefined);
  assert.equal(route.endpoint.contract.requires_key, true);
  assert.deepEqual(route.endpoint.contract.body.schema, {
    type: "string",
    nullable: true,
    format: "date",
  });
  doc.paths["/items/{id}"].put.operationId = "inventory.find-lot";
  const [named] = apiRoutes(doc);
  assert.equal(named.endpoint.operation_id, "inventory.find-lot");
  assert.equal(named.endpoint.name, "routeInventoryFindLot");
  for (const name of [
    "X-Forwarded-For",
    "X-API-Key",
    "Cookie",
    "Connection",
    "Authorization",
    "Host",
    "X-Request-ID",
    "X-CSRF",
  ]) {
    doc.paths["/items/{id}"].put.parameters = [
      { name, in: "header", schema: { type: "string" } },
    ];
    const [row] = apiRoutes(doc);
    assert.ok(!row.endpoint && row.reason, name);
  }
  for (const schema of [
    { type: "string", enum: ["Bearer private-sentinel"] },
    { type: "object", properties: { token: { type: "string" } } },
    { type: "array", minItems: 200, items: { type: "integer" } },
    { type: "string", pattern: "private-sentinel" },
    { type: "integer", minimum: 9, maximum: 8 },
    { type: ["string", "integer"] },
    { oneOf: [{ type: "string" }] },
    { $ref: "https://private-sentinel.invalid/example" },
  ]) {
    const [row] = apiRoutes({
      openapi: "3.1.0",
      paths: {
        "/check": {
          post: {
            ...response,
            requestBody: { content: { "application/json": { schema } } },
          },
        },
      },
    });
    assert.ok(!row.endpoint && row.reason);
    assert.doesNotMatch(JSON.stringify(row), /private-sentinel/i);
  }
});

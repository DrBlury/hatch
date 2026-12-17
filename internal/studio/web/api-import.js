// Read the combined document in this tab. The only output eligible for a
// Studio plan is a new object built from reviewed public rules. The Go
// renderer checks those rules again before preview, creation and download.
import { choiceError, nonBlankPattern, resolve } from "./blueprint.js";

const privateName =
  /password|passwd|secret|credential|(?:api|access|private)[_-]?key|token|authorization|cookie|signature|^x-auth|^bearer(?: |$)|^(?:basic|digest) |^(?:gh[pousr]_|github_pat_|sk-(?:live|test)-|xox[baprs]-)|^eyJ[a-z0-9_-]+\./i;
const isMap = (v) => v && typeof v === "object" && !Array.isArray(v);
const validKey = (name) =>
  typeof name === "string" &&
  /^[A-Za-z_][A-Za-z0-9._-]{0,79}$/.test(name) &&
  !privateName.test(name) &&
  !["constructor", "prototype", "__proto__"].includes(name);
const scalar = (t) => ["string", "boolean", "integer", "number"].includes(t);
const optional = (value) => value === undefined || value === false;
const fail = (message) => {
  throw Error(message);
};
const formats = {
  date: "2026-01-01",
  "date-time": "2026-01-01T00:00:00Z",
  uuid: "123e4567-e89b-42d3-a456-426614174000",
  email: "example@example.org",
  uri: "urn:example",
  "uri-reference": "example",
};
function publicHeader(name, response) {
  if (!validKey(name) || !/^[a-zA-Z][a-zA-Z0-9-]{0,62}$/.test(name))
    return false;
  const key = name.toLowerCase();
  if (
    (response
      ? ["location", "etag", "retry-after"]
      : ["if-match", "if-none-match", "prefer", "accept-language"]
    ).includes(key)
  )
    return true;
  return (
    key.startsWith("x-") &&
    key.length > 2 &&
    !/^x-(?:forwarded|original|real-ip|http-method|request-id|hatch|protoflow|proxy|redirect|rewrite|client-cert|csrf|xsrf)/.test(
      key,
    )
  );
}
function flag(obj, name) {
  if (!Object.hasOwn(obj, name)) return false;
  if (typeof obj[name] !== "boolean")
    fail("Use true or false for each switch.");
  return obj[name];
}
function sizeBounds(src, result, kind, limit) {
  const low = "min" + kind,
    high = "max" + kind;
  for (const k of [low, high]) {
    if (!Object.hasOwn(src, k)) continue;
    if (
      !Number.isInteger(src[k]) ||
      src[k] < 0 ||
      src[k] > (k === low ? limit : 2147483647)
    )
      fail("Use whole, nonnegative sizes and a smaller minimum.");
    result[k] = src[k];
  }
  if (result[low] > result[high]) fail("Minimum exceeds maximum.");
}

// Make schema construction independent of input key order. This also lets
// the picker check that an optional HTTP 202 echo has the same body schema.
function schema(ctx, raw, depth = 1, writeKey = false) {
  if (depth > 8 || ++ctx.nodes > 256)
    fail("Reduce the schema to eight levels and 256 nodes per operation.");
  const src = resolve(ctx.root, raw);
  let type =
    src.type === undefined && isMap(src.properties) ? "object" : src.type;
  const union = Array.isArray(type);
  if (union) {
    if (
      !ctx.root.openapi.startsWith("3.1.") ||
      type.length !== 2 ||
      src.nullable !== undefined ||
      type.filter((t) => t === "null").length !== 1
    )
      fail("Use one type, optionally paired with null in OpenAPI 3.1.");
    type = type.find((t) => t !== "null");
  }
  const result = { type };
  if (union || flag(src, "nullable")) result.nullable = true;
  const allowed = [
    "type",
    "nullable",
    "title",
    "description",
    "example",
    "examples",
    "externalDocs",
    "deprecated",
    "xml",
    "$comment",
    "default",
  ];
  if (Object.hasOwn(src, "default"))
    ctx.notes.add(
      "Source defaults are omitted. Supply optional values explicitly.",
    );
  for (const k of [
    "readOnly",
    "writeOnly",
    "exclusiveMinimum",
    "exclusiveMaximum",
    "uniqueItems",
  ]) {
    if (!optional(src[k]))
      fail(
        "Custom access rules, exclusive limits and unique items require manual migration.",
      );
    allowed.push(k);
  }
  if (type === "object") {
    allowed.push("properties", "required", "additionalProperties");
    if (src.additionalProperties !== undefined)
      result.additionalProperties = flag(src, "additionalProperties");
    const fields = src.properties === undefined ? {} : src.properties;
    if (!isMap(fields) || Object.keys(fields).length > 64)
      fail("Use up to 64 fields per object.");
    if (src.required !== undefined) {
      const keys = src.required;
      if (
        !Array.isArray(keys) ||
        !keys.length ||
        keys.length > 64 ||
        new Set(keys).size !== keys.length ||
        keys.some((k) => !validKey(k) || !Object.hasOwn(fields, k))
      )
        fail("List each required property once and define it in properties.");
      result.required = [...keys];
    }
    for (const key of Object.keys(fields).sort()) {
      if (!validKey(key)) fail("Remove private or unsupported field names.");
      (result.properties ??= {})[key] = schema(ctx, fields[key], depth + 1);
    }
  } else if (type === "array") {
    allowed.push("items", "minItems", "maxItems");
    sizeBounds(src, result, "Items", 64);
    result.items = schema(ctx, src.items, depth + 1);
  } else if (type === "string") {
    allowed.push("minLength", "maxLength", "pattern", "format", "enum");
    sizeBounds(src, result, "Length", 1024);
    if (src.pattern !== undefined) {
      if (src.pattern === nonBlankPattern && src.maxLength !== 0)
        result.pattern = nonBlankPattern;
      else if (
        !writeKey ||
        src.pattern !== "^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$"
      )
        fail("Custom patterns require manual migration.");
    }
    const fits = (value) =>
      !(value.length < result.minLength || value.length > result.maxLength);
    if (src.format !== undefined) {
      if (
        typeof src.format !== "string" ||
        !Object.hasOwn(formats, src.format) ||
        !fits(formats[src.format])
      )
        fail("Unsupported text format or incompatible length bounds.");
      result.format = src.format;
    }
    if (src.enum !== undefined) {
      if (
        choiceError(src.enum) ||
        src.format ||
        src.enum.some((v) => privateName.test(v) || !fits(v))
      )
        fail("Use short public text choices within the declared limits.");
      result.enum = [...src.enum];
    }
  } else if (type === "integer" || type === "number") {
    allowed.push("minimum", "maximum", "format");
    if (src.format !== undefined) {
      if (
        !(
          type === "integer" ? ["int32", "int64"] : ["float", "double"]
        ).includes(src.format)
      )
        fail("Unsupported number format.");
      result.format = src.format;
    }
    for (const key of ["minimum", "maximum"]) {
      if (!Object.hasOwn(src, key)) continue;
      const n = src[key];
      if (
        !Number.isFinite(n) ||
        Math.abs(n) > Number.MAX_SAFE_INTEGER ||
        (type === "integer" && !Number.isInteger(n)) ||
        (src.format === "int32" && (n < -2147483648 || n > 2147483647))
      )
        fail(
          "Use finite bounds in the exact JSON range and declared number format.",
        );
      result[key] = n;
    }
    if (result.minimum > result.maximum) fail("Minimum exceeds maximum.");
  } else if (type !== "boolean")
    fail("Choose a single JSON type without composition.");
  if (Object.keys(src).some((k) => !allowed.includes(k) && !k.startsWith("x-")))
    fail("Use a plain JSON schema without composition or custom rules.");
  return result;
}

function inputs(ctx, path, item, op, contract) {
  const params = new Map();
  for (const holder of [item, op]) {
    if (!Object.hasOwn(holder, "parameters")) continue;
    if (!Array.isArray(holder.parameters) || holder.parameters.length > 24)
      fail("Use up to 24 parameters.");
    const seen = new Set();
    for (const raw of holder.parameters) {
      const p = resolve(ctx.root, raw);
      if (!validKey(p.name) || !["path", "query", "header"].includes(p.in))
        fail(
          "Use public path, query and header names. Leave credentials and cookies out.",
        );
      const key =
        p.in + "." + (p.in === "header" ? p.name.toLowerCase() : p.name);
      if (seen.has(key)) fail("Declare each parameter only once.");
      seen.add(key);
      params.set(key, p);
    }
  }
  if (params.size > 24) fail("Use up to 24 parameters.");
  for (const name of path.matchAll(/\{([A-Za-z][A-Za-z0-9_]*)\}/g))
    if (!params.has("path." + name[1])) fail("Declare every path parameter.");
  for (const p of params.values()) {
    const required = flag(p, "required");
    if (
      p.content !== undefined ||
      !optional(p.allowEmptyValue) ||
      !optional(p.allowReserved) ||
      (p.style !== undefined &&
        p.style !== (p.in === "query" ? "form" : "simple"))
    )
      fail("Use simple path and header parameters and form query parameters.");
    const key = p.in === "header" && p.name.toLowerCase() === "idempotency-key";
    const rule = schema(ctx, p.schema, 1, key);
    if (p.explode !== undefined && !flag(p, "explode") && rule.type === "array")
      fail("Use repeated query values for lists.");
    if (key) {
      if (!required || rule.type !== "string" || Object.keys(rule).length > 1)
        fail("Custom Idempotency-Key rules require manual migration.");
      contract.requires_key = true;
      ctx.notes.add("Idempotency-Key requires shared or Kubernetes mode.");
      continue;
    }
    if (p.in === "header" && !publicHeader(p.name, false))
      fail(
        "Use a business X- header, If-Match, If-None-Match, Prefer or Accept-Language.",
      );
    if (p.in === "path" && (!required || !path.includes("{" + p.name + "}")))
      fail("Path parameters must match a required placeholder.");
    if (
      rule.nullable ||
      (!scalar(rule.type) &&
        !(
          p.in === "query" &&
          rule.type === "array" &&
          scalar(rule.items.type) &&
          !rule.items.nullable
        ))
    )
      fail("Use scalars or repeated query values.");
    if (
      rule.type === "array" &&
      rule.maxItems !== 0 &&
      rule.items.maxLength === 0
    )
      fail("A query list needs room for nonempty values.");
    if (required && (rule.maxLength === 0 || rule.maxItems === 0))
      fail("A required parameter needs room for at least one value.");
    (contract.parameters ??= []).push({
      name: p.name,
      in: p.in,
      ...(required ? { required } : {}),
      schema: rule,
    });
  }
  if (Object.hasOwn(op, "requestBody")) {
    const body = resolve(ctx.root, op.requestBody);
    const required = flag(body, "required");
    contract.body = {
      ...(required ? { required } : {}),
      schema: content(ctx, body.content, true).schema,
    };
  }
}

function content(ctx, raw, request) {
  if (
    !request &&
    (raw === undefined || (isMap(raw) && !Object.keys(raw).length))
  )
    return {};
  if (!isMap(raw) || Object.keys(raw).length !== 1)
    fail("Choose one JSON media type.");
  const media = Object.keys(raw)[0],
    item = raw[media];
  if (
    media !== "application/json" &&
    (request || media !== "application/problem+json")
  )
    fail("Use application/json or an application/problem+json response.");
  if (!isMap(item) || !item.schema || item.encoding !== undefined)
    fail("Each JSON body needs a schema without custom encoding.");
  return { media, schema: schema(ctx, item.schema) };
}

function responses(ctx, op, contract) {
  const items = resolve(ctx.root, op.responses);
  for (const status of Object.keys(items).sort()) {
    if (status.startsWith("x-")) continue;
    if (
      !/^(?:[245]\d\d|default)$/.test(status) ||
      contract.responses.length >= 16
    )
      fail("Use up to 16 distinct 2xx, 4xx, 5xx or default responses.");
    const item = resolve(ctx.root, items[status]);
    if (item.links !== undefined)
      fail("Response links require manual migration.");
    const res = { status, ...content(ctx, item.content, false) };
    if (["204", "205"].includes(status) && res.schema)
      fail("Use an empty 204 or 205 response.");
    if (item.headers !== undefined) {
      if (!isMap(item.headers) || Object.keys(item.headers).length > 16)
        fail("Use a short set of response headers.");
      const seen = new Set();
      for (const [name, raw] of Object.entries(item.headers)) {
        const key = name.toLowerCase();
        if (
          [
            "x-request-id",
            "hatch-submission-id",
            "idempotency-replayed",
            "hatch-event",
            "hatch-contract",
          ].includes(key)
        ) {
          ctx.notes.add(
            "Hatch sets its own request, delivery and replay headers.",
          );
          continue;
        }
        const field = resolve(ctx.root, raw);
        const required = flag(field, "required"),
          rule = schema(ctx, field.schema);
        if (
          !publicHeader(name, true) ||
          !scalar(rule.type) ||
          rule.nullable ||
          seen.has(key) ||
          seen.size >= 12 ||
          field.content !== undefined ||
          (field.style !== undefined && field.style !== "simple")
        )
          fail("Use distinct public response headers with scalar schemas.");
        seen.add(key);
        (res.headers ??= {})[name] = {
          ...(required ? { required } : {}),
          schema: rule,
        };
      }
    }
    if (!contract.status && status.startsWith("2"))
      contract.status = Number(status);
    contract.responses.push(res);
  }
  if (!contract.status) fail("Declare a successful HTTP response.");
}

function operation(root, method, path, item, notes) {
  if (method === "?" || path === "(invalid path)")
    fail("Use whole path segments and named placeholders like {tenant}.");
  if (!["get", "post", "put", "patch", "delete"].includes(method))
    fail("Use GET, POST, PUT, PATCH or DELETE.");
  if (/^\/(?:healthz$|readyz$|info(?:\/|$))/.test(path))
    fail("Hatch manages its own info and probe routes.");
  const ctx = { root, nodes: 0, notes };
  const op = resolve(root, item[method]);
  if (op.callbacks !== undefined) fail("Callbacks require manual migration.");
  if (op["x-hatch-publish"] !== undefined)
    notes.add("Choose a queue explicitly to publish a message.");
  if ([op, item, root].some((v) => Object.hasOwn(v, "servers")))
    notes.add(
      "Use the new service address. Server URLs and their path prefixes are omitted.",
    );
  if (root.webhooks !== undefined)
    notes.add(
      "Only paths are imported. OpenAPI webhooks need separate handlers.",
    );
  if (op.security !== undefined || root.security !== undefined)
    notes.add(
      "Hatch uses bearer access. Review the original authorization rules separately.",
    );
  const id = Object.hasOwn(op, "operationId")
    ? op.operationId
    : method +
      path
        .split(/[^A-Za-z0-9]+/)
        .filter(Boolean)
        .map((s) => s[0].toUpperCase() + s.slice(1))
        .join("");
  if (
    typeof id !== "string" ||
    id.length > 100 ||
    !/^[A-Za-z][A-Za-z0-9_]*(?:[.-][A-Za-z0-9_]+)*$/.test(id)
  )
    fail(
      "Use a short operationId starting with a letter and separate words with dots, underscores or hyphens.",
    );
  const name = /[.-]/.test(id)
    ? "route" +
      id
        .split(/[^A-Za-z0-9]+/)
        .filter(Boolean)
        .map((s) => s[0].toUpperCase() + s.slice(1))
        .join("")
    : id;
  if (
    name.length > 100 ||
    /^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])$/i.test(id) ||
    /^(?:break|case|chan|const|continue|default|defer|else|fallthrough|for|func|go|goto|if|import|interface|map|package|range|return|select|struct|switch|type|var)$/.test(
      id,
    ) ||
    [
      "APIError",
      "InternalServerError",
      "BadRequestError",
      "UnauthorizedError",
      "Errors",
    ].includes(id[0].toUpperCase() + id.slice(1))
  )
    fail(
      "Use an operationId that is a Go identifier and avoids APIWeaver handler names.",
    );
  const contract = { responses: [] };
  inputs(ctx, path, item, op, contract);
  if (method === "get" && (contract.body || contract.requires_key))
    fail("GET cannot declare a body or write key.");
  responses(ctx, op, contract);
  return { name, operation_id: id, method, path, contract };
}

export function apiRoutes(root) {
  if (typeof root.openapi !== "string" || !/^3\.[01]\./.test(root.openapi))
    fail("Use OpenAPI 3.0 or 3.1.");
  const paths = resolve(root, root.paths);
  const rows = [];
  let expanded = 0;
  for (const path of Object.keys(paths).sort()) {
    if (!path.startsWith("/")) continue;
    const variables = path.match(/\{[^{}]*\}/g) || [];
    const safePath =
      path.length <= 240 &&
      /^\/(?:[a-zA-Z0-9_-][a-zA-Z0-9_.-]*|\{[A-Za-z][A-Za-z0-9_]*\})(?:\/(?:[a-zA-Z0-9_-][a-zA-Z0-9_.-]*|\{[A-Za-z][A-Za-z0-9_]*\}))*$/.test(
        path,
      ) &&
      variables.length === new Set(variables).size
        ? path
        : "(invalid path)";
    if (rows.length >= 100) fail("Use a document with at most 100 operations.");
    let item;
    try {
      item = resolve(root, paths[path]);
    } catch (e) {
      rows.push({ method: "?", path: safePath, reason: e.message });
      continue;
    }
    for (const method of [
      "get",
      "post",
      "put",
      "patch",
      "delete",
      "options",
      "head",
      "trace",
    ]) {
      if (!Object.hasOwn(item, method)) continue;
      if (rows.length >= 100)
        fail("Use a document with at most 100 operations.");
      const notes = new Set();
      const entry = { method, path: safePath };
      try {
        entry.endpoint = operation(root, method, safePath, item, notes);
        entry.notes = [...notes];
      } catch (e) {
        entry.reason = e.message;
      }
      if (entry.endpoint) {
        expanded += new TextEncoder().encode(
          JSON.stringify(entry.endpoint),
        ).length;
        if (expanded > 2 * 1024 * 1024)
          fail("Split the document to keep expanded rules under 2 MiB.");
      }
      rows.push(entry);
    }
  }
  if (!rows.length) fail("No operations found under paths.");
  return rows;
}

export function canAccept(e) {
  const { body, responses } = e.contract;
  const ok = responses.find((r) => r.status === "202");
  return (
    ["post", "put", "patch"].includes(e.method) &&
    body?.required &&
    body.schema.type === "object" &&
    !body.schema.nullable &&
    ok &&
    !ok.headers &&
    (!ok.schema ||
      (ok.media === "application/json" &&
        JSON.stringify(ok.schema) === JSON.stringify(body.schema)))
  );
}

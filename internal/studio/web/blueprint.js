// Read request shapes in the tab. Only a deliberately applied list of field
// names, types and bounds can enter a plan. Never forward a pasted body, fetch
// a remote reference, or use sample values as generated example data.
import { JSON_SCHEMA, load } from "./js-yaml.js";

export const kinds = {
  string: "Text",
  integer: "Whole number",
  number: "Decimal",
  boolean: "True / false",
  array: "List of text",
  objects: "List of objects",
  object: "JSON object",
  int32: "Signed 32-bit",
  uint32: "Unsigned 32-bit",
};
const isMap = (v) => v && typeof v === "object" && !Array.isArray(v);
const fail = (message) => {
  throw Error(message);
};
const fieldName = /^[a-zA-Z][a-zA-Z0-9_]*$/;
const sensitive =
  /password|passwd|secret|credential|(?:api|access|private)[_-]?key|token|authorization|cookie|signature/i;
export function checkName(name) {
  if (!name || name.length > 80 || !fieldName.test(name))
    return "Start the field name with a letter. Use letters, numbers and underscores only.";
  if (sensitive.test(name))
    return "Keep credentials out of the service fields. Use secrets in Settings instead.";
  if (["constructor", "prototype"].includes(name))
    return "Choose another field name.";
  return "";
}

// The same vocabulary is supported in manual input, imported OpenAPI and
// scaffold.Field. Choices become part of the shared contract.
export function choiceError(options) {
  if (!Array.isArray(options) || !options.length || options.length > 32)
    return "Use 1 to 32 allowed values, or leave this blank to accept any text.";
  if (new Set(options).size !== options.length)
    return "List each allowed value only once.";
  if (
    options.some(
      (v) =>
        typeof v !== "string" ||
        !/^[A-Za-z0-9](?:[A-Za-z0-9_. -]{0,62}[A-Za-z0-9_.-])?$/.test(v),
    )
  )
    return "Use up to 64 letters A–Z, digits, spaces, dots, underscores or hyphens per value. Start with a letter or digit and remove empty entries.";
  return "";
}

export function checkPath(path) {
  return (
    path.length <= 160 &&
    /^\/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*(\/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*)*$/.test(
      path,
    )
  );
}

function decode(source) {
  source = source.trim();
  if (!source) fail("Paste a JSON object or choose a request or OpenAPI file.");
  if (new TextEncoder().encode(source).length > 512 * 1024)
    fail("Use a smaller JSON or YAML file or a single request under 512 KB.");
  if (
    !source.startsWith("{") &&
    !source.startsWith("[") &&
    /^(?:openapi|["']openapi["'])\s*:/m.test(source)
  ) {
    let spec;
    try {
      spec = load(source, { schema: JSON_SCHEMA, maxAliases: 0, maxDepth: 64 });
    } catch {
      fail(
        "Check the OpenAPI YAML. Use one document with unique fields, no YAML aliases and at most 64 nested levels.",
      );
    }
    if (!isMap(spec) || !Object.hasOwn(spec, "openapi"))
      fail(
        "Use an OpenAPI 3 YAML document, or paste a single request as JSON.",
      );
    return spec;
  }
  let data;
  try {
    data = JSON.parse(source);
  } catch {
    fail(
      'Use a JSON object with quoted field names, such as {"title":"Repair"}.',
    );
  }
  if (!isMap(data))
    fail("Use one JSON object. If you have a list, paste just one record.");
  // JSON.parse alone accepts duplicate keys. On syntactically valid JSON a
  // quoted token followed by a colon is always an object member name.
  const stack = [];
  for (const [part] of source.matchAll(/"(?:[^"\\]|\\.)*"\s*:?|[{}]/g)) {
    if (part === "{") stack.push(new Set());
    else if (part === "}") stack.pop();
    else if (part.endsWith(":")) {
      const field = JSON.parse(part.slice(0, -1)),
        keys = stack.at(-1);
      if (keys.has(field))
        fail(
          "A property name appears twice. Remove duplicate fields before using this data.",
        );
      keys.add(field);
    }
  }
  return data;
}

function nameFor(key) {
  const err = checkName(key);
  if (err) fail(err);
  return key;
}

// Treat each list element as another observation of the same record.
// A missing field is optional. Do not retain or infer enums from examples.
function observations(records, budget, depth = 1, prefix = "") {
  const keys = new Set();
  for (const record of records)
    for (const key of Object.keys(record)) {
      keys.add(key);
      if (keys.size > 32) fail("Use up to 32 fields per object.");
    }
  takeFields(budget, depth, keys.size);
  return Array.from(keys, (key) => {
    const name = nameFor(key),
      path = prefix + name;
    const values = records
      .filter((r) => Object.hasOwn(r, key))
      .map((r) => r[key]);
    const f = {
      name,
      type: "",
      required: values.length === records.length,
      min: "",
      max: "",
    };
    const types = new Set(
      values.map((v) =>
        v === null ? "null" : Array.isArray(v) ? "array" : typeof v,
      ),
    );
    if (types.has("null"))
      fail(
        path +
          " is null. Use a value that shows its type, or omit the field and add it as optional.",
      );
    if (types.size !== 1)
      fail(path + " has different types. Use the same type in every item.");
    f.type = types.values().next().value;
    if (f.type === "number") {
      if (
        values.some(
          (v) => !Number.isFinite(v) || Math.abs(v) > Number.MAX_SAFE_INTEGER,
        )
      )
        fail(
          "Use text for long identifiers. Put quotation marks around that value.",
        );
      if (values.every(Number.isSafeInteger)) f.type = "integer";
    } else if (f.type === "object") {
      if (values.some((v) => Object.keys(v).length))
        f.fields = observations(values, budget, depth + 1, path + ".");
    } else if (f.type === "array") {
      const entries = values.flat();
      if (!entries.length) budget.empty.push(path);
      else if (entries.every(isMap)) {
        f.type = "objects";
        f.fields = observations(entries, budget, depth + 1, path + "[].");
      } else if (!entries.every((v) => typeof v === "string"))
        fail(
          path +
            " needs a list of strings or a list of objects. Use the same type for every item.",
        );
    }
    return f;
  });
}
function takeFields(budget, depth, n) {
  if (n < 1 || n > 32) fail("Use between 1 and 32 fields in each object.");
  if (depth > 5 || (budget.remaining -= n) < 0)
    fail(
      "Use up to 64 fields across five levels. Check the document for circular references.",
    );
}
// Empty lists carry no evidence of their item type. Keep the decision with
// the person importing the request and discard it when either input changes.
export class EmptyLists extends Error {
  constructor(paths) {
    super(
      paths.join(", ") +
        (paths.length === 1 ? " is empty." : " are empty.") +
        " Include a text value or one object to show the item type.",
    );
    this.paths = paths;
  }
}

// The optional checker lives in the tab apart from the editable shape.
// Give it only the JSON bodies, never the URL, headers or a source file.
// Reuse the manual checker's byte counting, whitespace and field rules.
function exampleCheck(bodies) {
  return (fields, limit) =>
    bodies.map((body) => inspectBody(body, fields, limit)[0]);
}

function sample(body, { second, textLists, onCheck }, data = decode(body)) {
  const records = [data];
  if (second) {
    try {
      if (!second.trimStart().startsWith("{"))
        fail("Paste a single JSON object.");
      const other = decode(second);
      if (Object.hasOwn(other, "openapi") || (other.swagger && other.paths))
        fail("Use a request body instead of a service description.");
      records.push(other);
    } catch (e) {
      fail("Second request · " + e.message);
    }
  }
  if (records.some((record) => !Object.keys(record).length))
    fail("Include at least one field in each request.");
  const budget = { remaining: 64, empty: [] };
  const fields = observations(records, budget);
  if (budget.empty.length && !textLists) throw new EmptyLists(budget.empty);
  onCheck?.(exampleCheck(second ? [body, second] : [body]));
  return {
    fields,
    path: "",
    example: true,
    ...(second ? { compared: true } : {}),
  };
}

// Never fetch other documents or echo reference targets. They may include
// private file names, hostnames or credentials.
const splitSpec =
  "This API uses other files. Open a combined OpenAPI file or paste a test POST. In APIWeaver, save OpenAPI JSON. In a Hatch project, run hatch api export.";

export function resolve(root, item) {
  const seen = new Set();
  while (isMap(item) && Object.hasOwn(item, "$ref")) {
    const key = item.$ref;
    if (typeof key === "string" && key && !key.startsWith("#")) fail(splitSpec);
    if (
      typeof key !== "string" ||
      !key.startsWith("#/") ||
      key.length > 512 ||
      seen.has(key) ||
      seen.size >= 24
    )
      fail("Use local, non-circular references in one document.");
    if (
      Object.keys(item).some(
        (k) => !["$ref", "summary", "description"].includes(k),
      )
    )
      fail("Use a reference without extra schema rules.");
    seen.add(key);
    item = root;
    for (const part of key.slice(2).split("/")) {
      const name = part.replaceAll("~1", "/").replaceAll("~0", "~");
      const index = Array.isArray(item) && /^(?:0|[1-9][0-9]*)$/.test(name);
      if ((!isMap(item) && !index) || !Object.hasOwn(item, name))
        fail("One of the schema references is missing.");
      item = item[name];
    }
  }
  if (!isMap(item)) fail("Choose an operation with a JSON object schema.");
  return item;
}

// Keep these in sync with scaffold.propertySpec and the bounded example
// sizes. The server remains authoritative for every plan.
export function boundError(type, bound, value) {
  if (!value) return "";
  if (type === "objects") type = "array";
  const size = ["array", "string"].includes(type);
  const number = Number(value);
  if (type === "number") {
    return /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(value) &&
      Number.isFinite(number)
      ? ""
      : "Use a decimal number such as 0.5.";
  }
  if (!/^-?(0|[1-9]\d*)$/.test(value) || !Number.isSafeInteger(number))
    return "Use a whole number within the exact JSON integer range.";
  if (size) {
    const limit = bound === "min" ? (type === "array" ? 64 : 1024) : 2147483647;
    if (number > limit || value.startsWith("-"))
      return "Use a whole number from 0 to " + limit + ".";
  }
  if (type === "uint32" && (number < 0 || number > 4294967295))
    return "Use a whole number from 0 to 4294967295.";
  if (type === "int32" && (number < -2147483648 || number > 2147483647))
    return "Use a whole number from -2147483648 to 2147483647.";
  return "";
}

// Match only Hatch’s fixed, portable nonblank rule. Never compile a
// regular expression from an imported document.
export const nonBlankPattern = String.raw`[^\u0009-\u000D\u0020\u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]`;
// Check the small field editor's rules only. No service is running and this
// text never becomes part of a plan, command or source archive.
export function inspectBody(source, fields, limit) {
  const invalid = (message, rule) => [{ message, rule }];
  const size = new TextEncoder().encode(source).length;
  if (size > limit)
    return invalid(
      `This request uses ${size} bytes. The service limit is ${limit} bytes.`,
      size <= 512 * 1024 ? "size" : undefined,
    );
  if (size > 512 * 1024)
    return invalid(
      "The browser can check up to 512 KiB. Try this body with the local service.",
    );
  if (!/^[\r\n \t]*\{/.test(source))
    return invalid("Paste one JSON object. Start with { and end with }.");
  let body;
  try {
    body = decode(source);
    // decode accepts YAML and strips Unicode whitespace for imports. Test
    // the original JSON bytes, including any padding around the object.
    JSON.parse(source);
  } catch (e) {
    return invalid(
      e instanceof SyntaxError
        ? "Check the JSON syntax and surrounding whitespace."
        : e.message,
    );
  }
  if (!fields) return [];
  const problems = [];
  checkObject(body, fields, "", problems);
  return problems;
}
function checkObject(body, fields, prefix, problems) {
  // A rule identifies an editable control. Keep the guidance separate from
  // the user-facing wording and never retain the submitted value.
  const report = (path, message, rule) =>
    problems.push({ path, message, rule });
  const known = new Set(fields.map((f) => f.name.trim()));
  const extra = Object.keys(body).filter((key) => !known.has(key));
  if (extra.length) {
    const safe = extra.filter((key) => !checkName(key)).slice(0, 3);
    report(
      safe.length ? prefix + safe[0] : "",
      (prefix ? prefix.slice(0, -1) + " · " : "") +
        "Remove " +
        extra.length +
        " unlisted field" +
        (extra.length > 1 ? "s" : "") +
        (safe.length ? " including " + safe.join(", ") : "") +
        (prefix
          ? ", or import an updated definition for this object."
          : ", or add the fields in the previous step."),
      !prefix && fields.length < 32 ? "add" : undefined,
    );
  }
  for (const f of fields) {
    if (problems.length >= 10) return;
    const name = f.name.trim(),
      key = prefix + name;
    if (!Object.hasOwn(body, name)) {
      if (f.required)
        report(
          key,
          key + " is required. Add the field or make it optional.",
          "required",
        );
      continue;
    }
    const v = body[name];
    let ok,
      measure,
      unit = "";
    switch (f.type) {
      case "objects":
        ok = Array.isArray(v);
        if (ok) {
          measure = v.length;
          for (
            let index = 0;
            index < v.length && problems.length < 10;
            index++
          ) {
            const item = key + "[" + index + "]";
            if (!isMap(v[index]))
              report(item, item + " expects a JSON object.");
            else checkObject(v[index], f.fields, item + ".", problems);
          }
        }
        unit = " items";
        break;
      case "array":
        ok = Array.isArray(v) && v.every((item) => typeof item === "string");
        if (ok) measure = v.length;
        unit = " items";
        break;
      case "string":
        ok = typeof v === "string";
        if (ok) measure = Array.from(v).length;
        if (ok && f.choices && !f.choices.includes(v))
          report(
            key,
            key + " must be one of " + f.choices.join(", ") + ".",
            "choices",
          );
        if (ok && f.nonblank && !new RegExp(nonBlankPattern).test(v))
          report(
            key,
            key + " needs a character other than whitespace.",
            "nonblank",
          );
        unit = " characters";
        break;
      case "number":
        ok = Number.isFinite(v);
        measure = v;
        break;
      case "integer":
      case "int32":
      case "uint32":
        ok = Number.isSafeInteger(v);
        if (f.type === "int32") ok = ok && v >= -2147483648 && v <= 2147483647;
        if (f.type === "uint32") ok = ok && v >= 0 && v <= 4294967295;
        measure = v;
        break;
      case "boolean":
        ok = typeof v === "boolean";
        break;
      case "object":
        ok = isMap(v);
        if (ok && f.fields) checkObject(v, f.fields, key + ".", problems);
        break;
    }
    if (!ok) {
      report(
        key,
        key +
          " expects " +
          {
            string: "text",
            integer: "a whole number",
            int32: "a signed 32-bit integer",
            uint32: "an unsigned 32-bit integer",
            boolean: "true or false",
            array: "a list of text",
            objects: "a list of objects",
            object: "a JSON object",
            number: "a number",
          }[f.type] +
          (v === null && !f.required
            ? ". Omit this field instead of using null."
            : Number.isInteger(v) && !Number.isSafeInteger(v)
              ? ". Use text for long identifiers."
              : "."),
        !prefix && !f.fields ? "type" : undefined,
      );
    } else if (f.min.trim() && measure < Number(f.min)) {
      report(
        key,
        key +
          " needs at least " +
          f.min.trim() +
          (Number(f.min) === 1 ? unit.slice(0, -1) : unit) +
          ".",
        "min",
      );
    } else if (f.max.trim() && measure > Number(f.max)) {
      report(
        key,
        key +
          " allows at most " +
          f.max.trim() +
          (Number(f.max) === 1 ? unit.slice(0, -1) : unit) +
          ".",
        "max",
      );
    }
  }
}

// Called only for a valid, duplicate-free JSON document previously checked
// by inspectBody. Use offsets into the original text so repeated values,
// escaped names and Unicode don't change the selection or rewrite the body.
export function locateField(source, path) {
  const tokens = /"(?:[^"\\]|\\.)*"|[[\]{}]|[^\s,:"[\]{}]+/g;
  const read = () => tokens.exec(source)?.[0];
  const opens = (token) => token === "[" || token === "{";
  const closes = (token) => token === "]" || token === "}";
  function skip(token) {
    let depth = opens(token) ? 1 : 0;
    while (depth) {
      const t = read();
      if (!t) return false;
      if (opens(t)) depth++;
      if (closes(t)) depth--;
    }
    return true;
  }
  let value = read();
  for (const step of path.match(/\w+/g) || []) {
    if (!opens(value)) return;
    const array = value === "[";
    let i = 0;
    for (;;) {
      const token = read();
      if (!token) return;
      if (closes(token)) {
        // A missing property belongs just before this object's closing brace.
        if (array) return;
        return [tokens.lastIndex - 1, tokens.lastIndex - 1];
      }
      const key = array ? String(i++) : JSON.parse(token);
      value = array ? token : read();
      if (!value) return;
      if (key === step) break;
      if (!skip(value)) return;
    }
  }
  const start = tokens.lastIndex - value.length;
  if (skip(value)) return [start, tokens.lastIndex];
}

function supportedRules(rule, textField = false) {
  return (
    ![
      ...(textField ? [] : ["enum"]),
      "minProperties",
      "maxProperties",
      "patternProperties",
      "unevaluatedProperties",
      "propertyNames",
      "oneOf",
      "anyOf",
      "allOf",
      "not",
      "const",
      "multipleOf",
      "if",
      "then",
      "else",
      "contains",
      "prefixItems",
      "dependentRequired",
      "dependentSchemas",
    ].some((key) => Object.hasOwn(rule, key)) &&
    ["exclusiveMinimum", "exclusiveMaximum"].every(
      (k) => !Object.hasOwn(rule, k) || rule[k] === false,
    ) &&
    (!Object.hasOwn(rule, "pattern") ||
      (textField && rule.pattern === nonBlankPattern)) &&
    !rule.readOnly &&
    !rule.writeOnly &&
    !rule.nullable &&
    !rule.uniqueItems &&
    rule.format !== "password"
  );
}

// The contract can require more than the body we can transport. Explain
// discrepancies locally without copying parameter examples or header values.
function importDetails(root, entry) {
  const context = { remaining: 64, loose: false, formats: [] };
  const body = resolve(root, entry.post.requestBody);
  const media = body.content?.["application/json"];
  const fields = schemaFields(root, resolve(root, media?.schema), context);
  const notes = [];
  if (
    [entry, entry.post].some(
      (op) => Array.isArray(op.parameters) && op.parameters.length,
    )
  )
    notes.push(
      "URL parameters, cookies and header rules stay with the original API. Check the client before switching.",
    );
  if (context.formats.length)
    notes.push(
      "Check custom formats separately for " +
        context.formats.slice(0, 3).join(", ") +
        (context.formats.length > 3 ? " and other fields." : "."),
    );
  if (context.loose)
    notes.push(
      "Hatch rejects extra keys in objects with named fields. Your contract can allow them.",
    );
  return { fields, ...(notes.length ? { notes } : {}) };
}

function schemaFields(root, schema, budget, depth = 1, prefix = "") {
  if (
    !isMap(schema.properties) ||
    (schema.type && schema.type !== "object") ||
    !supportedRules(schema) ||
    typeof schema.additionalProperties === "object"
  )
    fail(
      "Use one object with named fields. Composed schemas need a manual review.",
    );
  if (schema.additionalProperties !== false) budget.loose = true;
  takeFields(budget, depth, Object.keys(schema.properties).length);
  const required = schema.required ?? [];
  if (
    !Array.isArray(required) ||
    required.length > 32 ||
    new Set(required).size !== required.length ||
    required.some(
      (name) =>
        typeof name !== "string" || !Object.hasOwn(schema.properties, name),
    )
  )
    fail("Check the required fields in the request schema.");
  return Object.entries(schema.properties).map(([key, property]) => {
    const name = nameFor(key),
      path = prefix + name;
    const rule = resolve(root, property);
    let type = rule.type;
    const text = type === "string";
    if (
      typeof type !== "string" ||
      !Object.hasOwn(kinds, type) ||
      type === "objects" ||
      !supportedRules(rule, text)
    )
      fail(
        path +
          " uses a rule Hatch cannot represent. Choose a simpler operation or paste a test request to start from its structure.",
      );
    if (type === "integer" && rule.format === "int32") type = "int32";
    else if (rule.format) budget.formats.push(path);
    let children;
    if (type === "object") {
      if (Object.hasOwn(rule, "properties"))
        children = schemaFields(root, rule, budget, depth + 1, path + ".");
      else if (
        rule.required ||
        rule.additionalProperties === false ||
        typeof rule.additionalProperties === "object"
      )
        fail(path + " needs an object with named fields.");
    }
    if (type === "array") {
      const item = resolve(root, rule.items);
      if (item.type === "object" || (!item.type && isMap(item.properties))) {
        type = "objects";
        children = schemaFields(root, item, budget, depth + 1, path + "[].");
      } else if (
        item.type !== "string" ||
        !supportedRules(item) ||
        Object.hasOwn(item, "maxLength") ||
        Object.hasOwn(item, "minLength") ||
        item.format
      )
        fail(
          path + " needs a list of plain text or objects with named fields.",
        );
    }
    const metric =
      type === "string"
        ? ["minLength", "maxLength"]
        : type === "array" || type === "objects"
          ? ["minItems", "maxItems"]
          : ["boolean", "object"].includes(type)
            ? []
            : ["minimum", "maximum"];
    const bounds = metric.map((k) => {
      if (!Object.hasOwn(rule, k)) return "";
      const value = rule[k];
      if (
        !Number.isFinite(value) ||
        Math.abs(value) > Number.MAX_SAFE_INTEGER ||
        (type !== "number" && !Number.isSafeInteger(value))
      )
        fail(
          "Some field bounds cannot be represented. Check the numbers in the request schema.",
        );
      const error = boundError(
        type,
        k === metric[0] ? "min" : "max",
        String(value),
      );
      if (error) fail("Check the limit on " + path + ". " + error);
      return String(value);
    });
    if (rule.pattern === nonBlankPattern && Number(bounds[1] || 1) === 0)
      fail("Nonblank text needs space for at least one character.");
    if (bounds[0] && bounds[1] && Number(bounds[0]) > Number(bounds[1]))
      fail("Check the minimum and maximum on " + path + ".");
    if (Object.hasOwn(rule, "enum")) {
      const options = rule.enum;
      if (
        !text ||
        choiceError(options) ||
        options.some(
          (v) =>
            v.length < Number(bounds[0]) ||
            (bounds[1] && v.length > Number(bounds[1])),
        )
      )
        fail(
          path +
            " needs 1 to 32 distinct text choices. Use up to 64 letters, digits, spaces, dots, underscores or hyphens, beginning with a letter or digit. Check the length limits.",
        );
    }
    return {
      name,
      type,
      required: required.includes(key),
      ...(children ? { fields: children } : {}),
      ...(rule.enum ? { choices: rule.enum } : {}),
      ...(rule.pattern === nonBlankPattern ? { nonblank: true } : {}),
      min: bounds[0] ?? "",
      max: bounds[1] ?? "",
    };
  });
}

// Read a small, literal subset of cURL as text. Never execute it, expand
// variables, read referenced files or contact a pasted address.
function commandWords(text) {
  const words = [];
  let word = "",
    quote = "",
    active = false;
  const bad = () =>
    fail(
      "Use one literal cURL POST with a JSON body. Leave out variables and shell commands, or paste just the JSON.",
    );
  const finish = () => {
    if (active) words.push(word);
    if (words.length > 128) bad();
    word = "";
    active = false;
  };
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quote && c === quote) {
      quote = "";
      continue;
    }
    if (quote !== "'") {
      if (c === "\\") {
        const next = text[++i];
        if (next === undefined) bad();
        if (next === "\r" && text[i + 1] === "\n") {
          i++;
          continue;
        }
        if (next === "\n") continue;
        if (quote === '"' && !['"', "\\", "$", "`"].includes(next))
          word += "\\";
        word += next;
        active = true;
        continue;
      }
      if (c === "$" || c === "`") bad();
    }
    if (!quote) {
      if (/[|;&<>()\r\n]/.test(c)) bad();
      if (c === "'" || c === '"') {
        quote = c;
        active = true;
        continue;
      }
      if (c === " " || c === "\t") {
        finish();
        continue;
      }
    }
    active = true;
    word += c;
  }
  if (quote) bad();
  finish();
  return words;
}
// Read one literal POST, either as cURL or a request copied from an HTTP
// client. Discard the authority and every header. Never resolve variables,
// load referenced files or interpret a second request.
function postPath(address) {
  const match = /^(?:https?:\/\/([^/?#@\s\\]+))?(\/[^\s?#]*)$/i.exec(address);
  if (!match || !checkPath(match[2]))
    fail(
      "Use a fixed path such as /repairs. Remove any query, embedded credentials and extra options.",
    );
  if (match[1]) {
    try {
      new URL(address);
    } catch {
      fail("Use a path like /repairs or a complete HTTP address.");
    }
  }
  return match[2];
}
const browserHeader =
  /^(?:accept(?:-language|-encoding)?|user-agent|origin|referer|sec-(?:ch-ua|fetch)(?:-[a-z0-9-]+)?|sec-gpc|dnt|host|connection|content-length|cache-control|pragma|priority|content-type):/i;
function checkHeader(header) {
  if (!browserHeader.test(header) || /[\r\n\0]/.test(header))
    fail(
      "Remove credentials, cookies and custom headers. Keep the POST path and JSON body.",
    );
  if (
    /^content-type:/i.test(header) &&
    !/^content-type:\s*application\/json\s*(?:;|$)/i.test(header)
  )
    fail(
      "Only JSON requests are supported. Paste a JSON object or a POST with Content-Type application/json.",
    );
}

// A .http file may start with a request label or comments. Leave YAML
// comments alone unless the next line really is a request line.
const leadingComments = /^(?:(?:#|\/\/)[^\r\n]*\r?\n\s*)*/;
function requestStart(text) {
  return text.trimStart().replace(leadingComments, "");
}
// Route an intentional paste in the first step to the request editor before
// a single-line service name field can truncate it or flatten its newlines.
// "Post office" and "curl helper" are still ordinary names.
export function isRequestPaste(text) {
  const start = requestStart(text);
  return (
    /^\s*(?:\{|curl[ \t]+(?:-|["']?https?:\/\/))/.test(text) ||
    /^(?:POST[ \t]+(?:\/|https?:\/\/)|(?:---\r?\n)?openapi:[ \t])/i.test(start)
  );
}
export function canCompareSamples(text) {
  return (
    /^\s*(?:\{|curl[\t ])/.test(text) || /^POST[\t ]/i.test(requestStart(text))
  );
}
function httpShape(text, options) {
  if (!/^POST[\t ]/i.test(text))
    fail(
      "Choose a POST request. To design a new POST from another method, paste just its JSON body.",
    );
  const source = text.replaceAll("\r\n", "\n");
  const separator = /\n[ \t]*\n/.exec(source);
  if (!separator)
    fail("Leave a blank line between the POST headers and the JSON body.");
  const lines = source.slice(0, separator.index).split("\n");
  const line =
    /^POST[ \t]+(\S+)(?:[ \t]+HTTP\/(?:1\.[01]|2(?:\.0)?|3))?[ \t]*$/i.exec(
      lines.shift(),
    );
  if (!line || lines.length > 100)
    fail(
      "Use one POST with a path, optional headers, a blank line and a JSON object.",
    );
  const path = postPath(line[1]);
  for (const header of lines) checkHeader(header);
  const body = source.slice(separator.index + separator[0].length);
  if (!body.trimStart().startsWith("{") || /^(?:###|POST[ \t])/im.test(body))
    fail(
      "Copy one POST at a time with its JSON body. Leave out file references and other requests.",
    );
  return [{ ...sample(body, options), path }];
}
function curlShape(source, options) {
  // APIWeaver appends one of two literal environment placeholders to its
  // exported request. Discard only that whole argument at the very end.
  // Keep the normal ban on credentials and shell expansion everywhere else.
  const args = commandWords(
    source.replace(/ -H "Authorization: Bearer \$(?:HATCH_)?API_TOKEN"$/, ""),
  );
  let path = "",
    body = "",
    explicit = false;
  const limits = () =>
    fail(
      "Use one cURL POST with a fixed path and one JSON object. You can paste the body on its own.",
    );
  for (let i = 1; i < args.length; i++) {
    const arg = args[i];
    const next = () => args[++i] || limits();
    if (
      [
        "--silent",
        "--show-error",
        "--fail",
        "--compressed",
        "--location",
        "--disable",
        "--include",
        "--globoff",
      ].includes(arg) ||
      /^-[fsSLqi]+$/.test(arg)
    )
      continue;
    if (arg === "--max-time") {
      if (!/^\d+(?:\.\d+)?$/.test(next())) limits();
      continue;
    }
    if (arg === "-X" || arg === "--request" || arg.startsWith("-X")) {
      const method =
        arg.startsWith("-X") && arg.length > 2 ? arg.slice(2) : next();
      if (method.toUpperCase() !== "POST" || explicit) limits();
      explicit = true;
      continue;
    }
    if (arg === "-H" || arg === "--header" || arg.startsWith("-H")) {
      const header =
        arg.startsWith("-H") && arg.length > 2 ? arg.slice(2) : next();
      checkHeader(header);
      continue;
    }
    if (
      ["--json", "--data", "--data-raw", "--data-binary", "-d"].includes(arg) ||
      arg.startsWith("-d")
    ) {
      if (body) limits();
      body = arg.startsWith("-d") && arg.length > 2 ? arg.slice(2) : next();
      if (body === "<JSON_BODY>")
        fail(
          "This template has no body. In APIWeaver, enter test data, select Include request data and copy curl again. Or open OpenAPI JSON.",
        );
      if (!body.trimStart().startsWith("{")) limits();
      continue;
    }
    if (
      arg === "-b" ||
      arg === "--cookie" ||
      arg === "--user" ||
      arg.startsWith("-u")
    )
      fail(
        "Remove cookies and credentials first. You can paste just the JSON body.",
      );
    if (path) limits();
    const address = arg === "--url" ? next() : arg;
    path = postPath(address);
  }
  if (!body || !path) limits();
  return [{ ...sample(body, options), path }];
}

// This is a starting shape for a separate service, not an OpenAPI conversion.
// Return selectable results only. Drop the source document immediately.
export function readShape(
  text,
  { second = "", textLists = false, onCheck, onOpenAPI } = {},
) {
  const options = { second, textLists, onCheck };
  if (new TextEncoder().encode(text + second).length > 512 * 1024)
    fail(
      second
        ? "Keep both requests together under 512 KB."
        : "Use a request or OpenAPI document up to 512 KB.",
    );
  const start = requestStart(text);
  if (/^(?:POST|PATCH|PUT|GET|DELETE|HEAD|OPTIONS)[ \t]/i.test(start))
    return httpShape(start, options);
  if (/^\s*curl[\t ]/.test(text)) {
    return curlShape(text.trim(), options);
  }
  const data = decode(text);
  if (!Object.hasOwn(data, "openapi") && !(data.swagger && data.paths))
    return [sample(text, options, data)];
  if (second) fail("Remove the second request to review an OpenAPI file.");
  if (
    typeof data.openapi !== "string" ||
    !/^3\./.test(data.openapi) ||
    !isMap(data.paths)
  )
    fail("Use an OpenAPI 3 document with a paths section.");
  const choices = [];
  let unresolved;
  // A generated api/api.yml can delegate the whole paths table to an
  // index. Resolve local pointers before looking for individual routes.
  const paths = resolve(data, data.paths);
  onOpenAPI?.(data);
  for (const [path, value] of Object.entries(paths)) {
    let entry;
    try {
      entry = resolve(data, value);
    } catch (e) {
      if (path.startsWith("/")) unresolved ??= e.message;
      continue;
    }
    if (!entry.post) continue;
    if (choices.length === 100)
      fail("Use a smaller OpenAPI file with at most 100 POST operations.");
    try {
      if (!checkPath(path))
        fail(
          "This path needs a parameter or an unsupported character. Choose a fixed path.",
        );
      choices.push({
        path,
        ...importDetails(data, entry),
        // Only show numeric success codes to the author. A request import
        // does not generate any of the original response bodies.
        success: isMap(entry.post.responses)
          ? Object.keys(entry.post.responses).filter((key) =>
              /^2\d\d$/.test(key),
            )
          : [],
      });
    } catch (e) {
      choices.push({ path, error: e.message });
    }
  }
  if (!choices.length)
    fail(
      unresolved ||
        "No POST operations found. Paste an example of a JSON request instead.",
    );
  if (choices.every((choice) => choice.error)) fail(choices[0].error);
  if (unresolved)
    for (const choice of choices) {
      if (!choice.error)
        (choice.notes ??= []).push(
          "Some routes could not be read. " + unresolved,
        );
    }
  return choices;
}

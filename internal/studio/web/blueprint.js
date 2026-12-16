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

function checkCount(fields) {
  if (!fields.length || fields.length > 32)
    fail(
      "Use between 1 and 32 fields. You can model more in the full builder.",
    );
  return fields;
}

function sample(data) {
  const fields = Object.entries(data).map(([key, value]) => {
    const name = nameFor(key);
    let type = typeof value;
    if (value === null)
      fail(
        "Replace null with a value that shows the field type, or add that field by hand.",
      );
    if (Array.isArray(value)) {
      if (!value.length || value.some((v) => typeof v !== "string"))
        fail(
          "Lists need one or more sample strings. Use a single object for structured data.",
        );
      type = "array";
    } else if (type === "number") {
      if (!Number.isFinite(value) || Math.abs(value) > Number.MAX_SAFE_INTEGER)
        fail(
          "Use text for long identifiers. Put quotation marks around that value.",
        );
      if (Number.isSafeInteger(value)) type = "integer";
    }
    return { name, type, required: true, min: "", max: "" };
  });
  return { fields: checkCount(fields), path: "", example: true };
}

function resolve(root, item) {
  const seen = new Set();
  while (isMap(item) && Object.hasOwn(item, "$ref")) {
    const key = item.$ref;
    if (
      typeof key !== "string" ||
      !key.startsWith("#/") ||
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
      if (!isMap(item) || !Object.hasOwn(item, name))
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
const nonBlankPattern = String.raw`[^\u0009-\u000D\u0020\u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]`;
// Check the small field editor's rules only. No service is running and this
// text never becomes part of a plan, command or source archive.
export function checkBody(source, fields, limit) {
  const size = new TextEncoder().encode(source).length;
  if (size > limit)
    return [
      `This request uses ${size} bytes. The service limit is ${limit} bytes.`,
    ];
  if (size > 512 * 1024)
    return [
      "The browser can check up to 512 KiB. Try this body with the local service.",
    ];
  if (!/^[\r\n \t]*\{/.test(source))
    return ["Paste one JSON object. Start with { and end with }."];
  let body;
  try {
    body = decode(source);
    // decode accepts YAML and strips Unicode whitespace for imports. Test
    // the original JSON bytes, including any padding around the object.
    JSON.parse(source);
  } catch (e) {
    return [
      e instanceof SyntaxError
        ? "Check the JSON syntax and surrounding whitespace."
        : e.message,
    ];
  }
  if (!fields) return [];
  const problems = [];
  const known = new Set(fields.map((f) => f.name.trim()));
  const extra = Object.keys(body).filter((key) => !known.has(key));
  if (extra.length) {
    const safe = extra.filter((key) => !checkName(key)).slice(0, 3);
    problems.push(
      "Remove " +
        extra.length +
        " unlisted field" +
        (extra.length > 1 ? "s" : "") +
        (safe.length ? " including " + safe.join(", ") : "") +
        ", or add the fields in the previous step.",
    );
  }
  for (const f of fields) {
    const key = f.name.trim();
    if (!Object.hasOwn(body, key)) {
      if (f.required)
        problems.push(key + " is required. Add the field or make it optional.");
      continue;
    }
    const v = body[key];
    let ok,
      measure,
      unit = "";
    switch (f.type) {
      case "array":
        ok = Array.isArray(v) && v.every((item) => typeof item === "string");
        if (ok) measure = v.length;
        unit = " items";
        break;
      case "string":
        ok = typeof v === "string";
        if (ok) measure = Array.from(v).length;
        if (ok && f.nonblank && !new RegExp(nonBlankPattern).test(v))
          problems.push(key + " needs a character other than whitespace.");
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
        break;
    }
    if (!ok) {
      problems.push(
        key +
          " expects " +
          {
            string: "text",
            integer: "a whole number",
            int32: "a signed 32-bit integer",
            uint32: "an unsigned 32-bit integer",
            boolean: "true or false",
            array: "a list of text",
            object: "a JSON object",
            number: "a number",
          }[f.type] +
          (v === null && !f.required
            ? ". Omit this field instead of using null."
            : Number.isInteger(v) && !Number.isSafeInteger(v)
              ? ". Use text for long identifiers."
              : "."),
      );
    } else if (f.min.trim() && measure < Number(f.min)) {
      problems.push(
        key +
          " needs at least " +
          f.min.trim() +
          (Number(f.min) === 1 ? unit.slice(0, -1) : unit) +
          ".",
      );
    } else if (f.max.trim() && measure > Number(f.max)) {
      problems.push(
        key +
          " allows at most " +
          f.max.trim() +
          (Number(f.max) === 1 ? unit.slice(0, -1) : unit) +
          ".",
      );
    }
  }
  return problems;
}

function supportedRules(rule, textField = false) {
  return (
    ![
      "enum",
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

function objectSchema(root, request) {
  const body = resolve(root, request);
  const media = body.content?.["application/json"];
  const schema = resolve(root, media?.schema);
  if (
    !isMap(schema.properties) ||
    (schema.type && schema.type !== "object") ||
    !supportedRules(schema)
  )
    fail(
      "Use one object with named fields. Composed schemas need a manual review.",
    );
  checkCount(Object.keys(schema.properties));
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
  const fields = Object.entries(schema.properties).map(([key, property]) => {
    const name = nameFor(key);
    const rule = resolve(root, property);
    let type = rule.type;
    if (
      typeof type !== "string" ||
      !Object.hasOwn(kinds, type) ||
      !supportedRules(rule, type === "string")
    )
      fail(
        "This request uses constraints that the field editor cannot represent. Choose a simpler operation or define its fields manually.",
      );
    if (type === "integer" && rule.format === "int32") type = "int32";
    if (type === "array") {
      const item = resolve(root, rule.items);
      if (
        item.type !== "string" ||
        !supportedRules(item) ||
        Object.hasOwn(item, "maxLength") ||
        Object.hasOwn(item, "minLength") ||
        item.format
      )
        fail("Only lists of plain text are supported here.");
    }
    const metric =
      type === "string"
        ? ["minLength", "maxLength"]
        : type === "array"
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
      if (error) fail("Check the limit on " + name + ". " + error);
      return String(value);
    });
    if (rule.pattern === nonBlankPattern && Number(bounds[1] || 1) === 0)
      fail("Nonblank text needs space for at least one character.");
    if (bounds[0] && bounds[1] && Number(bounds[0]) > Number(bounds[1]))
      fail("Check the minimum and maximum on " + name + ".");
    return {
      name,
      type,
      required: required.includes(key),
      ...(rule.pattern === nonBlankPattern ? { nonblank: true } : {}),
      min: bounds[0] ?? "",
      max: bounds[1] ?? "",
    };
  });
  return checkCount(fields);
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
function curlShape(source) {
  const args = commandWords(source);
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
      ].includes(arg) ||
      /^-[fsSL]+$/.test(arg)
    )
      continue;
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
      if (
        !/^(?:accept(?:-language)?|user-agent|origin|referer|sec-[a-z-]+|content-type):/i.test(
          header,
        ) ||
        /[\r\n]/.test(header)
      )
        fail(
          "Remove credentials and custom headers first. Only the JSON body and path are needed.",
        );
      if (
        /^content-type:/i.test(header) &&
        !/^content-type:\s*application\/json\s*(?:;|$)/i.test(header)
      )
        limits();
      continue;
    }
    if (
      ["--json", "--data", "--data-raw", "--data-binary", "-d"].includes(arg) ||
      arg.startsWith("-d")
    ) {
      if (body) limits();
      body = arg.startsWith("-d") && arg.length > 2 ? arg.slice(2) : next();
      if (!body.trimStart().startsWith("{")) limits();
      continue;
    }
    if (path) limits();
    const address = arg === "--url" ? next() : arg;
    const matched = /^(?:https?:\/\/([^/?#@\s\\]+))?(\/[^\s?#]*)$/i.exec(
      address,
    );
    if (!matched || !checkPath(matched[2]))
      fail(
        "Use a fixed path such as /repairs. Remove any query, embedded credentials and extra cURL options.",
      );
    if (matched[1]) {
      try {
        new URL(address);
      } catch {
        limits();
      }
    }
    path = matched[2];
  }
  if (!body || !path) limits();
  return [{ ...sample(decode(body)), path }];
}

// This is a starting shape for a separate service, not an OpenAPI conversion.
// Return selectable results only. Drop the source document immediately.
export function readShape(text) {
  if (/^\s*curl[\t ]/.test(text)) {
    if (new TextEncoder().encode(text).length > 512 * 1024)
      fail("Use one cURL command under 512 KB.");
    return curlShape(text.trim());
  }
  const data = decode(text);
  if (!Object.hasOwn(data, "openapi") && !(data.swagger && data.paths))
    return [sample(data)];
  if (
    typeof data.openapi !== "string" ||
    !/^3\./.test(data.openapi) ||
    !isMap(data.paths)
  )
    fail("Use an OpenAPI 3 document with a paths section.");
  const choices = [];
  for (const [path, value] of Object.entries(data.paths)) {
    let entry;
    try {
      entry = resolve(data, value);
    } catch {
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
        fields: objectSchema(data, entry.post.requestBody),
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
      "No POST operations found. Paste an example of a JSON request instead.",
    );
  if (choices.every((choice) => choice.error)) fail(choices[0].error);
  return choices;
}

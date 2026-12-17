import {
  kinds,
  readShape,
  canCompareSamples,
  isRequestPaste,
  choiceError,
  EmptyLists,
  checkName,
  checkPath,
  boundError,
  inspectBody,
  locateField,
} from "./blueprint.js";
import { deployControls, deploymentName, deploymentReview, distributed, explain } from "./deployment.js";
import { walkthrough } from "./visuals.js";
import { apiRoutes } from "./api-import.js";
import { routePicker, contractList, contractNotice } from "./route-picker.js";

const goals = {
  records: [
    "Save and edit records",
    "Store and update form submissions.",
    "box",
  ],
  webhook: ["Receive a webhook", "Process a POST in the background.", "route"],
  worker: ["Process messages", "Read from one or more topics.", "stack"],
};
const split = (value) => value.split(",").map((item) => item.trim());
const field = (name = "", type = "string", required = true) => ({
  name,
  type,
  required,
  min: "",
  max: "",
});
const defaults = (kind) => ({
  kind,
  choseGoal: false,
  name: "",
  module: "",
  path: "",
  fields: [field(kind === "records" ? "title" : "message")],
  topics: "",
  forward: "",
  owner: "here",
  keyed: false,
  recipients: [],
  target: "local",
  scaling: "fixed",
  replay: false,
  workflows: false,
  interruptions: "0",
  keep: true,
  bridge: true,
  limit: "",
  success: [],
  notes: [],
  offline: false,
});
function slug(name) {
  return name
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .replace(/\s+/g, "-")
    .toLowerCase();
}
// A path can include account identifiers. Only use a short descriptive
// segment for the proposed folder. Never infer a name from a JSON value.
function intakeName(path, kind) {
  const part = path?.split("/").at(-1) || "";
  const stem = /^[a-z][a-z_-]{0,30}$/i.test(part)
    ? slug(part).replace(/[_-]+$/, "")
    : "";
  if (kind === "records") return stem ? stem + "-records" : "saved-records";
  return stem ? stem + "-intake" : "incoming-events";
}
function defaultPath(name) {
  return (["healthz", "readyz"].includes(name) ? "/api/" : "/") + name;
}
export function defaultModule(catalog, name) {
  return catalog.reserved_modules.includes(name)
    ? "example.com/" + name + "-service"
    : name;
}
function addresses(state) {
  const name = slug(state.name) || "my-service";
  const path = state.path.trim() || defaultPath(name);
  const inputs =
    state.topics.trim() ||
    name + (state.kind === "records" ? ".changed" : ".in");
  return {
    name,
    path,
    inputs,
    outputs: state.forward.trim() ? split(state.forward) : [],
  };
}
function limits({ min = "", max = "", type, nonblank, choices }) {
  const scale =
    type === "string"
      ? " characters"
      : ["array", "objects"].includes(type)
        ? " items"
        : "";
  min = min.trim();
  max = max.trim();
  const bounds =
    min && max
      ? min + " to " + max
      : min
        ? "Min " + min
        : max
          ? "Max " + max
          : "";
  return [
    bounds && bounds + scale,
    nonblank && "nonblank",
    choices &&
      (choices.length === 1 ? "1 choice" : choices.length + " choices"),
  ]
    .filter(Boolean)
    .join(" · ");
}
// Paths in this tree are positions, never user-provided identifiers. The
// import and review screens can explain a nested rule without showing its data.
function* descendants(fields, prefix = "", idPrefix = "") {
  for (const [i, f] of fields.entries()) {
    const id = idPrefix + i,
      path = prefix + f.name.trim();
    yield { f, id, path };
    if (f.fields)
      yield* descendants(
        f.fields,
        path + (f.type === "objects" ? "[]." : "."),
        id + "-",
      );
  }
}
function structured(fields) {
  return fields.some((f) => f.fields || f.choices);
}
function toRules(fields) {
  return fields.map((f) => ({
    ...f,
    name: f.name.trim(),
    min: f.min.trim(),
    max: f.max.trim(),
    ...(f.fields ? { fields: toRules(f.fields) } : {}),
  }));
}

export function fieldSummary(fields, esc, all = false) {
  const rows = Array.from(descendants(fields));
  const items = all
    ? rows
    : rows.filter(({ id, f }) => id.includes("-") || f.choices);
  if (!items.length) return "";
  const title = all
    ? "Review " + rows.length + " fields"
    : "Review nested fields and choices";
  return `<details class="q-structure"><summary>${title}</summary><ul>${items.map(({ f, path }) => `<li><strong>${esc(path)}</strong><span>${esc([kinds[f.type], f.required ? "required" : "optional", limits(f)].filter(Boolean).join(" · "))}</span>${f.choices ? choiceList(f, esc) : ""}</li>`).join("")}</ul></details>`;
}
function choiceList(f, esc) {
  return `<div class="q-tags q-choices"><b>Allowed values</b>${f.choices.map((value) => `<span>${esc(value)}</span>`).join("")}</div>`;
}

function signature(fields) {
  return fields
    .map(({ name, type, required, nonblank, min, max }) =>
      [
        name.trim(),
        type,
        required ? "required" : "",
        nonblank ? "nonblank" : "",
        min.trim() ? "min=" + min.trim() : "",
        max.trim() ? "max=" + max.trim() : "",
      ]
        .filter(Boolean)
        .join(":"),
    )
    .join(",");
}
// An existing app can use the same request shape while relying on a
// different success status or response. Keep that visible before import.
function differences(notes, esc) {
  if (!notes?.length) return "";
  return `<details class="q-scope"><summary>What changes for my client?</summary>${notes.map((note) => `<p>${esc(note)}</p>`).join("")}</details>`;
}
function responseHint(kind, success) {
  const records = kind === "records";
  const code = records ? "201" : "202";
  const result = records
    ? "201 with a saved record"
    : "202 to confirm acceptance";
  const prefix =
    success?.length && !success.includes(code)
      ? "Your OpenAPI file lists HTTP " +
        success.slice(0, 3).join(", ") +
        (success.length > 3 ? " and more" : "") +
        ". "
      : "";
  return (
    prefix +
    "This service returns HTTP " +
    result +
    ". Check clients that need a specific response."
  );
}

const workerPath = (topic) => "/events/" + topic;
function destinationOwner(state) {
  return distributed(state) && state.forward.trim() ? state.owner : "here";
}

function recipientFor(state, topic, i) {
  const existing = state.recipients.find((row) => row.topic === topic);
  if (existing) return existing;
  const name = topic.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
  const unique = /^[a-z][a-z0-9-]{0,31}$/.test(name) && !state.recipients.some((row) => row.name === name);
  return { topic, name: unique ? name : "recipient-" + (i + 1), fields: "", keyed: false };
}

function recipientSettings(state, topic, i) {
  const owner = destinationOwner(state);
  if (owner === "https") return { deliver_http: true };
  if (owner !== "named") return {};
  const row = recipientFor(state, topic, i);
  return {
    deliver_http: true,
    recipient: row.name.trim(),
    delivery_policy: row.keyed ? "idempotent" : "review",
    ...(row.fields.trim() ? { delivery_fields: row.fields.trim() } : {}),
  };
}

function project(state) {
  const { name, path, inputs, outputs } = addresses(state);
  const api = state.kind !== "worker" || state.bridge,
    records = state.kind === "records";
  const draft = {
    starter: "minimal",
    name,
    module: state.module.trim(),
    ...(distributed(state) ? { target: state.target } : {}),
    ...(state.target === "kubernetes" ? { scaling: state.scaling } : {}),
    transport: distributed(state) ? "postgres" : "channel",
    database: distributed(state) ? "postgres" : records && state.keep ? "sqlite" : "memory",
    kv: "none",
    tools: [],
    features: { api, probes: api, dashboard: true, metrics: distributed(state),
      ...(distributed(state) && state.workflows ? { workflows: true } : {}) },
    offline: state.offline,
    runtime: {
      auth: api ? "bearer" : "none",
      operations: distributed(state) && state.replay ? "replay" : "read",
      auto_ports: true,
      secrets: [],
      ports: {},
      settings:
        api && state.limit.trim()
          ? { "body-limit": String(Number(state.limit) * 1024) }
          : {},
    },
    routes: [],
    inputs: [],
    resources: [],
    schemas: [],
    endpoints: [],
  };
  if (distributed(state) && state.replay && Number(state.interruptions) > 0)
    draft.runtime.settings["max-interruptions"] = state.interruptions;
  if (state.contracts) {
    draft.endpoints = structuredClone(state.contracts);
    draft.routes = structuredClone(state.routes);
    return draft;
  }
  if (state.kind === "worker" && state.bridge) {
    // One static, authenticated endpoint per selected topic. Callers cannot
    // choose an arbitrary destination or bypass the receiving handler.
    draft.endpoints = split(inputs).map((topic, i) => ({
      name: "Deliver" + (i + 1),
      method: "post",
      path: workerPath(topic),
      request_body: true,
      publish: topic,
      summary: "Deliver a JSON object to " + topic,
    }));
  } else if (api) {
    const row = {
      name: records ? "Entry" : "Receive",
      path,
      ...(structured(state.fields)
        ? { fields: toRules(state.fields) }
        : { properties: signature(state.fields) }),
      publish: inputs,
    };
    draft[records ? "resources" : "inputs"].push(row);
  }
  draft.routes.push({
    name: records ? "WatchChanges" : "Process",
    type: "json",
    consume: inputs,
    publish: outputs.join(","),
  });
  if (destinationOwner(state) !== "other") outputs.forEach((topic, i) =>
    draft.routes.push({
      name: "Destination" + (i + 1),
      ...recipientSettings(state, topic, i),
      type: "json",
      consume: topic,
      publish: "",
    }),
  );
  return draft;
}

// A small first project and the full builder share the same preview and apply
// requests. The server checks the exact plan again before creating any files.
export function onboarding({
  esc,
  icon,
  call,
  dialog,
  illustration,
  library,
  openRecipe,
  advanced,
  created,
  settings,
  portable,
}) {
  const $ = (id) => document.getElementById(id),
    root = $("quick");
  const btn = (action, text, css = "ghost", attrs = "") =>
    `<button type="button" class="${css}" data-quick="${action}" ${attrs}>${text}</button>`;
  let catalog,
    state,
    step,
    draft,
    plan,
    busy = false,
    shapeBackup,
    recheck,
    comparison,
    direct = false,
    selectedShapes,
    priorRequest;
  const label = (
    id,
    name,
    value,
    placeholder,
    hint = "",
    options = "",
  ) => `<label class="q-label" for="${id}"><span class="label">${name}</span>
 <input id="${id}" autocomplete="off" spellcheck="false" value="${esc(value)}" placeholder="${esc(placeholder)}" ${options}>
 ${hint ? `<span class="hint">${hint}</span>` : ""}</label>`;
  function naming() {
    return `<div class="q-naming">
  ${label("q-name", "Service name", state.name, "e.g. Repair desk", `<span id="q-destination"></span>`, 'maxlength="100" required aria-describedby="q-destination"')}
  </div>`;
  }
  function entry() {
    return `<p class="q-desc">Type a name, paste a test request or open an OpenAPI file.</p>
  ${catalog.existing_module ? `<div class="q-module">${icon("folder")}<p><b>Go module found in ${esc(catalog.folder)}/</b><br>Build a separate service in a new subfolder. Your current code stays in place. You can reuse the fields from an existing request.</p></div>` : ""}
  <div class="q-entry-name">
    <div class="q-start-from">
      <label class="label" for="q-name">Service name</label>
      ${btn("start-request", icon("file") + "Use my request", "link")}
    </div>
    <input id="q-name" autocomplete="off" spellcheck="false" value="${esc(state.name)}" placeholder="e.g. Repair desk" maxlength="100" required aria-describedby="q-destination">
    <span class="hint" id="q-destination"></span>
  </div>
  <div class="q-goals" role="group" aria-label="What should the service do?">
  ${Object.entries(goals)
    .map(([id, [title, body, symbol]]) =>
      btn(
        "goal:" + id,
        `<span class="icon-tile">${icon(symbol)}</span><span><b>${title}</b><small>${body}</small></span><span class="radio"></span>`,
        "option",
        `aria-pressed="${id === state.kind}"`,
      ),
    )
    .join("")}
  </div>`;
  }
  function rules(f, i, path) {
    const caption = esc(limits(f) || "Add limits");
    const boundLabel =
      f.type === "string"
        ? "characters"
        : ["array", "objects"].includes(f.type)
          ? "items"
          : "value";
    const hint = esc(path);
    const constraints = ["boolean", "object"].includes(f.type)
      ? ""
      : `<details class="q-limits"><summary>${caption}</summary>
    <div class="fields">
    ${label("f-min-" + i, "Minimum " + boundLabel, f.min, "No minimum", "", "maxlength=30")}
    ${label("f-max-" + i, "Maximum " + boundLabel, f.max, "No maximum", "", "maxlength=30")}
    </div>
    ${f.type === "string" ? `<label class="q-check"><input id="f-nonblank-${i}" type="checkbox" ${f.nonblank ? "checked" : ""} aria-label="${hint} reject blank text">Reject empty or whitespace-only text</label>` : ""}
    ${f.type === "string" ? label("f-choices-" + i, "Allowed values", (f.choices || []).join(", "), "e.g. low, normal, urgent", "Optional. Separate values with commas. The first is used in the test request. These values become public in the API schema.", `aria-label="${hint} allowed values"`) : ""}
    </details>`;
    return constraints;
  }
  function inside(f, i) {
    if (!f.fields) return "";
    const entries = Array.from(
      descendants(
        f.fields,
        f.name + (f.type === "objects" ? "[]." : "."),
        i + "-",
      ),
    );
    return `<details class="q-structure q-children" id="f-in-${i}">
 <summary>${entries.length} nested field${entries.length === 1 ? "" : "s"} · ${esc(
   f.fields
     .map((item) => item.name)
     .slice(0, 3)
     .join(", "),
 )}${f.fields.length > 3 ? "…" : ""}</summary>
 <p class="hint">Check what each ${f.type === "objects" ? "item" : "object"} needs. Uncheck Required if a caller can leave a field out.</p>
 ${entries
   .map(
     ({
       f: item,
       id,
       path,
     }) => `<div class="q-child" data-nested="${id}" role="group" aria-labelledby="n-label-${id}">
 <div class="q-child-row"><div><strong id="n-label-${id}">${esc(path)}</strong><span>${kinds[item.type]}</span></div>
 <label class="q-check"><input id="f-required-${id}" type="checkbox" ${item.required ? "checked" : ""}>Required</label></div>
 ${rules(item, id, path)}
 </div>`,
   )
   .join("")}
 </details>`;
  }
  function compact() {
    return shapeBackup && state.fields.length >= 5;
  }
  function description(f) {
    return [
      kinds[f.type],
      f.required ? "required" : "optional",
      f.fields &&
        f.fields.length + (f.fields.length === 1 ? " field" : " fields"),
      limits(f),
    ]
      .filter(Boolean)
      .join(" · ");
  }
  function focusRow(index, edit = false) {
    const input = $("f-name-" + index);
    const row = input.closest("details.q-row");
    if (row && !edit) row.querySelector("summary").focus();
    else {
      if (row) row.open = true;
      input.focus();
    }
  }
  function rows() {
    return state.fields
      .map((f, i) => {
        const fixed = f.fields;
        const container = compact() ? "details" : "div";
        return `<${container} class="q-row" data-row="${i}">
    ${compact() ? `<summary><span><b>${esc(f.name.trim() || "New field")}</b><small>${esc(description(f))}</small></span></summary>` : ""}
    <div class="q-grid">${label("f-name-" + i, "Field name", f.name, "e.g. priority", "", `aria-label="Field ${i + 1} name" maxlength="80" ${fixed ? "readonly" : ""}`)}
    <label class="q-label"><span class="label">Type</span>
    <select id="f-type-${i}" aria-label="Field ${i + 1} type" ${fixed ? "disabled" : ""}>${Object.entries(
      kinds,
    )
      .filter(([id]) => (fixed ? id === f.type : id !== "objects"))
      .map(
        ([id, text]) =>
          `<option value="${id}" ${f.type === id ? "selected" : ""}>${text}</option>`,
      )
      .join("")}</select></label>
    <label class="q-check"><input id="f-required-${i}" type="checkbox" ${f.required ? "checked" : ""} aria-label="Field ${i + 1} required">Required</label>
    ${btn("remove:" + i, icon("x"), "icon", `title="Remove field" aria-label="Remove field ${i + 1}" ${state.fields.length < 2 ? "disabled" : ""}`)}
    </div>
    ${rules(f, i, "Field " + (i + 1))}
    ${inside(f, i)}
    </${container}>`;
      })
      .join("");
  }
  function routing() {
    const worker = state.kind === "worker",
      rec = state.kind === "records";
    const { name } = addresses(state);
    const path = label(
      "q-path",
      rec ? "Collection path" : "POST path",
      state.path,
      defaultPath(name),
      "Starts with /. Leave it blank for the suggested path.",
      'maxlength="160"',
    );
    const topics = label(
      "q-topics",
      worker ? "Listen to" : "Message topic",
      state.topics,
      name + (rec ? ".changed" : ".in"),
      worker
        ? "Use one topic, or separate several with commas. Each starts a separate delivery."
        : "The HTTP route and its handler will use this name together.",
      'maxlength="1500"',
    );
    const forward = label(
      "q-forward",
      "Forward a copy to",
      state.forward,
      "e.g. repairs.audit, repairs.notify",
      "Optional. Use one name per copy. Separate topics with commas.",
      'maxlength="1500"',
    );
    const ownership = `<section class="q-recipients" id="q-owners" hidden>
      <label class="label" for="q-owner">Who handles the forwarded messages?</label>
      <select id="q-owner" aria-describedby="q-owner-help">
        <option value="here" ${state.owner==="here"?"selected":""}>This service · one handler per topic</option>
        <option value="other" ${state.owner==="other"?"selected":""}>Another consumer of this PostgreSQL queue</option>
        <option value="https" ${state.owner==="https"?"selected":""}>An HTTPS API with idempotent writes</option>
        <option value="named" ${state.owner==="named"?"selected":""}>Named HTTPS APIs</option>
      </select>
      <p class="hint" id="q-owner-help" aria-live="polite"></p>
      <label class="q-check" id="q-keyed-choice" hidden><input type="checkbox" id="q-keyed" ${state.keyed?"checked":""}>The receiving API stores Idempotency-Key with its changes.</label>
      <div id="q-destinations" hidden></div>
    </section>`;
    const more = `<details class="q-extra" id="q-extra">
  <summary id="q-advanced-title"></summary>
  ${worker || state.contracts ? "" : topics + forward + ownership}
  ${label("q-limit", "Maximum request size (KiB)", state.limit, "1024", "Applies to all HTTP request bodies. For a 16 KiB limit, enter 16. Leave blank for 1 MiB.", 'inputmode="numeric" maxlength="8"')}
  ${label("q-module", "Go module path", state.module, defaultModule(catalog, name), "Optional. Use the import path of the new module, such as example.org/team/my-service.", 'maxlength="190"')}
  ${portable ? "" : `<label class="q-check"><input id="q-offline" type="checkbox" ${state.offline ? "checked" : ""}>Skip downloading Go dependencies for now</label>`}</details>`;
    if (state.contracts) {
      return `<p class="q-desc">Keep your API’s paths and response shapes in a separate Go service. Review an operation to see its public rules.</p>
       <div class="panel q-editor">${naming()}
        <div class="row"><h2>Operations</h2>${btn("edit-contracts", "Change selection", "link")}</div>
        ${contractList(state.contracts)}
        <div id="q-contract-note" aria-live="polite"></div>
        ${btn("start-request", icon("file") + "Use another file", "link")}
       </div>${deployControls(state, "q", state.routes.length > 0)}${more}`;
    }
    if (worker)
      return `<p class="q-desc">Name the topics that start your handler. Keep the suggestions for a local test.</p>
    <div class="panel q-worker">${topics}${forward}${ownership}
    <div class="q-storage"><label class="q-check"><input id="q-bridge" type="checkbox" ${state.bridge ? "checked" : ""} aria-describedby="q-bridge-help">Let other apps send JSON over HTTP</label>
    <p id="q-bridge-help" class="hint"></p></div>
    <p class="q-tip"><b>Already using Kafka, NATS or another broker?</b> ${portable ? "Open the ZIP’s hatch.yaml in local Hatch Studio and choose your current transport." : "Choose the existing transport in the full builder."} The shared and Kubernetes modes below use PostgreSQL queues.</p></div>${deployControls(state,"q",true)}${more}`;
    const introduction = direct
      ? rec
        ? "Review the new record service. Change the name, route or fields here."
        : "Review the new webhook. Change the name, route or fields here. Choose Back to switch to saving records."
      : (rec
          ? "Choose what each saved record contains."
          : "Describe the JSON your service should receive.") +
        " Keep the suggested field or bring a request from your app.";
    return `<p class="q-desc">${introduction}</p>
   <div class="panel q-editor">${direct ? naming() : ""}${path}
   <div class="row"><h2>Fields</h2>${btn("import", icon("file") + "Use my request", "link")}</div>
   ${shapeBackup ? `<div class="q-loaded row"><span>${compact() ? state.fields.length + " fields loaded. Open a field to edit it." : "Fields loaded. Check required fields. Use Add limits for sizes and allowed values."}</span>${btn("restore", "Undo", "link")}</div>` : ""}
   <div id="q-rows">${rows()}</div>
   ${btn("add", icon("plus") + "Add field", "link", state.fields.length >= 32 ? "disabled" : "")}
   ${
     rec
       ? `<div class="q-storage"><label class="q-check"><input id="q-keep" type="checkbox" ${state.keep ? "checked" : ""}>Keep records after restart</label>
   <span id="q-storage" class="hint"></span></div>`
       : ""
   }
   </div>${deployControls(state,"q",true)}${more}`;
  }
  // Use exact topic matches so reordering or replacing a destination never
  // assigns another recipient's field list or retry contract to it.
  function showRecipients(topics, visible) {
    const box = $("q-destinations");
    box.hidden = !visible;
    const displayed = topics.slice(0, 31);
    const signature = JSON.stringify(displayed);
    if (!visible || box.dataset.topics === signature) return;
    box.dataset.topics = signature;
    const example = state.kind === "records" ? "id=record.id" : "id=order_id,sku=item.sku";
    box.innerHTML = displayed.map((topic, i) => {
      const row = recipientFor(state, topic, i);
      return `<section class="q-destination" data-topic="${esc(topic)}">
        <h3>${esc(topic || "Destination " + (i + 1))}</h3>
        ${label("q-recipient-" + i, "Recipient name", row.name, "billing", "Give this API a worker credential after setup. Never enter a token here.", 'maxlength="32"')}
        ${label("q-projection-" + i, "Send only these fields", row.fields, example, "Optional. Use output=input.path. Empty sends the entire JSON object.", 'maxlength="4096"')}
        <label class="q-check"><input id="q-retry-${i}" type="checkbox" ${row.keyed ? "checked" : ""}>This API stores Idempotency-Key with its changes. Allow retries.</label>
      </section>`;
    }).join("");
  }
  function summary() {
    const { name, path, inputs, outputs } = addresses(state),
      records = state.kind === "records",
      api = state.kind !== "worker";
    const item = (k, v) => `<div><dt>${k}</dt><dd>${esc(v)}</dd></div>`;
    if (state.contracts) {
      const queued = state.contracts.filter(e => e.publish).length;
      $("q-summary").innerHTML =
        `<div class="q-badge">${icon("route")}Imported API</div>
         <div class="preview-name">${esc(name)}</div>
         <div class="preview-code">${esc(state.contracts[0].method.toUpperCase() + " " + state.contracts[0].path)}</div>
         <dl>${item("Operations", state.contracts.length)}${item("Previews", state.contracts.length - queued)}
          ${item("Queue routes", queued)}${item("Runs on", deploymentName(state))}</dl>`;
      $("q-what").textContent = "The generated service runs your own code. No requests are forwarded to the original API.";
      if ($("q-destination")) {
        $("q-destination").textContent = portable ? "Download · " + name + ".zip" : "New folder · " + catalog.folder + "/" + name + "/";
        $("q-module").placeholder = defaultModule(catalog, name);
        $("q-advanced-title").textContent = "HTTP limit · Go settings";
        $("q-contract-note").innerHTML = contractNotice(state.contracts, distributed(state));
      }
      $("q-badge").textContent = distributed(state) ? deploymentName(state) : "Local";
      explain(state, "q", queued > 0);
      if ($("q-target-hint") && state.contracts.some(e => e.contract.requires_key))
        $("q-target-hint").textContent += " An imported write requires Idempotency-Key. Use Shared server or Kubernetes to retain results.";
      return;
    }
    const source = api
      ? "POST " + path
      : state.bridge
        ? "POST " + workerPath(split(inputs)[0])
        : inputs;
    const owner = destinationOwner(state);
    const forwarding = {
      here: "Hatch adds a Go handler to each topic. It logs delivery until you add your own behavior.",
      other: "Hatch leaves these messages for another consumer. Use the same database and queue schema. Without a consumer, messages stay pending.",
      named: "Choose an API per forwarded topic. By default, a lost reply needs manual review. Enable replay access for operator decisions.",
      https: "Use one destination topic. A worker sends the entire JSON object to one HTTPS endpoint. It reuses the same key on retry. Only choose this if the recipient deduplicates requests.",
    }[owner];
    if ($("q-owners")) {
      $("q-owners").hidden = !distributed(state) || !state.forward.trim();
      $("q-owner-help").textContent = forwarding;
      $("q-keyed-choice").hidden = owner !== "https";
      showRecipients(outputs, owner === "named");
    }
    const what = records
      ? "Save a record, then publish the change."
      : api
        ? "Accept JSON and publish a message."
        : state.bridge
          ? "Each input topic gets a protected POST route."
          : "Test any input with a JSON message in isolation.";
    $("q-summary").innerHTML =
      `<div class="q-badge">${icon(goals[state.kind][2])}${goals[state.kind][0]}</div>
  <div class="preview-name">${esc(name)}</div>
  <div class="preview-code">${esc(source)}</div>
  <dl>${item("First step", records ? "Save a record" : api ? "Accept JSON" : "Send an event")}
  ${api ? item("Fields", state.fields.length) : item("Input topics", split(inputs).length)}
  ${item("Handlers", 1 + (owner === "other" ? 0 : outputs.length))}
  ${distributed(state) ? item("Runs on", deploymentName(state)) : ""}
  ${item("Storage", distributed(state) ? "PostgreSQL" : records ? (state.keep ? "SQLite" : "In memory") : "No database server")}</dl>`;
    $("q-what").textContent =
      what +
      " " +
      (outputs.length
        ? forwarding
        : "A Go handler logs each delivery.");
    if ($("q-destination"))
      $("q-destination").textContent = state.name.trim()
        ? portable
          ? "Download · " + name + ".zip"
          : "New folder · " + catalog.folder + "/" + name + "/"
        : "Spaces become hyphens in the folder name.";
    if ($("q-path")) {
      $("q-path").placeholder = defaultPath(name);
      $("q-module").placeholder = defaultModule(catalog, name);
      $("q-topics").placeholder = name + (records ? ".changed" : ".in");
    }
    if ($("q-limit")) {
      const http = api || state.bridge;
      $("q-limit").closest("label").hidden = !http;
      $("q-advanced-title").textContent = [
        ...(api ? ["Topics"] : []),
        ...(http ? ["HTTP limit"] : []),
        portable ? "Go module" : "Go settings",
      ].join(" · ");
    }
    $("q-badge").textContent = distributed(state) ? deploymentName(state) : "Local";
    explain(state,"q",true);
    if ($("q-keep")) $("q-keep").closest(".q-storage").hidden = distributed(state);
    if ($("q-bridge-help")) {
      $("q-bridge-help").textContent = state.bridge
        ? "A separate route per topic, starting with POST " +
          workerPath(split(inputs)[0]) +
          ". Use your API bearer token."
        : distributed(state)
          ? "API off. A producer must write to the same Protoflow PostgreSQL queue. Use hatch try for an isolated test."
          : "API off. Use hatch try for an isolated test. The in-process channel cannot receive messages from other services.";
    }
    if ($("q-storage"))
      $("q-storage").textContent = state.keep
        ? "SQLite stores records on disk. Requires Go, CGO and a C compiler."
        : "In-memory records disappear when you stop the service.";
  }
  function bodySample() {
    // Whitespace counts against the configured request limit. Keep the compact
    // example if formatting would cross that limit or change a number.
    const raw = plan.body;
    const data = JSON.parse(raw);
    const display = JSON.stringify(data, null, 2);
    return JSON.stringify(data) === raw &&
      new TextEncoder().encode(display).length <=
        Number(draft.runtime.settings["body-limit"] || 1048576)
      ? display
      : raw;
  }
  function bodyCheck() {
    return `<details id="q-try" class="q-extra">
      <summary>Check a JSON body</summary>
      <p class="sub" id="q-try-note">Edit the generated sample or paste a test body without secrets. Try one your app accepts and one it rejects. Both checks run in this tab.</p>
      <label class="label" for="q-body">Request body</label>
      <div class="q-body-field"><textarea id="q-body" rows="${structured(state.fields) ? 12 : 6}" spellcheck="false" autocomplete="off" aria-describedby="q-try-note">${esc(bodySample())}</textarea></div>
      <div class="q-try-actions">${btn("check", "Check JSON", "ghost")}${btn("reset-body", "Restore sample", "link")}</div>
      <div id="q-verdict">
        <div role="status" aria-live="polite" aria-atomic="true" tabindex="-1" id="q-feedback"></div>
        <button id="q-check-related" type="button" class="link" aria-controls="q-checks" hidden></button>
        <button id="q-mismatch" type="button" class="link" aria-controls="q-adjust" aria-expanded="false" hidden></button>
        ${btn("finish", "Finish comparison", "link", 'id="q-finish" hidden')}
      </div>
      <div id="q-adjust" hidden>
        <label class="label" for="q-target">Which rule needs a closer look?</label>
        <select id="q-target" aria-describedby="q-target-help"></select>
        <p id="q-target-help" class="hint"></p>
        <p class="sub">Use the same rule as your app. Hatch retests this body in the tab when you review.</p>
        <button type="button" class="ghost" id="q-edit-rule">Edit rule ${icon("right")}</button>
        ${walkthrough("compare")}
      </div>
    </details>`;
  }
  function ruleHint(field) {
    switch (field.type) {
      case "string":
        return "Check length, blank text or allowed values.";
      case "objects":
      case "array":
        return "Check the number of items.";
      case "boolean":
      case "object":
        return "Check whether the field is required.";
      default:
        return "Check the minimum and maximum.";
    }
  }
  function comparisonResult(result, valid) {
    const matched = valid === comparison.expectValid;
    result.className = matched ? "q-pass" : "q-revise";
    const outcome = document.createElement("strong");
    if (valid) {
      outcome.textContent = matched
        ? "Accepted as expected in this preview."
        : "Still accepted. Your app rejects this request.";
      result.replaceChildren(outcome);
    } else {
      outcome.textContent = matched
        ? "Rejected as expected in this preview."
        : "Still rejected. Your app accepts this request.";
      result.prepend(outcome);
    }
    return matched;
  }
  // This is a local expectation for one request. Never place the body in
  // state, the preview sent to Studio, or a generated sample.
  function offerComparison(source, errors) {
    const issue = errors[0];
    const valid = !issue;
    const mismatch = $("q-mismatch"),
      panel = $("q-adjust"),
      selector = $("q-target");
    mismatch.hidden = true;
    panel.hidden = true;
    mismatch.setAttribute("aria-expanded", "false");
    $("q-finish").hidden = !comparison;
    if (comparison && comparisonResult($("q-feedback"), valid)) return;
    if (issue && !issue.rule) return;
    // The byte limit is checked before decoding. A syntax error or a
    // browser-only size limit cannot be fixed by changing the service.
    if (
      issue?.rule === "size" &&
      inspectBody(source.value, null, 512 * 1024).length
    )
      return;
    const choices =
      state.kind === "worker" ? [] : Array.from(descendants(state.fields));
    const first = issue?.path?.replace(/\[\d+\]/g, "[]");
    const selected = choices.find(({ path }) => path === first);
    selector.replaceChildren();
    for (const { id, path } of choices) selector.add(new Option(path, id));
    selector.add(new Option("Maximum request size", "size"));
    if (issue?.rule === "add") {
      selector.add(new Option("Add a missing field", "add"));
      selector.value = "add";
    } else if (
      issue?.rule === "size" ||
      (!issue && comparison?.path === null)
    ) {
      selector.value = "size";
    } else {
      const field =
        selected || choices.find(({ path }) => path === comparison?.path);
      if (field) selector.value = field.id;
    }
    const choice = () => choices.find(({ id }) => id === selector.value);
    const hint = () => {
      const current = choice();
      const label = $("q-target-help");
      if (current)
        label.textContent = current.path + " · " + ruleHint(current.f);
      else if (selector.value === "add")
        label.textContent =
          "Add the field from your test. Use the same name and type as your app.";
      else
        label.textContent =
          "This body uses " +
          new TextEncoder().encode(source.value).length +
          " bytes. One KiB is 1,024 bytes.";
    };
    selector.onchange = hint;
    hint();
    mismatch.hidden = false;
    mismatch.textContent = comparison
      ? "Review another rule"
      : valid
        ? "My app rejects this"
        : "My app accepts this";
    mismatch.onclick = () => {
      panel.hidden = !panel.hidden;
      mismatch.setAttribute("aria-expanded", String(!panel.hidden));
      if (!panel.hidden) {
        selector.focus({ preventScroll: true });
        panel.scrollIntoView({ block: "nearest" });
      }
    };
    $("q-edit-rule").onclick = () => {
      const id = selector.value;
      comparison = {
        body: source.value,
        expectValid: !valid,
        path: choice()?.path ?? null,
      };
      editRule(id, id === selected?.id ? issue.rule : "min");
    };
  }
  function editRule(id, rule) {
    step = 1;
    draw(false);
    const field =
      id === "size"
        ? $("q-limit")
        : id === "add"
          ? root.querySelector('[data-quick="add"]')
          : $("f-" + rule + "-" + id) || $("f-required-" + id);
    revealControl(field);
    // Replacing a numeric bound should take one keystroke. Avoid selecting
    // the whole list when the user may want to add one more allowed value.
    if (field.matches("#q-limit, [id^=f-min-], [id^=f-max-]"))
      field.setSelectionRange(0, field.value.length);
  }

  // Check positive examples independently of a manual comparison. A rule
  // chosen for a rejected test can also exclude a previously valid input.
  // Never put either example in state, plan, markup or a service request.
  function checkImports() {
    const box = $("q-checks");
    if (!box || !recheck || state.kind === "worker") return;
    const checks = recheck(
      state.fields,
      Number(draft.runtime.settings["body-limit"] || 1048576),
    );
    const first = checks.findIndex(Boolean);
    const issue = checks[first];
    const both = checks.length === 2;
    const title = issue
      ? both && checks.every(Boolean)
        ? "Both examples conflict with these rules"
        : (both ? "Example " + (first + 1) : "Your example") +
          " conflicts with a rule"
      : both
        ? "Both examples fit these rules"
        : "Your example fits these rules";
    const text = issue
      ? (checks.every(Boolean) && both ? "Example 1 · " : "") + issue.message
      : "Checked the JSON fields and body size in this tab.";
    box.hidden = false;
    $("q-intro").hidden = true;
    box.classList.toggle("q-conflict", !!issue);
    const forget = both ? "Forget examples" : "Forget example";
    const path = issue?.path?.replace(/\[\d+\]/g, "[]");
    const id = ["add", "size"].includes(issue?.rule)
      ? issue.rule
      : issue?.rule &&
        Array.from(descendants(state.fields)).find((f) => f.path === path)?.id;
    box.innerHTML = `<div><strong class="${issue ? "q-revise" : "q-pass"}">${esc(title)}</strong>
      <p id="q-import-reason">${esc(text)}</p></div>
      <div class="q-import-actions">
       ${id ? '<button type="button" class="ghost" id="q-fix-import" aria-describedby="q-import-reason">' + (id === "add" ? "Review fields" : "Edit rule") + icon("right") + "</button>" : ""}
       <button type="button" class="link" id="q-forget-import">${forget}</button>
      </div>`;
    if (id) $("q-fix-import").onclick = () => editRule(id, issue.rule);
    // A manual retest scrolls to the verdict near the bottom of the page.
    // Keep an imported conflict reachable there even when that test passes.
    const related = $("q-check-related");
    if (issue && related) {
      related.textContent = title + " ↑";
      related.onclick = () => {
        ($("q-fix-import") || box).focus({ preventScroll: true });
        box.scrollIntoView({ block: "center" });
      };
    }
    $("q-forget-import").onclick = () => {
      recheck = null;
      if (related) {
        related.hidden = true;
        related.onclick = null;
        related.textContent = "";
      }
      box.replaceChildren();
      box.hidden = true;
      $("q-intro").hidden = false;
      $("q-heading").focus();
    };
  }
  function revealControl(input) {
    for (
      let d = input.closest("details");
      d;
      d = d.parentElement?.closest("details")
    )
      d.open = true;
    input.focus({ preventScroll: true });
    input.scrollIntoView({ block: "center" });
  }
  function revealField(source, path) {
    const range = locateField(source.value, path);
    source.focus();
    if (!range) return;
    source.setSelectionRange(...range);
    if (source.scrollHeight > source.clientHeight) {
      // Setting a range need not scroll a textarea. Measure the same wrapped
      // prefix at the same width, without changing its value or undo stack.
      const probe = document.createElement("textarea");
      probe.className = "q-measure";
      probe.setAttribute("aria-hidden", "true");
      probe.value = source.value.slice(0, range[0] + 1);
      source.after(probe);
      const y = probe.scrollHeight;
      probe.remove();
      source.scrollTop = y - source.clientHeight / 2;
    }
    source.scrollIntoView({ block: "nearest" });
  }
  function clearTest() {
    comparison = null;
    $("q-feedback").replaceChildren();
    $("q-check-related").hidden = true;
    $("q-mismatch").hidden = $("q-adjust").hidden = $("q-finish").hidden = true;
    $("q-mismatch").setAttribute("aria-expanded", "false");
    $("q-mismatch").onclick =
      $("q-edit-rule").onclick =
      $("q-target").onchange =
        null;
    $("q-body").removeAttribute("aria-invalid");
    $("q-body").removeAttribute("aria-errormessage");
  }
  function testBody(reset) {
    const source = $("q-body"),
      feedback = $("q-feedback");
    if (reset) {
      clearTest();
      source.value = bodySample();
      source.focus();
      return;
    }
    feedback.replaceChildren();
    source.removeAttribute("aria-invalid");
    source.removeAttribute("aria-errormessage");
    const worker = state.kind === "worker";
    const errors = inspectBody(
      source.value,
      worker ? null : state.fields,
      Number(draft.runtime.settings["body-limit"] || 1048576),
    );
    if (!errors.length) {
      feedback.className = "q-pass";
      feedback.textContent =
        (worker
          ? "This is a JSON object within the size limit."
          : "This matches the fields and limits you reviewed.") +
        " Run the service to test authentication and behavior.";
    } else {
      feedback.className = "q-revise";
      const list = document.createElement("ul");
      for (const problem of errors) {
        const li = document.createElement("li");
        li.textContent = problem.message;
        if (problem.path) {
          const go = document.createElement("button");
          const item = Array.from(problem.path.matchAll(/\[(\d+)\]/g)).at(-1);
          go.type = "button";
          go.className = "link";
          go.textContent = item
            ? "Go to item " + (Number(item[1]) + 1)
            : "Go to field";
          go.setAttribute("aria-label", go.textContent + " · " + problem.path);
          go.onclick = () => revealField(source, problem.path);
          li.append(" ", go);
        }
        list.append(li);
      }
      feedback.append(list);
      if (!comparison || comparison.expectValid) {
        source.setAttribute("aria-invalid", "true");
        source.setAttribute("aria-errormessage", "q-feedback");
      }
    }
    offerComparison(source, errors);
    const related = $("q-check-related");
    related.hidden = !related.textContent;
    if (comparison) feedback.focus({ preventScroll: true });
    $("q-verdict").scrollIntoView({ block: "nearest" });
  }
  function review() {
    if (state.contracts)
      return `<p class="q-desc" id="q-intro">Review the public contract and the behavior you chose for each operation.</p>
       <div class="panel q-review">
        <h2>${icon("folder")}${portable ? esc(draft.name) + ".zip" : esc(catalog.folder) + "/" + esc(draft.name) + "/"}</h2>
        <p class="sub">${plan.files.length} files · Go module, API, tests and a recipe. ${portable ? "Run setup in the extracted folder to create local credentials." : state.offline ? "Install Go dependencies later." : "Hatch will download Go dependencies as needed."}</p>
        ${contractList(draft.endpoints)}
        ${contractNotice(draft.endpoints, distributed(draft))}
        <p class="sub">Run the generated tests with <code>go test ./...</code>. Implement application responses in <code>internal/server/handler/apihandler</code>.</p>
       </div>
       ${deploymentReview(draft)}
       ${plan.request ? `<details class="q-extra"><summary>Preview the first test</summary>
       <p>Run this from the new folder with the service running. ${plan.first?.operation ? "Hatch fills the parameters with synthetic values." : "This checks service readiness."}</p>
       <pre>${esc(plan.request)}</pre></details>` : ""}`;
    const { path, inputs, outputs } = addresses(state),
      worker = state.kind === "worker",
      records = state.kind === "records";
    const http = draft.features.api;
    return `<p class="q-desc" id="q-intro">Check what the service will do. You can try it locally before connecting any external systems.</p>
   <div id="q-checks" role="status" tabindex="-1" hidden></div>
   <div class="panel q-review">
   <h2>${icon("folder")}${portable ? esc(draft.name) + ".zip" : esc(catalog.folder) + "/" + esc(draft.name) + "/"}</h2>
   <p class="sub">${portable ? `${plan.files.length} files including the Go module, dependency checksums and tests. The first run downloads dependencies and creates local credentials.` : `Create ${plan.files.length} files in a new directory. ${state.offline ? "Install Go dependencies later." : "Hatch will download Go dependencies as needed."}`}</p>
   <ol class="q-list">
    <li><div><b>${worker ? "Receive JSON" : records ? "Create a record" : "Accept a request"}</b>
    <p>${
      worker
        ? http
          ? `POST any JSON object to one protected route to start a delivery. Each route publishes to its matching topic.`
          : `Each of these topics starts the handler independently. <code>${esc(inputs)}</code>`
        : `<code>POST ${esc(path)}</code>${records ? " creates a record. Use GET to list records or read one by ID." : shapeBackup ? " checks the request and publishes a message." : " validates the request. HTTP 202 means the message was accepted."}`
    }</p>
     ${!worker && shapeBackup ? `<p class="q-import-note">${esc(responseHint(state.kind, state.success))}</p>${differences(state.notes, esc)}` : ""}
     ${http && state.limit.trim() ? `<p>Maximum HTTP body · ${Number(state.limit)} KiB</p>` : ""}
     ${worker ? (http ? `<div class="q-tags">${draft.endpoints.map((e) => `<span>POST ${esc(e.path)}</span>`).join("")}</div>` : "") : `<div class="q-tags">${state.fields.map((f) => `<span>${esc(f.name.trim())} · ${kinds[f.type]}${f.required ? "" : " · optional"}${limits(f) ? " · " + esc(limits(f)) : ""}</span>`).join("")}</div>`}${worker ? "" : fieldSummary(state.fields, esc)}</div></li>
    <li><div><b>${outputs.length ? "Route to " + outputs.length + " destinations" : "Run a background handler"}</b>
      <p>${distributed(state) ? `PostgreSQL holds <code>${esc(inputs)}</code> until a worker handles each message.` : worker ? "The local transport stays inside the process." : `An in-process message on <code>${esc(inputs)}</code> triggers the handler.`}
       ${outputs.length ? `It forwards a copy to <code>${esc(outputs.join(", "))}</code>.` : ""}
       ${destinationOwner(state) === "other"
         ? "A separate consumer must read those topics from the same PostgreSQL queue. This service leaves them pending."
         : destinationOwner(state) === "https"
           ? "A dedicated worker sends the JSON to an idempotent HTTPS recipient. Review the fields before configuring the URL and credential."
           : destinationOwner(state) === "named"
             ? "Each worker uses the named API’s credentials. Review your outgoing fields before enabling delivery."
             : "Generated handlers log deliveries. Add your business logic in <code>handlers</code>."}</p></div></li>
    <li><div><b>Run locally</b><p>${plan.cgo ? "Go, CGO and a C compiler" : "Go"} · ${distributed(state) ? "Docker Compose for PostgreSQL" : "no Docker"}. Hatch checks for free ports ${portable ? "on local setup" : "when it creates the service"}. It generates ${distributed(state) ? "local credentials" : http ? "separate API and dashboard read keys" : "a read key for the dashboard"} in the private <code>.env</code>.</p></div></li>
   </ol></div>
   ${deploymentReview(draft)}
   ${http && plan.body ? bodyCheck() : ""}
   <details class="q-extra"><summary>Preview the first test</summary><p class="sub">After creation, run this from the new folder${http ? " with the service running." : "."}</p><pre>${esc(http ? plan.request : plan.sample)}</pre></details>`;
  }
  function draw(focus = true) {
    const worker = state.kind === "worker";
    const titles = [
      "Start your own service",
      state.contracts
        ? "Configure your API"
        : worker
        ? "Connect your topics"
        : state.kind === "records"
          ? "Define a record"
          : "Define a request",
      "Review your service",
    ];
    const next =
      step === 0
        ? worker
          ? "Choose topics"
          : "Choose fields"
        : step === 1
          ? comparison
            ? "Review and retest"
            : "Review service"
          : portable
            ? "Download ZIP"
            : "Create service";
    root.innerHTML = `<div class="q-body">
   <div class="q-actions row">
    <span class="q-steps" aria-label="Step ${step + 1} of 3"><span>${String(step + 1).padStart(2, "0")} / 03</span>${[0, 1, 2].map((n) => `<i class="${n <= step ? "active" : ""}"></i>`).join("")}</span>
    ${portable ? btn("help", icon("terminal") + "How to run", "link") : btn("advanced", icon("settings") + "Full builder", "link")}
   </div>
   <h1 id="q-heading" tabindex="-1">${titles[step]}</h1>
   ${step === 1 ? btn("skip-edit", "Skip to review", "skip q-skip") : ""}
   ${step === 1 && comparison ? `<div id="q-rechecking" class="q-loaded"><p>You expect this body to be ${comparison.expectValid ? "accepted" : "rejected"}. Choose <b>Review and retest</b> to check it again.</p>${btn("forget", "Forget test", "link")}</div>` : ""}
   ${step === 0 ? entry() : step === 1 ? routing() : review()}
   <div id="q-issue" role="alert" hidden></div>
   <div class="actions">
     ${step ? btn("back", icon("left") + "Back", "link") : `<span class="q-hint">${icon("lock")}${portable ? "Built in this tab. No uploads." : "Nothing is written until you confirm."}</span>`}
     ${btn("next", next + icon(portable && step === 2 ? "download" : "right"), "primary", step === 1 ? 'id="q-next" aria-keyshortcuts="Control+Enter Meta+Enter" title="Review with Ctrl+Enter or Command+Enter"' : 'id="q-next"')}
   </div>
   ${portable && step === 2 ? `<div class="q-secondary">${btn("recipe", icon("file") + "Save hatch.yaml for Studio", "link")}</div>` : ""}
   ${step === 0 && !portable ? `<div class="q-secondary">${btn("library", icon("stack") + "Browse examples", "link")}${btn("open", icon("folder") + "Open recipe or ZIP", "link")}${catalog.local ? btn("settings", "Local settings", "link") : ""}</div>` : ""}
   </div>
   <aside class="q-rail" aria-label="Your service">
    <div class="preview"><div class="row"><span class="eyebrow">${icon("stack")}Your service</span><span class="pill" id="q-badge">Local</span></div>
    ${illustration}<div id="q-summary"></div></div>
    <p id="q-what"></p>
    <div class="q-more">${icon("settings")}<p>${portable ? "Need a broker, another database or extra routes? Open hatch.yaml in Hatch Studio to customize your service." : "Need a broker, database or extra routes? Open the full builder to customize these choices."}</p></div>
   </aside>`;
    summary();
    document.title = titles[step] + (portable ? " · Hatch" : " · Hatch Studio");
    if (step === 2 && !state.contracts) checkImports();
    if (step === 2 && comparison && $("q-body")) {
      $("q-try").open = true;
      $("q-body").value = comparison.body;
      testBody(false);
    } else if (focus) {
      $("q-heading").focus({ preventScroll: true });
      window.scrollTo(0, 0);
    }
  }
  function read() {
    if ($("q-name")) state.name = $("q-name").value;
    if (step !== 1) return;
    for (const key of ["path", "topics", "forward", "module", "limit"])
      if ($("q-" + key)) state[key] = $("q-" + key).value;
    state.target = root.querySelector('input[name="q-target"]:checked')?.value || "local";
    state.scaling = $("q-scaling")?.value || "fixed";
    state.replay = !!$("q-replay")?.checked;
    state.workflows = !!$("q-workflows")?.checked;
    state.interruptions = state.replay ? $("q-interruptions")?.value || "0" : "0";
    state.owner = $("q-owner")?.value || "here";
    state.keyed = !!$("q-keyed")?.checked;
    if ($("q-destinations")?.children.length) {
      state.recipients = Array.from($("q-destinations").children, (row, i) => ({
        topic: row.dataset.topic,
        name: $("q-recipient-" + i).value,
        fields: $("q-projection-" + i).value,
        keyed: $("q-retry-" + i).checked,
      }));
    }
    for (const key of ["keep", "offline", "bridge"])
      if ($("q-" + key)) state[key] = $("q-" + key).checked;
    if (!state.contracts && state.kind !== "worker") state.fields = readFields(state.fields);
  }
  function readFields(fields, prefix = "") {
    return fields.map((old, index) => {
      const i = prefix + index;
      const type = $("f-type-" + i)?.value ?? old.type;
      const allowed = type === "string" && $("f-choices-" + i)?.value.trim();
      return {
        ...old,
        name: $("f-name-" + i)?.value ?? old.name,
        required: $("f-required-" + i).checked,
        nonblank: type === "string" && !!$("f-nonblank-" + i)?.checked,
        choices: allowed ? allowed.split(",").map((v) => v.trim()) : undefined,
        type,
        min: old.type === type ? $("f-min-" + i)?.value ?? "" : "",
        max: old.type === type ? $("f-max-" + i)?.value ?? "" : "",
        ...(old.fields ? { fields: readFields(old.fields, i + "-") } : {}),
      };
    });
  }
  function clear() {
    const target = $("q-issue");
    target.hidden = true;
    target.textContent = "";
    $("q-inline-error")?.remove();
    root.querySelectorAll("[aria-invalid]").forEach((field) => {
      field.removeAttribute("aria-invalid");
      field.removeAttribute("aria-errormessage");
    });
  }
  function problem(message, id) {
    const target = $("q-issue"),
      input = $(id);
    target.textContent = message;
    target.hidden = false;
    target.classList.remove("q-sr");
    if (input) {
      const inline = document.createElement("span");
      inline.textContent = message;
      inline.id = "q-inline-error";
      inline.setAttribute("aria-hidden", "true");
      input.after(inline);
      target.classList.add("q-sr");
      input.setAttribute("aria-invalid", "true");
      input.setAttribute("aria-errormessage", "q-issue");
      revealControl(input);
    } else target.scrollIntoView({ block: "nearest" });
    return false;
  }
  function validate() {
    const { name, path, inputs, outputs } = addresses(state);
    if (!state.name.trim())
      return problem("Give the service a name, such as Repair desk.", "q-name");
    if (!/^[a-z0-9][a-z0-9_-]{0,62}$/.test(name))
      return problem(
        "Use letters A–Z, digits, spaces, hyphens or underscores. Start with a letter or digit and keep the folder name within 63 characters.",
        "q-name",
      );
    if (/^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])$/i.test(name))
      return problem(
        "This folder name is reserved on Windows. Try " + name + "-service.",
        "q-name",
      );
    if (step === 0) return true;
    if (!state.contracts && state.kind !== "worker") {
      if (!checkPath(path))
        return problem(
          "Use a path like /repairs. Leave out the host, query and trailing slash.",
          "q-path",
        );
      const used = new Set();
      for (const [i, f] of state.fields.entries()) {
        const key = f.name.trim();
        const error = checkName(key);
        if (error || used.has(key))
          return problem(
            error ||
              "This field is already used. Give each field a different name.",
            "f-name-" + i,
          );
        used.add(key);
      }
      const list = Array.from(descendants(state.fields));
      if (list.length > 64)
        return problem(
          "Use at most 64 fields including nested fields.",
          "f-name-0",
        );
      for (const { f, id: i } of list) {
        for (const bound of ["min", "max"]) {
          const value = f[bound].trim();
          if (!value) continue;
          const error = boundError(f.type, bound, value);
          if (error) return problem(error, "f-" + bound + "-" + i);
        }
        if (f.choices) {
          const message = choiceError(f.choices);
          if (message) return problem(message, "f-choices-" + i);
          for (const bound of ["min", "max"]) {
            const value = f[bound].trim();
            if (
              value &&
              f.choices.some((item) =>
                bound === "min"
                  ? item.length < Number(value)
                  : item.length > Number(value),
              )
            )
              return problem(
                "Allow enough room for every text choice.",
                "f-" + bound + "-" + i,
              );
          }
        }
        if (f.nonblank && f.max.trim() && Number(f.max) === 0)
          return problem(
            "Allow at least one character or turn off the blank text check.",
            "f-max-" + i,
          );
        if (f.min.trim() && f.max.trim() && Number(f.min) > Number(f.max))
          return problem("Maximum must be at least the minimum.", "f-max-" + i);
      }
    }
    if (
      (state.kind !== "worker" || state.bridge) &&
      state.limit.trim() &&
      (!/^[1-9]\d*$/.test(state.limit.trim()) || Number(state.limit) > 65536)
    )
      return problem(
        "Use a whole number from 1 to 65536 KiB, or leave this blank for 1 MiB.",
        "q-limit",
      );
    if (state.contracts) {
      if (!distributed(state) && state.contracts.some(e => e.contract.requires_key))
        return problem("This API requires Idempotency-Key. Use Shared server or Kubernetes for retained write results.", "q-target-shared");
      return true;
    }
    if (destinationOwner(state) === "https") {
      if (outputs.length !== 1)
        return problem("Choose one destination for the HTTPS recipient. Use the full builder for a mix of internal and external topics.", "q-forward");
      if (!state.keyed)
        return problem("Confirm that the recipient deduplicates the key. If it cannot, keep a local handler for manual reconciliation.", "q-keyed");
    }
    const seen = new Set(),
      sources = split(inputs);
    if (state.kind === "worker" && state.bridge && sources.length > 32)
      return problem(
        "Use up to 32 HTTP inputs, or turn off HTTP to test up to 64 topics.",
        "q-topics",
      );
    if (state.kind !== "worker" && sources.length > 1)
      return problem(
        "Use one input topic for this route. You can forward to several destinations below.",
        "q-topics",
      );
    for (const [list, id, max] of [
      [sources, "q-topics", 64],
      [outputs, "q-forward", 31],
    ]) {
      if (list.length > max)
        return problem("Use up to " + max + " topics here.", id);
      for (const topic of list) {
        if (!/^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$/.test(topic))
          return problem(
            "Use names like repairs.new. Separate multiple topics with commas.",
            id,
          );
        if (
          state.kind === "worker" &&
          state.bridge &&
          id === "q-topics" &&
          !checkPath(workerPath(topic))
        )
          return problem(
            "Use up to 152 characters per topic for HTTP delivery.",
            id,
          );
        if (seen.has(topic))
          return problem(
            "Use each topic only once. An input cannot also be its own destination.",
            id,
          );
        seen.add(topic);
      }
    }
    if (destinationOwner(state) === "named") {
      const recipients = new Set();
      for (const [i, topic] of outputs.entries()) {
        const { recipient, delivery_fields: fields } = recipientSettings(state, topic, i);
        if (!/^[a-z]([a-z0-9-]{0,30}[a-z0-9])?$/.test(recipient))
          return problem("Start with a lowercase letter. Use up to 32 lowercase letters, digits and interior hyphens.", "q-recipient-" + i);
        if (recipients.has(recipient))
          return problem("Choose a separate name for each API here. Use the full builder to share credentials.", "q-recipient-" + i);
        recipients.add(recipient);
        if (fields) {
          const pairs = split(fields);
          const outputs = new Set(pairs.map((pair) => pair.split("=")[0]));
          if (pairs.length > 64 || outputs.size !== pairs.length ||
            pairs.some((pair) => !/^[a-zA-Z_][a-zA-Z0-9_-]{0,99}=[a-zA-Z_][a-zA-Z0-9_-]{0,99}(\.[a-zA-Z_][a-zA-Z0-9_-]{0,99}){0,15}$/.test(pair)))
            return problem("Use up to 64 unique output=input.path pairs, separated by commas.", "q-projection-" + i);
        }
      }
    }
    return true;
  }

  // A file can be dropped on the start screen or on the fields step.
  // Always show a review before replacing any part of the current draft.
  function dropTarget(area, receive) {
    area.ondragover = (event) => {
      if (!event.dataTransfer?.types.includes("Files")) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = "copy";
      area.classList.add("q-dropping");
    };
    area.ondragleave = (event) => {
      if (!area.contains(event.relatedTarget))
        area.classList.remove("q-dropping");
    };
    area.ondrop = (event) => {
      area.classList.remove("q-dropping");
      const files = event.dataTransfer?.files;
      if (!files?.length) return;
      event.preventDefault();
      receive(files);
    };
  }
  function importRequest(files, text) {
    if (busy || root.hidden || $("dialog").open) return;
    if (step > 1 || (step === 1 && state.kind === "worker"))
      return problem("Go back to the first step to open a request file.");
    const start = step === 0 || !!state.contracts;
    clear();
    read();
    const action = start ? "start-request" : "import";
    root
      .querySelector(`[data-quick="${action}"]`)
      ?.focus({ preventScroll: true });
    pickFields(start, files, text);
  }
  dropTarget(root, importRequest);
  root.addEventListener("paste", (event) => {
    if (
      step !== 0 ||
      busy ||
      root.hidden ||
      $("dialog").open ||
      event.defaultPrevented
    )
      return;
    const value = event.clipboardData?.getData("text/plain");
    if (!value || !isRequestPaste(value)) return;
    event.preventDefault();
    importRequest(undefined, value);
  });
  function useContracts(rows, selected) {
    if (!state.contracts)
      priorRequest = { state, step, direct, shapeBackup };
    const topics = [...new Set(selected.map(e => e.publish).filter(Boolean))];
    const stem = selected[0].path.split("/").reverse().find(s => /^[a-z][a-z_-]{0,30}$/i.test(s));
    const needKeys = selected.some(e => e.contract.requires_key);
    state = {
      ...defaults("webhook"),
      name: state.name.trim() || (stem ? slug(stem) + "-api" : "my-api"),
      module: state.module, offline: state.offline, limit: state.limit,
      target: needKeys && !distributed(state) ? "shared" : state.target,
      scaling: topics.length ? state.scaling : "fixed",
      replay: topics.length > 0 && state.replay,
      workflows: topics.length > 0 && state.workflows,
      interruptions: topics.length ? state.interruptions : "0",
      starter: "minimal", features: { api: true },
      contracts: selected, inventory: rows,
      routes: topics.map((topic, i) => ({ name: "Receive" + (i + 1), type: "json", consume: topic })),
    };
    recheck = comparison = shapeBackup = null;
    direct = true;
    step = 1;
    $("dialog").close();
    draw();
  }
  function editContracts() {
    const rows = state.inventory;
    const panel = dialog("Review API operations",
      `<div id="q-import" tabindex="0" role="region" aria-label="API operations"><div id="q-choices"></div></div>
       <div id="q-submit"><button type="button" class="primary" id="q-use-routes"></button></div>`);
    panel.addEventListener("abort", () => $("modal").replaceChildren(), { once: true });
    routePicker(rows, state.contracts, selected => useContracts(rows, selected));
  }
  function pickFields(fromStart = false, initialFiles, pasted) {
    let revision = 0;
    const panel = dialog(
      "Use my request",
      `<div id="q-import" tabindex="0" role="region" aria-label="Request details">
    <div id="q-paste"><p>${fromStart ? "Start a separate service. " : ""}Paste JSON or a POST request, or drop in an OpenAPI 3 file. Use test data and remove credentials first.</p>
    <details class="q-scope" id="q-find-request"><summary>Where do I find a request?</summary>
      ${walkthrough("paste")}
      <p><b>Browser</b> · Open the Network panel in developer tools. Submit a test form. Pick the POST and copy its JSON payload or use Copy as cURL. Remove tokens, cookies and query parameters.</p>
      <p><b>HTTP client</b> · Copy one POST, a blank line and its JSON body. You can also open a <code>.http</code> or <code>.rest</code> file.</p>
      <p><b>API specification</b> · Open one combined OpenAPI 3 file in JSON or YAML. Keep the API operations, or choose one POST to start from its fields. For a Hatch service, run <code>hatch api export</code> in its folder and copy the output.</p>
      <p><b>APIWeaver</b> · Save <b>OpenAPI JSON</b> to keep field rules. For one test POST, open <b>Copy a client example</b>. With synthetic data only, select <b>Include request data</b>. Paste the copied curl or open the saved <code>request.sh</code> here. Hatch reads it as text.</p>
    </details>
    <div class="q-file"><label class="label" for="q-source">Request or OpenAPI document</label>
    <button class="link" id="q-choose" type="button">${icon("folder")}Open file</button>
    <input type="file" id="q-file" accept=".json,.yml,.yaml,.http,.rest,.curl,.sh,.txt,application/json,application/yaml,text/yaml" hidden></div>
    <textarea id="q-source" aria-describedby="q-privacy" spellcheck="false" autocomplete="off" placeholder='{"machine":"Press 7","hours":2,"urgent":false}'></textarea>
    <p class="hint" id="q-privacy">Hatch rechecks example bodies in this tab without sending them. You can clear them at review. Only the public names, paths, rules and choices you approve go into the plan.</p>
    <button class="link" id="q-add-example" type="button" aria-controls="q-second" hidden>${icon("plus")}Add a second example</button>
    <div id="q-second" hidden>
      <div class="q-file"><label class="label" for="q-another">Second request body</label>
      <button class="link" id="q-remove-example" type="button">Remove</button></div>
      <textarea id="q-another" spellcheck="false" autocomplete="off" rows="4" aria-describedby="q-another-help" placeholder='{"machine":"Press 3","hours":1}'></textarea>
      <p class="hint" id="q-another-help">Paste another JSON object for the same route. A field missing from either request starts as optional.</p>
    </div>
    <div id="q-failed" role="alert" hidden></div></div>
    <button class="link" id="q-edit-source" type="button" hidden>${icon("left")}Edit request or change file</button>
    <div id="q-choices" hidden></div>
  </div>
  <div id="q-submit">
    <button type="button" class="primary" id="q-inspect">Review fields ${icon("right")}</button>
  </div>`,
    );
    const paste = $("q-paste"),
      edit = $("q-edit-source"),
      source = $("q-source"),
      choose = $("q-choose"),
      file = $("q-file"),
      choices = $("q-choices"),
      add = $("q-add-example"),
      second = $("q-second"),
      another = $("q-another"),
      error = $("q-failed"),
      inspect = $("q-inspect");
    let pendingCheck, routes, unavailable;
    function chooseRoutes() {
      paste.hidden = true;
      edit.hidden = false;
      choices.hidden = false;
      inspect.hidden = true;
      $("q-use")?.remove();
      $("q-submit").insertAdjacentHTML("beforeend", '<button type="button" class="primary" id="q-use-routes"></button>');
      routePicker(routes, undefined, selected => useContracts(routes, selected));
    }
    function reset() {
      revision++;
      pendingCheck = routes = unavailable = null;
      $("q-use-routes")?.remove();
      add.hidden = !second.hidden || !canCompareSamples(source.value);
      $("q-text-lists")?.remove();
      selectedShapes = null;
      choices.hidden = true;
      choices.replaceChildren();
      inspect.hidden = false;
      inspect.parentElement?.querySelector("#q-use")?.remove();
      error.textContent = "";
      error.hidden = true;
      paste.hidden = false;
      edit.hidden = true;
      choose.disabled = false;
    }
    function failed(message) {
      error.textContent = message;
      error.hidden = false;
      error.scrollIntoView({ block: "nearest" });
    }
    edit.onclick = () => {
      reset();
      source.focus();
    };
    source.oninput = reset;
    another.oninput = reset;
    add.onclick = () => {
      second.hidden = false;
      reset();
      another.focus();
    };
    function removeExample() {
      second.hidden = true;
      another.value = "";
      reset();
    }
    $("q-remove-example").onclick = () => {
      removeExample();
      (add.hidden ? source : add).focus();
    };
    panel.addEventListener(
      "abort",
      () => {
        revision++;
        pendingCheck = null;
        source.value = "";
        another.value = "";
        file.value = "";
        if ($("q-import")?.contains(source)) {
          selectedShapes = null;
          $("modal").replaceChildren();
        }
      },
      { once: true },
    );
    // A request alone starts an intake. Respect a goal the caller already
    // chose, including an explicit click on the default records card.
    let kind =
      fromStart && (!state.choseGoal || state.kind === "worker")
        ? "webhook"
        : state.kind;
    function showChoice(index) {
      const picked = selectedShapes[index];
      const serviceName = () =>
        state.name.trim() || intakeName(picked.path, kind);
      const message = picked.example
        ? (picked.path
            ? `Use POST ${esc(picked.path)}. The request stays in this tab. `
            : "") +
          "Check required fields. Fields missing from some items start as optional."
        : "This replaces the path and fields. You can undo it.";
      const response = `<p id="q-response" class="q-import-note" aria-live="polite">${esc(responseHint(kind, picked.success))}</p>`;
      $("q-shape").innerHTML = `${
        fromStart
          ? `<label class="q-label" for="q-goal"><span class="label">What should this service do?</span>
        <select id="q-goal" aria-describedby="q-response">${["webhook", "records"].map((id) => `<option value="${id}" ${kind === id ? "selected" : ""}>${goals[id][0]}</option>`).join("")}</select></label>
        <p id="q-proposal" class="sub" aria-live="polite"></p>${response}`
          : ""
      }
      <h3>${picked.fields.length} field${picked.fields.length === 1 ? "" : "s"} to review</h3>
      <div class="q-tags">${picked.fields.map((f) => `<span>${esc(f.name)} · ${kinds[f.type]}${f.required ? "" : " · optional"}${f.nonblank ? " · nonblank" : ""}</span>`).join("")}</div>
      ${fromStart ? (picked.example && !picked.compared ? '<p class="hint">From one request. Check required fields and limits in the next step.</p>' : "") : `<p class="sub">${message}</p>`}
      ${picked.compared ? '<p class="q-compared">Compared two requests. Fields missing from either example or any list item start as optional.</p>' : ""}
      ${fieldSummary(picked.fields, esc)}
      ${fromStart ? "" : response}
      ${differences(picked.notes, esc)}
      ${Array.from(descendants(picked.fields)).some(({ f }) => f.choices) ? '<p class="sub">Text choices become part of the service. Check the allowed values before using these fields.</p>' : ""}
      <details class="q-scope"><summary>What should I check?</summary>
        <p>A sample can’t tell you the allowed values or size limits. Use Add limits on a field to set these rules. Open HTTP limit to cap the total request size.</p>
        <p>Check access, formats, responses and business rules separately. Named fields reject extra properties. Sample values stay in this tab. You can undo the import.</p>
      </details>`;
      if (fromStart) {
        const goal = $("q-goal");
        function updateGoal() {
          kind = goal.value;
          const name = slug(serviceName());
          const path = picked.path || defaultPath(name);
          $("q-proposal").innerHTML =
            `<b>${esc(name)}</b> · POST <code>${esc(path)}</code>`;
          $("q-response").textContent = responseHint(kind, picked.success);
        }
        goal.onchange = updateGoal;
        updateGoal();
      }
      inspect.hidden = true;
      if (!$("q-use"))
        inspect.insertAdjacentHTML(
          "afterend",
          `<button type="button" class="primary" id="q-use">Use these fields ${icon("check")}</button>`,
        );
      $("q-use").onclick = () => {
        if (state.contracts) {
          state = { ...defaults(kind), name: state.name, module: state.module, target: state.target, offline: state.offline };
          priorRequest = null;
        }
        comparison = null;
        recheck = pendingCheck;
        shapeBackup = {
          fromStart,
          direct,
          previous: {
            path: state.path,
            fields: state.fields,
            success: state.success,
            notes: state.notes,
            ...(fromStart
              ? {
                  name: state.name,
                  kind: state.kind,
                  choseGoal: state.choseGoal,
                }
              : {}),
          },
        };
        if (fromStart) {
          direct = true;
          step = 1;
          state.name = serviceName();
          state.kind = kind;
          state.choseGoal = true;
          state.path = picked.path || "";
        }
        state.success = picked.success ?? [];
        state.notes = picked.notes ?? [];
        state.fields = picked.fields;
        if (picked.path) state.path = picked.path;
        $("dialog").close();
        draw(fromStart);
        if (!fromStart) focusRow(0);
      };
    }
    function inspectSource(textLists = false) {
      reset();
      if (!second.hidden && !another.value.trim()) {
        failed(
          "Paste a second JSON object or choose Remove to use just one example.",
        );
        another.focus();
        return;
      }
      try {
        selectedShapes = readShape(source.value, {
          second: another.value,
          textLists,
          onOpenAPI: (root) => {
            try {
              routes = apiRoutes(root);
              if (!routes.some(r => r.endpoint))
                unavailable = routes.map(r => `<p>${esc(r.method.toUpperCase() + " " + r.path)} · ${esc(r.reason)}</p>`).join("");
            } catch (issue) {
              unavailable = `<p>${esc(issue.message)}</p>`;
            }
            if (unavailable)
              unavailable = `<details class="q-scope"><summary>Why can’t I keep these API routes?</summary>${unavailable}</details>`;
          },
          onCheck: (check) => {
            pendingCheck = check;
          },
        });
      } catch (err) {
        if (routes?.some(row => row.endpoint)) return chooseRoutes();
        if (err instanceof EmptyLists) {
          const many = err.paths.length > 1;
          const prompt = document.createElement("button");
          prompt.id = "q-text-lists";
          prompt.type = "button";
          prompt.className = "primary";
          prompt.textContent = many
            ? "Use text for all " + err.paths.length + " lists"
            : "Use a list of text";
          prompt.setAttribute("aria-describedby", "q-failed");
          prompt.onclick = () => inspectSource(true);
          inspect.hidden = true;
          inspect.after(prompt);
          const tip = second.hidden
            ? "choose Add a second example and include an item."
            : "include an item in either request.";
          failed(
            err.paths.join(", ") +
              (many
                ? " are empty. Do they all hold text?"
                : " is empty. Does it hold text?") +
              " For objects, " +
              tip,
          );
          prompt.focus({ preventScroll: true });
        } else {
          failed(err.message);
          if (unavailable) {
            choices.innerHTML = unavailable;
            choices.hidden = false;
          }
        }
        return;
      }
      const valid = selectedShapes.findIndex((choice) => !choice.error);
      choices.hidden = false;
      paste.hidden = true;
      edit.hidden = false;
      choices.innerHTML = `${routes?.some(r => r.endpoint) ? `<div class="q-api-offer">
        <div><b>Need the original interface?</b><p>Keep methods, parameters and response shapes. Choose one operation or several.</p></div>
        <button type="button" class="ghost" id="q-keep-api">Keep API routes</button></div>
        <p class="sub">Or start a new service from the fields of a single POST.</p>` : unavailable || ""}${
        selectedShapes[0].example
          ? ""
          : `<label class="q-label"><span class="label">Choose a POST route</span>
      <select id="q-operation">${selectedShapes.map((s, i) => `<option value="${i}" ${s.error ? "disabled" : ""} ${i === valid ? "selected" : ""}>POST ${esc(s.path)}${s.error ? " · unavailable" : ""}</option>`).join("")}</select></label>
      ${
        selectedShapes.some((s) => s.error)
          ? `<details><summary>Why are some routes unavailable?</summary>${selectedShapes
              .filter((s) => s.error)
              .map(
                (s) => `<p><code>${esc(s.path)}</code> · ${esc(s.error)}</p>`,
              )
              .join("")}</details>`
          : ""
      }`
      }
      <div id="q-shape"></div>`;
      if ($("q-keep-api")) $("q-keep-api").onclick = chooseRoutes;
      const operation = $("q-operation");
      if (operation)
        operation.onchange = () => showChoice(Number(operation.value));
      showChoice(valid);
      (operation || $("q-goal") || $("q-use")).focus({ preventScroll: true });
      $("q-import").scrollTop = 0;
    }
    choose.onclick = () => file.click();
    file.onchange = () => openSource(file.files[0]);
    function openFiles(files) {
      if (files.length !== 1) {
        reset();
        return failed(
          "Drop one file. Use Add a second example to compare two request bodies.",
        );
      }
      openSource(files[0], true);
    }
    dropTarget($("q-import"), openFiles);
    async function openSource(chosen, dropped = false) {
      if (!chosen) return;
      file.value = "";
      reset();
      if (/^hatch\.ya?ml$|\.zip$/i.test(chosen.name)) {
        const where = portable
          ? "Run hatch studio and choose Open recipe or ZIP."
          : "Close this dialog and choose Open recipe or ZIP on the first screen.";
        return failed(
          /\.zip$/i.test(chosen.name)
            ? where +
                " For a Starter download, select hatch.yaml in the extracted folder. For a contract ZIP, select the original ZIP."
            : where,
        );
      }
      if (
        dropped &&
        !/\.(json|ya?ml|http|rest|curl|sh|txt)$/i.test(chosen.name) &&
        !/^(application\/json|application\/yaml|text\/yaml)$/.test(chosen.type)
      )
        return failed(
          "Open a JSON, YAML, HTTP, REST, cURL or text file. You can also paste a request.",
        );
      if (chosen.size > 512 * 1024)
        return failed("Choose a file up to 512 KB.");
      choose.disabled = true;
      const start = revision;
      try {
        const data = await chosen.text();
        if (revision !== start || !source.isConnected || !$("dialog").open)
          return;
        if (/\.sh$/i.test(chosen.name) && !/^\s*curl[\t ]/.test(data))
          return failed(
            "Open a single saved cURL POST, such as request.sh from APIWeaver. You can also paste the JSON body.",
          );
        removeExample();
        source.value = data;
        $("q-find-request").open = false;
        inspectSource();
      } catch {
        if (revision === start && source.isConnected && $("dialog").open) {
          reset();
          failed("Could not read the file. Try pasting the request instead.");
        }
      }
    }
    inspect.onclick = () => inspectSource();
    source.focus();
    if (initialFiles) openFiles(initialFiles);
    if (pasted) {
      if (new TextEncoder().encode(pasted).length > 512 * 1024)
        return failed("Paste a single request under 512 KB.");
      source.value = pasted;
      reset();
    }
  }

  function report(result) {
    const issue = result.issue || "Review your choices and try again.";
    let field = result.invalid;
    if (field === "name") {
      step = 0;
      draw();
      return problem(issue, "q-name");
    }
    if (step === 2) {
      step = 1;
      draw();
    }
    if (field === "module") return problem(issue, "q-module");
    const prop = state.fields.findIndex((f) =>
      issue.includes("property " + f.name.trim() + ":"),
    );
    if (prop >= 0)
      return problem(
        issue,
        "f-" +
          (issue.includes("max")
            ? "max"
            : issue.includes("min")
              ? "min"
              : "name") +
          "-" +
          prop,
      );
    if (/topic/.test(issue)) return problem(issue, "q-topics");
    if (/path|route/.test(issue) && $("q-path"))
      return problem(issue, "q-path");
    return problem(issue);
  }
  async function next() {
    if (busy || !validate()) return;
    if (step === 0) {
      step = 1;
      draw();
      return;
    }
    const apply = step === 2;
    if (apply && portable) return portable.save(draft, plan);
    if (!apply) draft = project(state);
    busy = true;
    root.inert = true;
    const nextLabel = $("q-next").innerHTML;
    $("q-next").textContent = apply ? "Creating service…" : "Checking service…";
    $("q-progress").textContent = $("q-next").textContent;
    let result;
    try {
      result = await call(
        apply ? "apply" : "preview",
        apply ? { create: draft, review: plan.review } : { create: draft },
      );
    } catch (err) {
      result = { issue: err.message };
    } finally {
      root.inert = false;
      busy = false;
      $("q-next").innerHTML = nextLabel;
      $("q-progress").textContent = "";
    }
    if (portable && result.cancelled) {
      $("q-next").focus();
      return;
    }
    if (
      result.issue ||
      !(apply
        ? result.saved
        : portable
          ? result.archive?.length
          : result.review)
    )
      return report(result);
    if (apply) {
      recheck = comparison = null;
      return created(draft, result);
    }
    const limit = draft.runtime.settings["body-limit"];
    const data = result.body;
    if (limit && data && new TextEncoder().encode(data).length > Number(limit))
      return problem(
        "Your first test request exceeds this limit. Raise the limit or lower the field minimums.",
        "q-limit",
      );
    plan = result;
    step = 2;
    draw();
  }
  // A sticky review button must not obscure keyboard focus. Some engines
  // skip scroll margins when tabbing, or when we replace a changed select.
  function showControl(input) {
    if (!input.closest(".q-editor, .q-worker, .q-deploy, #q-extra")) return;
    const actions = root.querySelector(".actions");
    if (getComputedStyle(actions).position !== "sticky") return;
    const box = input.getBoundingClientRect();
    const end = actions.getBoundingClientRect().top - 8;
    if (box.bottom > end || box.top < 0)
      input.scrollIntoView({ block: "center" });
  }
  root.addEventListener("focusin", (ev) => {
    if (ev.target.matches(":focus-visible")) showControl(ev.target);
  });
  root.addEventListener("input", (ev) => {
    if (busy) return;
    if (ev.target.id === "q-body") {
      clearTest();
      return;
    }
    const id = ev.target.id;
    if ($("q-keyed") && ["q-forward", "q-topics", "q-owner", "q-target-local"].includes(id))
      $("q-keyed").checked = false;
    if (id.startsWith("q-recipient-")) $("q-retry-" + id.split("-").pop()).checked = false;
    if (["q-topics", "q-owner", "q-target-local"].includes(id))
      for (const check of root.querySelectorAll("#q-destinations input[type=checkbox]")) check.checked = false;
    read();
    clear();
    summary();
    if (/^f-(min|max|nonblank|choices)-/.test(id)) {
      const key = id.split("-").slice(2).join("-");
      const current = Array.from(descendants(state.fields)).find(
        ({ id }) => id === key,
      );
      ev.target.closest(".q-limits").querySelector("summary").textContent =
        limits(current.f) || "Add limits";
    }
    const section = ev.target.closest("details.q-row");
    if (section) {
      const current = state.fields[Number(section.dataset.row)];
      section.querySelector("summary b").textContent =
        current.name.trim() || "New field";
      section.querySelector("summary small").textContent = description(current);
    }
    if (id.startsWith("f-type-")) {
      const index = Number(id.slice(7));
      const row = ev.target.closest(".q-row");
      const tpl = document.createElement("template");
      tpl.innerHTML = rows();
      const updated = tpl.content.querySelector('[data-row="' + index + '"]');
      if (section) updated.open = true;
      row.replaceWith(updated);
      $(id).focus({ preventScroll: true });
      showControl($(id));
    }
  });
  root.addEventListener("keydown", (ev) => {
    if (
      ev.key !== "Enter" ||
      ev.isComposing ||
      ev.repeat ||
      ev.defaultPrevented
    )
      return;
    // The shortcut only previews. Leave the final create or download
    // action and the JSON comparison editor under the user's control.
    const review =
      step === 1 &&
      (ev.ctrlKey || ev.metaKey) &&
      !ev.altKey &&
      !ev.shiftKey &&
      ev.target.matches("input, select, textarea");
    if (ev.target.id === "q-name" || review) {
      ev.preventDefault();
      $("q-next").click();
    }
  });
  root.addEventListener("click", (ev) => {
    const button = ev.target.closest("button[data-quick]");
    if (!button || button.disabled || busy) return;
    const [action, id] = button.dataset.quick.split(":");
    clear();
    read();
    if (action === "goal") {
      state.choseGoal = true;
      if (state.kind === id) return;
      const prior = defaults(state.kind);
      if (
        !shapeBackup &&
        !structured(state.fields) &&
        state.fields.length === 1 &&
        signature(state.fields) === signature(prior.fields)
      )
        state.fields = defaults(id).fields;
      state.kind = id;
      if (id === "worker") recheck = null;
      draw(false);
      root
        .querySelector('[data-quick="goal:' + id + '"]')
        .focus({ preventScroll: true });
    } else if (action === "next" || (action === "skip-edit" && step === 1))
      next();
    else if (action === "forget") {
      comparison = null;
      $("q-rechecking").remove();
      $("q-next").innerHTML = "Review service" + icon("right");
      $("q-heading").focus();
    } else if (action === "back") {
      if (step === 1 && state.contracts && priorRequest) {
        ({ state, step, direct, shapeBackup } = priorRequest);
        priorRequest = null;
      } else step--;
      if (step === 0) comparison = null;
      draw();
    } else if (["check", "reset-body", "finish"].includes(action))
      testBody(action !== "check");
    else if (action === "help") portable.help();
    else if (action === "recipe") portable.recipe(plan);
    else if (action === "library") library();
    else if (action === "open") openRecipe();
    else if (action === "advanced") {
      if (!state.name.trim() && step === 0) return advanced(null, 0);
      if (!validate()) return;
      advanced(project(state), step === 0 ? 0 : 1);
    } else if (action === "settings") settings();
    else if (action === "edit-contracts") editContracts();
    else if (action === "start-request") pickFields(true);
    else if (action === "import") pickFields();
    else if (action === "restore") {
      recheck = comparison = null;
      Object.assign(state, shapeBackup.previous);
      direct = shapeBackup.direct;
      if (shapeBackup.fromStart) step = 0;
      shapeBackup = null;
      draw(step === 0);
      if (step === 1) focusRow(0);
    } else if (action === "add" || action === "remove") {
      if (action === "add") state.fields.push(field());
      else state.fields.splice(Number(id), 1);
      const more = $("q-extra").open;
      // Restore the exact open sections, including limits on a nested field.
      const expanded = [];
      for (const row of root.querySelectorAll(".q-row")) {
        const i = Number(row.dataset.row);
        if (action === "remove" && i === Number(id)) continue;
        const to = action === "remove" && i > Number(id) ? i - 1 : i;
        const inner = Array.from(
          row.querySelectorAll("details"),
          (el) => el.open,
        );
        if (row.open || inner.some(Boolean))
          expanded.push({ to, inner, open: row.open });
      }
      draw(false);
      $("q-extra").open = more;
      for (const { to, inner, open } of expanded) {
        const row = root.querySelector('[data-row="' + to + '"]');
        if (open && row.matches("details")) row.open = true;
        row.querySelectorAll("details").forEach((el, i) => {
          if (inner[i]) el.open = true;
        });
      }
      focusRow(
        action === "add"
          ? state.fields.length - 1
          : Math.min(Number(id), state.fields.length - 1),
        action === "add",
      );
    }
  });

  function show(active) {
    if (!active) recheck = comparison = null;
    $("main").classList.toggle("guided", active);
    if (portable) {
      root.hidden = !active;
      return;
    }
    for (const name of ["nav", "center", "rail"]) $(name).hidden = active;
    root.hidden = !active;
    if (active) {
      for (const name of ["nav", "form", "rail", "actions"])
        $(name).replaceChildren();
    } else root.replaceChildren();
  }
  return {
    get active() {
      return !root.hidden;
    },
    start(data, reset = true) {
      catalog = data;
      if (reset || !state) {
        state = defaults("records");
        step = 0;
        direct = false;
        priorRequest = recheck = comparison = shapeBackup = plan = draft = null;
      }
      show(true);
      draw();
      if (portable && data.openRequest) importRequest();
    },
    hide() {
      if (!root.hidden) show(false);
    },
  };
}

import {
  esc,
  icon,
  illustration,
  dialog,
  installControls,
  walkthrough,
} from "./visuals.js";
import { onboarding, defaultModule, fieldSummary } from "./onboarding.js";
import { apiOnly, deployControls, deploymentName, deploymentReview, distributed, explain } from "./deployment.js";
import { handoffs } from "./handoff.js";
import { contractList, contractNotice } from "./route-picker.js";
import { compareBundles } from "./compare.js";

(() => {
  "use strict";
  const $ = (id) => document.getElementById(id);
  const { still } = installControls();
  const key = location.hash.slice(1);
  history.replaceState(null, "", "/");
  let catalog,
    draft,
    mode = "new",
    profile = "local",
    tab = "cases",
    index = 0,
    local,
    plan,
    pending = false,
    saving = false,
    serial = 0,
    delayID,
    toastID,
    saved = false,
    previous;
  const commands = new Map();
  const steps = ["Service", "Stack", "Routes", "Settings", "Review"];
  const titles = [
    "Start a service",
    "Choose your stack",
    "Connect your routes",
    "Set runtime options",
    "Review the project",
  ];
  const intros = [
    "Choose a name. Leave Go module blank to use the suggested import path.",
    "Choose a profile, then tailor the broker, storage and development tools.",
    "Connect HTTP requests to event handlers. Enter multiple topics separated by commas.",
    "Set access, secrets and ports. Defaults are stored in the shared recipe.",
    "Check the generated files and the commands you’ll run next.",
  ];
  const labels = {
    local: "Local files",
    backend: "Backend",
    full: "Full stack",
    starter: "Template only",
    channel: "In-process channel",
    sqlite: "SQLite",
    postgres: "PostgreSQL",
    io: "Append-only file",
    kafka: "Kafka",
    rabbitmq: "RabbitMQ",
    nats: "NATS",
    "nats-jetstream": "NATS JetStream",
    http: "HTTP",
    aws: "AWS · local Moto",
    read: "Read only",
    off: "Counters only",
    replay: "Read + SQL replay",
    bearer: "Bearer token",
    none: "None",
    json: "JSON",
    proto: "Protobuf JSON",
    raw: "Raw bytes",
    cloudevents: "CloudEvents",
    worker: "Queue worker",
    minimal: "Minimal",
    pipeline: "Event pipeline",
    api: "Async API",
    orders: "Orders",
    catalog: "Product catalog",
    cache: "Key-value API",
  };
  const pretty = (value) =>
    labels[value] ||
    value.replace(/(^|-)(\w)/g, (_, a, b) => (a ? " " : "") + b.toUpperCase());
  const nItems = (n, name) => n + " " + name + (n === 1 ? "" : "s");
  const isCase = () => catalog.scenarios.some((x) => x.name === draft.starter);
  const sql = () => ["sqlite", "postgres"].includes(draft.transport);
  const session = (live) => {
    $("session").classList.toggle("offline", !live);
    $("session").innerHTML =
      `<span></span>${live ? "Local session" : "Disconnected"}`;
  };
  async function call(path, body, { type, digest, signal, binary, pins } = {}) {
    let r;
    const multipart = body instanceof FormData;
    try {
      r = await fetch("/api/" + path, {
        method: body ? "POST" : "GET",
        headers: {
          "X-Hatch-Session": key,
          ...(body && !multipart
            ? { "Content-Type": type || "application/json" }
            : {}),
          ...(pins?.baseline
            ? { "X-Hatch-Baseline-SHA256": pins.baseline }
            : {}),
          ...(pins?.candidate
            ? { "X-Hatch-Candidate-SHA256": pins.candidate }
            : {}),
          ...(digest ? { "X-Hatch-SHA256": digest } : {}),
        },
        body: body && !type && !multipart ? JSON.stringify(body) : body,
        signal,
        credentials: "omit",
        redirect: "error",
        cache: "no-store",
      });
    } catch (err) {
      if (signal?.aborted) throw err;
      session(false);
      throw Error(
        "Studio is offline. Restart hatch studio and open the new private link.",
      );
    }
    if (binary && r.ok && r.headers.get("Content-Type") === "application/zip") {
      session(true);
      return r;
    }
    const v = await r.json();
    if (v.error) throw Object.assign(Error(v.error), { status: r.status });
    if (!r.ok && !v.issue) throw Error("Could not check the project.");
    session(true);
    return v;
  }
  function toast(text) {
    const e = $("notice");
    clearTimeout(toastID);
    e.hidden = false;
    e.textContent = text;
    toastID = setTimeout(() => {
      e.hidden = true;
    }, 3500);
  }
  function invalidField(message) {
    if (plan?.invalid) return $(plan.invalid);
    if (message.includes("secret")) return $("secrets");
    const prefix = mode === "edit" ? "local-" : "runtime-";
    if (message.includes("port from 1 to 65535")) {
      const inputs = $("form").querySelectorAll('[inputmode="numeric"]');
      for (const input of inputs)
        if (
          input.value &&
          (!/^\d{1,5}$/.test(input.value) ||
            +input.value < 1 ||
            +input.value > 65535)
        )
          return input;
    }
    const clash = message.match(/([\w-]+) and ([\w-]+) both use port/);
    if (clash) {
      const ports = clash.slice(1).map((id) => $(prefix + "ports-" + id));
      return (
        ports.find((el) => el && el === document.activeElement) ||
        ports.find((el) => el?.value)
      );
    }
    if (message.includes("max-interruptions"))
      return $(prefix + "settings-max-interruptions");
    if (message.includes("sql-max-deliver must"))
      return $(prefix + "settings-sql-max-deliver");
    const setting = message.match(/invalid ([\w-]+) setting/);
    if (setting) return $(prefix + "settings-" + setting[1]);
    if (message.includes("space-separated origins"))
      return $(prefix + "settings-cors");
  }
  function note(text) {
    if (text?.includes("port from 1 to 65535"))
      text = "Enter a port from 1 to 65535 or leave the field blank.";
    const previous = $("form").querySelector('[aria-invalid="true"]');
    previous?.removeAttribute("aria-invalid");
    previous?.removeAttribute("aria-describedby");
    $("field-error")?.remove();
    $("note").hidden = !text;
    $("note").textContent = text || "";
    if (!text) return;
    const field = invalidField(text);
    if (!field) return;
    field.setAttribute("aria-invalid", "true");
    field.setAttribute("aria-describedby", "note");
    const details = field.closest("details");
    if (details) details.open = true;
    const error = document.createElement("span");
    error.id = "field-error";
    error.setAttribute("aria-hidden", "true");
    error.textContent = text;
    field.after(error);
  }
  function guide() {
    const start =
      mode === "edit"
        ? "Change only the ports or settings you need. Check the preview before saving. Restart your service to apply the changes."
        : "Enter a name and select <b>Choose fields</b>. Already have an app? Select <b>Use my request</b> to skip the name.";
    dialog(
      "Studio guide",
      `<p>${start}</p>
 ${walkthrough()}
 <div class="q-guide">
 <details><summary>Which option should I choose?</summary>
 <p><strong>Save and edit records</strong> stores form submissions. Keep the suggested title field for a quick test.</p>
 <p><strong>Receive a webhook</strong> accepts a JSON POST for background work. For a route that returns a price or a tracking number, keep the current handler until you implement that response.</p>
 <p><strong>Process messages</strong> runs a handler for each input topic. Enter one topic or separate several with commas.</p>
 </details>
 <details><summary>What can I paste?</summary>
 <p>Use a test JSON body, one HTTP or cURL POST, or an OpenAPI 3 file. Remove credentials and customer data. A second JSON example helps find optional fields.</p>
 <p>Review both examples. Try one your app rejects under <b>Check a JSON body</b>. Select <b>My app rejects this</b> if the preview accepts it.</p>
 ${walkthrough("compare")}
 </details>
 <details><summary>How do I run it?</summary>
 <p>After creating a service, open a terminal in the new folder. Run <code>hatch dev</code>. When it says <b>running</b>, press <kbd>t</kbd> to preview a test and <kbd>Enter</kbd> to send it once.</p>
 <p>For an HTTP API, press <kbd>o</kbd> to open the explorer. Use the value of <code>HATCH_API_TOKEN</code> from this service’s private <code>.env</code> if asked. Live flow uses <code>PROTOFLOW_OPERATIONS_READ_TOKEN</code>.</p>
 </details>
 <details><summary>When to use the full builder</summary>
 <p>Choose <b>Full builder</b> to change the database, add routes or connect a broker. For replay, select SQLite or PostgreSQL as the message transport and enable replay.</p>
 <p>For typed messages, open <b>Browse examples</b> and search for Protobuf.</p>
 </details>
 <details><summary>Share or compare projects</summary>
 <p>Use <b>Open recipe or ZIP</b> to review a project. Check the ZIP’s SHA-256 with the sender. Review lets you download a new ZIP. Use Git to share source edits.</p>
 <p>Open <b>Compare</b> to check two ZIPs, or <b>Compare with ZIP</b> in Review to use your current plan as the candidate. Start with the released baseline. Inspect affected fields and topics or export JSON or HTML.</p>
 </details>
 <details><summary>Keyboard and session</summary>
 <p>Use <kbd>Tab</kbd> to move and <kbd>Esc</kbd> to close. In the full builder, <kbd>Alt</kbd> + <kbd>1</kbd> … <kbd>5</kbd> switches steps. Press <kbd>/</kbd> in Routes to find a handler, path or schema.</p>
 <p>Keep this session link private. Refreshing clears the draft and session key. Reopen the link printed by Hatch to reconnect. Press Ctrl+C in the terminal to stop Studio.</p>
 </details>
 </div>`,
    );
  }
  $("help").onclick = guide;
  const btn = (action, body, cls = "ghost", extra = "") =>
    `<button type="button" class="${cls}" data-action="${esc(action)}" ${extra}>${body}</button>`;
  function text(path, name, value, placeholder = "", options = {}) {
    const id = path.replaceAll(".", "-");
    const attrs = `id="${id}" data-path="${path}" autocomplete="off" spellcheck="false" placeholder="${esc(placeholder)}"${options.port ? ' inputmode="numeric"' : ""}${options.max ? ' maxlength="' + options.max + '"' : ""}${options.disabled ? " disabled" : ""}${options.schemas ? ' list="schemaChoices"' : ""}`;
    return `<label class="${options.full ? "full" : ""}"><span class="label">${esc(name)}${options.optional ? '<span class="optional">Optional</span>' : ""}</span>${options.area ? `<textarea ${attrs}>${esc(value)}</textarea>` : `<input ${attrs} value="${esc(value)}">`}${options.hint ? `<span class="hint">${esc(options.hint)}</span>` : ""}</label>`;
  }
  function select(path, name, value, opts, hint = "", disabled = false) {
    return `<label><span class="label">${esc(name)}</span><select id="${path.replaceAll(".", "-")}" data-path="${path}" ${disabled ? "disabled" : ""}>${opts
      .map((v) => {
        const id = v.id ?? v;
        return `<option value="${esc(id)}" ${id === value ? "selected" : ""}>${esc(v.name || labels[id] || id)}</option>`;
      })
      .join(
        "",
      )}</select>${hint ? `<span class="hint">${esc(hint)}</span>` : ""}</label>`;
  }
  function toggle(path, name, value, detail, locked = false) {
    return `<label class="switch"><input type="checkbox" role="switch" id="${path.replaceAll(".", "-")}" data-path="${path}" ${value ? "checked" : ""} ${locked ? "disabled" : ""}><span><b>${esc(name)}</b>${detail ? `<small>${esc(detail)}</small>` : ""}</span></label>`;
  }
  const card = (act, id, description, selected, symbol, title) =>
    btn(
      act,
      `<span class="icon-tile">${icon(symbol)}</span><span><b>${esc(title || pretty(id))}</b><small>${esc(description)}</small></span><span class="radio"></span>`,
      "option",
      `aria-pressed="${selected}"`,
    );
  const heading = (name, token) => `<h2>${icon(token)}${esc(name)}</h2>`;
  const tags = (a) =>
    `<div class="taglist">${(a || []).map((x) => `<span class="tag">${esc(x)}</span>`).join("")}</div>`;
  function setDraft(id, starting, keep = true) {
    const last = draft;
    const p = structuredClone(catalog.presets[id][starting]);
    p.name = keep ? last.name : "parcel-desk";
    p.module = keep ? last.module : "";
    p.tools ??= [];
    // Keep edits across stack changes. When switching starters, leave the
    // unedited catalog samples behind as a pair, or carry both if customized.
    const switching = keep && id !== last.starter;
    const samples = catalog.presets.catalog.starter;
    const catalogRows = ["routes", "resources"];
    const dropSamples =
      switching &&
      last.starter === "catalog" &&
      catalogRows.every(
        (k) => JSON.stringify(last[k][0]) === JSON.stringify(samples[k][0]),
      );
    for (const k of [...catalogRows, "inputs", "schemas", "endpoints"]) {
      const rows = keep ? last[k] : [];
      if (switching && catalogRows.includes(k)) {
        const added = (p[k] ?? []).filter(
          (sample) => !rows.some((r) => r.name === sample.name),
        );
        p[k] = [...added, ...rows.slice(dropSamples ? 1 : 0)];
      } else p[k] = keep ? rows : p[k] ?? [];
    }
    p.runtime.secrets = keep ? last.runtime.secrets : [];
    p.runtime.ports = {};
    p.runtime.settings = {};
    p.runtime.auto_ports = !!p.runtime.auto_ports;
    p.offline = keep && last.offline;
    profile = starting;
    draft = p;
    if (
      p.inputs.length ||
      p.resources.length ||
      p.schemas.length ||
      p.endpoints.length
    )
      draft.features.api = true;
  }
  const sharing = handoffs({
    icon,
    esc,
    btn,
    dialog,
    call,
    load: loadRecipe,
    code,
  });
  const compare = (draft) =>
    compareBundles({ call, dialog, icon, esc, sharing }, draft);
  $("compareBundles").innerHTML = icon("swap") + "<span>Compare</span>";
  $("compareBundles").onclick = () => compare();
  $("openRecipe").onclick = () => sharing.open();
  $("openRecipe").innerHTML = icon("folder") + "Open recipe or ZIP";
  function loadRecipe(incoming) {
    previous = { draft, tab, profile, guided: quick.active };
    draft = incoming;
    for (const field of [
      "routes",
      "resources",
      "inputs",
      "schemas",
      "endpoints",
      "tools",
    ])
      draft[field] ??= [];
    draft.runtime.secrets ??= [];
    draft.runtime.ports ??= {};
    draft.runtime.settings ??= {};
    profile = "custom";
    tab = isCase() ? "cases" : "templates";
    resetImported();
  }
  function resetImported() {
    commands.clear();
    plan = null;
    index = 0;
    render(true);
    schedule(true);
    $("name").focus({ preventScroll: true });
  }
  function service() {
    return `${previous ? `<div class="loaded row"><span>${icon("check")}Recipe loaded. Edit the new project below.</span>${btn("undo", "Undo import", "link")}</div>` : ""}<div class="panel fields service">
 ${text("name", "Service name", draft.name, "parcel-desk", { max: 63 })}
 ${text("module", "Go module", draft.module, defaultModule(catalog, draft.name) || "Based on the service name", { optional: true })}
 </div>
 <div class="sample-invite"><span>Want a complete service to explore?</span>${btn("library", icon("stack") + "Browse examples", "link")}</div>
 <div class="row group-title"><h2>Starting point</h2><div class="segment">${btn("tab:cases", "Business cases", "", "aria-pressed=" + (tab === "cases"))}${btn("tab:templates", "Templates", "", "aria-pressed=" + (tab === "templates"))}</div></div>
 <div class="collection ${tab === "templates" ? "compact" : ""}">
 ${(tab === "cases" ? catalog.scenarios : catalog.starters).map((x) => card("starter:" + x.name, x.name, x.description, x.name === draft.starter, { inventory: "warehouse", rollout: "rollout", reconciliation: "receipt" }[x.name] || "box", x.title)).join("")}</div>
 ${(tab === "cases") !== isCase() ? `<span class="hint">Selected · ${esc(starterName())}. Choose an option above to switch.</span>` : ""}`;
  }
  function starterName() {
    return (
      catalog.scenarios.find((x) => x.name === draft.starter)?.title ||
      pretty(draft.starter)
    );
  }

  // A deployment is a constraint on the stack. Preserve the last local
  // choices when exploring targets. Keep the user's routes and secret names.
  const localChoices = new WeakMap();
  function changeTarget(target) {
    const d = draft;
    if (target === "local") {
      const was = localChoices.get(d);
      delete d.target;
      delete d.features.workflows;
      delete d.scaling;
      const defaults = was || catalog.presets[d.starter].local;
      d.transport = defaults.transport;
      d.database = defaults.database;
      d.kv = defaults.kv;
      d.runtime.settings = { ...defaults.runtime.settings };
      d.runtime.ports = { ...defaults.runtime.ports };
      d.runtime.operations = defaults.runtime.operations;
      d.runtime.auth = d.features.api ? defaults.runtime.auth || "bearer" : "none";
      d.features.metrics = !!defaults.features.metrics;
      d.features.simulator = !!defaults.features.simulator;
      d.features.dashboard = !!defaults.features.dashboard;
      profile = was?.originalProfile || "local";
    } else {
      if (!distributed(d)) localChoices.set(d, { ...structuredClone(d), originalProfile: profile });
      d.target = target;
      if (target === "kubernetes") d.scaling ||= "fixed";
      else delete d.scaling;
      d.transport = d.database = "postgres";
      if (["memory", "bbolt"].includes(d.kv)) d.kv = isCase() && !d.features.kv_api ? "none" : "redis";
      d.features.simulator = false;
      d.features.dashboard = true;
      if (!d.runtime.operations || d.runtime.operations === "off") d.runtime.operations = "read";
      delete d.runtime.settings["poison-queue"];
      delete d.runtime.ports.broker;
      profile = "custom";
    }
    reconcile("transport");
    plan = undefined;
  }
  function stack() {
    const f = draft.features,
      d = draft;
    const databases = isCase()
      ? catalog.databases.filter((x) => ["sqlite", "postgres"].includes(x.id))
      : catalog.databases;
    const remote = distributed(d);
    const stores = catalog.kv.filter((x) =>
      !(d.starter === "cache" && x.id === "none") &&
      !(remote && ["memory", "bbolt"].includes(x.id)));
    const profiles = [...catalog.profiles];
    if (!isCase())
      profiles.push({
        id: "starter",
        name: "Template only",
        description: "Use the starter’s own defaults without a profile.",
      });
    const required =
      isCase() ||
      ["api", "orders", "catalog", "cache"].includes(d.starter) ||
      !!(
        d.resources.length +
        d.inputs.length +
        d.endpoints.length +
        d.schemas.length
      ) ||
      f.kv_api;
    const toggles = [
      ["api", "HTTP API", "APIWeaver routes and contracts.", required],
      [
        "probes",
        "Health & docs",
        "Probes and offline explorers.",
        !f.api || isCase() || remote,
      ],
      ["dashboard", "Dashboard", "Rates, counts and live flow."],
      ...(remote ? [["workflows", "Timers and joins", "Wait for several replies or schedule a task in Go. PostgreSQL retains the deadline across restarts."]] : []),
      [
        "metrics",
        "Metrics",
        "Prometheus scrape endpoint.",
        d.tools.includes("prometheus") || remote,
      ],
      [
        "otel",
        "OpenTelemetry",
        "Trace and log exporters.",
        d.tools.includes("jaeger"),
      ],
      [
        "simulator",
        "Event simulator",
        "Generate and audit sample events.",
        d.starter === "pipeline" || remote,
      ],
      [
        "kv_api",
        "Key-value API",
        "Get, replace and expire keys.",
        !f.api || !d.kv || d.kv === "none" || d.starter === "cache",
      ],
      [
        "examples",
        "Sample handlers",
        "Submit and collect example jobs.",
        isCase() || d.starter === "api",
      ],
    ];
    return `${d.starter === "pipeline" ? '<p class="hint">The simulator runs on one computer. Choose a worker or API for replaceable replicas.</p>' : deployControls(d, "d")}
 ${remote ? "" : `<div class="collection compact">${profiles.map((x) => card("profile:" + x.id, x.id, x.description, profile === x.id, "stack", x.name)).join("")}</div>
 <p class="hint">${profile === "custom" ? "Using your custom stack. " : ""}Changing profile resets stack options and port overrides. Added routes and secret names stay.</p>`}
 <section class="panel">${heading("Infrastructure", "stack")}
 <div class="fields">
 ${select("transport", "Message transport", d.transport, catalog.transports, remote ? "SQL deliveries survive replacement." : sql() ? "Can replay native dead letters." : "Choose a SQL transport for replay.", remote)}
 ${select("database", "Application storage", d.database || "memory", databases, remote ? "The queue and writes need the same database." : isCase() ? "The command journal uses SQLite or PostgreSQL." : databases.find((x) => x.id === d.database)?.description, remote)}
 ${select("kv", "Key-value store", d.kv || "none", stores, (stores.find((x) => x.id === d.kv)?.description || "") + (remote && d.kv && d.kv !== "none" ? " Supply an external KV_URL. These changes cannot roll back with SQL." : ""))}
 ${select("runtime.operations", "Dashboard access", d.runtime.operations || "off", sql() ? ["off", "read", "replay"] : ["off", "read"], remote ? "Read lets operators inspect failures. Replay adds a separate token to retry a reviewed message." : "Uses separate keys from the application API.", !f.dashboard)}
 </div></section>
 <section class="panel"><div class="row">${heading("Service features", "blocks")}</div>
 <div class="switches">${toggles.map(([id, n, h, lock]) => toggle("features." + id, n, !!f[id], h, lock)).join("")}</div></section>
 <section class="panel"><div class="row">${heading("Development tools", "terminal")}</div>
 <div class="switches">${catalog.tools
   .map((x) => {
     const invalid =
       (x.id === "adminer" &&
         !["mysql", "mariadb", "postgres"].includes(d.database)) ||
       (x.id === "redis-commander" && !["redis", "valkey"].includes(d.kv));
     return toggle(
       "tools." + x.id,
       x.name,
       d.tools.includes(x.id),
       x.description,
       invalid || (x.id === "prometheus" && d.tools.includes("grafana")),
     );
   })
   .join("")}</div></section>`;
  }
  const parts = (raw = "") =>
    raw
      .split(",")
      .map((x) => x.trim())
      .filter(Boolean);
  const topicList = (str, empty) =>
    `<div class="topic">${(parts(str).length ? parts(str) : [empty]).map((x) => `<span>${esc(x)}</span>`).join("")}</div>`;
  const sendsHTTPS = (r) => !!(r.deliver_http || r.recipient);
  const diagram = (r) =>
    `${topicList(r.consume, "Source")}${icon("right")}<span class="node">${esc(r.name || "Handler")}${r.subscription ? " · " + esc(r.subscription) : ""}</span>${icon("right")}${topicList(r.publish, r.recipient || (sendsHTTPS(r) ? "HTTPS" : "Finish"))}`;
  function clearRecipient(route) {
    for (const key of Object.keys(route))
      if (key === "recipient" || key.startsWith("delivery_")) delete route[key];
  }
  function startRecipient(route) {
    // Default a new network handoff to one attempt. Switching to the
    // legacy shared endpoint or opting into retries is a separate choice.
    const suggested = (route.name || "")
      .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
      .toLowerCase().replace(/[^a-z0-9]+/g, "-")
      .slice(0, 27).replace(/-+$/g, "");
    const base = /^[a-z]/.test(suggested) ? suggested : "recipient";
    let name = base, i = 1;
    while (draft.routes.some((r) => r.recipient === name)) name = base + "-" + (++i);
    route.recipient = name;
    route.delivery_policy = "review";
    route.deliver_http = true;
  }
  function deliveryControls(id, r) {
    const enabled = sendsHTTPS(r);
    let controls = toggle(id + "deliver_http", "Send JSON to an HTTPS API", enabled,
      "Use one input and no output topics. Set the actual URL and token on the worker.",
      !enabled && (!!r.publish || parts(r.consume).length > 1));
    if (!enabled) return controls;
    const named = !!(r.recipient || r.delivery_policy);
    controls += select(id + "delivery_mode", "Recipient", named ? "named" : "shared", [
      { id: "named", name: "Named · separate credential" },
      { id: "shared", name: "Shared · full JSON" },
    ], named ? "Reuse a name only to share its endpoint and credential." :
      "Sends the entire object. Only use if this API stores Idempotency-Key atomically with its changes. Choose Named for review or selected fields.");
    if (!named) return controls;
    const auto = r.delivery_policy === "idempotent";
    controls += text(id + "recipient", "Recipient name", r.recipient, "billing", {
      max: 32, hint: "Use lowercase letters, digits and interior hyphens. Start with a letter.",
    });
    controls += text(id + "delivery_action", "Action", r.delivery_action, "post", {
      max: 80, optional: true, hint: "Part of the delivery key. Use a stable name, like capture-v1.",
    });
    controls += text(id + "delivery_fields", "Send only these fields", r.delivery_fields, "id=record.id,amount=record.data.cents", {
      max: 4096, full: true, optional: true,
      hint: "List output=input.path pairs. A missing path stops delivery. Leave empty to send the full JSON object.",
    });
    controls += select(id + "delivery_policy", "If the reply is lost", r.delivery_policy || "review", [
      { id: "review", name: "Wait for review" },
      { id: "idempotent", name: "Retry with the same key" },
    ], auto ? "Only if this API deduplicates Idempotency-Key. The queue can stop earlier." :
      "Send once. Manual retries require replay access.");
    if (auto) controls += select(id + "delivery_attempts", "Maximum sends", String(r.delivery_attempts || 4),
      Array.from({ length: 16 }, (_, i) => String(i + 1)));
    controls += text(id + "delivery_timeout", "Request timeout", r.delivery_timeout, "5s", {
      optional: true, max: 16, hint: "Between 100ms and 5s.",
    });
    return controls + toggle(id + "delivery_lookup", "Check status before resending", !!r.delivery_lookup,
      "Only if the API implements the Hatch status GET contract. Unverified results block another send.");
  }
  function routeRow(type, r, i) {
    const id = type + "." + i + ".",
      handler = type === "routes",
      post = type === "inputs";
    const name = handler ? "Handler" : post ? "POST input" : "Collection";
    return `<section class="panel"><div class="row">${heading(name + " " + (i + 1), handler ? "route" : post ? "tab" : "box")}${btn("remove:" + type + ":" + i, icon("x") + "Remove", "link", `aria-label="Remove ${name} ${i + 1}"`)}</div>
 <div class="fields">
 ${text(id + "name", name + " name", r.name, handler ? "Dispatch" : post ? "SubmitParcel" : "Ticket", { max: 80 })}
 ${
   handler
     ? select(id + "type", "Format", r.type, catalog.formats) +
       (r.type === "proto"
         ? select(
             id + "proto_type",
             "Protobuf message",
             r.proto_type || "",
             [
               { id: "", name: "Struct · flexible JSON" },
               { id: "ParcelScan", name: "ParcelScan · shipping.v1" },
             ],
             r.proto_type === "ParcelScan"
               ? "Includes parcel.proto and the Go binding. Uses ProtoJSON."
               : "Accepts a JSON object with arbitrary fields.",
           )
         : "") +
       text(
         id + "consume",
         "Consume from",
         r.consume,
         "orders.web, orders.shop",
         { full: true },
       ) +
       text(
         id + "publish",
         "Publish to",
         r.publish,
         "stock.reserve, audit.orders",
         { full: true, optional: true, disabled: sendsHTTPS(r) },
       ) +
       (distributed(draft)
         ? text(id + "subscription", "Independent copy", r.subscription, "billing", {
             max: 63, full: true, optional: true,
             hint: "Leave empty for one consumer. For independent copies, give every handler on this topic a different subscription. Start with a lowercase letter, then use lowercase letters, digits, _ or -. The name pfsub is reserved.",
           })
         : "") +
       (distributed(draft) && r.type === "json"
         ? deliveryControls(id, r)
         : "")
     : text(
         id + "path",
         post ? "POST path" : "Collection path",
         r.path,
         post ? "/parcels" : "/tickets",
       ) +
       (r.fields
         ? fieldSummary(r.fields, esc, true)
         : text(
             id + "properties",
             "Fields",
             r.properties,
             "sku:string:required,quantity:integer",
             {
               full: true,
               hint: "Separate fields with commas. Try units:int32:required:min=1 or title:string:nonblank:max=80.",
             },
           )) +
       text(
         id + "publish",
         post ? "Publish to" : "Change topic",
         r.publish,
         post ? "orders.web" : "tickets.changed",
         { full: true, optional: !post },
       )
 }
 </div>
 ${handler ? `<div class="route-diagram" id="diagram-${i}">${diagram(r)}</div>` : ""}</section>`;
  }
  // Keep the guided POST + handler path compact. A full HTTP operation can
  // also refer to schemas shared by several endpoints and carry OpenAPI text.
  function schemaChoices() {
    const names = [
      ...draft.schemas.map((s) => s.name),
      ...draft.resources.flatMap((r) =>
        r.name ? [r.name, r.name + "Input"] : [],
      ),
      ...draft.inputs.map((r) => r.name && r.name + "Request"),
    ].filter(Boolean);
    return Array.from(
      new Set(names),
      (name) => `<option value="${esc(name)}"></option>`,
    ).join("");
  }
  function schemaRow(s, i) {
    const id = "schemas." + i + ".";
    return `<section class="panel">
     <div class="row">${heading("Shared schema " + (i + 1), "blocks")}${btn("remove:schemas:" + i, icon("x") + "Remove", "link", `aria-label="Remove schema ${i + 1}"`)}</div>
     <div class="fields">
     ${text(id + "name", "Schema name", s.name, "Shipment", { max: 100 })}
     ${select(
       id + "type",
       "Schema group",
       s.type || "types",
       catalog.schema_types.map((v) => ({ id: v, name: pretty(v) })),
     )}
     ${s.fields ? fieldSummary(s.fields, esc, true) : text(id + "properties", "Fields", s.properties, "sku:string:required,quantity:integer", { full: true, optional: true, area: true, hint: "Choose string, integer, int32, uint32, number, boolean, array of strings (array) or object. Add :required for presence and :nonblank to reject blank text. Use :min=1 or :max=80 for value or size." })}
     </div></section>`;
  }
  function endpointRow(e, i) {
    if (e.contract) return `<section class="panel">
       <div class="row">${heading("Imported operation " + (i + 1), "tab")}${btn("remove:endpoints:" + i, icon("x") + "Remove", "link", `aria-label="Remove HTTP endpoint ${i + 1}"`)}</div>
       ${contractList([e])}
       <p class="hint">Preserved from OpenAPI. Edit its contract in hatch.yaml and reopen the recipe to change these rules.</p>
     </section>`;
    const id = "endpoints." + i + ".";
    const ref = { optional: true, schemas: true, max: 100 };
    const method = (e.method || "get").toLowerCase();
    const needs = !!(e.request || e.publish);
    const meta = e.tag || e.summary || e.description;
    return `<section class="panel">
       <div class="row">${heading("HTTP endpoint " + (i + 1), "tab")}${btn("remove:endpoints:" + i, icon("x") + "Remove", "link", `aria-label="Remove HTTP endpoint ${i + 1}"`)}</div>
       <div class="fields">
       ${text(id + "name", "Endpoint name", e.name, "TrackShipment", { max: 100 })}
       ${select(
         id + "method",
         "Method",
         method,
         catalog.methods.map((v) => ({ id: v, name: v.toUpperCase() })),
       )}
       ${text(id + "path", "Route path", e.path, "/shipments/{id}", { optional: true })}
       ${text(id + "operation_id", "Operation ID", e.operation_id, "Derived from method and name", { optional: true, max: 100 })}
       ${text(id + "request", "Request schema", e.request, "Shipment", ref)}
       ${text(id + "response", "Response schema", e.response, "ShipmentStatus", ref)}
       ${text(id + "publish", "Publish to", e.publish, "shipments.in", { full: true, optional: true, hint: "Publish the JSON request to one topic. Add a handler above to forward it to multiple destinations." })}
       <div class="full">${toggle(id + "request_body", "Require a JSON body", needs || e.request_body, "Required for a request schema or event. GET cannot accept a body.", needs || (method === "get" && !e.request_body))}</div>
       </div>
       <details ${meta ? "open" : ""}><summary>OpenAPI descriptions</summary>
       <div class="fields">
         ${text(id + "tag", "Tag", e.tag, "Application", { optional: true })}
         ${text(id + "summary", "Summary", e.summary, "Track a shipment", { optional: true })}
         ${text(id + "description", "Description", e.description, "Explain the operation and its side effects.", { optional: true, area: true, full: true })}
       </div></details>
     </section>`;
  }
  function customHTTP(d) {
    if (!d.features.api) return "";
    const count = d.schemas.length + d.endpoints.length;
    return `<details id="customHTTP" ${count || $("customHTTP")?.open ? "open" : ""}>
     <summary>Shared schemas and HTTP endpoints${count ? " · " + count : ""}</summary>
     <p class="sub">Define a schema once and reuse it across routes. Endpoints validate JSON and can publish messages. They echo matching inputs or return an example until you add business logic.</p>
     <datalist id="schemaChoices">${schemaChoices()}</datalist>
     ${d.schemas.map(schemaRow).join("")}
     ${d.endpoints.some(e => e.contract) ? contractNotice(d.endpoints.filter(e => e.contract), distributed(d)) : ""}
     ${d.endpoints.map(endpointRow).join("")}
     <div class="adds">${btn("add:schemas", icon("plus") + "Schema")}${btn("add:endpoints", icon("plus") + "HTTP endpoint")}</div>
    </details>`;
  }
  function updateEndpoint(path) {
    if (path.endsWith(".name") && $("schemaChoices"))
      $("schemaChoices").innerHTML = schemaChoices();
    const [group, num] = path.split(".");
    if (group !== "endpoints") return;
    const e = draft.endpoints[num],
      needs = !!(e.request || e.publish);
    const input = $("endpoints-" + num + "-request_body");
    input.disabled =
      needs || ((e.method || "get").toLowerCase() === "get" && !e.request_body);
    input.checked = needs || !!e.request_body;
  }
  const routeGroups = {
    inputs: "POST input",
    resources: "Collection",
    routes: "Handler",
    schemas: "Schema",
    endpoints: "HTTP endpoint",
  };
  function findRoute() {
    const rows = Object.entries(routeGroups).flatMap(([group, label]) =>
      draft[group].map((item, index) => {
        const path = [item.method?.toUpperCase(), item.path]
          .filter(Boolean)
          .join(" ");
        const route = [path || item.consume, item.publish]
          .filter(Boolean)
          .join(" → ");
        const meta = [route, item.operation_id || item.proto_type || item.type]
          .filter(Boolean)
          .join(" · ");
        return {
          target: group + "-" + index + "-name",
          search: [label, ...Object.values(item)].join(" ").toLowerCase(),
          label,
          title: item.name || "Untitled " + (index + 1),
          meta,
        };
      }),
    );
    dialog(
      "Find a route",
      `<div id="finder">
        <label><span class="label">Search this draft <span id="matches" role="status"></span></span>
        <input id="find" type="search" autocomplete="off" spellcheck="false" placeholder="Topic, path, schema or handler"></label>
        <div id="results"></div>
        <p id="noRows" class="hint" hidden>No matches. Try a topic or a field name.</p>
        <span class="hint">Use the arrow keys to navigate, then press Enter to edit.</span></div>`,
    );
    const modal = $("dialog"),
      input = $("find"),
      results = $("results");
    function showResults() {
      const words = input.value.toLowerCase().trim().split(/\s+/);
      const shown = rows.filter((row) =>
        words.every((w) => row.search.includes(w)),
      );
      $("matches").textContent = shown.length + " of " + rows.length;
      $("noRows").hidden = !!shown.length;
      results.innerHTML = shown
        .map(
          (row) =>
            `<button type="button" data-jump="${row.target}"><span>${esc(row.label)}</span><b>${esc(row.title)}</b>
        ${row.meta ? `<small>${esc(row.meta)}</small>` : ""}</button>`,
        )
        .join("");
      results.scrollTop = 0;
    }
    input.oninput = showResults;
    results.onclick = (e) => {
      const button = e.target.closest("[data-jump]");
      if (!button) return;
      const field = $(button.dataset.jump);
      modal.close();
      const details = field.closest("details");
      if (details) details.open = true;
      field.focus({ preventScroll: true });
      field.scrollIntoView({ block: "center" });
    };
    $("finder").onkeydown = (e) => {
      if (e.isComposing || e.ctrlKey || e.altKey || e.metaKey) return;
      const list = [input, ...results.children];
      const current = list.indexOf(e.target);
      if (e.key === "Enter" && !current) {
        e.preventDefault();
        list[1]?.click();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        list[
          (current + (e.key === "ArrowDown" ? 1 : -1) + list.length) %
            list.length
        ].focus();
      } else if (e.key === "Escape") {
        e.preventDefault();
        modal.close();
      }
    };
    showResults();
    input.focus();
  }
  $("findRoute").onclick = findRoute;
  function routes() {
    const d = draft,
      active =
        d.inputs.length +
          d.routes.length +
          d.resources.length +
          d.schemas.length +
          d.endpoints.length >
        0;
    const scenario = catalog.scenarios.find((x) => x.name === d.starter);
    const flow = scenario
      ? `POST /${scenario.collection}/{scope}/commands → ${d.starter}.commands`
      : d.starter === "catalog"
        ? "Edit the product collection and inventory handler below. Removed rows stay out of the generated service."
        : d.starter === "minimal" && active
          ? "Each input triggers a separate delivery. A handler can forward its result to every output topic."
          : catalog.starters.find((x) => x.name === d.starter).flow;
    const canDemo = d.features.api && !active;
    return `<section class="panel">${heading(starterName(), "stack")}<p class="sub">${esc(flow)}</p>
 ${
   canDemo
     ? `<div class="gridblock"><h3>Try a parcel dispatch flow</h3><p class="sub">Receive parcels from a shop or website. Forward each one to a stock handler and an audit handler. Both record processing in the service log.</p>
 <div class="route-diagram">${diagram({ name: "Dispatch", consume: "orders.web, orders.shop", publish: "stock.reserve, audit.orders" })}</div>
 ${btn("demo", icon("plus") + "Add parcel example")}</div>`
     : ""
 }
 ${!d.features.api ? '<p class="hint">Enable the HTTP API in Stack to add POST inputs or resource collections.</p>' : ""}
 </section>
 ${["inputs", "resources", "routes"].map((type) => d[type].map((r, i) => routeRow(type, r, i)).join("")).join("")}
 <div class="adds">${btn("add:routes", icon("plus") + "Handler")}${d.features.api ? btn("add:inputs", icon("plus") + "POST input") + btn("add:resources", icon("plus") + "Collection") : ""}</div>${customHTTP(d)}`;
  }
  const crashHint = (replay) => replay ? "0 keeps retrying. Set 3 to pause after three consecutive expired leases until an operator reviews and releases the message." : "Track interruptions and keep retrying. Enable replay to allow holds.";
  const settingNames = {
    log: "Log format",
    level: "Log level",
    "poison-queue": "Poison queue",
    retries: "Handler retries",
    "sql-max-deliver": "SQL deliveries",
    "max-interruptions": "Lost leases before holding a message",
    "retry-initial": "Initial delay",
    "retry-max": "Maximum delay",
    bind: "Server bind address",
    "metrics-bind": "Metrics bind address",
    "message-limit": "Event limit (bytes)",
    "body-limit": "Body limit (bytes)",
    interval: "Simulator interval",
    timeout: "Request timeout",
    cors: "Browser origins",
    db: "Database",
    kv: "Key-value",
    api: "API",
    "nats-ack-wait": "NATS ack wait",
    "kafka-offset": "Kafka initial offset",
  };
  const queueHint = (replay) =>
    replay
      ? "SQL replay keeps forwarding off so failed messages stay in the database."
      : "Clear to disable forwarding after retries.";
  function sqlAttempts(retry, total, poison) {
    if (
      !/^\+?\d+$/.test(retry) ||
      !/^\+?\d+$/.test(total) ||
      Number(retry) > 1000 ||
      Number(total) < 1 ||
      Number(total) > 16
    ) {
      return "Choose 1–16 SQL deliveries and 0–1000 handler retries.";
    }
    const calls = Number(retry) + 1,
      deliveries = Number(total);
    const perDelivery =
      calls === 1 ? "1 handler call" : calls + " handler calls";
    if (poison.trim())
      return (
        perDelivery +
        " per delivery if every attempt fails. Successful poison forwarding ends native retries."
      );
    return (
      deliveries +
      " SQL " +
      (deliveries === 1 ? "delivery" : "deliveries") +
      " × " +
      perDelivery +
      " = " +
      deliveries * calls +
      " " +
      (deliveries * calls === 1 ? "call" : "calls") +
      " before dead letters. A crash or manual replay can add work."
    );
  }
  function showAttempts() {
    const target = $("sql-attempts");
    if (!target) return;
    const prefix = mode === "edit" ? "local-settings-" : "runtime-settings-";
    target.textContent = sqlAttempts(
      $(prefix + "retries").value,
      $(prefix + "sql-max-deliver").value,
      $(prefix + "poison-queue").value,
    );
  }
  function deliveryCard(fields, edit) {
    if (!fields.some((f) => f.id === "sql-max-deliver")) return "";
    const data = edit ? local : draft.runtime;
    const get = (id) =>
      data.settings?.[id] ?? fields.find((f) => f.id === id)?.value ?? "";
    const replay =
      (edit ? catalog.local.operations : draft.runtime.operations) === "replay";
    return `<aside class="sql-attempts"><strong>If every failure is retryable</strong><span id="sql-attempts" aria-live="polite">${esc(sqlAttempts(get("retries"), get("sql-max-deliver"), replay ? "" : get("poison-queue")))}</span></aside>`;
  }
  function settingsFields() {
    const edit = mode === "edit";
    const all = edit ? catalog.local.fields : plan?.fields || [];
    if (!all.length) return '<p class="hint">Checking active settings…</p>';
    const set = (f) => {
      const label = settingNames[f.id] || pretty(f.id);
      const target = f.port ? "ports" : "settings";
      const path = (edit ? "local." : "runtime.") + target + "." + f.id;
      const override = (edit ? local : draft.runtime)[target]?.[f.id];
      if (f.choices) return select(path, label, override ?? f.value, f.choices);
      const replay =
        (edit ? catalog.local.operations : draft.runtime.operations) ===
        "replay";
      const locked = distributed(edit ? catalog.local : draft);
      const disabled = (f.id === "poison-queue" && (replay || locked)) || (f.id === "max-interruptions" && !replay);
      const hint =
        f.id === "cors"
          ? "Space-separated origins. Clear to turn off."
          : f.id === "poison-queue"
            ? locked ? "Shared deliveries stay in the native dead-letter queue." : queueHint(replay)
            : f.id === "max-interruptions"
              ? crashHint(replay)
            : f.id === "sql-max-deliver"
              ? "1–16 total deliveries, including the first."
              : f.id === "retries"
                ? "Extra handler attempts per delivery. Use 0 to disable."
                : f.key;
      return text(
        path,
        label,
        disabled ? "" : override ?? (f.port ? "" : f.value),
        disabled ? "Off" : f.value || "Off",
        // Let validation reject a six-digit paste instead of truncating it
        // to an unintended (and potentially valid) five-digit port.
        {
          hint,
          disabled,
          port: f.port,
          full: hasSQL && f.id === "poison-queue",
          max: f.port ? 32 : 2048,
        },
      );
    };
    const ports = all.filter((f) => f.port);
    const policy = [
      "retries",
      "sql-max-deliver",
      "max-interruptions",
      "retry-initial",
      "retry-max",
      "poison-queue",
    ];
    const hasSQL = all.some((f) => f.id === "sql-max-deliver");
    const retryFields = hasSQL
      ? policy.map((id) => all.find((f) => f.id === id)).filter(Boolean)
      : [];
    const others = all.filter((f) => !f.port && !retryFields.includes(f));
    const delivery = hasSQL
      ? `<section class="delivery-settings" aria-label="Delivery policy"><div class="fields">${retryFields.map(set).join("")}</div>${deliveryCard(all, edit)}</section>`
      : "";
    const auto = edit ? local.auto : draft.runtime.auto_ports;
    return `${
      ports.length
        ? `<section class="panel">${heading("Local ports", "settings")}
 <p class="sub">${edit ? "Port already in use? Stop this project, leave that field blank and choose Find available ports." : "Leave ports blank to use their defaults. Explicit ports stay fixed."}</p>
 <div class="fields">${ports.map(set).join("")}
 <div class="full">${toggle(edit ? "local.auto" : "runtime.auto_ports", "Find available ports", auto, edit ? "Busy ports move when you apply. Ports you enter stay fixed." : "Check for conflicts when saving. The final ports may differ from this preview.", edit && catalog.local.fresh && local.auto)}</div></div></section>`
        : ""
    }
 <details id="more-settings"><summary>Logging, retries & network</summary>
 ${delivery}<div class="fields">${others.map(set).join("")}</div></details>`;
  }
  function settings() {
    const d = draft;
    return `<section class="panel">
 ${heading("Access & secrets", "lock")}
 <div class="fields">
 ${d.features.api ? select("runtime.auth", "Application routes", d.runtime.auth || "none", ["bearer", "none"], distributed(d) ? "Replicas require bearer auth. Health checks and docs remain open." : "Health checks and docs remain open.", distributed(d)) : ""}
 ${d.features.dashboard ? select("runtime.operations", "Dashboard access", d.runtime.operations || "off", sql() ? ["off", "read", "replay"] : ["off", "read"], "Replay requires SQLite or PostgreSQL transport.") : ""}
 ${text("secrets", "Additional secret names", d.runtime.secrets.join(", "), "SESSION_KEY, WEBHOOK_SECRET", { full: true, optional: true, hint: "Names only. Hatch generates a different random value for each key when you create the service.", max: 4224 })}
 </div></section>
 <div id="active-settings">${settingsFields()}</div>
 <section class="panel">${toggle("offline", "Generate offline", d.offline, "Skip Go downloads now. Run go mod tidy before testing or sharing the project.")}</section>`;
  }
  function code(label, content, id) {
    commands.set(id, content);
    return `<div class="code"><div class="row"><h3>${esc(label)}</h3>${btn("copy:" + id, icon("copy") + "Copy", "link", `aria-label="Copy ${esc(label)}"`)}</div><pre tabindex="0"><code>${esc(content)}</code></pre></div>`;
  }
  function keyPanel(list) {
    return list?.length
      ? `<details><summary>${nItems(list.length, "private key")} in .env</summary><dl>${list.map((k) => `<div><dt><code>${esc(k.Key)}</code></dt><dd>${esc(k.Purpose)}</dd></div>`).join("")}</dl></details>`
      : "";
  }
  function review() {
    if (pending)
      return '<section class="panel">Rendering service files…</section>';
    if (!plan?.review)
      return '<p class="callout">Fix the issue below before saving. Your files are unchanged.</p>';
    return `<section class="panel"><div class="row">${heading(plan.name + "/", "folder")}<span class="pill">Ready</span></div>
 <p class="sub">A new folder in <code>${esc(catalog.folder)}/</code>. ${draft.offline ? "Dependency resolution is deferred." : "Hatch will use go mod tidy to resolve dependencies."} Creation won’t start containers or publish a repository.</p>
 <dl><div><dt>Starting point</dt><dd>${esc(starterName())}</dd></div><div><dt>Application API</dt><dd>${draft.features.api ? pretty(draft.runtime.auth || "none") : "Disabled"}</dd></div><div><dt>Flow access</dt><dd>${draft.features.dashboard ? pretty(draft.runtime.operations || "off") : "Disabled"}</dd></div></dl>
 ${plan.cgo ? '<p class="sub">Native SQLite builds require CGO and a C compiler.</p>' : ""}
 ${plan.dependencies?.length ? tags(plan.dependency_labels || plan.dependencies) : ""}
 </section>
 ${deploymentReview(draft)}
 ${sharing.inventory(plan)}
 ${keyPanel(plan.secrets)}
 <details><summary>${plan.files.length} planned files</summary><ul class="paths" tabindex="0" aria-label="Planned files">${plan.files.map((n) => `<li>${esc(n)}</li>`).join("")}</ul></details>
 <div class="panel">
 ${sharing.controls()}
 ${code("hatch.yaml", plan.recipe, "recipe")}</div>`;
  }
  function editView() {
    const c = catalog.local;
    return `<div class="row group-title"><h2>${esc(c.name)}</h2>${btn("reload", icon("refresh") + "Reload from disk", "link")}</div>
 ${c.fresh ? '<div class="callout">First setup will create .env from the checked-in example and generate fresh credentials.</div>' : ""}
 <details id="local-start"><summary>Run and test this service</summary>${runInstructions(c, false)}</details>
 <div id="active-settings">${settingsFields()}</div>
 <div id="changes" tabindex="-1" aria-live="polite" aria-atomic="true">${changes()}</div>
 ${keyPanel(c.secrets)}`;
  }
  function portChanges(final = false) {
    const changed = catalog.local.fields.filter(
      (f) => f.port && plan.changes?.includes(f.key),
    );
    if (!changed.length) {
      return !final && local.auto && !catalog.local.fresh
        ? '<p class="hint">No ports need to move. Any numbers you entered stay fixed.</p>'
        : "";
    }
    const rows = changed.map((f) => {
      const after = final
        ? plan.fields?.find((p) => p.port && p.id === f.id)?.value
        : local.ports[f.id];
      const label = settingNames[f.id] || pretty(f.id);
      const next = after || (final ? "See hatch config" : "Free port on save");
      return `<li><strong>${esc(label)}</strong><span>${esc(f.value)} <span aria-hidden="true">→</span><span class="sr-only"> to </span> <b>${esc(next)}</b></span></li>`;
    });
    return `<ul class="port-changes" aria-label="${final ? "Saved ports" : "Proposed ports"}">${rows.join("")}</ul>`;
  }
  function changes() {
    if (pending || plan?.issue || !plan) return "";
    return `<section class="panel">${heading("Changes to .env", "file")}
 <p class="sub">${plan.fresh ? "Create the private file and set these keys." : plan.changes?.length ? "Only these keys will change. Restart the service to apply them." : "No settings have changed."}
 ${plan.permissions ? "Restore private file permissions." : ""}</p>
 ${portChanges()}${tags(plan.changes)}</section>`;
  }

  let initialBuilder,
    guidedResult = false;
  const quick = onboarding({
    esc,
    icon,
    call,
    illustration,
    dialog,
    library: () => sharing.open(catalog.examples),
    openRecipe: () => sharing.open(),
    settings: () => edit(),
    advanced: (prepared, at) => {
      if (prepared) {
        draft = prepared;
        profile = "custom";
      }
      initialBuilder = JSON.stringify(draft);
      index = at;
      render(true);
      schedule(true);
    },
    created: (prepared, result) => {
      draft = prepared;
      profile = "custom";
      plan = result;
      guidedResult = true;
      saved = true;
      previous = undefined;
      index = 4;
      render(true);
    },
  });
  function returnToGuide() {
    if (initialBuilder === JSON.stringify(draft)) return start(false);
    dialog(
      "Return to guided setup?",
      `<p>You’ll return to the last choices you made in guided setup. Edits made in the full builder will be lost. Close this window to keep editing.</p>
     <button id="q-return" type="button" class="primary">Return to guided setup</button>`,
    );
    $("close").focus();
    $("q-return").onclick = () => {
      $("dialog").close();
      start(false);
    };
  }
  function rail() {
    const edit = mode === "edit",
      p = edit ? catalog.local : draft;
    const good = !!plan?.review || saved;
    if (!$("liveSummary"))
      $("rail").innerHTML =
        `<div class="preview"><div class="row"><span class="eyebrow">${icon("stack")} Service plan</span><span id="validity" class="pill" role="status"></span></div>
 ${illustration}<div id="liveSummary"></div></div><div class="meta" id="meta"></div>`;
    $("validity").className = "pill" + (good && !pending ? "" : " pending");
    $("validity").textContent = saved
      ? "Saved"
      : saving
        ? "Saving…"
        : pending
          ? "Checking…"
          : good
            ? "Ready"
            : "Check plan";
    const info = (a, b) => `<div><dt>${a}</dt><dd>${esc(b)}</dd></div>`;
    const title = edit
      ? "Local environment"
      : guidedResult && saved
        ? draft.resources.length
          ? "Record service"
          : draft.inputs.length
            ? "Webhook receiver"
            : "Message worker"
        : starterName();
    $("liveSummary").innerHTML =
      `<h2 class="preview-name">${esc(p.name || "Your service")}</h2><p class="preview-code">${esc(title)}</p><dl>
 ${distributed(p) ? info("Runs on", deploymentName(p)) : ""}
 ${info("Transport", pretty(p.transport))}${
   edit
     ? info("Live flow", pretty(p.operations)) +
       info("Runtime", nItems(p.fields.length, "setting"))
     : info(
         "Storage",
         catalog.databases.find((x) => x.id === (p.database || "memory"))?.name,
       ) +
       info(
         "Key-value",
         catalog.kv.find((x) => x.id === (p.kv || "none"))?.name,
       )
 }
 ${info("Private keys", String((edit ? p.secrets : plan?.secrets)?.length ?? (plan?.files ? 0 : "—")))}</dl>`;
    let meta = "";
    if (!edit && plan?.files && !pending) {
      meta += `<div class="summary"><span class="pinline">${icon("file")}${plan.files.length} files</span>${btn("viewRecipe", "View recipe " + icon("right"), "link")}</div>`;
    }
    const current = edit ? p : plan;
    const deps = current?.dependency_labels || current?.dependencies;
    if (deps?.length)
      meta += `<span class="eyebrow">Docker Compose</span>${tags(deps)}`;
    if (!edit && plan?.files && !deps?.length)
      meta += `<p>Runs with Go${plan.cgo ? " and a C compiler" : ""}. No containers required.</p>`;
    if (!saved)
      meta += `<p>${icon("lock")} ${edit ? "Only local settings can change. Secret values stay on disk." : "Nothing is written before review. Credentials are generated locally."}</p>`;
    $("meta").innerHTML = meta;
  }

  function localPages(p) {
    const from = p.links;
    if (!from)
      return '<p class="hint">Run <code>hatch config</code> after setup to find the local addresses.</p>';
    const card = (url, symbol, title, hint) =>
      url
        ? `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer"><span class="icon-tile">${icon(symbol)}</span><span><b>${title}</b><small>${hint}</small></span>${icon("right")}</a>`
        : "";
    const route = p.routes?.find(
      (r) =>
        p.first?.operation ? r.operation_id === p.first.operation : r.method.toUpperCase() === p.first?.method && r.path === p.first.path,
    );
    const explorer =
      from.explorer && route?.operation_id
        ? from.explorer + "#" + encodeURIComponent(route.operation_id)
        : from.explorer;
    const live = from.dashboard?.endsWith("#stream");
    const api = p.secrets?.some((k) => k.Key === "HATCH_API_TOKEN");
    return `<section class="service-links" aria-label="Local service links">
       <h3>Open once your service is running</h3>
       ${explorer ? `<p class="hint">Press <kbd>o</kbd> in the dev console to open the API explorer on its current port. Check for <b>${esc(p.name)}</b> before entering any key.</p>` : ""}
       ${card(explorer, "terminal", "API explorer", api ? "Use HATCH_API_TOKEN from .env in the Bearer token field." : "Open an operation and send a request.")}
       ${card(from.dashboard, "route", live ? "Live flow" : "Handler dashboard", live ? "Use PROTOFLOW_OPERATIONS_READ_TOKEN from .env to follow deliveries." : "View handler activity.")}
       ${card(from.events, "stack", "Event explorer", "Inspect published and consumed messages without a key.")}
       <p class="hint">These links use .env ports. Press <kbd>Tab</kbd> in the dev console for current addresses.</p>
    </section>`;
  }
  function runInstructions(p, fromParent) {
    const cd = fromParent ? "cd " + p.name + "\n" : "";
    const dep = !!p.dependencies?.length;
    const prep =
      cd +
      (fromParent && draft.offline
        ? "go mod tidy\n"
        : !fromParent && p.fresh
          ? "hatch setup\n"
          : "");
    const start = prep + "hatch dev" + (dep ? " --deps" : "");
    const prefix = fromParent ? "" : "local-";
    const tools =
      "Go 1.26+" +
      (p.cgo ? ", CGO and a C compiler" : "") +
      (dep ? " and Docker Compose" : "");
    const parent = fromParent
      ? "Open a terminal in the folder where you launched Studio."
      : "Run these commands here in the project folder.";
    const hint = dep
      ? "Starts dependencies with Docker Compose. Press q in the console to stop the service, then run hatch down to stop the dependencies."
      : "Press q in the console to stop the service.";
    const pages =
      localPages(p) +
      (p.links || dep
        ? `
      <details class="port-help"><summary>Port already in use?</summary>
        <p>Stop this project’s console.${dep ? " Run <code>hatch down</code> in its folder to stop its containers." : ""} Leave other projects running.</p>
        <p>In the service folder, run <code>hatch setup --auto-ports</code> or open <code>hatch studio</code> and choose <strong>Find available ports</strong>. Review the changes, then restart with <code>hatch dev${dep ? " --deps" : ""}</code>.</p>
        <p>Run <code>hatch config</code> to find the updated addresses.</p>
      </details>`
        : "");
    const key = p.secrets?.some((k) => k.Key === "HATCH_API_TOKEN");
    const probe = p.request === "hatch request /readyz";
    const intro = `<p class="sub">${parent} You’ll need ${tools}.</p>`;
    const dev = `${code("1 · Start the service", start, prefix + "start")}<p class="hint">${hint}</p>`;
    if (!p.request && p.sample)
      return `${intro}${code("1 · Test the handler", prep + p.sample, prefix + "sample")}
      <p class="hint">This runs your Go handler in a separate process with an in-memory queue. No running service is needed. The dashboard of a running service won’t receive this test.</p>
      ${code("2 · Start the service", cd + "hatch dev" + (dep ? " --deps" : ""), prefix + "start")}<p class="hint">${hint}</p>${pages}`;
    if (p.request?.startsWith("hatch request ")) {
      const first = p.first;
      const flow = p.links?.dashboard?.endsWith("#stream") && first?.publishes;
      const meaning = first?.operation && !first.publishes ? "· local preview with synthetic data" : {
        201: "Created",
        202: "Accepted for processing",
        204: "Saved without a response body",
        200: "OK",
      }[first?.status];
      return `${intro}${dev}
      <div class="q-tip"><b>2 · Test in the same terminal</b>
      <p>Once you see <b>running</b>, press <kbd>t</kbd> to review a sample. Press <kbd>Enter</kbd> to send it once or <kbd>Esc</kbd> to cancel.${key ? " Hatch reads your local API key." : ""}</p>
      ${meaning ? `<p><code>${esc(first.method)} ${esc(first.path)}</code> · Expect <b>HTTP ${esc(first.status)} ${meaning}</b>.</p>` : ""}
      ${flow ? "<p>Press <kbd>f</kbd> on the response to follow the message. Check the results before sending it again.</p>" : ""}</div>
      <details class="q-extra"><summary>Use a second terminal instead</summary>
      <p>Run this once while your service is running. This sends a new request each time.</p>
      ${code(probe ? "Check readiness" : "Send a request", cd + p.request, prefix + "sample")}</details>
      ${pages}`;
    }
    const title =
      p.request === "hatch exercise"
        ? "Run the business scenario"
        : "Find your local addresses";
    return `${intro}${dev}
      ${code("2 · " + title, cd + (p.request || "hatch config"), prefix + "sample")}
      <p class="hint">Use a second terminal once the service starts.</p>
      ${pages}`;
  }
  function finish() {
    if (mode === "edit")
      return `<div class="success">${icon("check")} Saved to .env</div>
 <p>Restart this service to use your saved settings.</p>${portChanges(true)}${code("Verify configuration", "hatch validate --verbose\nhatch config", "check")}${tags(plan.changes)}
 <details><summary>Run and test this service</summary>${runInstructions({ ...catalog.local, links: plan.links, fresh: false }, false)}</details>`;
    return `<div class="success">${icon("check")} ${plan.files.length} files created in ${esc(draft.name)}/</div>
 ${deploymentReview(draft)}
 <div class="panel">${heading("Try it locally", "terminal")}${runInstructions(plan, true)}</div>
 <details><summary>Share with your team</summary>
 <p class="sub">In the service folder, export the checked contracts or preview a private GitHub repository. Replace OWNER with your GitHub account or organization. Publishing requires an explicit --publish.</p>
 ${code("Team handoff", "hatch bundle ../" + draft.name + ".zip\nhatch github OWNER/" + draft.name, "handoff")}</details>`;
  }
  function nav() {
    const edit = mode === "edit";
    const list = steps
      .map((s, i) =>
        btn(
          "step:" + i,
          `<span class="num">${i < index || saved ? icon("check") : String(i + 1).padStart(2, "0")}</span><span>${s}</span>`,
          "step" + (i < index || saved ? " done" : ""),
          saved
            ? "disabled"
            : i === index && !edit
              ? 'aria-current="step"'
              : "",
        ),
      )
      .join("");
    const workspace = catalog.local
      ? `<div class="steps">${btn("new", icon("plus") + "New project", "step", !edit ? 'aria-current="page"' : "")}${btn("local", icon("settings") + "Local settings", "step", edit ? 'aria-current="page"' : "")}</div>`
      : "";
    $("nav").innerHTML =
      `<span class="eyebrow">${catalog.local ? "Workspace" : "New project"}</span>${workspace}
 ${edit ? "" : `<div class="steps">${list}</div>${saved ? "" : btn("guided", icon("left") + "Guided setup", "link")}`}
 <div class="sidebar-foot"><b>${icon("folder")} ${esc(catalog.folder)}/</b>
 <p>${edit ? "Manage this machine’s .env." : "New projects are created in this folder."}</p>
 <p>${icon("terminal")} Ctrl+C closes Studio</p></div>`;
  }
  let actionMarkup;
  function actions() {
    const edit = mode === "edit";
    let html = "";
    if (saved)
      html = btn(
        edit ? "reload" : "again",
        icon("refresh") + (edit ? "Open settings" : "Build another service"),
      );
    else if (edit && plan?.recheck && !pending && !saving)
      html = btn(
        "recheck",
        icon("refresh") + "Review changes again",
        "primary",
      );
    else if (edit || index === 4) {
      const blocked =
        pending ||
        saving ||
        !plan?.review ||
        (edit && !plan.changes?.length && !plan.permissions && !plan.fresh);
      html =
        (edit ? "" : btn("prev", icon("left") + "Back")) +
        btn(
          "apply",
          saving
            ? "Saving…"
            : edit
              ? "Apply changes"
              : "Create service " + icon("right"),
          "primary",
          blocked ? "disabled" : "",
        );
    } else {
      html =
        (index > 0
          ? btn("prev", icon("left") + "Back")
          : "<p>Step 1 of 5</p>") +
        btn("next", "Continue " + icon("right"), "primary");
    }
    // A background preview must not replace the button a keyboard user just
    // tabbed to, even when the response arrives while they are navigating.
    if (actionMarkup !== html) {
      actionMarkup = html;
      $("actions").innerHTML = html;
    }
  }
  function render(move = false, focus = "") {
    quick.hide();
    $("main").classList.toggle(
      "quick-complete",
      guidedResult && saved && mode === "new",
    );
    const edit = mode === "edit";
    const title = saved
      ? edit
        ? "Settings saved"
        : plan.name + " is ready"
      : edit
        ? "Local settings"
        : titles[index];
    $("heading").textContent = title;
    $("openRecipe").hidden = edit || saved || index !== 0;
    $("findRoute").hidden =
      edit ||
      saved ||
      index !== 2 ||
      !Object.keys(routeGroups).some((k) => draft[k].length);
    document.title = title + " · Hatch Studio";
    const intro = edit
      ? "Update this checkout’s .env without changing its shared recipe. Shell overrides still take priority."
      : intros[index];
    $("form").innerHTML = saved
      ? finish()
      : `<p class="intro">${intro}</p>` +
        (edit
          ? editView()
          : [service, stack, routes, settings, review][index]());
    if (!edit && !saved && index === 1) explain(draft, "d");
    nav();
    rail();
    note(plan?.issue);
    actions();
    if (move) {
      $("heading").focus({ preventScroll: true });
      window.scrollTo(0, 0);
    }
    if (focus) $(focus)?.focus({ preventScroll: true });
  }

  const body = () =>
    mode === "edit"
      ? {
          setup: {
            revision: catalog.local.revision,
            auto: local.auto,
            ports: Object.entries(local.ports).map(([k, v]) => k + "=" + v),
            settings: Object.entries(local.settings).map(
              ([k, v]) => k + "=" + v,
            ),
          },
        }
      : { create: activeDraft() };
  function activeDraft() {
    if (draft.runtime.operations !== "replay") return draft;
    // Suppress forwarding while native SQL replay owns dead letters, without
    // losing the developer's queue name when they switch dashboard modes.
    const settings = { ...draft.runtime.settings };
    if (settings["poison-queue"]) delete settings["poison-queue"];
    return { ...draft, runtime: { ...draft.runtime, settings } };
  }
  function schedule(now = false) {
    clearTimeout(delayID);
    const revision = ++serial;
    pending = true;
    // A different profile or stack changes the set of fields. Do not mount
    // stale ports if someone jumps to Settings before preview returns.
    plan = mode === "new" && index === 3 ? { fields: plan?.fields } : null;
    actions();
    rail();
    note("");
    if (mode === "edit") $("changes").innerHTML = "";
    const go = async () => {
      let result;
      try {
        result = await call("preview", body());
      } catch (ex) {
        result = { issue: ex.message };
      }
      if (revision !== serial) return;
      plan = result;
      pending = false;
      if (mode === "new" && index === 4) {
        render();
        return;
      }
      if (
        mode === "new" &&
        index === 3 &&
        $("active-settings") &&
        !$("active-settings").querySelector("input")
      )
        $("active-settings").innerHTML = settingsFields();
      if (mode === "edit") $("changes").innerHTML = changes();
      actions();
      rail();
      note(plan.issue);
    };
    if (now) return go();
    else delayID = setTimeout(go, 190);
  }
  async function apply() {
    if (pending || saving || saved || !plan?.review) return;
    if (mode === "new" && index !== 4) return;
    saving = true;
    note("");
    actions();
    rail();
    $("main").inert = true;
    try {
      const result = await call("apply", { ...body(), review: plan.review });
      if (!result.saved)
        throw Error(result.issue || "Review your plan before continuing.");
      saved = true;
      previous = undefined;
      plan = result;
    } catch (ex) {
      plan.issue = ex.message;
      plan.review = null;
      plan.recheck = mode === "edit" && ex.status === 409;
      note(ex.message);
    } finally {
      saving = false;
      $("main").inert = false;
      render(saved);
    }
  }
  function edit() {
    $("notice").hidden = true;
    mode = "edit";
    previous = undefined;
    index = 0;
    plan = null;
    saved = false;
    local = { settings: {}, ports: {}, auto: !!catalog.local.auto };
    render(true);
    schedule(true);
  }
  function start(reset = true) {
    clearTimeout(delayID);
    serial++;
    pending = false;
    mode = "new";
    saved = false;
    previous = plan = initialBuilder = actionMarkup = undefined;
    tab = "templates";
    index = 0;
    setDraft("minimal", "starter", false);
    draft.name = "my-service";
    draft.runtime.auto_ports = true;
    commands.clear();
    $("notice").hidden = true;
    guidedResult = false;
    $("main").classList.remove("quick-complete");
    quick.start(catalog, reset);
  }
  function jump(step) {
    if (mode !== "new" || saved || saving || step < 0 || step > 4) return;
    index = step;
    render(true);
    if (pending || !plan?.review) schedule(true);
  }
  function mutate(path, value) {
    const keys = path.split("."),
      last = keys.pop();
    if (path === "secrets") {
      draft.runtime.secrets = parts(value);
      return;
    }
    if (keys[0] === "tools") {
      draft.tools = draft.tools.filter((x) => x !== last);
      if (value) draft.tools.push(last);
      return;
    }
    let target = draft;
    if (keys[0] === "local") {
      keys.shift();
      target = local;
    }
    for (const k of keys) target = target[k];
    if (keys[0] === "routes" && last === "delivery_mode") {
      clearRecipient(target);
      target.deliver_http = true;
      // An unfinished named recipient must fail validation, never silently
      // switch to the shared endpoint and its broader retry policy.
      if (value === "named") startRecipient(target);
      return;
    }
    if (keys[0] === "routes" && last === "deliver_http" && value) startRecipient(target);
    if (keys[0] === "routes" && last === "delivery_attempts") value = Number(value);
    if (keys.at(-1) === "ports") {
      if (value === "") delete target[last];
      else
        target[last] =
          mode === "edit" ? value : /^\d{1,5}$/.test(value) ? Number(value) : 0;
    } else target[last] = value;
  }
  function reconcile(path) {
    const d = draft,
      f = d.features,
      r = d.runtime;
    let tools = d.tools;
    if (!["mysql", "mariadb", "postgres"].includes(d.database))
      tools = tools.filter((x) => x !== "adminer");
    if (!["redis", "valkey"].includes(d.kv))
      tools = tools.filter((x) => x !== "redis-commander");
    if (tools.includes("grafana") && !tools.includes("prometheus"))
      tools.push("prometheus");
    if (tools.includes("prometheus")) f.metrics = true;
    if (tools.includes("jaeger")) f.otel = true;
    d.tools = tools;
    if (distributed(d)) {
      if (d.target === "kubernetes" && apiOnly(d)) d.scaling = "fixed";
      f.metrics = true;
      f.probes = !!f.api;
      r.auth = f.api ? "bearer" : "none";
      delete r.settings["poison-queue"];
    }
    if (!f.api) {
      f.probes = false;
      f.kv_api = false;
      if (r.auth) r.auth = "none";
    }
    if (!d.kv || d.kv === "none") f.kv_api = false;
    if (!f.dashboard && r.operations) r.operations = "off";
    if (!sql() && r.operations === "replay") r.operations = "read";
    const limit = $("runtime-settings-max-interruptions");
    if (r.operations !== "replay" || !distributed(d)) delete r.settings["max-interruptions"];
    if (path === "runtime.operations" && limit) {
      limit.disabled = r.operations !== "replay";
      limit.value = limit.disabled ? "" : r.settings["max-interruptions"] || "0";
      limit.placeholder = limit.disabled ? "Off" : "0";
      limit.closest("label").querySelector(".hint").textContent = crashHint(!limit.disabled);
    }
    const queue = $("runtime-settings-poison-queue");
    if (path === "runtime.operations" && queue) {
      const replay = r.operations === "replay" || distributed(d);
      queue.disabled = replay;
      queue.placeholder = replay ? "Off" : "messages-poison";
      queue.value = replay
        ? ""
        : r.settings["poison-queue"] ?? queue.placeholder;
      queue.closest("label").querySelector(".hint").textContent =
        queueHint(replay);
    }
    if (
      path === "transport" ||
      path === "database" ||
      path === "kv" ||
      path.startsWith("tools.") ||
      path.startsWith("features.")
    ) {
      // Do not carry overrides for a removed dependency into a later plan.
      const allowed = new Set([
        "dashboard",
        "api",
        "metrics",
        "broker",
        "db",
        "kv",
      ]);
      if (!f.api) allowed.delete("api");
      if (!f.metrics) allowed.delete("metrics");
      if (!f.dashboard) allowed.delete("dashboard");
      if (distributed(d) || ["io", "channel", "sqlite"].includes(d.transport))
        allowed.delete("broker");
      if (!d.database || ["memory", "sqlite"].includes(d.database))
        allowed.delete("db");
      if (!d.kv || ["memory", "bbolt", "none"].includes(d.kv))
        allowed.delete("kv");
      for (const id of d.tools) {
        allowed.add(id);
        if (id === "s3") allowed.add("s3-api");
        if (id === "mailpit") allowed.add("smtp");
        if (id === "jaeger") allowed.add("otlp");
      }
      for (const id of Object.keys(r.ports))
        if (!allowed.has(id)) delete r.ports[id];
      for (const id of Object.keys(r.settings)) {
        if (
          (id.startsWith("nats-") &&
            (!d.transport.startsWith("nats") ||
              (id !== "nats-group" && d.transport === "nats"))) ||
          (id.startsWith("kafka-") && d.transport !== "kafka") ||
          (id === "sql-max-deliver" && !sql()) ||
          (id === "message-limit" && d.transport !== "http") ||
          (!f.api && ["cors", "body-limit", "timeout"].includes(id)) ||
          (id === "interval" && !f.simulator) ||
          (id === "bind" && !f.api && !f.dashboard) ||
          (id === "metrics-bind" && !f.metrics) ||
          (id === "log" && !f.otel && r.settings.log.startsWith("otel"))
        )
          delete r.settings[id];
      }
    }
  }
  $("form").addEventListener("input", (e) => {
    const el = e.target,
      path = el.dataset.path;
    if (!path || el.type === "checkbox" || el.tagName === "SELECT") return;
    mutate(path, el.value);
    if (path.includes(".settings.")) showAttempts();
    if (index === 2) updateEndpoint(path);
    if (path === "name")
      $("module").placeholder =
        defaultModule(catalog, el.value) || "Based on the service name";
    if (path.startsWith("routes.")) {
      const i = path.split(".")[1];
      const r = draft.routes[i], option = $("routes-" + i + "-deliver_http");
      if (option) option.disabled = !sendsHTTPS(r) && (!!r.publish || parts(r.consume).length > 1);
      $("diagram-" + i).innerHTML = diagram(r);
    }
    schedule();
  });
  $("form").addEventListener("change", (e) => {
    const el = e.target,
      path = el.dataset.path;
    if (mode === "new" && (el.name === "d-target" || el.id === "d-scaling")) {
      if (el.id === "d-scaling") draft.scaling = el.value;
      else changeTarget(el.value);
      render(false, el.id);
      schedule(true);
      return;
    }
    if (!path || !(el.type === "checkbox" || el.tagName === "SELECT")) return;
    mutate(path, el.type === "checkbox" ? el.checked : el.value);
    if (mode === "new") {
      if (index === 1 || path === "runtime.operations") reconcile(path);
      if (index === 2) updateEndpoint(path);
      if (path.startsWith("routes.") && /\.(type|proto_type|deliver_http|delivery_mode|delivery_policy)$/.test(path)) {
        const route = draft.routes[path.split(".")[1]];
        if (route.type !== "proto") delete route.proto_type;
        if (route.type !== "json" || (path.endsWith(".deliver_http") && !el.checked)) {
          delete route.deliver_http;
          clearRecipient(route);
        }
        if (route.delivery_policy === "review") delete route.delivery_attempts;
        render(false, el.id);
      } else if (index === 1) render(false, el.id);
    }
    showAttempts();
    schedule(true);
  });
  const demo = () => {
    draft.inputs = ["web", "shop"].map((source) => ({
      name: "Submit" + pretty(source),
      path: "/parcels/" + source,
      properties: "sku:string:required,quantity:integer:required",
      publish: "orders." + source,
    }));
    draft.routes = [
      {
        name: "Dispatch",
        type: "json",
        consume: "orders.web, orders.shop",
        publish: "stock.reserve, audit.orders",
      },
      { name: "Stock", type: "json", consume: "stock.reserve", publish: "" },
      { name: "AuditLog", type: "json", consume: "audit.orders", publish: "" },
    ];
  };
  function recipe() {
    if (!plan?.recipe) return;
    dialog(
      "Service recipe",
      (saved || !plan.review ? "" : sharing.controls()) +
        code("hatch.yaml", plan.recipe, "recipe"),
    );
  }
  async function reload() {
    const editing = mode === "edit" && !saved;
    if (editing) {
      clearTimeout(delayID);
      serial++;
      pending = true;
      actions();
      rail();
    }
    const revision = serial;
    try {
      const current = await call("catalog");
      if (revision !== serial || saving) return;
      if (!current.local)
        throw Error(current.local_error || "No service was found.");
      catalog = current;
      edit();
    } catch (ex) {
      if (revision !== serial || saving) return;
      if (editing) {
        plan = { issue: ex.message };
        pending = false;
        $("changes").innerHTML = "";
        actions();
        rail();
      }
      note(ex.message);
      toast(ex.message);
    }
  }
  document.addEventListener("click", async (ev) => {
    const b = ev.target.closest("button[data-action]");
    if (!b || b.disabled || saving) return;
    const [act, id, num] = b.dataset.action.split(":");
    if (act === "recheck" && mode === "edit" && plan?.recheck) {
      await schedule(true);
      if (!pending && plan?.review) $("changes")?.focus();
      return;
    }
    if (act === "guided") return returnToGuide();
    if (act === "next") {
      // Flush a debounced edit before deciding whether to advance. A later
      // edit or explicit step change takes precedence over this click.
      if (pending) {
        const check = schedule(true);
        const revision = serial;
        await check;
        if (revision !== serial) return;
      }
      const invalid = $("form").querySelector('[aria-invalid="true"]');
      if (invalid) {
        invalid.focus();
        invalid.closest("label").scrollIntoView({ block: "center" });
        return;
      }
      return jump(index + 1);
    }
    if (act === "prev") return jump(index - 1);
    if (act === "step") return jump(Number(id));
    if (act === "new" && mode === "new" && !saved) return jump(0);
    if (act === "local" && mode === "edit" && !saved) return;
    if (act === "again" || act === "new") return start();
    if (act === "local" || act === "reload") return reload();
    if (act === "library") return sharing.open(catalog.examples);
    if (act === "apply") return apply();
    if (act === "undo" && previous) {
      if (previous.guided) return start(false);
      ({ draft, profile, tab } = previous);
      previous = undefined;
      resetImported();
      return;
    }
    if (act === "download" && plan?.recipe) return sharing.yaml(plan.recipe);
    if (act === "compare" && plan?.review && !pending && mode === "new")
      return compare({ ...body(), review: plan.review });
    if (act === "bundle" && plan?.review && !pending)
      return sharing.zip(b, { ...body(), review: plan.review });
    if (act === "copy") {
      try {
        await navigator.clipboard.writeText(commands.get(id));
        b.textContent = "Copied";
        setTimeout(() => {
          b.innerHTML = icon("copy") + "Copy";
        }, 1800);
      } catch {
        const found = b.closest(".code")?.querySelector("code");
        if (found) {
          const r = new Range();
          r.selectNodeContents(found);
          getSelection().removeAllRanges();
          getSelection().addRange(r);
          b.textContent = "Select & copy";
        }
      }
      return;
    }
    if (act === "viewRecipe") {
      if (!pending) recipe();
      return;
    }
    if (act === "tab") {
      tab = id;
      render();
      document.querySelector('[data-action="tab:' + id + '"]')?.focus();
      return;
    }
    if (act === "starter" && draft.starter !== id) {
      const target = draft.target;
      const scaling = draft.scaling;
      setDraft(
        id,
        profile === "custom" || (profile === "starter" && tab === "cases")
          ? "local"
          : profile,
      );
      if (target && target !== "local" && id !== "pipeline") {
        changeTarget(target);
        if (target === "kubernetes" && !apiOnly(draft)) draft.scaling = scaling || "fixed";
      }
    }
    if (act === "profile" && profile !== id) setDraft(draft.starter, id);
    if (act === "demo") demo();
    if (act === "add") {
      const defaults = {
        routes: { name: "", type: "json", consume: "", publish: "" },
        schemas: { name: "", type: "types", properties: "" },
        endpoints: { name: "", method: "get", path: "", operation_id: "" },
      };
      draft[id].push(
        defaults[id] ?? { name: "", path: "", properties: "", publish: "" },
      );
    }
    if (act === "remove") {
      draft[id].splice(Number(num), 1);
      if (id === "routes" && draft.target === "kubernetes" && apiOnly(draft)) draft.scaling = "fixed";
    }
    render();
    schedule(true);
    if (act === "add") $(id + "-" + (draft[id].length - 1) + "-name").focus();
    else if (act === "remove") {
      const row = Math.min(Number(num), draft[id].length - 1);
      const target =
        row >= 0
          ? $(id + "-" + row + "-name")
          : document.querySelector('[data-action="add:' + id + '"]');
      target?.focus();
    } else if (act === "demo") $("inputs-0-name").focus();
    else if (act === "starter" || act === "profile")
      document
        .querySelector('[data-action="' + act + ":" + id + '"]')
        ?.focus({ preventScroll: true });
  });
  document.addEventListener("keydown", (ev) => {
    if ($("dialog").open || saving || !catalog) return;
    if (!quick.active && ev.altKey && !ev.ctrlKey && /^[1-5]$/.test(ev.key)) {
      ev.preventDefault();
      jump(Number(ev.key) - 1);
    }
    if (
      ev.target.matches("input,textarea,select") ||
      ev.ctrlKey ||
      ev.metaKey ||
      ev.altKey
    )
      return;
    if (ev.key === "?") guide();
    if (!quick.active && ev.key === "/" && !$("findRoute").hidden) {
      ev.preventDefault();
      findRoute();
    }
  });
  async function open() {
    try {
      if (!/^[a-zA-Z0-9_-]{32,100}$/.test(key))
        throw Error(
          "Open the full private link printed by hatch studio. Refreshing this page clears the session.",
        );
      catalog = await call("catalog");
      if (catalog.no_motion) still(true);
      if (catalog.local) {
        setDraft("minimal", "starter", false);
        edit();
      } else {
        start();
        if (catalog.local_error) toast(catalog.local_error);
      }
    } catch (ex) {
      session(false);
      $("heading").textContent = "Open your private session";
      note(ex.message);
      $("form").innerHTML =
        '<p class="intro">Run <code>hatch studio</code> in a terminal and use the new link. No files have been changed.</p>';
    }
  }
  open();
})();

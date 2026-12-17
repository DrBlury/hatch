// The guided builder and Studio share the same decisions. The Go renderer
// validates them again on preview, export and creation.
const targets = {
  local: ["This computer", "A first run"],
  shared: ["Shared server", "Several processes"],
  kubernetes: ["Kubernetes", "Replaceable pods"],
};
const traffic = {
  fixed: ["Steady or unsure", "Start with three workers. No autoscaler to install."],
  queue: ["Bursts of work · KEDA", "KEDA adds workers as the queue grows and keeps one warm. Install the operator and supply a read-only database login."],
  idle: ["Long quiet periods · KEDA", "KEDA can stop all workers. The next message waits for polling and a pod to start. Install the operator and supply a read-only database login."],
};
const external = (d) => d.routes?.some((h) => h.deliver_http || h.recipient);
const subscribed = (d) => d.routes?.some((h) => h.subscription);
export const apiOnly = (d) =>
  ["minimal", "catalog"].includes(d.starter) && !d.routes?.length && !d.features?.examples && !d.features?.workflows && !(distributed(d) && d.workflows);

export const distributed = (d) => d.target === "shared" || d.target === "kubernetes";
export const deploymentName = (d) => targets[d.target || "local"]?.[0] || "Local";
export const capacity = (d) => traffic[d.scaling || "fixed"]?.[1] || "";

// Match the unmodified chart. Keep operator overrides and provider costs
// separate from this estimate. The guided state gets its API from the goal.
function poolEstimate(d) {
  const api = (d.kind ? d.kind !== "worker" || d.bridge : d.features?.api) ? 2 : 0;
  const mode = d.scaling || "fixed";
  const maximum = apiOnly(d) ? 0 : mode === "fixed" ? 3 : 8;
  if (!api && !maximum) return [];
  const workers = maximum === 8 ? (mode === "idle" ? "0–8" : "1–8") : maximum;
  const connections = 8 * (api + maximum);
  const surge = 8 * (Number(!!api) + Number(!!maximum));
  return [`${api} API pods · ${workers} workers · up to ${connections} connections`, `Each pod can open 3 application and 5 queue connections. Reserve ${surge} more for a rolling update, plus room for terminating pods, the scaler and administration. Adjust the pools or replica cap to fit your database.`, { api, maximum, mode, surge }];
}

// The capacity check is private page state. Never add form scratch values
// to the recipe, generated source, network preview or credential file.
const budgets = new WeakMap();

function sizeFor(limit, { api, maximum, mode, surge }) {
  // Mirror Project.SizeConnections, including the minimum KEDA cap.
  const base = api + surge / 8;
  const minPods = base + Math.min(maximum, 2);
  if (limit < minPods * 5)
    return [`Allow at least ${minPods * 5} connections for two replica slots per deployment and room for rollout. Request more capacity or review availability with your operator.`];
  const shrink = limit < minPods * 8;
  const perPod = shrink ? 5 : 8;
  const workers = Math.min(maximum, Math.floor(limit / perPod) - base);
  const required = (base + workers) * perPod;
  const values = [];
  if (shrink) values.push("connections.application=2", "connections.queue=3");
  if (workers < maximum)
    values.push((mode === "fixed" ? "worker.replicas=" : "worker.scaling.maxReplicas=") + workers);
  if (!values.length)
    return [`The default pools and replica limits fit. Allow ${required} connections including surge.`];
  return [
    `This plan needs ${required} connections including surge. Review this Helm override. ` +
    (shrink ? "Smaller pools allow one queue transaction per pod at a time. " : "") +
    (workers < maximum ? "Fewer workers can increase queue wait time." : ""),
    "--set " + values.join(","),
  ];
}

function checkBudget(d, get, plan) {
  const input = get("budget");
  const hint = get("budget-result");
  const code = get("budget-flag");
  if (!input || !plan) return;
  if (budgets.has(d)) input.value = budgets.get(d);
  input.placeholder = "e.g. " + (8 * (plan.api + plan.maximum) + plan.surge);
  const update = () => {
    const raw = input.value.trim();
    const valid = /^[1-9][0-9]*$/.test(raw) && Number(raw) <= 2147483647;
    const [message, option] = !raw ? [""] : valid ? sizeFor(Number(raw), plan)
      : ["Use a positive whole number of connections, for example 64."];
    hint.textContent = message;
    code.textContent = option || "";
    code.hidden = !option;
    if (raw && !valid) input.setAttribute("aria-invalid", "true");
    else input.removeAttribute("aria-invalid");
  };
  input.oninput = (e) => {
    e.stopPropagation();
    budgets.set(d, input.value);
    update();
  };
  input.onkeydown = (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      e.stopPropagation();
      update();
    }
  };
  update();
}

export function deployControls(d, prefix, quick = false) {
  const local = !distributed(d);
  return `<section class="panel q-deploy" id="${prefix}-deploy">
    <fieldset><legend>Where will the service run?</legend>
      <div class="q-targets">${Object.entries(targets).map(([id, [label, line]]) =>
        `<label><input id="${prefix}-target-${id}" type="radio" ${id === "local" && (external(d) || subscribed(d)) ? "disabled" : ""} name="${prefix}-target" value="${id}" ${(d.target || "local") === id ? "checked" : ""} aria-describedby="${prefix}-target-hint"><span>${label}<small>${line}</small></span></label>`).join("")}</div>
    </fieldset>
    <p class="hint" id="${prefix}-target-hint" aria-live="polite"></p>
    <div id="${prefix}-traffic" ${d.target === "kubernetes" ? "" : "hidden"}>
      <label for="${prefix}-scaling" class="label">How often does work arrive?</label>
      <select id="${prefix}-scaling" aria-describedby="${prefix}-scale-hint">
      ${Object.entries(traffic).map(([id, [label]]) =>
        `<option value="${id}" ${(d.scaling || "fixed") === id ? "selected" : ""}>${label}</option>`).join("")}</select>
      <p class="hint" role="status" id="${prefix}-scale-hint"></p>
    </div>
    <details class="q-pool" id="${prefix}-pool" hidden>
      <summary>Database capacity <span id="${prefix}-pool-size"></span></summary>
      <p class="hint" id="${prefix}-pool-note"></p>
      <div class="q-sizing">
        <label for="${prefix}-budget">How many connections can this service use?</label>
        <p id="${prefix}-budget-note">Optional. Count running and surge pods. Set aside connections for the other clients above first. This estimate won’t change your project.</p>
        <input id="${prefix}-budget" type="text" inputmode="numeric" autocomplete="off" maxlength="10" aria-describedby="${prefix}-budget-note ${prefix}-budget-result">
        <div role="status"><p id="${prefix}-budget-result"></p><code id="${prefix}-budget-flag" hidden></code></div>
      </div>
    </details>
    ${quick ? `<div id="${prefix}-recovery" ${local ? "hidden" : ""}>
      <label class="q-check"><input id="${prefix}-replay" type="checkbox" ${d.replay ? "checked" : ""} aria-describedby="${prefix}-replay-note">Let operators retry failed messages</label>
      <p class="hint" id="${prefix}-replay-note"></p>
      <details class="q-pool q-runtime" id="${prefix}-runtime" ${d.workflows || Number(d.interruptions) ? "open" : ""}>
        <summary>Timers and crash recovery <span id="${prefix}-runtime-note"></span></summary>
        <div class="q-sizing">
         <label for="${prefix}-interruptions">What if workers keep stopping on the same message?</label>
         <select id="${prefix}-interruptions" aria-describedby="${prefix}-loss-note">
          ${["0","3","5","10"].map(n => `<option value="${n}" ${d.interruptions === n ? "selected" : ""}>${n === "0" ? "Keep retrying and track interruptions" : "Hold after " + n + " consecutive losses"}</option>`).join("")}
         </select>
         <p id="${prefix}-loss-note" role="status"></p>
        </div>
        <label class="q-check"><input id="${prefix}-workflows" type="checkbox" ${d.workflows ? "checked" : ""} aria-describedby="${prefix}-clock-note">Wait for several replies or schedule future work</label>
        <p class="hint" id="${prefix}-clock-note" role="status"></p>
      </details>
    </div>` : ""}
  </section>`;
}

export function explain(d, prefix, quick = false) {
  const get = (suffix) => document.getElementById(prefix + "-" + suffix);
  if (!get("deploy")) return;
  const shared = distributed(d);
  get("target-hint").textContent = shared
    ? (d.target === "kubernetes" ?  "Includes a Helm chart. Bring a service image and external PostgreSQL. " : "") +
      "Use one PostgreSQL database for the queue and business changes. A replacement can resume work without the old disk. Docker Compose runs the database locally."
    : quick
      ? "No Docker needed. Queued work disappears on stop. Choose Shared server to recover unfinished work after a restart."
      : "Choose the stack below. In-memory queues lose pending work when the process stops.";
  if (subscribed(d)) get("target-hint").textContent += " Clear independent copies to switch to a local queue.";
  if (external(d)) get("target-hint").textContent += " Turn off HTTPS delivery on your handler to switch to a local queue.";
  if (apiOnly(d) && d.target === "kubernetes")
    get("target-hint").textContent += d.features.api ? " Only the API will run. A published message stays queued until a consumer handles it. Add a handler to enable worker scaling." : " Add a handler or an API before installing the chart.";
  get("traffic").hidden = d.target !== "kubernetes" || (apiOnly(d) && (!d.scaling || d.scaling === "fixed"));
  get("scale-hint").textContent = capacity(d);
  const [size, note, plan] = poolEstimate(d);
  get("pool").hidden = !size || d.target !== "kubernetes";
  get("pool-size").textContent = size || "";
  get("pool-note").textContent = note || "";
  if (d.target === "kubernetes") checkBudget(d, get, plan);
  if (quick) {
    get("recovery").hidden = !shared;
    const losses = d.replay ? Number(d.interruptions || 0) : 0;
    get("interruptions").disabled = !d.replay;
    if (!d.replay) get("interruptions").value = "0";
    get("runtime-note").textContent = (d.workflows ? "Timers on" : "Timers off") +
      (losses ? " · Hold after " + losses + " lost leases" : " · Observe interruptions");
    get("loss-note").textContent = !d.replay
      ? "Workers can resume after a crash. Allow operator retries above to make reviewed holds available."
      : losses
        ? "Pause this delivery after " + losses + " consecutive expired leases. Other messages can continue. Someone must review and release it in Protoflow."
        : "The default keeps trying. A transport outage can also cause a lost lease. Hold messages only if someone can review them.";
    get("clock-note").textContent = d.workflows
      ? "PostgreSQL saves replies and deadlines. Write the join or timer in a Go handler." +
        (d.target === "kubernetes" && d.scaling === "idle" ? " With zero workers, polling and startup can delay a timer." : "")
      : "Leave off for ordinary queues. Turn on for timeouts, scheduled reminders or work that waits for multiple results.";
    get("replay-note").textContent = d.replay
      ? "A separate replay key lets an operator requeue one reviewed failure. Fix the cause first."
      : "Read-only by default. After four failed deliveries the message stays in PostgreSQL for inspection.";
  }
}

function deliveryReview(d, kube) {
  if (!external(d)) return "";
  const routes = d.routes.filter((r) => r.recipient);
  const shared = d.routes.some((r) => r.deliver_http && !r.recipient);
  const names = [...new Set(routes.map((r) => r.recipient))];
  const recipients = names.filter((name) => /^[a-z][a-z0-9-]{0,31}$/.test(name)).join(", ");
  const lines = [];
  if (shared) lines.push("The shared endpoint receives the full JSON object. It must deduplicate Idempotency-Key.",
    kube ? "Use a separate <code>hatch-recipient</code> Secret." : "Set <code>HATCH_DELIVERY_URL</code> and <code>HATCH_DELIVERY_TOKEN</code> on the worker.");
  if (routes.length) {
    lines.push("Named recipients · <strong>" + recipients + "</strong>.",
      kube ? "Run <code>hatch cluster --recipient NAME</code> for each worker Secret." : "Give each recipient its own worker URL and token. See README.md.");
    if (routes.some((r) => !r.delivery_fields)) lines.push("Routes without a field list send the entire JSON object.");
    if (routes.some((r) => r.delivery_policy === "idempotent")) lines.push("Automatic retries require a recipient that stores Idempotency-Key with its changes.");
    if (d.runtime?.operations === "replay")
      lines.push("Open Deliveries in Protoflow to verify uncertain outcomes. A replay operator can record a decision.");
    else if (d.runtime?.operations === "read")
      lines.push("Deliveries in Protoflow is read-only. Enable replay access before generating if operators need to confirm or retry a send.");
    else
      lines.push("The review console is off. Enable protected operations to inspect uncertain deliveries.");
  }
  return "<p><strong>HTTPS delivery</strong> · " + lines.join(" ") + " Without local credentials, messages stay pending. Run <code>hatch try</code> to preview without sending.</p>";
}

export function deploymentReview(d) {
  if (!distributed(d)) return "";
  const kube = d.target === "kubernetes";
  const [size] = poolEstimate(d);
  return `<section class="panel q-deploy q-decision">
    <h2>${deploymentName(d)} · PostgreSQL</h2>
    <p>${apiOnly(d)
      ? d.features.api ? "API only. Published messages wait for a consumer on this PostgreSQL queue. Add a handler for work that belongs to this service." : "Start with an empty registry. Add a handler or API before deploying."
      : kube ? capacity(d) : d.features.api ? "Run the API and workers as separate processes. Start them together for local testing." : "Worker only. Use a producer on the same PostgreSQL queue. No HTTP API is exposed."}</p>
    ${kube && size ? `<p class="q-capacity">${size}</p>` : ""}
    ${kube && d.scaling && d.scaling !== "fixed" ? "<p>Use <code>worker.scaling.mode=fixed</code> for the first install while you prepare KEDA and grant the scaler read access.</p>" : ""}
    ${d.features.api ? "<p>Use a new <code>Idempotency-Key</code> for each write that requires one. Retry with the same key and body to recover the result.</p>" : ""}
    <p>Workers can retry after a crash. Only SQL changes made through <code>postgres.Tx(ctx)</code> and the outgoing messages commit together. For payments, email or another API, use a stable key with that provider.</p>
    ${subscribed(d) ? "<p>Independent copies use one subscription per handler. Each has its own queue, retries and dead letters. Keep subscription names stable across deployments.</p>" : ""}
    ${d.features?.workflows ? "<p><strong>Timers and joins</strong> · A worker watches deadlines stored in PostgreSQL. Write the schedule and reply rules in your handlers. A timer can run late during an outage or when workers scale to zero.</p>" : ""}
    ${Number(d.runtime?.settings?.["max-interruptions"]) > 0 ? `<p><strong>Review required</strong> · After ${Number(d.runtime.settings["max-interruptions"])} consecutive lost leases, an uncommitted delivery waits for an operator. Inspect it with <code>hatch interruptions</code>.</p>` : ""}
    ${deliveryReview(d, kube)}
    ${kube ? "<p>Run <code>hatch cluster</code> for required keys. Follow <code>deploy/README.md</code> to prepare the database, then check access with <code>hatch cluster preflight</code>. No cluster is changed here.</p>" : ""}
  </section>`;
}

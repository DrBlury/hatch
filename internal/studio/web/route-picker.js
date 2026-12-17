import { canAccept } from "./api-import.js";
import { esc } from "./visuals.js";

const key = (r) => r.method.toUpperCase() + " " + r.path;
const parameters = (contract) => [
  ...(contract.parameters ?? []).map(
    (p) => p.in + " " + p.name + (p.required ? "*" : ""),
  ),
  ...(contract.body ? ["JSON" + (contract.body.required ? "*" : "")] : []),
  ...(contract.requires_key ? ["Idempotency-Key*"] : []),
];
const replies = (c) =>
  c.responses.map((r) => r.status + (r.schema ? " " + r.schema.type : ""));
const result = (e) =>
  e.publish ? "Queue · " + e.publish : "Preview · HTTP " + e.contract.status;

function rules(c) {
  const values = parameters(c);
  return `${values.length ? `<p>Inputs · ${esc(values.join(", "))}</p>` : ""}
  <p>Responses · ${esc(replies(c).join(", "))}</p>
  <details class="q-api-rules"><summary>See public rules</summary>
   <pre tabindex="0">${esc(JSON.stringify({ parameters: c.parameters, body: c.body, responses: c.responses }, null, 2))}</pre>
  </details>`;
}

export function contractList(endpoints) {
  return `<div class="q-api-list">${endpoints
    .map(
      (e) => `<details>
   <summary><span>${esc(key(e))}</span> <small>${esc(result(e))}</small></summary>
   <div><b>${esc(e.operation_id)}</b>${rules(e.contract)}</div>
  </details>`,
    )
    .join("")}</div>`;
}

export function contractNotice(endpoints, shared) {
  const previews = endpoints.some((e) => !e.publish);
  const queued = endpoints.some((e) => e.publish);
  return `<div class="q-api-notice">
    ${
      previews
        ? `<p><b>${shared ? "Preview routes return HTTP 501 here." : "Local previews use synthetic replies."}</b> ${
            shared
              ? "Choose This computer to try them on loopback. Replace each projection in Go before serving real data."
              : "Matching inputs fill declared response fields. Look for Hatch-Contract: preview. Remote clients get HTTP 501."
          } No business changes or calls to your original service.</p>`
        : ""
    }
    ${
      queued
        ? `<p><b>Queue routes publish real events.</b> A 202 accepts a JSON envelope with path, query, business headers and body. ${
            shared
              ? "Use a fresh Idempotency-Key for each write and reuse it for a retry."
              : "The in-process queue loses pending work on stop."
          } Generated handlers log delivery.</p>`
        : ""
    }
    <p>Use Hatch’s bearer key. Review tenant access, error handling and permissions before deployment.</p>
  </div>`;
}

function topicFor(e) {
  return (
    e.operation_id
      .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
      .toLowerCase()
      .slice(0, 100) + ".in"
  );
}
function row(entry, i, picked, selectAll) {
  const e = entry.endpoint;
  const title = esc(key(entry));
  if (!e)
    return `<div class="q-api-row q-api-disabled" data-row="${i}">
    <span>${title}</span><p>Unavailable · ${esc(entry.reason)}</p>
  </div>`;
  const existing = picked.get(key(e));
  const checked = existing || selectAll;
  const c = e.contract,
    mode = existing?.publish
      ? "queue"
      : String(existing?.contract.status || c.status);
  const options = c.responses
    .filter((r) => r.status.startsWith("2"))
    .map((r) => [r.status, "Preview HTTP " + r.status]);
  if (canAccept(e)) options.push(["queue", "Publish to a queue · HTTP 202"]);
  return `<section class="q-api-row" data-row="${i}">
    <label class="q-check"><input id="q-pick-${i}" type="checkbox" ${checked ? "checked" : ""} aria-label="${title}">
    <span>${title}<small>${esc(e.operation_id)}</small></span></label>
    <div class="q-api-body">
     ${rules(c)}
     <div id="q-mode-${i}" ${checked ? "" : "hidden"}>
      <label class="q-label" for="q-action-${i}" ${options.length > 1 ? "" : "hidden"}><span class="label">Behavior</span>
      <select id="q-action-${i}" aria-label="Behavior for ${title}">
       ${options.map(([value, name]) => `<option value="${value}" ${value === mode ? "selected" : ""}>${name}</option>`).join("")}
      </select></label>
      ${options.length === 1 ? `<small>${options[0][1]}</small>` : ""}
      <label class="q-label" id="q-queue-${i}" for="q-dest-${i}" ${mode === "queue" ? "" : "hidden"}>
       <span class="label">Topic for ${esc(e.operation_id)}</span>
       <input id="q-dest-${i}" value="${esc(existing?.publish || topicFor(e))}" maxlength="128" autocomplete="off" spellcheck="false">
       <span class="hint">A real event goes to this topic. The new Go handler logs delivery. Your existing service is never called.</span>
      </label>
     </div>
    </div>
  </section>`;
}

// Reopen only normalized choices. Neither the text from the clipboard nor
// the source file is kept in the service draft or sent to the server.
export function routePicker(rows, previous, submit) {
  const $ = (id) => document.getElementById(id);
  const target = $("q-choices"),
    use = $("q-use-routes");
  const valid = rows.filter((r) => r.endpoint);
  const picked = new Map((previous || []).map((e) => [key(e), e]));
  const notes = new Set(valid.flatMap((r) => r.notes));
  const blocked = rows.length - valid.length;
  target.innerHTML = `<h3 id="q-api-heading" tabindex="-1">Choose API operations</h3>
   <p class="sub">${valid.length} supported${blocked ? " · " + blocked + " unavailable" : ""}. Keep methods, paths, public parameters and response rules. * required.</p>
   <p class="q-import-note">Previews run on local loopback only. They use synthetic data and make no business changes. Choose a queue only if you want to publish real events.</p>
   <details class="q-scope"><summary>What changes in the new service?</summary>
    <p>Hatch uses bearer access. Original servers, source examples, defaults, credentials and authorization rules stay out of the plan. Review the public names and allowed values before continuing.</p>
    <p>Business errors need your own Go logic. Middleware may return its own error body. Shared and Kubernetes previews return HTTP 501.</p>
    ${[...notes].map((n) => `<p>${esc(n)}</p>`).join("")}
   </details>
   <div class="q-api-controls">
    <button class="link" id="q-pick-all" type="button" ${valid.length > 32 ? "hidden" : ""}>Select supported</button>
    <button class="link" id="q-pick-none" type="button">Clear selection</button>
   </div>
   ${rows.length > 8 ? '<input id="q-route-filter" type="search" aria-label="Filter operations" placeholder="Find a path or operation ID" autocomplete="off">' : ""}
   <div class="q-api-rows">${rows.map((entry, i) => row(entry, i, picked, !previous && valid.length <= 8)).join("")}</div>
   <p class="hint" id="q-route-empty" hidden>No matching operations. Clear the filter to see them all.</p>
   <div id="q-route-error" role="alert" hidden></div>`;
  const controls = rows.flatMap(({ endpoint: e }, i) =>
    e
      ? [
          {
            e,
            i,
            pick: $("q-pick-" + i),
            mode: $("q-action-" + i),
            topic: $("q-dest-" + i),
          },
        ]
      : [],
  );
  const error = $("q-route-error");
  function refresh() {
    const n = controls.filter((c) => c.pick.checked).length;
    use.textContent = n
      ? "Use " + n + " operation" + (n === 1 ? "" : "s")
      : "Choose operations";
    use.disabled = !n;
    for (const { i, pick, mode } of controls) {
      $("q-mode-" + i).hidden = !pick.checked;
      $("q-queue-" + i).hidden = mode.value !== "queue";
    }
    error.hidden = true;
  }
  for (const { pick, mode } of controls) {
    pick.onchange = refresh;
    mode.onchange = refresh;
  }
  for (const [id, checked] of [
    ["q-pick-all", true],
    ["q-pick-none", false],
  ]) {
    $(id).onclick = () => {
      for (const { pick } of controls) pick.checked = checked;
      refresh();
    };
  }
  const filter = $("q-route-filter");
  if (filter)
    filter.oninput = () => {
      const term = filter.value.trim().toLowerCase();
      let count = 0;
      for (const section of target.querySelectorAll("[data-row]")) {
        const current = rows[Number(section.dataset.row)];
        section.hidden = !(
          key(current) +
          " " +
          (current.endpoint?.operation_id || "")
        )
          .toLowerCase()
          .includes(term);
        if (!section.hidden) count++;
      }
      $("q-route-empty").hidden = count > 0;
    };
  function fail(message, el) {
    error.textContent = message;
    error.hidden = false;
    if (filter) {
      filter.value = "";
      filter.oninput();
    }
    el?.focus({ preventScroll: true });
    error.scrollIntoView({ block: "nearest" });
  }
  use.onclick = () => {
    const selected = [],
      ids = new Set();
    for (const { pick, mode, topic, e } of controls) {
      if (!pick.checked) continue;
      const name = e.name.toLowerCase(),
        queue = mode.value === "queue";
      if (ids.has(name))
        return fail(
          "Choose operation IDs with distinct Go handler names, ignoring case.",
          pick,
        );
      if (selected.length >= 32)
        return fail("Choose up to 32 operations.", pick);
      ids.add(name);
      const next = {
        ...e,
        contract: { ...e.contract, status: queue ? 202 : Number(mode.value) },
      };
      if (queue) {
        const value = topic.value.trim();
        if (
          value.length > 128 ||
          !/^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$/.test(value)
        )
          return fail(
            "Use one topic up to 128 characters, such as inventory.scans.",
            topic,
          );
        next.publish = value;
      }
      selected.push(next);
    }
    if (!selected.length) return;
    if (new TextEncoder().encode(JSON.stringify(selected)).length > 92 * 1024)
      return fail(
        "Choose fewer operations to keep the service plan under 96 KiB.",
      );
    submit(selected);
  };
  refresh();
  $("q-api-heading").focus({ preventScroll: true });
  $("q-import").scrollTop = 0;
}

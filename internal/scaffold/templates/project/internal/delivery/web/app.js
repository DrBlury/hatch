(() => {
  "use strict";
  const get = (id) => document.getElementById(id);
  const api = "/api/hatch/deliveries";
  const size = 8;
  const states = {
    sending: "A worker reserved this delivery. Wait for in-flight requests to finish. A crash can also leave it here.",
    uncertain: "The result is unknown. A worker may still be retrying. Check with the recipient before deciding.",
    held: "Automatic sending stopped. Check the key and exact body digest with the recipient.",
    approved: "An operator authorized one additional send. The original message might still need dead-letter replay.",
    accepted: "Acceptance is recorded. The recipient may still be processing the request.",
  };
  const labels = {
    reserved: "Send reserved", accepted: "Accepted by API", unconfirmed: "Missing or unsuccessful reply",
    matched: "Receipt verified", absent: "Absence verified", unknown: "Status check inconclusive",
    held: "Paused for review", confirmed: "Operator confirmed acceptance", retry_approved: "Operator authorized one send",
  };
  const stamp = (value) => new Date(value).toLocaleString();
  const el = (tag, text) => {
    const node = document.createElement(tag);
    node.textContent = text;
    return node;
  };
  let authMode = "", token = "", binding = "", expires = 0, timer;
  let active, scope = [], selected, offset = 0, filterHash = "";
  function notice(message, error = false) {
    get("notice").dataset.error = String(error);
    get("notice").textContent = message;
  }
  function clearDetail() {
    selected = null;
    get("review").reset();
    get("ticket").value = "";
    get("ticket").setCustomValidity("");
    get("detail").hidden = true;
    get("empty").hidden = false;
    get("review").hidden = true;
    get("evidence").hidden = true;
    get("submit").disabled = true;
    get("state").removeAttribute("data-state");
    for (const id of ["heading", "meaning", "state", "metadata", "events"]) get(id).replaceChildren();
    for (const row of get("records").children) row.setAttribute("aria-pressed", "false");
  }
  function resetFilter() {
    filterHash = "";
    get("filter").open = false;
    get("filterTitle").textContent = "Find a request";
    get("correlation").value = "";
  }
  function resetResults() {
    clearDetail();
    get("records").replaceChildren();
    get("count").textContent = "";
    get("older").disabled = get("newer").disabled = true;
  }
  function lock(message = "", error = false) {
    if (active?.writing) {
      message += " Check the current record before acting again. The decision may have reached the service.";
      error = true;
    }
    active?.controller.abort();
    active = null;
    clearTimeout(timer);
    expires = offset = 0;
    binding = token = "";
    scope = [];
    resetFilter();
    resetResults();
    get("topic").replaceChildren();
    get("identity").textContent = "";
    get("key").value = "";
    get("work").hidden = get("lock").hidden = true;
    get("access").hidden = false;
    get("unlock").hidden = authMode === "oidc";
    get("login").hidden = !authMode;
    busy(false);
    notice(message, error);
  }
  function busy(value) {
    get("work").setAttribute("aria-busy", String(value));
    for (const node of document.querySelectorAll("#unlock button,#session,#tools button,#topic,#waiting,#correlation,#review input"))
      node.disabled = value;
    checkDecision();
  }

  // Every request belongs to a single interaction. A late reply cannot
  // repopulate the page after locking, expiry or another sign-in.
  async function run(task, writing = false) {
    if (active) return;
    const turn = { controller: new AbortController(), writing };
    active = turn;
    const timeout = setTimeout(() => turn.controller.abort(), 9000);
    notice("");
    busy(true);
    try {
      await task();
    } catch (error) {
      if (turn !== active) return;
      const code = error?.status;
      if (code === 401 || code === 403 || get("work").hidden) {
        turn.writing = false;
        lock(authMode ? "Session or permissions changed. Sign in again to continue." : "Check the operations key and dashboard connection.", true);
      } else {
        const conflict = code === 409 || code === 412;
        clearDetail();
        notice(conflict ? "This delivery is active or has changed. Refresh and verify the current record."
          : writing ? "Decision outcome unknown. Refresh and verify the record before taking further action."
          : "Could not read deliveries. Check your connection and refresh.", true);
      }
      get("notice").scrollIntoView({ block: "nearest" });
    } finally {
      clearTimeout(timeout);
      if (active === turn) {
        active = null;
        busy(false);
      }
    }
  }
  async function request(path, data) {
    const turn = active;
    const headers = { Accept: "application/json" };
    if (token) headers.Authorization = "Bearer " + token;
    else {
      headers["X-Protoflow-Session"] = "1";
      if (binding) headers["X-Protoflow-Binding"] = binding;
      if (data && !binding) throw { status: 401 };
    }
    if (data) headers["Content-Type"] = "application/json";
    const response = await fetch(api + path, {
      method: data ? "POST" : "GET",
      credentials: token ? "omit" : "same-origin", referrerPolicy: "same-origin",
      mode: "same-origin", redirect: "error", cache: "no-store",
      headers, signal: turn.controller.signal, body: data ? JSON.stringify(data) : undefined,
    });
    if (active !== turn) throw Error();
    if (response.status !== 200) throw { status: response.status };
    if (!token) {
      const current = response.headers.get("X-Protoflow-Binding");
      const ttl = Number(response.headers.get("X-Protoflow-TTL"));
      if (!current || (binding && current !== binding) || !Number.isInteger(ttl) || ttl < 1 || ttl > 900)
        throw { status: 401 };
      binding = current;
      expires = Date.now() + ttl * 1000;
      clearTimeout(timer);
      timer = setTimeout(expire, ttl * 1000);
    }
    const result = await response.json();
    if (active !== turn) throw Error();
    return result;
  }
  function expire() {
    if (binding) lock("Session expired. Sign in again to continue.");
  }
  function unlock(key = "") {
    if (active) return;
    get("key").value = "";
    token = key;
    run(async () => {
      const info = await request("");
      scope = info.topics;
      get("identity").textContent = info.service + "  ·  " + info.actor;
      get("access").hidden = true;
      get("work").hidden = get("lock").hidden = false;
      get("tools").hidden = get("columns").hidden = !scope.length;
      for (const row of scope)
        get("topic").append(new Option(row.name + " → " + row.recipient, row.name));
      if (!scope.length) return notice("Your account has no named delivery topics for this service.");
      get("waiting").checked = true;
      await page(0);
    });
  }
  async function discover() {
    if (!window.isSecureContext) return notice("Open the dashboard over HTTPS or a trusted loopback port.", true);
    try {
      const response = await fetch("/api/handlers", {
        credentials: "omit", mode: "same-origin", cache: "no-store",
        redirect: "error", signal: AbortSignal.timeout(6000),
      });
      if (!response.ok) throw Error();
      authMode = response.headers.get("X-Protoflow-Login") || "";
      if (authMode && !["oidc", "oidc-token"].includes(authMode)) throw Error();
      lock();
      if (authMode) unlock();
    } catch {
      notice("Could not check the sign-in method. Verify your dashboard connection and reload.", true);
    }
  }

  function badge(node, state) {
    node.dataset.state = state;
    node.textContent = state;
  }
  function facts(record) {
    return "Attempt " + record.attempts + (record.http_status ? " · HTTP " + record.http_status : "");
  }
  function topicPath() {
    return "/" + encodeURIComponent(get("topic").value);
  }
  async function page(start) {
    resetResults();
    const waiting = get("waiting").checked;
    const filter = filterHash ? "&correlation_sha256=" + filterHash : "";
    const result = await request(topicPath() + "?limit=" + size + "&offset=" + start + "&waiting=" + waiting + filter);
    if (result.topic !== get("topic").value || !Array.isArray(result.items)) throw Error();
    offset = start;
    const rows = result.items;
    get("count").textContent = rows.length
      ? (start + 1) + "–" + (start + rows.length) + " · Last updated first"
      : start ? "No older records." : filterHash ? "No matching deliveries on this topic."
      : waiting ? "No outstanding deliveries." : "No recorded deliveries yet.";
    get("newer").disabled = start === 0;
    get("older").disabled = rows.length < size || start + size > 1000000;
    for (const row of rows) {
      const button = el("button", "");
      button.className = "record";
      button.setAttribute("aria-pressed", "false");
      const status = el("span", "");
      status.className = "badge";
      badge(status, row.state);
      button.append(status, el("strong", row.action + " · " + row.id.slice(0, 10)),
        el("small", facts(row)), el("small", stamp(row.updated_at)));
      button.onclick = () => run(() => inspect(row, button));
      get("records").append(button);
    }
  }
  async function inspect(row, button) {
    clearDetail();
    const result = await request(topicPath() + "/" + encodeURIComponent(row.id));
    const rec = result.record;
    if (rec.id !== row.id || rec.topic !== get("topic").value || !Object.hasOwn(states, rec.state)) throw Error();
    const canReview = scope.some((item) => item.name === rec.topic && item.review);
    const changed = rec.revision !== row.revision;
    selected = { record: rec, canReview };
    button.setAttribute("aria-pressed", "true");
    get("empty").hidden = true;
    get("detail").hidden = false;
    get("heading").textContent = rec.recipient + " · " + rec.action;
    badge(get("state"), rec.state);
    get("meaning").textContent = states[rec.state];
    const fields = [
      ["Delivery ID", rec.id], ["Provider key", rec.key], ["Body SHA-256", rec.body_sha256],
      ["Correlation SHA-256", rec.correlation_sha256], ["Review revision", rec.revision],
    ];
    for (const [label, value] of fields)
      if (value) get("metadata").append(el("dt", label), el("dd", value));
    for (const event of result.history) {
      const li = el("li", labels[event.event] || "Recorded");
      li.append(el("small", stamp(event.at) + " · " + facts(event) + (event.ticket ? " · " + event.ticket : "")));
      get("events").append(li);
    }
    get("retryChoice").hidden = rec.state === "approved";
    get("readOnly").hidden = canReview;
    get("review").hidden = changed || !canReview || rec.state === "accepted";
    if (changed) notice("This delivery changed. Refresh the list before recording a decision.", true);
    get("heading").focus();
  }

  function checkDecision() {
    const form = get("review");
    const action = form.elements.action.value;
    const id = get("ticket").value;
    const valid = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/.test(id) &&
      !(token && id.includes(token)) && !(binding && id.includes(binding));
    get("ticket").setCustomValidity(valid || !id ? "" : "Use a non-secret ticket ID with letters, digits, dots, hyphens or underscores.");
    get("submit").disabled = !!active || form.hidden || !selected?.canReview || !valid ||
      !get("verified").checked || !action || (action === "retry" && selected.record.state === "approved");
  }
  get("review").oninput = (event) => {
    if (event.target.name === "action") {
      const retry = event.target.value === "retry";
      get("verified").checked = false;
      get("evidence").hidden = false;
      get("statement").textContent = retry
        ? "I verified that no effect occurred and stopped all earlier senders. One more POST is safe."
        : "I verified that the provider accepted this exact key and body digest. No further POST is needed.";
      get("submit").textContent = retry ? "Authorize one retry" : "Confirm acceptance";
    }
    checkDecision();
  };
  get("review").onsubmit = (event) => {
    event.preventDefault();
    checkDecision();
    if (get("submit").disabled) return;
    const rec = selected.record;
    const action = get("review").elements.action.value;
    const payload = { action, revision: rec.revision, ticket: get("ticket").value };
    run(async () => {
      const path = topicPath() + "/" + encodeURIComponent(rec.id);
      const next = await request(path + "/review", payload);
      if (next.id !== rec.id || next.topic !== rec.topic || next.key !== rec.key ||
          next.body_sha256 !== rec.body_sha256 || next.revision === rec.revision ||
          next.state !== (action === "confirm" ? "accepted" : "approved")) throw Error();
      resetResults();
      notice((action === "retry" ? "One retry authorized." : "Acceptance confirmed.") +
        " No message was moved. Refresh to see the latest state. Inspect any dead letter separately.");
      get("notice").scrollIntoView({ block: "nearest" });
      get("refresh").focus({ preventScroll: true });
    }, true);
  };
  get("find").onsubmit = (event) => {
    event.preventDefault();
    const id = get("correlation").value.trim();
    if (!/^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$/.test(id) || (token && id.includes(token)) ||
        (binding && id.includes(binding))) {
      notice("Use a non-secret request ID with letters, digits, dots, underscores, colons or hyphens.", true);
      return;
    }
    run(async () => {
      const turn = active;
      const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(id));
      if (turn !== active) return;
      filterHash = Array.from(new Uint8Array(hash), (v) => v.toString(16).padStart(2, "0")).join("");
      get("correlation").value = "";
      get("filterTitle").textContent = "Filtered by request · " + filterHash.slice(0, 10);
      get("waiting").checked = false;
      await page(0);
    });
  };
  get("clear").onclick = () => run(async () => {
    resetFilter();
    await page(0);
  });
  get("unlock").onsubmit = (event) => {
    event.preventDefault();
    const key = get("key").value.trim();
    if (key) unlock(key);
  };
  get("session").onclick = () => unlock();
  get("lock").onclick = () => lock(authMode
    ? "Details hidden. Use Protoflow to sign out of all views." : "Details and key cleared.");
  get("topic").onchange = get("waiting").onchange = get("refresh").onclick = () => run(() => page(0));
  get("newer").onclick = () => run(() => page(Math.max(0, offset - size)));
  get("older").onclick = () => run(() => page(offset + size));
  window.addEventListener("pagehide", () => lock());
  document.addEventListener("visibilitychange", () => {
    if (expires && Date.now() >= expires) expire();
  });
  discover();
})();

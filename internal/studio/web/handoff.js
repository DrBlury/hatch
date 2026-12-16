// File handoffs stay in the local Studio session. No file names or paths are
// sent to Hatch and selecting a file never replaces the current draft.
export function handoffs({ icon, esc, btn, dialog, call, load, code }) {
  const $ = (id) => document.getElementById(id);
  const count = (n, what) => n + " " + what + (n === 1 ? "" : "s");
  function inventory({ routes, topics }) {
    const http = routes ?? [],
      events = topics ?? [];
    if (!http.length && !events.length)
      return '<p class="hint">No HTTP routes or event topics in this plan.</p>';
    const row = (flag, name, description, tone) =>
      `<li><span class="badge ${tone}">${esc(flag)}</span><div><code>${esc(name)}</code><small>${esc(description)}</small></div></li>`;
    const items = [
      ...http.map((r) =>
        row(
          r.method,
          r.path,
          [r.operation_id, r.auth, r.publishes && "Publishes to " + r.publishes]
            .filter(Boolean)
            .join(" · "),
          "http",
        ),
      ),
      ...events.map((t) =>
        row(
          t.kind || "EVENT",
          t.name,
          [
            t.sources?.length && "From " + t.sources.join(", "),
            t.handler ? "Handler " + t.handler : "No local consumer",
            t.forwards?.length && "To " + t.forwards.join(", "),
          ]
            .filter(Boolean)
            .join(" · "),
          "event",
        ),
      ),
    ];
    return `<details class="inventory">
      <summary>${count(http.length, "HTTP route")} · ${count(events.length, "event topic")}</summary>
      <label><span class="label">Search the service <span role="status">${items.length} of ${items.length}</span></span>
      <input type="search" autocomplete="off" spellcheck="false" placeholder="Path, topic, handler or access"></label>
      <ul class="inventory-list" tabindex="0" aria-label="Routes and topics">${items.join("")}</ul>
      <p class="hint" hidden>No matches. Try a topic name or an HTTP method.</p></details>`;
  }
  document.addEventListener("input", (event) => {
    if (!event.target.matches(".inventory input")) return;
    const box = event.target.closest(".inventory");
    const words = event.target.value.toLowerCase().trim().split(/\s+/);
    const rows = box.querySelectorAll("li");
    let matches = 0;
    for (const row of rows) {
      const text = Array.from(
        row.querySelectorAll("span, code, small"),
        (el) => el.textContent,
      )
        .join(" ")
        .toLowerCase();
      row.hidden = !words.every((w) => text.includes(w));
      if (!row.hidden) matches++;
    }
    box.querySelector('[role="status"]').textContent =
      matches + " of " + rows.length;
    box.querySelector(".hint").hidden = matches > 0;
    box.querySelector("ul").scrollTop = 0;
  });
  const download = (blob, name) => {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 30000);
  };
  function yaml(recipe) {
    download(new Blob([recipe], { type: "application/yaml" }), "hatch.yaml");
  }
  async function build(body, signal) {
    const response = await call("bundle", body, { binary: true, signal });
    const blob = await response.blob();
    const bytes = await crypto.subtle.digest(
      "SHA-256",
      await blob.arrayBuffer(),
    );
    const digest = Array.from(new Uint8Array(bytes), (b) =>
      b.toString(16).padStart(2, "0"),
    ).join("");
    if (digest !== response.headers.get("X-Hatch-SHA256"))
      throw Error("The generated archive changed in transit. Try again.");
    return { blob, digest };
  }
  async function zip(trigger, body) {
    const panel = trigger.closest(".handoff");
    const result = panel.querySelector(".digest");
    trigger.disabled = true;
    result.textContent = "Building and checking the ZIP…";
    try {
      const { blob, digest } = await build(body);
      if (!panel.isConnected) return;
      download(blob, body.create.name + ".zip");
      result.innerHTML =
        code("ZIP SHA-256", digest, "digest") +
        "<p class='hint'>Share this digest through a separate trusted channel.</p>";
    } catch (error) {
      result.textContent = error.message;
    } finally {
      trigger.disabled = false;
    }
  }
  function controls() {
    return `<div class="handoff">
     <div class="row"><h2>${icon("file")}Share this design</h2>
      <div class="handoff-buttons">${btn("compare", icon("swap") + "Compare with ZIP")}${btn("download", icon("download") + "hatch.yaml")}${btn("bundle", icon("download") + "Contract ZIP")}</div>
     </div>
     <p class="sub">The ZIP includes the recipe, AsyncAPI and, for HTTP services, OpenAPI and Postman. Review settings, examples and secret names before sharing. Private values stay on disk.</p>
     <div class="digest" role="status"></div>
    </div>`;
  }
  function open(samples) {
    const title = samples ? "Built-in examples" : "Open a shared service";
    const panel = dialog(
      title,
      `<div id="handoffDialog">
    <div id="importSource">
      <label id="sampleFilter" ${samples ? "" : "hidden"}>
        <span class="label">Search examples <span id="sampleCount" role="status"></span></span>
        <input type="search" id="sampleQuery" autocomplete="off" placeholder="Protobuf, Redis, orders…">
      </label>
      <div class="import-scroll">
      <div id="sampleList" ${samples ? "" : "hidden"}></div>
      <div ${samples ? "hidden" : ""}>
      <p>Open <b>hatch.yaml</b> from your extracted project or a <b>contract ZIP</b> from Studio or hatch bundle. Review it before replacing your draft.</p>
      <div class="segment">
        <button id="fileChoice" aria-pressed="true">Open file</button><button id="pasteChoice" aria-pressed="false">Paste YAML</button>
      </div>
      <div id="chooseFile">
       <label class="dropbox" id="dropbox">
        <input type="file" id="sourceFile" accept=".yaml,.yml,.zip" aria-label="Select a Hatch recipe or ZIP">
        ${icon("folder")}<b id="fileLabel">Choose a file or drop it here</b>
        <span class="hint">YAML up to 256 KiB · Hatch ZIP up to 16 MiB</span>
       </label>
       <label id="pinLine" hidden><span class="label">Expected SHA-256<span class="optional">Optional</span></span>
        <input id="zipPin" autocomplete="off" spellcheck="false" placeholder="64 hexadecimal characters">
        <span class="hint">Use the value from a trusted source to confirm the sender’s ZIP.</span>
       </label>
      </div>
      <label id="pasteLine" hidden><span class="label">Recipe</span>
       <textarea id="pasteRecipe" placeholder="name: parcels&#10;template: orders" spellcheck="false" autocomplete="off" autocapitalize="off"></textarea>
      </label>
      <p class="hint">${icon("lock")} Keep .env files and private credentials out of this form. Only the local Hatch process receives the contents.</p>
      </div>
      <div id="importIssue" role="alert" class="callout" hidden></div>
      </div>
      <button id="checkSource" class="primary" ${samples ? "hidden" : ""} disabled>Check service ${icon("right")}</button>
    </div>
    <div id="importReview" hidden></div>
   </div>`,
    );
    const main = $("handoffDialog"),
      source = $("importSource"),
      review = $("importReview");
    const check = $("checkSource"),
      issue = $("importIssue"),
      box = $("dropbox"),
      pin = $("zipPin"),
      paste = $("pasteRecipe");
    const modal = $("dialog");
    modal.classList.add("handoff-dialog");
    const close = $("close");
    close.setAttribute("aria-label", "Close");
    close.innerHTML = icon("x");
    modal.scrollTop = 0;
    let file = null,
      mode = samples ? "sample" : "file",
      selected,
      request;
    const isZip = () => mode === "file" && /\.zip$/i.test(file?.name);
    function error(message) {
      issue.textContent = message;
      issue.hidden = !message;
      if (message) issue.scrollIntoView({ block: "nearest" });
    }
    function refresh() {
      request?.abort();
      request = null;
      error("");
      check.innerHTML = "Check service " + icon("right");
      check.disabled =
        mode === "file"
          ? !file
          : mode === "sample"
            ? !selected
            : !paste.value.trim();
      $("pinLine").hidden = !isZip();
    }
    function switchMode(next) {
      mode = next;
      $("fileChoice").setAttribute("aria-pressed", String(mode === "file"));
      $("pasteChoice").setAttribute("aria-pressed", String(mode === "paste"));
      $("chooseFile").hidden = mode !== "file";
      $("pasteLine").hidden = mode !== "paste";
      refresh();
      if (mode === "paste") paste.focus();
    }
    $("fileChoice").onclick = () => switchMode("file");
    $("pasteChoice").onclick = () => switchMode("paste");
    paste.oninput = pin.oninput = refresh;
    function select(files) {
      file = null;
      pin.value = "";
      box.classList.remove("chosen");
      $("fileLabel").textContent = "Choose a file or drop it here";
      refresh();
      if (files.length !== 1 || !/\.(ya?ml|zip)$/i.test(files[0].name)) {
        error("Choose a single .yaml, .yml or .zip file.");
        return;
      }
      const zip = /\.zip$/i.test(files[0].name);
      if (
        !files[0].size ||
        files[0].size > (zip ? 16 * 1024 * 1024 : 256 * 1024)
      ) {
        error("The file is empty or exceeds the size limit.");
        return;
      }
      file = files[0];
      $("fileLabel").textContent = file.name;
      box.classList.add("chosen");
      refresh();
    }
    $("sourceFile").onchange = (event) => {
      if (event.target.files.length) select(event.target.files);
      event.target.value = "";
    };
    box.ondragover = (e) => {
      e.preventDefault();
      box.classList.add("drag");
    };
    box.ondragleave = () => box.classList.remove("drag");
    box.ondrop = (e) => {
      e.preventDefault();
      box.classList.remove("drag");
      select(e.dataTransfer.files);
    };
    function confirm(result) {
      const d = result.draft,
        verified = result.source;
      const label = verified
        ? result.pinned
          ? "SHA-256 matched"
          : "ZIP contents verified"
        : "Recipe checked";
      const warn = result.changes?.length
        ? `<div class="callout">${esc(result.changes.join(", "))} differs from a fresh render. Studio regenerates the recipe. Keep the original checkout for manual edits.</div>`
        : "";
      const hash = verified
        ? `<div class="hash-line"><span>ZIP SHA-256</span><code>${esc(verified.sha256)}</code></div>
        ${!result.pinned ? '<p class="hint">No sender digest supplied. Internal checks alone cannot confirm who produced a ZIP.</p>' : ""}`
        : "";
      review.innerHTML = `<div class="import-scroll"><div class="import-head">
         <span class="pill">${icon("check")}${label}</span>
         <h3 id="serviceLabel" tabindex="-1">${esc(d.name)}</h3>
         ${d.module ? `<code>${esc(d.module)}</code>` : ""}
        </div>
        <dl class="import-meta">
         <div><dt>Transport</dt><dd>${esc(d.transport)}</dd></div>
         <div><dt>Database</dt><dd>${esc(d.database || "memory")}</dd></div>
         <div><dt>Key-value</dt><dd>${esc(d.kv || "none")}</dd></div>
        </dl>
        ${warn}
        <p class="hint">The new service will start with these routes and topics.</p>${inventory(result)}
        ${hash}
        <p>Use this recipe to replace your current draft. You can rename the service, adjust settings and review it before creating files.</p>
        </div><div class="row import-actions">
         <button id="importBack" class="ghost">${icon("left")} Back</button>
         <button id="useRecipe" class="primary">Use recipe ${icon("right")}</button>
        </div>`;
      $("importBack").onclick = () => {
        source.hidden = false;
        review.hidden = true;
        $("modalHeading").textContent = title;
        review.replaceChildren();
        refresh();
        if (samples) {
          const row = main.querySelector('[data-sample="' + selected.id + '"]');
          (row || $("sampleQuery")).focus();
        } else check.focus();
      };
      $("useRecipe").onclick = () => {
        modal.close();
        load(result.draft);
      };
      source.hidden = true;
      review.hidden = false;
      $("modalHeading").textContent = "Review the service";
      modal.scrollTop = 0;
      $("serviceLabel").focus({ preventScroll: true });
    }
    check.onclick = async () => {
      if (check.disabled) return;
      const digest = isZip() ? pin.value : "";
      if (digest && !/^[a-f0-9]{64}$/i.test(digest)) {
        error("Enter all 64 hexadecimal characters or leave the digest blank.");
        pin.focus();
        return;
      }
      const payload =
        mode === "file"
          ? file
          : new Blob([samples ? selected.yaml : paste.value]);
      if (!payload || !payload.size) return;
      if (!isZip() && payload.size > 256 * 1024) {
        error("The recipe exceeds 256 KiB.");
        return;
      }
      const token = (request = new AbortController());
      check.disabled = true;
      check.textContent = "Checking…";
      error("");
      try {
        const result = await call("import", payload, {
          type: isZip() ? "application/zip" : "application/yaml",
          digest,
          signal: token.signal,
        });
        if (!token.signal.aborted && modal.open && main.isConnected)
          confirm(result);
      } catch (ex) {
        if (!token.signal.aborted && modal.open && main.isConnected) {
          refresh();
          error(ex.message);
        }
      }
    };
    if (samples) {
      const field = $("sampleQuery"),
        list = $("sampleList");
      const filter = () => {
        selected = null;
        refresh();
        const words = field.value.trim().toLowerCase().split(/\s+/);
        const matches = samples.filter((r) => {
          const text = [r.title, r.id, r.stack, r.summary]
            .join(" ")
            .toLowerCase();
          return words.every((word) => text.includes(word));
        });
        $("sampleCount").textContent = matches.length + " of " + samples.length;
        list.innerHTML =
          matches
            .map(
              (
                r,
              ) => `<button type="button" class="sample" data-sample="${esc(r.id)}">
          <span><b>${esc(r.title)}</b><small>${esc(r.summary)}</small>
          <code>${esc(r.stack)}</code></span>${icon("right")}</button>`,
            )
            .join("") ||
          '<p class="hint">No examples match. Try a stack or a shorter name.</p>';
        list.parentElement.scrollTop = 0;
      };
      field.oninput = filter;
      field.onkeydown = (e) => {
        if (e.isComposing || (e.key !== "ArrowDown" && e.key !== "Enter"))
          return;
        e.preventDefault();
        const first = list.querySelector("button");
        if (e.key === "ArrowDown") first?.focus();
        else first?.click();
      };
      list.onkeydown = (e) => {
        if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
        e.preventDefault();
        const next =
          e.key === "ArrowDown"
            ? e.target.nextElementSibling
            : e.target.previousElementSibling;
        (next || field).focus();
      };
      list.onclick = (e) => {
        const row = e.target.closest("button[data-sample]");
        if (!row) return;
        selected = samples.find((r) => r.id === row.dataset.sample);
        refresh();
        check.click();
      };
      filter();
      field.focus();
    }
    panel.addEventListener(
      "abort",
      () => {
        request?.abort();
        main.remove();
        modal.classList.remove("handoff-dialog");
        close.textContent = "Close";
        close.removeAttribute("aria-label");
      },
      { once: true },
    );
  }
  return { open, inventory, yaml, zip, controls, build, download };
}

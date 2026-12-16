// Read-only review. Files and optional trusted digests are kept in this
// dialog only. Do not retain a report across an input change or navigation.
export function compareBundles({ call, dialog, icon, esc, sharing }, draft) {
  const $ = (id) => document.getElementById(id);
  const modal = $("dialog"),
    close = $("close");
  const roles = ["baseline", "candidate"];
  const levels = {
    risk: "At risk",
    review: "Review",
    added: "Added",
    info: "Notes",
  };
  const types = {
    http: "HTTP",
    schema: "Schema",
    events: "Events",
    service: "Service",
  };
  const label = (role) => (role === "baseline" ? "Baseline" : "Candidate");
  const files = {};
  let controller;
  const slot = (role) => {
    const plan = role === "candidate" && draft;
    return `<section class="side" data-side="${role}" aria-labelledby="${role}Title">
      <h3 id="${role}Title"><span>${role === "baseline" ? "01" : "02"}</span>${label(role)}</h3>
      ${
        plan
          ? `<div class="drop-current">${icon("check")}<b>Current Studio plan</b><small>${esc(draft.create.name)}</small></div>
        <p>Hatch will render the reviewed ZIP in memory.</p>`
          : `<input type="file" id="${role}File" accept=".zip,application/zip" hidden>
      <button type="button" class="drop-pick" id="${role}Choose" aria-describedby="${role}Title">
      ${icon("folder")}<b>Choose ZIP</b><small>or drop a file here</small></button>
      <label class="pinfield">Expected SHA-256 <span>optional</span>
      <input id="${role}Pin" aria-describedby="${role}Title" type="text" spellcheck="false" autocomplete="off" placeholder="64 hexadecimal characters"></label>`
      }
    </section>`;
  };
  dialog(
    "Compare contracts",
    `<div id="compareBody">
    <div id="compareInput">
    <p class="cmp-intro">Compare an earlier release with ${draft ? "the current design" : "a proposed ZIP"}. Hatch checks both archives locally without extracting them or changing your service.</p>
    <div class="pair">${roles.map(slot).join("")}</div>
    <p>Use original Hatch ZIPs up to 16 MiB each. For independent verification, enter both digests from a trusted source.</p>
    <p role="alert" id="compareError" hidden></p>
    <div class="compare-actions">${draft ? "" : `<button type="button" class="ghost" id="swapInputs">${icon("swap")}Swap files</button>`}
      <button type="button" class="primary" id="runCompare" disabled>Compare contracts ${icon("right")}</button>
    </div></div>
    <div id="compareOutput" hidden></div></div>`,
  );
  const input = $("compareInput"),
    output = $("compareOutput"),
    issue = $("compareError"),
    run = $("runCompare"),
    swap = $("swapInputs");
  const owner = $("compareBody");
  modal.classList.add("compare-dialog");
  close.setAttribute("aria-label", "Close");
  close.innerHTML = icon("x");
  modal.addEventListener(
    "close",
    () => {
      controller?.abort();
      // A new dialog can open before the queued close event fires.
      if (modal.open && $("compareBody") !== owner && $("compareBody")) return;
      modal.classList.remove("compare-dialog");
      close.textContent = "Close";
      close.removeAttribute("aria-label");
      owner.remove();
    },
    { once: true },
  );
  function warn(message) {
    issue.hidden = !message;
    issue.textContent = message;
  }
  function refresh() {
    controller?.abort();
    controller = undefined;
    warn("");
    output.replaceChildren();
    output.hidden = true;
    run.disabled = !files.baseline || !(files.candidate || draft);
    run.innerHTML = "Compare contracts " + icon("right");
    if (swap) swap.disabled = !files.baseline && !files.candidate;
  }
  function showFile(role) {
    const file = files[role],
      button = $(role + "Choose");
    button.classList.toggle("picked", !!file);
    button.querySelector("b").textContent = file ? file.name : "Choose ZIP";
    button.querySelector("small").textContent = file
      ? Math.ceil(file.size / 1024) + " KiB · Replace ZIP"
      : "or drop a file here";
  }
  function assign(role, list) {
    const f = list[0];
    const valid =
      list.length === 1 &&
      /\.zip$/i.test(f.name) &&
      f.size &&
      f.size <= 16 * 1024 * 1024;
    files[role] = valid ? f : null;
    showFile(role);
    refresh();
    if (!valid) warn("Choose one non-empty " + role + " ZIP up to 16 MiB.");
  }
  for (const role of roles) {
    const file = $(role + "File"),
      button = $(role + "Choose");
    if (!button) continue;
    showFile(role);
    button.onclick = () => file.click();
    file.onchange = () => {
      if (file.files.length) assign(role, file.files);
      file.value = "";
    };
    button.ondragover = (e) => {
      e.preventDefault();
      button.classList.add("over");
    };
    button.ondragleave = () => button.classList.remove("over");
    button.ondrop = (e) => {
      e.preventDefault();
      button.classList.remove("over");
      assign(role, e.dataTransfer.files);
    };
    $(role + "Pin").oninput = refresh;
  }
  if (swap)
    swap.onclick = () => {
      [files.baseline, files.candidate] = [files.candidate, files.baseline];
      const a = $("baselinePin"),
        b = $("candidatePin");
      [a.value, b.value] = [b.value, a.value];
      roles.forEach(showFile);
      refresh();
    };
  refresh();
  $("baselineChoose").focus({ preventScroll: true });
  modal.scrollTop = 0;
  run.onclick = async () => {
    warn("");
    const pins = {};
    for (const role of roles) {
      const pin = $(role + "Pin");
      if (!pin?.value) continue;
      if (!/^[a-f0-9]{64}$/i.test(pin.value.trim())) {
        warn(
          "Check the " +
            role +
            " hash. Use 64 hexadecimal characters or leave the field empty.",
        );
        pin.focus();
        return;
      }
      pins[role] = pin.value.trim().toLowerCase();
    }
    const task = new AbortController();
    controller = task;
    const valid = () => !task.signal.aborted && owner.isConnected && modal.open;
    run.disabled = true;
    run.textContent = "Verifying both ZIPs…";
    try {
      const data = new FormData();
      data.append("baseline", files.baseline, "baseline.zip");
      if (draft) {
        const { blob, digest } = await sharing.build(draft, task.signal);
        if (!valid()) return;
        data.append("candidate", blob, "candidate.zip");
        pins.candidate = digest;
      } else data.append("candidate", files.candidate, "candidate.zip");
      const { report: result, html } = await call("compare", data, {
        pins,
        signal: task.signal,
      });
      if (!valid()) return;
      for (const role of roles)
        if (pins[role] && pins[role] !== result[role]?.sha256)
          throw Error(
            "The returned digest differs. Compare the original ZIPs again.",
          );
      show(result, pins, html);
    } catch (error) {
      if (valid()) {
        warn(error.message);
        issue.scrollIntoView({ block: "nearest" });
      }
    } finally {
      if (valid()) {
        run.disabled = false;
        run.innerHTML = "Compare contracts " + icon("right");
        controller = undefined;
      }
    }
  };

  function show(report, pins, html) {
    const summary = report.identical
      ? "Identical ZIPs"
      : report.needs_review
        ? "Review required"
        : "No blocking findings";
    const side = (role) => {
      const value = report[role];
      const check =
        draft && role === "candidate"
          ? "Current plan"
          : pins[role]
            ? "SHA-256 matched"
            : "Checksum verified";
      return `<details class="side"><summary>${label(role)} · ${esc(value.project)} <samp>${esc(value.sha256.slice(0, 12))}</samp></summary>
      <span>${value.routes} HTTP ${value.routes === 1 ? "route" : "routes"} · ${value.topics} ${value.topics === 1 ? "topic" : "topics"} · ${check}</span>
      <code>${esc(value.sha256)}</code></details>`;
    };
    const n = report.changes.length;
    output.innerHTML = `<div class="compare-head">
        <h3 id="reviewTitle" tabindex="-1" class="${report.needs_review ? "attention" : ""}">${icon(report.needs_review ? "file" : "check")}${summary}</h3>
        <div class="compare-actions">
         <button type="button" class="ghost" id="changeInputs">${icon("left")}Inputs</button>
         <button type="button" class="ghost" id="reviewDownload">${icon("download")}JSON</button>
         <button type="button" class="ghost" id="reviewHTML">${icon("download")}HTML</button>
        </div></div>
       <div class="pair">${roles.map(side).join("")}</div>
       <p>${report.identical ? "Both verified archives contain exactly the same bytes." : report.needs_review ? "The CLI check would stop this change. Review the affected definitions and run your client tests." : "The CLI check would pass. Test existing clients and handler behavior separately."}</p>
       ${report.omitted ? `<p class="truncated">Showing ${n} findings. ${report.omitted} more count toward the decision. Search and downloads include only the displayed findings.</p>` : ""}
       ${
         n
           ? `<div id="changeLevels" role="group" aria-label="Filter by severity">
        <button type="button" data-level="" aria-pressed="true">All ${n + report.omitted}</button>
        ${Object.entries(levels)
          .map(
            ([v, title]) =>
              `<button type="button" data-level="${v}" aria-pressed="false" ${!report.counts[v] ? "disabled" : ""}>${title} ${report.counts[v]}</button>`,
          )
          .join("")}
       </div>
       <div class="compare-search"><input type="search" aria-label="Search changes" id="changeSearch" autocomplete="off" placeholder="Find a change">
       <span role="status" id="changeCount"></span></div>
       <ul id="changes" aria-label="Contract findings"></ul>
       <p id="noChanges" hidden>No matching findings. Try another filter or search.</p>`
           : ""
       }
       <p class="cmp-foot">Downloads include every displayed finding, even when filtered. Use HTML to read or print offline. Review identifiers and verify both digests before sharing.</p>`;
    $("changeInputs").onclick = () => {
      input.hidden = false;
      refresh();
      $("baselineChoose").focus({ preventScroll: true });
      modal.scrollTop = 0;
      owner.scrollTop = 0;
    };
    $("reviewHTML").onclick = () =>
      sharing.download(
        new Blob([html], { type: "text/html;charset=utf-8" }),
        "hatch-comparison.html",
      );
    $("reviewDownload").onclick = () =>
      sharing.download(
        new Blob([JSON.stringify(report, null, 2) + "\n"], {
          type: "application/json",
        }),
        "hatch-comparison.json",
      );
    input.hidden = true;
    output.hidden = false;
    $("reviewTitle").focus({ preventScroll: true });
    modal.scrollTop = 0;
    $("compareBody").scrollTop = 0;
    if (!n) return;
    const toggles = Array.from($("changeLevels").querySelectorAll("button"));
    let selected = "";
    function draw() {
      const terms = $("changeSearch").value.trim().toLowerCase().split(/\s+/);
      const matching = report.changes.filter((c) => {
        if (selected && c.level !== selected) return false;
        const haystack = [
          levels[c.level],
          types[c.area],
          c.target,
          c.code,
          c.detail,
        ]
          .join(" ")
          .toLowerCase();
        return terms.every((t) => haystack.includes(t));
      });
      $("changes").innerHTML = matching
        .map(
          (c) => `<li data-severity="${esc(c.level)}">
       <strong>${esc(levels[c.level])}</strong>
       <div><code>${esc(c.target)}</code><p>${esc(c.detail)}</p><small>${esc(types[c.area])} · ${esc(c.code)}</small></div>
       </li>`,
        )
        .join("");
      $("changeCount").textContent = matching.length + " / " + n;
      $("noChanges").hidden = matching.length > 0;
    }
    for (const button of toggles)
      button.onclick = () => {
        selected = button.dataset.level;
        for (const b of toggles)
          b.setAttribute("aria-pressed", String(b === button));
        draw();
      };
    $("changeSearch").oninput = draw;
    draw();
  }
}

import { onboarding } from "../../internal/studio/web/onboarding.js";
import {
  esc,
  icon,
  illustration,
  dialog,
  walkthrough,
  installControls,
} from "../../internal/studio/web/visuals.js";

const $ = (id) => document.getElementById(id);
installControls({ themeStorageKey: "hatch.starter.theme" });
const go = "go run " + STARTER_MODULE;
const unavailable =
  "This browser couldn’t run the local generator. Use a recent browser with WebAssembly or open How to run for local Studio.";
// The form is usable while the browser is still parsing the embedded engine.
// Never send a partial runtime to the worker or replace a draft on completion.
function waitForGenerator() {
  const panel = $("preparing");
  return new Promise((resolve) => {
    const ready = () => {
      // Escape or "Keep editing" can close the dialog just before the
      // DOMContentLoaded event. In that case the close event wins.
      if (panel.open) panel.close("ready");
    };
    panel.returnValue = "";
    panel.addEventListener(
      "close",
      () => {
        document.removeEventListener("DOMContentLoaded", ready);
        resolve(panel.returnValue === "ready");
      },
      { once: true },
    );
    $("resume-edit").onclick = () => panel.close("edit");
    document.addEventListener("DOMContentLoaded", ready, { once: true });
    panel.showModal();
  });
}

async function render(_action, { create }) {
  if (document.readyState === "loading" && !(await waitForGenerator()))
    return { cancelled: true };
  if (!$("complete"))
    return {
      issue:
        "The generator download was interrupted. Check your connection and reopen the page to try again.",
    };
  return new Promise((resolve) => {
    let worker, timer;
    const finish = (result) => {
      clearTimeout(timer);
      worker?.terminate();
      resolve(result);
    };
    const fail = () => finish({ issue: unavailable });
    try {
      // A file opened from disk has an opaque origin in some browsers.
      // Use a fixed, bundled worker URL. Uploaded data is never part of it.
      worker = new Worker(
        "data:text/javascript;charset=utf-8," +
          encodeURIComponent(STARTER_WORKER),
      );
      worker.onerror = fail;
      worker.onmessageerror = fail;
      worker.onmessage = ({ data }) => {
        if (data.failed) return fail();
        if (data.issue) return finish({ issue: data.issue });
        const plan = JSON.parse(data.plan);
        finish({ ...plan, archive: data.archive });
      };
      timer = setTimeout(fail, 60000);
      worker.postMessage({
        engine: $("runtime").textContent,
        draft: JSON.stringify(create),
      });
    } catch {
      fail();
    }
  });
}
function download(file, body, type) {
  const a = document.createElement("a");
  a.download = file;
  a.href = URL.createObjectURL(new Blob([body], { type }));
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 30000);
}
function command(title, id) {
  return `<section class="code"><div class="row"><h3>${title}</h3>
 <button type="button" class="link" data-copy="${id}" aria-label="Copy ${title.toLowerCase()}">${icon("copy")}Copy</button></div>
 <pre tabindex="0" id="${id}"></pre></section>`;
}
function copyButtons() {
  for (const button of $("modal").querySelectorAll("[data-copy]")) {
    button.onclick = async () => {
      const code = $(button.dataset.copy),
        status = $("copy-message");
      status.textContent = "";
      try {
        await navigator.clipboard.writeText(code.textContent);
        status.textContent = "Copied. Paste into your terminal.";
        button.innerHTML = icon("check") + "Copied";
        setTimeout(() => (button.innerHTML = icon("copy") + "Copy"), 2000);
      } catch {
        code.focus();
        const selection = getSelection();
        const range = document.createRange();
        range.selectNodeContents(code);
        selection.removeAllRanges();
        selection.addRange(range);
        status.textContent = "Text selected. Use your device’s Copy command.";
      }
    };
  }
}
function help() {
  dialog(
    "How to run your service",
    `<p>Give it a name, choose fields or topics and download the ZIP. Open the extracted folder containing <code>go.mod</code>. The download includes tests and instructions for your own service.</p>
 ${walkthrough()}
 <p>Run <code>go version</code> in that terminal. Use Go 1.26 or later. SQLite also needs a C compiler and CGO. Uncheck <b>Keep records after restart</b> for a memory-only service.</p>
 <p>Need a different database, broker or more routes? Run the full Studio in a folder where you want to create a project. You can open a saved <code>hatch.yaml</code> there.</p>
 ${command("Open local Studio", "launch-studio")}
 <div id="copy-message" role="status"></div>`,
  );
  $("launch-studio").textContent = go + " studio";
  copyButtons();
}
function save(draft, plan) {
  download(plan.name + ".zip", plan.archive, "application/zip");
  const api = draft.features.api;
  const shared = draft.target === "shared" || draft.target === "kubernetes";
  const first = api ? plan.request : plan.sample;
  const preview = plan.first?.operation && !plan.first.publishes;
  const readiness = plan.request === "hatch request /readyz";
  dialog(
    "Run " + plan.name,
    `<p>Extract <b>${esc(plan.name)}.zip</b>. Open a terminal in the folder with <code>go.mod</code>. Use Go 1.26+${plan.cgo ? ", CGO and a C compiler" : ""}${shared ? " and Docker Compose for PostgreSQL" : ""}.</p>
 ${draft.target === "kubernetes" ? "<p>Use <code>deploy/README.md</code> for your cluster. You can try it locally first.</p>" : ""}
 ${draft.routes.some((r) => r.deliver_http) ? "<p>Use <code>hatch try</code> to preview. Local HTTPS deliveries wait in PostgreSQL until you supply a trusted recipient. See the delivery section of <code>README.md</code> before enabling it.</p>" : ""}
 <label id="runner" class="q-check"><input id="installed" type="checkbox" aria-describedby="runner-hint">Use my installed Hatch</label>
 <p class="hint" id="runner-hint" hidden>If your CLI doesn’t recognize a field, uncheck this box for the matching Go command.</p>
 ${command("Start the service", "run-local")}
 <p>Hatch picks free ports and saves keys in <code>.env</code>. Keep it private. Press <kbd>q</kbd> to stop the service.${shared ? " PostgreSQL keeps running until you stop it below." : ""}</p>
 ${
   first && api
     ? `<div class="q-first"><h3>Try it in the same terminal</h3>
 <p>When you see <b>running</b>, choose one way to test.</p>
 <p><kbd>t</kbd> Review a sample here. <kbd>Enter</kbd> sends it once using your local key. <kbd>Esc</kbd> cancels.</p>
 <p><kbd>o</kbd> Open the API explorer to edit the fields yourself. Check for <b>${esc(plan.name)}</b> before using the <code>HATCH_API_TOKEN</code> value from <code>.env</code>.</p>
 <p>${preview ? "Hatch-Contract: preview marks synthetic data. Replace the projection in internal/server/handler/apihandler before handling real requests."
   : readiness ? "This checks service readiness. Review the imported operations in README.md before connecting an application."
   : (draft.resources.length ? "HTTP 201 means a record was created." : "HTTP 202 means the message was accepted. Processing can still fail.") + " Press <kbd>f</kbd> to follow the message when available."}</p></div>
 <details class="q-extra"><summary>Use a second terminal instead</summary>
 <p>In the same folder, run this once while the service is running. ${shared && plan.first?.method !== "GET" ? "Repeat the key and body to see the same result. Use a new key for another write." : "It sends another request if you already used the console."}</p>${command("Send a request", "run-test")}</details>`
     : first
       ? `${command("Test the handler", "run-test")}
 <p>Open a second terminal in the same folder to run an isolated test. It won’t appear in the running dashboard.</p>`
       : ""
 }
 ${shared ? `<details class="q-extra"><summary>Stop the local database</summary>
 <p>Press <kbd>q</kbd> in the console first. Run this in the same folder to stop the containers. Docker keeps the database volume for your next session.</p>
 ${command("Stop Compose", "run-shutdown")}</details>` : ""}
 ${draft.target === "kubernetes" ? `<details class="q-extra"><summary>Plan a Kubernetes deployment</summary>
 <p>Check which credentials and database connections you’ll need. This reads the project locally and leaves your cluster untouched. Follow <code>deploy/README.md</code> to deploy.</p>
 ${command("Review cluster requirements", "run-cluster")}</details>` : ""}
 <details class="q-extra"><summary>Port already in use?</summary>
 <p>Leave your other projects running. Press <kbd>q</kbd> if this project’s console is open. In its folder run this once, then start the service again.</p>
 ${command("Find available ports", "run-ports")}
 <p>Hatch keeps existing keys and updates busy ports in <code>.env</code>. If your terminal overrides a port, change or unset that variable first.</p></details>
 <div id="copy-message" role="status"></div>
 <details class="q-extra"><summary>Where do I go next?</summary>
 ${walkthrough("run")}
 <p>Use <kbd>Tab</kbd> in the dev console to find your local addresses. ${api ? "In Live flow, use PROTOFLOW_OPERATIONS_READ_TOKEN from .env to follow a recent request." : "Use PROTOFLOW_OPERATIONS_READ_TOKEN from .env in the dashboard. "+(shared ? "The worker uses PostgreSQL." : "The default worker uses an in-process channel.")}</p>
 <p>Start with your event code in <code>handlers</code> and your business logic in <code>internal/usecase</code>. See <code>README.md</code> for local settings and tests. The ZIP includes <code>go.sum</code> and a GitHub Actions workflow.</p>
 <p>Inside a separate Go workspace, add the module to that workspace or use <code>GOWORK=off</code> for standalone commands.</p></details>`,
  );
  const commands = () => {
    const installed = $("installed").checked;
    $("runner-hint").hidden = !installed;
    const cli = installed ? "hatch" : go;
    $("run-local").textContent = cli + " dev" + (shared ? " --deps" : "");
    if (shared) $("run-shutdown").textContent = cli + " down";
    if (draft.target === "kubernetes") $("run-cluster").textContent = cli + " cluster";
    $("run-ports").textContent = cli + " setup --auto-ports";
    if (first) $("run-test").textContent = first.replace(/^hatch /, cli + " ");
  };
  $("installed").onchange = commands;
  commands();
  copyButtons();
}
$("licenses").onclick = () => {
  dialog("Software notices", '<pre id="licenses-text" tabindex="0"></pre>');
  $("licenses-text").textContent = $("notices").content.textContent;
};
onboarding({
  esc,
  icon,
  illustration,
  dialog,
  call: render,
  portable: {
    help,
    save,
    recipe: (plan) => download("hatch.yaml", plan.recipe, "application/yaml"),
  },
}).start({
  reserved_modules: RESERVED_MODULES,
  // This is a fixed screen selector. Never read a payload or a URL from it.
  openRequest: location.hash === "#request",
});

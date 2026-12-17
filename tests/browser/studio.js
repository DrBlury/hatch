// Start the real CLI with a private pipe. Invitations and credentials are
// asserted in memory, never printed, persisted as traces or sent as query data.
import {
  companion,
  expandedStack,
  guidedStart,
  originalService,
  reopenRequest,
} from "./onboarding.js";
import { reviewInventory } from "./api-import.js";
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import {
  copyFile,
  mkdir,
  mkdtemp,
  readFile,
  readdir,
  rename,
  rm,
  writeFile,
} from "node:fs/promises";
import { createServer } from "node:net";
import { servicePorts } from "./ports.js";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
const env = { ...process.env, GOWORK: "off" };
function child(binary, args, cwd, extra = {}) {
  const p = spawn(binary, args, {
    cwd,
    env: { ...env, ...extra },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let out = "";
  p.stdout.on("data", (chunk) => {
    if (out.length < 8192) out += chunk;
  });
  p.stderr.resume();
  const exit = once(p, "exit");
  return {
    p,
    output: () => out,
    close: async () => {
      if (p.exitCode !== null || p.signalCode !== null) return;
      p.kill("SIGTERM");
      const timer = setTimeout(() => p.kill("SIGKILL"), 6000);
      try {
        await exit;
      } finally {
        clearTimeout(timer);
      }
    },
  };
}
async function waitFor(check, msg, attempts = 150) {
  for (let i = 0; i < attempts; i++) {
    if (await check()) return;
    await delay(100);
  }
  throw Error(msg);
}
async function launchStudio(t, hatch, dir) {
  const session = child(hatch, ["studio", "--no-open"], dir);
  t.after(session.close);
  await waitFor(
    () => session.output().includes("Press Ctrl+C"),
    "Studio failed to start",
  );
  const url = session
    .output()
    .match(/http:\/\/127\.0\.0\.1:\d+\/#[a-zA-Z0-9_-]+/)?.[0];
  assert.ok(url, "missing Studio invitation");
  return { origin: new URL(url).origin, url, session };
}
const captures = process.env.HATCH_STUDIO_CAPTURES;
async function capture(p, tag, when) {
  await p.evaluate(() => document.fonts.ready);
  assert.ok(
    await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
    "horizontal overflow in " + when,
  );
  if (!captures || !tag.startsWith("chromium-")) return;
  await mkdir(captures, { recursive: true });
  await p.screenshot({
    path: join(captures, tag + "-" + when + ".png"),
    caret: "initial",
    fullPage:
      when !== "protobuf" &&
      when !== "attempts" &&
      !(await p.locator("dialog[open]").count()),
  });
}
const bearer = (token) => ({ Authorization: "Bearer " + token });
async function startDispatch(t, hatch, dir, webPage, allow, keys, tag) {
  const exe = join(
    dir,
    process.platform === "win32" ? "service.exe" : "service",
  );
  execFileSync(hatch, ["contracts"], { cwd: dir, env });
  execFileSync("go", ["build", "-mod=readonly", "-o", exe, "."], {
    cwd: dir,
    env,
  });
  // This project was created before the other Studio exercises. Use ports
  // chosen at launch instead of sending its test keys to an earlier address.
  const [httpPort, dashboardPort] = await servicePorts();
  const api = "http://127.0.0.1:" + httpPort;
  const web = "http://127.0.0.1:" + dashboardPort;
  allow.add(web);
  allow.add(api);
  const app = child(exe, [], dir, {
    APP_SERVER_PORT: String(httpPort),
    WEBUI_PORT: String(dashboardPort),
    METRICS_ENABLED: "false",
  });
  t.after(app.close);
  await waitFor(async () => {
    if (app.p.exitCode !== null) throw Error("generated service exited");
    if (!app.output().includes("Application API starting")) return false;
    try {
      const r = await fetch(api + "/readyz", {
        signal: AbortSignal.timeout(1000),
      });
      await r.text();
      return r.ok;
    } catch {
      return false;
    }
  }, "generated service was not ready");
  const reader = keys.PROTOFLOW_OPERATIONS_READ_TOKEN,
    writer = keys.PROTOFLOW_OPERATIONS_TOKEN;
  assert.equal(
    (
      await fetch(web + "/api/events", {
        headers: bearer(keys.HATCH_API_TOKEN),
      })
    ).status,
    401,
  );
  const wrong = await fetch(api + "/parcels/shop", {
    method: "POST",
    headers: { ...bearer(reader), "Content-Type": "application/json" },
    body: '{"sku":"blue","quantity":3}',
  });
  assert.equal(wrong.status, 401);
  const ids = [];
  for (const from of ["web", "shop"]) {
    const r = await fetch(api + "/parcels/" + from, {
      method: "POST",
      headers: {
        ...bearer(keys.HATCH_API_TOKEN),
        "Content-Type": "application/json",
      },
      body: JSON.stringify({ sku: "glaze-" + from, quantity: 3 }),
    });
    assert.equal(r.status, 202);
    assert.equal(r.headers.get("Hatch-Event"), "published");
    const id = r.headers.get("X-Request-ID");
    assert.ok(id);
    ids.push(id);
    await r.text();
    const events = web + "/api/events?correlation_id=" + encodeURIComponent(id);
    await waitFor(async () => {
      const resp = await fetch(events, { headers: bearer(reader) });
      assert.equal(resp.status, 200);
      const data = await resp.json();
      assert.ok(data.dlq_supported && !data.can_replay);
      assert.ok(!JSON.stringify(data).includes("glaze-"));
      const topics = data.items
        .filter((e) => e.kind === "processed")
        .map((e) => e.topic);
      return ["orders." + from, "stock.reserve", "audit.orders"].every((x) =>
        topics.includes(x),
      );
    }, "missing correlated stock or audit delivery from " + from);
  }
  assert.notEqual(ids[0], ids[1]);
  await webPage.goto(web);
  await webPage.getByRole("link", { name: "Live flow" }).click();
  await webPage.locator("#token").fill(writer);
  await webPage.getByRole("button", { name: "Unlock", exact: true }).click();
  await webPage
    .getByRole("button", { name: "Follow correlation " + ids[0], exact: true })
    .first()
    .click();
  await webPage.locator("#flowTitle").filter({ hasText: "timeline" }).waitFor();
  for (const topic of ["orders.web", "stock.reserve", "audit.orders"])
    await webPage.locator(".lane").filter({ hasText: topic }).waitFor();
  assert.equal(await webPage.locator("#access").textContent(), "Operator");
  await capture(webPage, tag, "fanout");
  await webPage.getByRole("link", { name: "Dead letters" }).click();
  await webPage.locator("#topic").selectOption("orders.web");
  await webPage
    .locator("#queue")
    .filter({ hasText: "No messages waiting" })
    .waitFor();
  await webPage.locator("#lock").click();
  await app.close();
}

async function checkStudioChoices(p, click, ready) {
  await click("tab:templates");
  // Catalog rows are actual editable entries. Changing the stack must
  // preserve a deliberate removal, including an empty catalog.
  await click("starter:catalog");
  await click("step:1");
  await ready();
  const prior = await p.locator("#transport").inputValue();
  await p.locator("#d-target-kubernetes").check();
  await ready();
  assert.ok(await p.locator("#transport").isDisabled());
  assert.equal(await p.locator("#transport").inputValue(), "postgres");
  assert.ok(await p.locator("#database").isDisabled());
  assert.ok(await p.locator("#features-metrics").isDisabled());
  assert.equal(await p.locator("#kv option[value=memory]").count(), 0);
  await p.locator("#features-workflows").check();
  await ready();
  await p.locator("#d-scaling").selectOption("queue");
  await ready();
  assert.match(await p.locator("#d-pool-size").textContent(), /1–8 workers · up to 80/);
  await p.locator("#d-pool summary").click();
  await p.locator("#d-budget").fill("64");
  assert.equal(await p.locator("#d-budget-flag").innerText(), "--set worker.scaling.maxReplicas=4");
  await click("step:2");
  await p.locator("#routes-0-deliver_http").check();
  await ready();
  assert.ok(await p.locator("#routes-0-publish").isDisabled());
  await p.locator("#routes-0-subscription").fill("dispatch");
  assert.equal(await p.locator("#routes-0-delivery_policy").inputValue(), "review");
  assert.equal(await p.locator("#routes-0-recipient").inputValue(), "inventory");
  await p.locator("#routes-0-delivery_mode").selectOption("shared");
  assert.equal(await p.locator("#routes-0-recipient").count(), 0);
  await p.locator("#routes-0-delivery_mode").selectOption("named");
  await p.locator("#routes-0-recipient").fill("warehouse");
  await p.locator("#routes-0-delivery_action").fill("reserve-v1");
  await p.locator("#routes-0-delivery_fields").fill("id=record.id");
  await p.locator("#routes-0-delivery_policy").selectOption("idempotent");
  await p.locator("#routes-0-delivery_attempts").selectOption("3");
  await p.locator("#routes-0-delivery_timeout").fill("2s");
  await p.locator("#routes-0-delivery_lookup").check();
  await ready();
  await click("step:4");
  await ready();
  const destination = await p.locator("#form .code pre").textContent();
  assert.match(destination, /subscription: dispatch/);
  assert.match(destination, /workflows: true/);
  assert.match(destination, /recipient: warehouse/);
  assert.match(destination, /delivery_action: reserve-v1/);
  assert.match(destination, /delivery_fields: id=record.id/);
  assert.match(destination, /delivery_policy: idempotent/);
  assert.match(destination, /delivery_attempts: 3/);
  assert.match(destination, /delivery_timeout: 2s/);
  assert.match(destination, /delivery_lookup: true/);
  await click("step:2");
  await p.locator("#routes-0-delivery_policy").selectOption("review");
  assert.equal(await p.locator("#routes-0-delivery_attempts").count(), 0);
  await p.locator("#routes-0-subscription").fill("");
  await ready();
  await click("step:1");
  assert.ok(await p.locator("#d-target-local").isDisabled());
  await click("step:2");
  await p.locator("#routes-0-deliver_http").uncheck();
  await ready();
  await click("step:3");
  assert.ok(await p.locator("#runtime-auth").isDisabled());
  assert.equal(await p.locator("#runtime-auth").inputValue(), "bearer");
  assert.ok(await p.locator("#runtime-settings-poison-queue").isDisabled());
  const stops = p.locator("#runtime-settings-max-interruptions");
  assert.ok(await stops.isDisabled());
  await p.locator("#runtime-operations").selectOption("replay");
  await ready();
  await p.locator("#more-settings > summary").click();
  await stops.fill("3");
  await ready();
  await click("step:4");
  await ready();
  assert.match(await p.locator(".q-decision").innerText(), /KEDA/);
  assert.match(await p.locator("#form .code pre").textContent(), /scaling: queue/);
  assert.match(await p.locator(".q-decision").innerText(), /3 consecutive lost leases/);
  await click("step:1");
  await p.locator("#d-target-local").check();
  await ready();
  assert.equal(await p.locator("#transport").inputValue(), prior);
  assert.equal(await p.locator("#features-workflows").count(), 0);
  await click("step:2");
  await ready();
  assert.equal(await p.locator("#resources-0-name").inputValue(), "Product");
  assert.equal(await p.locator("#routes-0-name").inputValue(), "Inventory");
  // Dropping the final handler must not leave the user with a hidden,
  // invalid KEDA choice. The API remains deployable on its own.
  await click("step:1");
  await p.locator("#d-target-kubernetes").check();
  await p.locator("#d-scaling").selectOption("idle");
  await ready();
  await click("step:2");
  await click("remove:routes:0");
  await ready();
  await click("step:1");
  assert.ok(await p.locator("#d-traffic").isHidden());
  assert.match(await p.locator("#d-pool-size").textContent(), /0 workers · up to 16/);
  await p.locator("#d-pool summary").click();
  await p.locator("#d-budget").fill("16");
  assert.equal(await p.locator("#d-budget-flag").innerText(), "--set connections.application=2,connections.queue=3");
  assert.match(await p.locator("#d-target-hint").innerText(), /stays queued/);
  await click("step:4");
  await ready();
  assert.doesNotMatch(await p.locator("#form .code pre").textContent(), /scaling: (idle|queue)/);
  await p.locator(".q-decision").filter({ hasText: "API only" }).waitFor();
  await click("step:1");
  await p.locator("#d-target-local").check();
  await ready();
  await click("step:2");
  await click("remove:resources:0");
  await ready();
  await click("step:1");
  await click("profile:full");
  await ready();
  await click("step:4");
  const empty = await p.locator("#form .code pre").textContent();
  assert.match(empty, /handlers: \[\]/);
  assert.match(empty, /resources: \[\]/);
  await click("step:1");
  await click("profile:local");
  await click("step:0");
  await click("starter:cache");
  await click("step:1");
  await ready();
  assert.equal(await p.locator('#kv option[value="none"]').count(), 0);
  await p.locator("#kv").selectOption("redis");
  await ready();
  assert.ok(await p.locator("#features-kv_api").isChecked());
  assert.ok(await p.locator("#features-kv_api").isDisabled());
  // Optional MongoDB still has a configurable port. Changing an unrelated
  // feature must not lose the override.
  await p.locator("#database").selectOption("optional");
  await click("step:3");
  await p.locator("#runtime-ports-db").fill("27823");
  await ready();
  await click("step:1");
  await p.locator("#tools-mailpit").check();
  await ready();
  await click("step:3");
  assert.equal(await p.locator("#runtime-ports-db").inputValue(), "27823");
  await click("step:0");
  await click("tab:cases");
  await click("starter:inventory");
  await click("step:1");
  await ready();
  assert.deepEqual(
    await p
      .locator("#database option")
      .evaluateAll((opts) => opts.map((o) => o.value)),
    ["sqlite", "postgres"],
  );
  await click("profile:backend");
  await ready();
  await click("step:3");
  await p.locator("#runtime-ports-api").fill("8181");
  await ready();
  await click("step:1");
  // Exercise an actual in-flight profile preview, independently of machine speed.
  let release;
  const gate = new Promise((resolve) => {
    release = resolve;
  });
  const hold = async (route) => {
    await gate;
    return route.fallback();
  };
  await p.route("**/api/preview", hold);
  try {
    await click("profile:full");
    await p.keyboard.press("Alt+Digit4");
    await p.locator("#secrets").waitFor();
    assert.equal(await p.locator("#runtime-ports-api").count(), 0);
  } finally {
    release();
    await p.unroute("**/api/preview", hold);
  }
  await ready();
  assert.equal(
    await p.locator("#runtime-ports-mailpit").getAttribute("placeholder"),
    "8025",
  );
  assert.equal(
    await p.locator("#runtime-ports-api").getAttribute("placeholder"),
    "8080",
  );
  await click("step:1");
  await click("profile:local");
  await ready();
  await click("step:0");
}

// Compare the active plan and two actual CLI archives. Verify the JSON
// download even with filters active, so sharing never drops a finding.
async function compareContracts(
  p,
  click,
  hatch,
  root,
  temp,
  tag,
  archive,
  pin,
) {
  const l = (selector) => p.locator(selector);
  const review = l("#form .code pre");
  const original = await review.allTextContents();
  assert.equal(original.length, 2);
  const close = async () => {
    await l("#dialog").waitFor({ state: "hidden" });
    assert.deepEqual(await review.allTextContents(), original);
    assert.deepEqual(await readdir(root), []);
  };
  await click("compare");
  assert.equal(await l("#candidateFile").count(), 0);
  assert.ok(await l("#runCompare").isDisabled());
  await l("#baselineFile").setInputFiles(archive);
  await l("#baselinePin").fill(pin);
  await l("#runCompare").click();
  await l("#reviewTitle").filter({ hasText: "Identical ZIPs" }).waitFor();
  assert.deepEqual(await l("#compareOutput code").allTextContents(), [
    pin,
    pin,
  ]);
  await p.keyboard.press("Escape");
  await close();

  const cli = (...args) =>
    execFileSync(hatch, args, { cwd: temp, env, encoding: "utf8" });
  const yaml = await readFile(
    new URL("../../examples/parcel-scans.yaml", import.meta.url),
    "utf8",
  );
  await writeFile(
    join(temp, "proposed.yaml"),
    yaml.replace("labels:array:max=8", "labels:array:max=2"),
  );
  cli("bundle", "released.zip", "--from", "example:parcel-scans");
  cli("bundle", "proposed.zip", "--from", "proposed.yaml");
  const report = JSON.parse(
    cli("bundle", "compare", "released.zip", "proposed.zip", "--json"),
  );
  await l("#compareBundles").click();
  const baseline = l("#baselinePin");
  const candidate = l("#candidatePin");
  assert.equal(await baseline.inputValue(), "");
  await l("#baselineFile").setInputFiles(join(temp, "released.zip"));
  await l("#candidateFile").setInputFiles({
    name: "unreadable.zip",
    mimeType: "application/zip",
    buffer: Buffer.from("PRIVATE_TEST_DATA"),
  });
  await l("#runCompare").click();
  const issue = l("#compareError");
  await issue.filter({ hasText: "candidate ZIP" }).waitFor();
  assert.doesNotMatch(await issue.textContent(), /PRIVATE_TEST_DATA/);
  await l("#candidateFile").setInputFiles(join(temp, "proposed.zip"));
  await candidate.fill(report.candidate.sha256);
  await baseline.fill("0".repeat(64));
  await l("#runCompare").click();
  await issue.filter({ hasText: "baseline SHA-256" }).waitFor();
  await baseline.fill(report.baseline.sha256);
  await l("#swapInputs").click();
  assert.equal(await candidate.inputValue(), report.baseline.sha256);
  assert.equal(await baseline.inputValue(), report.candidate.sha256);
  assert.equal(await l("#baselineChoose b").textContent(), "proposed.zip");
  await l("#swapInputs").click();
  await l("#runCompare").click();
  await l("#reviewTitle").filter({ hasText: "Review required" }).waitFor();
  assert.equal(await l("#changes li[data-severity=risk]").count(), 3);
  assert.equal(
    await l("#compareOutput samp").first().textContent(),
    report.baseline.sha256.slice(0, 12),
  );
  await capture(p, tag, "comparison");
  const search = l("#changeSearch");
  await search.fill("scans.pickup LABELS");
  assert.equal(await l("#changes li").count(), 1);
  await l("#changeLevels button[data-level=info]").click();
  assert.ok(await l("#noChanges").isVisible());
  await search.fill("");
  assert.equal(await l("#changes li[data-severity=info]").count(), 1);
  const saving = p.waitForEvent("download");
  await l("#reviewDownload").click();
  const saved = await saving;
  assert.equal(saved.suggestedFilename(), "hatch-comparison.json");
  assert.deepEqual(
    JSON.parse(await readFile(await saved.path(), "utf8")),
    report,
  );
  const savingPage = p.waitForEvent("download");
  await l("#reviewHTML").click();
  const pageFile = await savingPage;
  assert.equal(pageFile.suggestedFilename(), "hatch-comparison.html");
  const page = await readFile(await pageFile.path(), "utf8");
  assert.equal(
    page,
    cli("bundle", "compare", "released.zip", "proposed.zip", "--html"),
  );
  assert.match(page, /scans\.pickup/);
  assert.doesNotMatch(page, /<script|127\.0\.0\.1|PRIVATE_TEST_DATA/);
  await l("#changeInputs").click();
  assert.equal(await baseline.inputValue(), report.baseline.sha256);
  assert.equal(await l("#changes").count(), 0);
  assert.ok(await l("#runCompare").isEnabled());
  await l("#close").click();
  await close();
}

// Check a shared design in both directions. The original applies only after
// loading the downloaded ZIP, so this also exercises a real imported service.
async function transfer(p, click, ready, hatch, root, temp, tag, yaml, live) {
  const l = (selector) => p.locator(selector);
  const download = p.waitForEvent("download");
  await click("bundle");
  const zip = await download;
  assert.equal(zip.suggestedFilename(), "parcel-desk.zip");
  const archive = join(temp, "shared.zip");
  await zip.saveAs(archive);
  const pin = await l(".digest code").textContent();
  const report = JSON.parse(
    execFileSync(
      hatch,
      ["bundle", "verify", archive, "--sha256", pin, "--json"],
      { cwd: temp, env, encoding: "utf8" },
    ),
  );
  assert.equal(report.sha256, pin);
  assert.equal(report.topics, 5);
  assert.equal(report.files, 5);
  await compareContracts(p, click, hatch, root, temp, tag, archive, pin);
  await click("step:0");
  const name = l("#name");
  await name.fill("local-draft");
  await ready();
  await l("#openRecipe").click();
  await l("#pasteChoice").click();
  await l("#pasteRecipe").fill("TOKEN=SHOULD_NEVER_BE_ECHOED");
  await l("#checkSource").click();
  await l("#importIssue").waitFor();
  assert.doesNotMatch(
    await l("#importIssue").textContent(),
    /SHOULD_NEVER_BE_ECHOED/,
  );
  await l("#pasteRecipe").fill(yaml);
  await l("#checkSource").click();
  await l("#useRecipe").click();
  await ready();
  assert.equal(await name.inputValue(), "parcel-desk");
  await click("undo");
  await ready();
  assert.equal(await name.inputValue(), "local-draft");
  await l("#openRecipe").click();
  await l("#sourceFile").setInputFiles(archive);
  await l("#zipPin").fill("0".repeat(64));
  await l("#checkSource").click();
  await l("#importIssue").filter({ hasText: "does not match" }).waitFor();
  assert.equal(await name.inputValue(), "local-draft");
  await l("#zipPin").fill(pin);
  await l("#checkSource").click();
  await l("#importReview .pill")
    .filter({ hasText: "SHA-256 matched" })
    .waitFor();
  await l("#importReview summary").click();
  const find = l("#importReview input");
  await find.fill("audit");
  assert.equal(await l("#importReview li:visible").count(), 3);
  await capture(p, tag, "handoff");
  await find.fill("missing-term");
  assert.equal(await l("#importReview li:visible").count(), 0);
  await l("#importBack").click();
  assert.equal(await l("#zipPin").inputValue(), pin);
  await l("#checkSource").click();
  await l("#useRecipe").click();
  await ready();
  await click("step:2");
  assert.equal(
    await l("#routes-0-consume").inputValue(),
    "orders.web, orders.shop",
  );
  assert.equal(await l("#inputs-1-path").inputValue(), "/parcels/shop");
  await click("step:3");
  // The offline switch is local to this generation, not part of the recipe.
  if (!live) await l("#offline").check();
  await ready();
  await click("next");
  await ready();
  assert.equal(await l("#form .code pre").textContent(), yaml);
  assert.deepEqual(await readdir(root), []);
  return archive;
}

async function editContract(p, click, ready, tag) {
  const l = (selector) => p.locator(selector);
  await l("#openRecipe").click();
  await l("#sourceFile").setInputFiles(
    fileURLToPath(new URL("../../examples/parcel-scans.yaml", import.meta.url)),
  );
  await l("#checkSource").click();
  await l("#useRecipe").click();
  await ready();
  await click("step:2");
  const kind = l("#routes-0-type");
  const binding = l("#routes-0-proto_type");
  assert.equal(await kind.inputValue(), "proto");
  assert.equal(await binding.inputValue(), "ParcelScan");
  await binding.scrollIntoViewIfNeeded();
  await capture(p, tag, "protobuf");
  await kind.selectOption("json");
  assert.equal(await binding.count(), 0);
  await kind.selectOption("proto");
  assert.equal(await binding.inputValue(), "");
  await binding.selectOption("ParcelScan");
  await ready();
  await click("step:4");
  assert.match(
    await l("#form .code pre").textContent(),
    /proto_type: ParcelScan/,
  );
  await click("step:0");
  await click("undo");
  await ready();
  await l("#openRecipe").click();
  await l("#sourceFile").setInputFiles(
    fileURLToPath(new URL("../../examples/fulfillment.yaml", import.meta.url)),
  );
  await l("#checkSource").click();
  await l("#useRecipe").click();
  await ready();
  await click("step:2");
  await l("#customHTTP > summary").click();
  await p.keyboard.press("/");
  await l("#find").fill("endpoint shipments.in");
  assert.equal(await l("#results button").count(), 1);
  await l("#find").press("Enter");
  await l("#endpoints-0-name:focus").waitFor();
  assert.equal(await l("#schemas-0-name").inputValue(), "Shipment");
  assert.equal(
    await l("#endpoints-0-summary").inputValue(),
    "Send a shipment notification",
  );
  assert.equal(await l("#endpoints-0-request").inputValue(), "Shipment");
  assert.ok(await l("#endpoints-0-request_body").isChecked());
  assert.ok(await l("#endpoints-0-request_body").isDisabled());
  await click("add:schemas");
  await l("#schemas-1-name").fill("ShipmentStatus");
  await l("#schemas-1-type").selectOption("responses");
  await l("#schemas-1-properties").fill("status:string:required");
  await click("add:endpoints");
  await l("#endpoints-1-name").fill("LookUp");
  await l("#endpoints-1-path").fill("/shipments/{id}");
  await l("#endpoints-1-response").fill("ShipmentStatus");
  await l("#endpoints-1-operation_id").fill("trackShipment");
  await ready();
  await capture(p, tag, "http-editor");
  await click("step:4");
  await l("#form .inventory summary").click();
  await l("#form .inventory input").fill("trackShipment GET");
  await l("#form .inventory li:visible")
    .filter({ hasText: "/shipments/{id}" })
    .waitFor();
  await click("step:0");
  await click("undo");
  await ready();
}

// An application outside Hatch calls the generated sibling with its own
// net/http code. Follow it in Live flow without copying an identifier.
async function runCompanion(t, p, hatch, dir, allow) {
  const cwd = join(dir, "repair-desk");
  const bin = join(
    cwd,
    process.platform === "win32" ? "companion.exe" : "companion",
  );
  const links = await p
    .locator(".service-links a")
    .evaluateAll((anchors) => anchors.map((a) => a.href));
  const saved = await readFile(join(cwd, ".env"), "utf8");
  const keys = generatedKeys(saved);
  execFileSync("go", ["build", "-mod=readonly", "-o", bin, "."], { cwd, env });
  // companion() has checked all three links against the saved configuration.
  // Those addresses may be occupied after the build. Keep their routes and
  // fragments, but isolate this process and its clients on fresh ports.
  const [httpPort, dashboardPort] = await servicePorts();
  const ports = {
    APP_SERVER_PORT: String(httpPort),
    WEBUI_PORT: String(dashboardPort),
    METRICS_ENABLED: "false",
  };
  const [explorer, flow, events] = links.map((link, index) => {
    const url = new URL(link);
    url.port = index === 1 ? ports.WEBUI_PORT : ports.APP_SERVER_PORT;
    return url;
  });
  const api = explorer.origin;
  allow.add(api);
  allow.add(flow.origin);
  const running = child(bin, [], cwd, ports);
  t.after(running.close);
  try {
    await waitFor(async () => {
      if (running.p.exitCode !== null) throw Error("companion exited");
      if (!running.output().includes("Application API starting")) return false;
      return fetch(api + "/readyz", { signal: AbortSignal.timeout(1000) }).then(
        async (r) => {
          await r.text();
          return r.ok;
        },
        () => false,
      );
    }, "companion did not start");
    // Run the two commands under our control without evaluating shell text
    // from either the site or the developer's module.
    const sample = (
      await p.locator("#form .code pre").nth(1).textContent()
    ).split("\n")[1];
    const args = sample.match(
      /^hatch request POST (\/v2\/repairs) -i --data '([^']+)'$/,
    );
    assert.ok(args);
    const out = execFileSync(
      hatch,
      ["request", "POST", args[1], "-i", "--data", args[2]],
      { cwd, env: { ...env, ...ports }, encoding: "utf8" },
    );
    assert.match(out, /202 Accepted/);
    const request = (machine) =>
      fetch(api + args[1], {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: "Bearer " + keys.HATCH_API_TOKEN,
        },
        body: JSON.stringify({ machine, hours: 2 }),
      }).then(async (response) => {
        await response.arrayBuffer();
        return response.status;
      });
    assert.equal(await request("  "), 400);
    assert.equal(await request("\u3000\u00A0"), 400);
    assert.equal(await request("x".repeat(16 * 1024)), 413);
    const id = execFileSync("go", ["run", "."], {
      cwd: dir,
      env: { ...env, LOCAL_API: api, LOCAL_KEY: keys.HATCH_API_TOKEN },
      encoding: "utf8",
      timeout: 60000,
    }).trim();
    assert.match(id, /^[A-Z0-9]{26}$/);
    assert.ok(!out.includes(id));
    await p.goto(flow.href);
    await p.locator("#token").fill(keys.PROTOFLOW_OPERATIONS_READ_TOKEN);
    await p.getByRole("button", { name: "Unlock", exact: true }).click();
    await p.locator("#requests button").filter({ hasText: id }).press("Enter");
    for (const topic of ["repairs.queue", "repairs.audit", "repairs.notify"])
      await p.locator(".lane").filter({ hasText: topic }).waitFor();
    assert.ok(!(await p.locator("body").innerText()).includes("lathe"));
    await p.locator("#lock").click();
    assert.equal(await p.locator("#requests button").count(), 0);
    await p.goto(explorer.href);
    await p.locator("#fields").waitFor();
    assert.equal(await p.locator("#path").textContent(), "/v2/repairs");
    await p.getByLabel("hours", { exact: true }).fill("2");
    await p.locator("#token").fill(keys.HATCH_API_TOKEN);
    await p.locator("#send").click();
    await p.locator("#status").filter({ hasText: "202" }).waitFor();
    await p.locator("#token").fill("");
    await p.goto(events.href);
    await p.locator("#filter").fill("repairs.queue");
    await p.locator("#address").waitFor();
  } finally {
    await running.close();
    assert.ok(
      (await readFile(join(cwd, ".env"), "utf8")) === saved,
      "the companion exercise changed the local environment",
    );
  }
}

function generatedKeys(raw) {
  return Object.fromEntries(
    [...raw.matchAll(/^([A-Z_]+)=([0-9a-f]{64})$/gm)].map(([, k, v]) => [k, v]),
  );
}

async function resolveBusyPort(t, hatch, dir, p, allow, ready, click, tag) {
  const cmd = (...args) =>
    execFileSync(hatch, args, { cwd: dir, env, encoding: "utf8" });
  const blocker = createServer((socket) => socket.destroy());
  try {
    blocker.listen(0, "127.0.0.1");
    await once(blocker, "listening");
    const busy = String(blocker.address().port);
    cmd("setup", "--port", "api=" + busy, "--auto-ports");
    const file = join(dir, ".env");
    const before = await readFile(file, "utf8");
    const local = await launchStudio(t, hatch, dir);
    allow.add(local.origin);
    await p.goto(local.url);
    await ready();
    assert.equal(
      await p.locator("#local-ports-api").getAttribute("placeholder"),
      busy,
    );
    assert.ok(!(await p.locator("#local-auto").isChecked()));
    // Another developer or a Compose test can start a broker during this
    // review. Pin the non-API fields so only our listener can affect the plan.
    const fixed = p.locator('input[id^="local-ports-"]:not(#local-ports-api)');
    assert.ok((await fixed.count()) >= 4);
    for (const field of await fixed.all()) {
      await field.fill(await field.getAttribute("placeholder"));
    }
    await p.locator("#local-auto").check();
    const changes = p
      .locator("#changes .port-changes li")
      .filter({ hasText: "API" });
    await changes.waitFor();
    assert.ok((await changes.innerText()).includes(busy));
    assert.equal(await changes.locator("b").innerText(), "Free port on save");
    assert.ok(
      (await readFile(file, "utf8")) === before,
      "preview changed the existing project",
    );
    await changes.scrollIntoViewIfNeeded();
    await capture(p, tag, "busy");
    // Make the preview stale without touching the service or its private file.
    await new Promise((resolve) => blocker.close(resolve));
    await click("apply");
    await p
      .locator("#note")
      .filter({ hasText: "available ports changed" })
      .waitFor();
    assert.ok(
      (await readFile(file, "utf8")) === before,
      "stale port review was applied",
    );
    assert.ok(await p.locator("#local-auto").isChecked());
    await click("recheck");
    await p
      .locator("#changes:focus")
      .filter({ hasText: "No ports need to move" })
      .waitFor();
    assert.ok(await p.locator('[data-action="apply"]').isDisabled());
    await p.locator("#local-auto").uncheck();
    blocker.listen(Number(busy), "127.0.0.1");
    await once(blocker, "listening");
    await p.locator("#local-auto").check();
    await changes.waitFor();
    await click("apply");
    await p.locator("#heading").filter({ hasText: "Settings saved" }).waitFor();
    const after = await readFile(file, "utf8");
    const moved = String(JSON.parse(cmd("config", "--json")).ports.api);
    assert.notEqual(moved, busy);
    assert.ok(
      after ===
        before.replace("APP_SERVER_PORT=" + busy, "APP_SERVER_PORT=" + moved),
      "settings outside the reviewed port changed",
    );
    assert.ok(Object.keys(generatedKeys(before)).length >= 5);
    assert.ok(
      JSON.stringify(generatedKeys(before)) ===
        JSON.stringify(generatedKeys(after)),
      "port change rotated credentials",
    );
    const saved = p
      .locator("#form .port-changes li")
      .filter({ hasText: "API" });
    assert.ok((await saved.innerText()).includes(busy));
    assert.equal(await saved.locator("b").innerText(), moved);
    await capture(p, tag, "saved-ports");
    const run = p
      .locator("#form details")
      .filter({ has: p.locator(".service-links") })
      .first();
    await run.locator("summary").first().click();
    const link = await p
      .locator(".service-links a")
      .first()
      .getAttribute("href");
    assert.equal(new URL(link).port, moved);
    await p.locator(".port-help summary").click();
    assert.match(
      await p.locator(".port-help").innerText(),
      /hatch down.*\n.*hatch setup --auto-ports/s,
    );
  } finally {
    if (blocker.listening) blocker.close();
  }
}

export async function testStudio(t, browser, hatch, name, width) {
  const temp = await mkdtemp(join(tmpdir(), "hatch-browser-studio-"));
  t.after(() => rm(temp, { recursive: true, force: true }));
  const root = join(temp, "services");
  await mkdir(root);
  const tag = name + "-" + width;
  const studio = await launchStudio(t, hatch, root);
  const allow = new Set([studio.origin]);
  const ctx = await browser.newContext({
    viewport: { width, height: width > 600 ? 944 : 725 },
    colorScheme: width > 600 ? "light" : "dark",
    reducedMotion: "reduce",
    acceptDownloads: true,
  });
  t.after(() => ctx.close());
  const p = await ctx.newPage();
  p.setDefaultTimeout(15500);
  let leaks = false;
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.name));
  p.on("console", (m) => {
    if (
      m.type() === "error" &&
      /content security policy|script-src|style-src/i.test(m.text())
    )
      errors.push("CSP");
  });
  await p.route("**/*", (route) => {
    const u = new URL(route.request().url());
    if (!allow.has(u.origin) || u.href.includes(studio.url.split("#")[1])) {
      leaks = true;
      return route.abort();
    }
    return route.continue();
  });
  const click = (key) =>
    p
      .locator('[data-action="' + key + '"]')
      .first()
      .click();
  const ready = async () => {
    await p.locator("#validity").filter({ hasText: "Ready" }).waitFor();
    assert.equal(await p.locator("#note").textContent(), "");
  };
  const clean = async () => {
    assert.ok(!leaks);
    assert.deepEqual(errors, []);
    assert.equal(
      await p.evaluate(() => localStorage.length + sessionStorage.length),
      0,
    );
  };
  await p.goto(studio.url);
  await p.locator("#q-name").waitFor();
  assert.ok(p.url() === studio.origin + "/", "invitation still in address bar");
  await capture(p, tag, "start");
  await reviewInventory(p, false, (when) => capture(p, tag, when));
  for (let i = 0; i < 2; i++) await p.locator('[data-quick="back"]').click();
  assert.equal(await p.locator("#q-name").inputValue(), "");
  await p.locator("#theme").click();
  await p.locator("#theme").click();
  await p.locator("#help").press("Enter");
  await p.locator("#dialog").waitFor();
  const help = p.locator("#modal .q-walkthrough");
  assert.deepEqual(
    await help.evaluateAll((links) => links.map((a) => a.href)),
    ["https://csr.sh/hatch/guide", "https://csr.sh/hatch/guide#compare"],
  );
  assert.ok(
    await help.evaluateAll((links) =>
      links.every(
        (a) =>
          a.target === "_blank" &&
          a.rel === "noopener noreferrer" &&
          a !== document.activeElement,
      ),
    ),
  );
  assert.equal(await p.locator(".q-guide details[open]").count(), 0);
  await p.getByText("What can I paste?", { exact: true }).press("Enter");
  await help.last().waitFor();
  const last = p.getByText("Keyboard and session", { exact: true });
  await last.press("Enter");
  await p.waitForFunction(() => {
    const dialog = document.querySelector("#dialog").getBoundingClientRect();
    const question = document.querySelector(
      ".q-guide details:last-child summary",
    );
    const answer = question.nextElementSibling.getBoundingClientRect();
    return (
      question === document.activeElement &&
      question.parentElement.open &&
      question.getBoundingClientRect().top >= dialog.top &&
      answer.bottom <= dialog.bottom
    );
  });
  await p.keyboard.press("Escape");
  await p.locator("#help:focus").waitFor();
  await reopenRequest(p, "#help");
  await reopenRequest(p, "#compareBundles");
  await reopenRequest(p, '[data-quick="library"]');
  await guidedStart(p, click, ready, (when) => capture(p, tag, when));
  await checkStudioChoices(p, click, ready);
  await click("library");
  const search = p.locator("#sampleQuery");
  assert.ok((await p.locator("#sampleList button").count()) >= 11);
  await capture(p, tag, "examples");
  await search.fill("missing-term");
  assert.equal(await p.locator("#sampleList button").count(), 0);
  await search.fill("sqlite proto");
  assert.equal(await p.locator("#sampleList button").count(), 1);
  await search.press("Enter");
  await p
    .locator("#serviceLabel")
    .filter({ hasText: "parcel-scans" })
    .waitFor();
  await p.locator("#importBack").click();
  await p.locator('button[data-sample="parcel-scans"]:focus').press("Enter");
  await p.locator("#useRecipe").click();
  await ready();
  assert.equal(await p.locator("#name").inputValue(), "parcel-scans");
  await click("undo");
  await ready();
  await editContract(p, click, ready, tag);
  await p.locator("#name").fill("../oops");
  await click("next");
  await p.locator("#note").filter({ hasText: "project name" }).waitFor();
  assert.ok(
    await p
      .locator('#name:focus[aria-invalid="true"][aria-describedby="note"]')
      .count(),
  );
  await capture(p, tag, "name-error");
  await p.locator("#name").fill("parcel-desk");
  await click("next");
  await p.locator("#transport").selectOption("sqlite");
  await p.locator("#runtime-operations").selectOption("replay");
  await ready();
  await capture(p, tag, "stack");
  await click("next");
  await capture(p, tag, "route-map");
  await click("add:routes");
  await p.locator("#routes-0-name:focus").waitFor();
  await click("remove:routes:0");
  await p.locator('[data-action="add:routes"]:focus').waitFor();
  await click("demo");
  await ready();
  await p.locator("#findRoute").click();
  await p.locator("#find").fill("audit");
  assert.equal(await p.locator("#results button").count(), 2);
  await capture(p, tag, "route-finder");
  await p.keyboard.press("ArrowDown");
  await p.keyboard.press("ArrowDown");
  await p.keyboard.press("Enter");
  await p.locator("#routes-2-name:focus").waitFor();
  await p.locator("#routes-0-publish").fill("stock.reserve, orders.shop");
  await p.locator("#note").filter({ hasText: "loop" }).waitFor();
  await p.locator("#routes-0-publish").fill("stock.reserve, audit.orders");
  await ready();
  await click("next");
  const queue = p.locator("#runtime-settings-poison-queue");
  await p.locator("#active-settings summary").click();
  assert.equal(
    await p.locator("#runtime-settings-sql-max-deliver").inputValue(),
    "1",
  );
  assert.match(
    await p.locator("#sql-attempts").innerText(),
    /1 SQL delivery × 6 handler calls = 6 calls/,
  );
  assert.ok(await queue.isDisabled());
  await p.locator("#runtime-operations").selectOption("read");
  await queue.fill("orders.failed");
  assert.match(
    await p.locator("#sql-attempts").innerText(),
    /poison forwarding/,
  );
  await ready();
  await p.locator("#runtime-operations").selectOption("replay");
  await ready();
  assert.ok(await queue.isDisabled());
  assert.equal(await queue.inputValue(), "");
  await p.locator("#runtime-operations").selectOption("read");
  await ready();
  assert.equal(await queue.inputValue(), "orders.failed");
  await p.locator("#runtime-operations").selectOption("replay");
  await ready();
  await p.locator("#secrets").fill("INVALID");
  await p.locator('#secrets[aria-invalid="true"]').waitFor();
  await p.locator("#secrets").fill("SESSION_KEY");
  await p.locator('[data-action="next"]').focus();
  await ready();
  assert.ok(await p.locator('[data-action="next"]:focus').count());
  const live = name === "chromium" && width > 600;
  if (!live) await p.locator("#offline").check();
  await ready();
  await click("next");
  await ready();
  await capture(p, tag, "review");
  assert.deepEqual(await readdir(root), []);
  const downloading = p.waitForEvent("download");
  await click("download");
  const file = await downloading;
  assert.equal(file.suggestedFilename(), "hatch.yaml");
  const yaml = await readFile(await file.path(), "utf8");
  assert.match(yaml, /operations: replay/);
  assert.doesNotMatch(yaml, /orders\.failed/);
  assert.match(yaml, /stock.reserve, audit.orders/);
  assert.match(yaml, /SESSION_KEY/);
  const shipped = await readFile(
    new URL("../../examples/parcel-desk.yaml", import.meta.url),
    "utf8",
  );
  assert.equal(
    yaml,
    shipped.replaceAll("\r\n", "\n"),
    "parcel walkthrough drifted",
  );
  const archive = await transfer(
    p,
    click,
    ready,
    hatch,
    root,
    temp,
    tag,
    yaml,
    live,
  );
  await click("apply");
  await p
    .locator("#heading")
    .filter({ hasText: "parcel-desk is ready" })
    .waitFor({ timeout: 150000 });
  await capture(p, tag, "created");
  assert.equal(
    await p.locator('#nav [data-action^="step:"]:enabled').count(),
    0,
  );
  await clean();
  const dir = join(root, "parcel-desk"),
    read = (path) => readFile(join(dir, path), "utf8");
  assert.equal(await read("hatch.yaml"), yaml);
  const output = join(temp, "checkout.zip");
  execFileSync(hatch, ["bundle", output], { cwd: dir, env });
  assert.ok(
    (await readFile(archive)).equals(await readFile(output)),
    "CLI export changed the reviewed contract ZIP",
  );
  const original = await read(".env");
  const keys = generatedKeys(original);
  assert.equal(new Set(Object.values(keys)).size, 4);
  assert.ok(!original.includes("messages-poison"));
  const local = await launchStudio(t, hatch, dir);
  allow.add(local.origin);
  const audit = [];
  p.on("response", (response) => {
    if (response.url().startsWith(local.origin + "/api/"))
      audit.push(
        response.text().then((text) => {
          if (Object.values(keys).some((k) => text.includes(k))) leaks = true;
        }),
      );
  });
  await p.goto(local.url);
  await ready();
  assert.ok(await p.locator("#local-settings-poison-queue").isDisabled());
  const apiPort = p.locator("#local-ports-api");
  await apiPort.fill("100000");
  assert.equal(await apiPort.inputValue(), "100000");
  await p.locator('#local-ports-api[aria-invalid="true"]').waitFor();
  await p.locator("#field-error").filter({ hasText: "65535" }).waitFor();
  await capture(p, tag, "port-error");
  await apiPort.fill("8181");
  await ready();
  const manifest = join(dir, "hatch.yaml");
  await rename(manifest, manifest + ".hold");
  try {
    await click("reload");
    await p.locator("#note").filter({ hasText: "Could not load" }).waitFor();
    assert.ok(await p.locator('[data-action="apply"]').isDisabled());
    assert.equal(await apiPort.inputValue(), "8181");
    await apiPort.fill("8182");
    await p
      .locator("#note")
      .filter({ hasText: "local project unavailable" })
      .waitFor();
  } finally {
    await rename(manifest + ".hold", manifest);
  }
  await click("reload");
  await ready();
  assert.ok(await p.locator("#notice").isHidden());
  assert.equal(await apiPort.inputValue(), "");
  await p.locator("#local-start > summary").click();
  assert.match(await p.locator("#local-start").innerText(), /hatch exercise/);
  await p.locator("#local-start > summary").click();
  assert.ok(await p.locator("#local-settings-sql-max-deliver").isHidden());
  await p.locator("#more-settings summary").click();
  const delivery = p.locator("#local-settings-sql-max-deliver");
  await delivery.fill("17");
  await p
    .locator('#local-settings-sql-max-deliver[aria-invalid="true"]')
    .waitFor();
  await p.locator("#note").filter({ hasText: "1 to 16" }).waitFor();
  assert.ok(await p.locator('[data-action="apply"]').isDisabled());
  await delivery.fill("2");
  await p.locator("#local-settings-retries").fill("1");
  await ready();
  assert.match(
    await p.locator("#sql-attempts").innerText(),
    /2 SQL deliveries × 2 handler calls = 4 calls/,
  );
  await p
    .locator("#changes")
    .filter({ hasText: "PROTOFLOW_SQL_MAX_DELIVER" })
    .waitFor();
  await p
    .locator(".delivery-settings")
    .evaluate((el) => el.scrollIntoView({ block: "center" }));
  await capture(p, tag, "attempts");
  await p.locator("#local-settings-level").selectOption("debug");
  await p.locator("#changes").filter({ hasText: "LOGGER_LEVEL" }).waitFor();
  await capture(p, tag, "local");
  assert.ok(
    (await read(".env")) === original,
    "preview wrote the private file",
  );
  await click("apply");
  await p.locator("#heading").filter({ hasText: "Settings saved" }).waitFor();
  await Promise.all(audit);
  assert.ok(
    (await read(".env")) ===
      original
        .replace("LOGGER_LEVEL=info", "LOGGER_LEVEL=debug")
        .replace("PROTOFLOW_SQL_MAX_DELIVER=1", "PROTOFLOW_SQL_MAX_DELIVER=2")
        .replace(
          "PROTOFLOW_RETRY_MAX_RETRIES=5",
          "PROTOFLOW_RETRY_MAX_RETRIES=1",
        ),
    "local save changed more than the chosen setting",
  );
  assert.equal(await read("hatch.yaml"), yaml);
  await clean();
  // First setup must not create credentials on preview or reuse credentials
  // from the source project. Copy just the project markers and setup inputs.
  const clone = join(root, "clone");
  await mkdir(join(clone, "handlers"), { recursive: true });
  for (const file of [
    "go.mod",
    "handlers/registry.go",
    "hatch.yaml",
    ".env.example",
  ])
    await copyFile(join(dir, file), join(clone, file));
  const fresh = await launchStudio(t, hatch, clone);
  allow.add(fresh.origin);
  const responses = [];
  p.on("response", (response) => {
    if (response.url().startsWith(fresh.origin + "/api/"))
      responses.push(response.text());
  });
  await p.goto(fresh.url);
  await ready();
  await p.locator(".callout").filter({ hasText: "First setup" }).waitFor();
  assert.ok(!(await readdir(clone)).includes(".env"));
  await click("apply");
  await p.locator("#heading").filter({ hasText: "Settings saved" }).waitFor();
  const created = generatedKeys(await readFile(join(clone, ".env"), "utf8"));
  assert.deepEqual(Object.keys(created).sort(), Object.keys(keys).sort());
  const allKeys = new Set([...Object.values(keys), ...Object.values(created)]);
  assert.equal(allKeys.size, 8, "clone did not get independent credentials");
  for (const body of await Promise.all(responses))
    for (const value of allKeys)
      assert.ok(!body.includes(value), "credential returned to the browser");
  await clean();
  const existing = join(temp, "facilities");
  await mkdir(existing);
  const verifyOriginal = await originalService(existing);
  const other = await launchStudio(t, hatch, existing);
  allow.add(other.origin);
  await p.goto(other.url);
  await companion(p, existing, hatch, live, (when) => capture(p, tag, when));
  if (live) await runCompanion(t, p, hatch, existing, allow);
  await verifyOriginal();
  await p.goto(studio.url);
  await expandedStack(p, click, ready);
  await resolveBusyPort(
    t,
    hatch,
    join(root, "estimate-plans"),
    p,
    allow,
    ready,
    click,
    tag,
  );
  if (live) await startDispatch(t, hatch, dir, p, allow, keys, tag);
  await clean();
}

import { buildStarter } from "./build-starter.js";
import { testStarter, testStarterTheme, testStreaming } from "./starter.js";
import { testStudio } from "./studio.js";
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import { copyFile, mkdtemp, readFile, rm } from "node:fs/promises";
import { servicePorts } from "./ports.js";
import { createServer as createHTTPServer } from "node:http";
import { tmpdir, userInfo } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { test } from "node:test";
import { chromium, firefox, webkit } from "playwright";

const root = resolve(import.meta.dirname, "../..");
const engines = { chromium, firefox, webkit };
const screens = [
  [1280, 920, "light"],
  [375, 812, "dark"],
  [320, 725, "light"],
];

function canLaunchWebKit() {
  if (process.platform !== "darwin") return true;
  if (process.env.HOME !== userInfo().homedir || process.env.CFFIXED_USER_HOME) return false;
  try {
    return Boolean(
      execFileSync("/usr/bin/security", ["default-keychain", "-d", "user"], { encoding: "utf8" }).trim(),
    );
  } catch {
    return false;
  }
}

async function startService(t, inventory = false) {
  const dir = await mkdtemp(join(tmpdir(), "hatch-browser-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const exe = process.platform === "win32" ? ".exe" : "";
  const hatch = join(dir, "hatch" + exe);
  const service = join(dir, "service" + exe);
  const cwd = join(dir, "dispatch");
  const env = { ...process.env, GOWORK: "off" };
  // The container runs as a different user from the mounted checkout. This temporary
  // test fixture needs no VCS stamp. Release and normal builds retain theirs.
  execFileSync("go", ["build", "-buildvcs=false", "-o", hatch, "./cmd/hatch"], { cwd: root, env });
  if (inventory) {
    execFileSync(hatch, ["init", "dispatch", "--scenario", "inventory"], { cwd: dir, env });
  } else {
    execFileSync(hatch, ["init", "dispatch", "--template", "orders", "--with-simulator", "--kv", "memory", "--with-kv-api", "--auth", "bearer", "--operations", "read"], { cwd: dir, env });
    execFileSync(
      hatch,
      [
        "api",
        "add-resource",
        "Ticket",
        "--properties",
        "title:string:required,priority:integer,closed:boolean",
      ],
      { cwd, env },
    );
  }
  // Patch only the disposable service when working on sibling modules.
  const local = [
    ["apiweaver", env.HATCH_TEST_APIWEAVER_DIR],
    ["protoflow", env.HATCH_TEST_PROTOFLOW_DIR],
  ].filter(([, path]) => path);
  for (const [module, path] of local) {
    execFileSync("go", ["mod", "edit", "-replace", `github.com/drblury/${module}=${resolve(root, path)}`], { cwd, env });
  }
  if (local.length) execFileSync("go", ["mod", "tidy"], { cwd, env });
  execFileSync("go", ["build", "-mod=readonly", "-o", service, "."], { cwd, env });
  const token = (await readFile(join(cwd, ".env"), "utf8")).match(/^HATCH_API_TOKEN=([a-f0-9]{64})$/m)?.[1];
  assert.ok(token, "missing local API token");
  const reader = (await readFile(join(cwd, ".env"), "utf8")).match(/^PROTOFLOW_OPERATIONS_READ_TOKEN=([a-f0-9]{64})$/m)?.[1];
  assert.ok(reader && reader !== token, "missing independent flow key");
  const [api, web] = await servicePorts();
  const client = createHTTPServer((_req, res) => {
    res.writeHead(200, { "Content-Type": "text/html" });
    res.end("<!doctype html><title>Local client</title>");
  });
  client.listen(0, "127.0.0.1");
  await once(client, "listening");
  t.after(() => client.close());
  const frontendOrigin = "http://127.0.0.1:" + client.address().port;
  execFileSync(hatch, ["setup", "--set", "cors=" + frontendOrigin, "--port", "api=" + api, "--port", "dashboard=" + web], { cwd, env });
  const proc = spawn(service, [], {
    cwd,
    stdio: ["ignore", "ignore", "inherit"],
    env: {
      APP_SERVER_PORT: String(api),
      WEBUI_PORT: String(web),
      WEBUI_ENABLED: "true",
      METRICS_ENABLED: "false",
      SIMULATOR_INTERVAL: "300ms",
      MONGO_URL: "",
      PUB_SUB_SYSTEM: "channel",
    },
  });
  const exited = once(proc, "exit");
  t.after(async () => {
    if (proc.exitCode === null && proc.signalCode === null) {
      proc.kill("SIGTERM");
      const force = setTimeout(() => proc.kill("SIGKILL"), 15000);
      try {
        await exited;
      } finally {
        clearTimeout(force);
      }
    }
  });
  const origin = "http://127.0.0.1:";
  for (let i = 0; i < 150; ++i) {
    assert.equal(proc.exitCode, null, "service exited");
    try {
      const res = await fetch(origin + api + "/readyz", { signal: AbortSignal.timeout(1000) });
      await res.text();
      if (res.ok) return { api: origin + api, web: origin + web, token, reader, frontendOrigin, hatch, cwd };
    } catch {}
    await delay(100);
  }
  throw Error("service did not become ready");
}

// Traffic may already be in the thousands on a shared CI service. A display
// such as "1,234" or "1 234" is not a JavaScript number. Keep snapshots until
// pause so an in-flight browser poll cannot race an independent API fetch.
function sampleCounts(page, origin) {
  const pending = [];
  function observe(response) {
    if (response.url() !== origin + "/api/handlers" || !response.ok()) return;
    pending.push(
      response.json().then(
        (rows) => rows.reduce((sum, row) => sum + (row.stats?.messages_processed ?? 0), 0),
        // A poll can be cancelled by Pause while the body is still in flight.
        () => null,
      ),
    );
  }
  page.on("response", observe);
  return async () => {
    page.off("response", observe);
    const totals = (await Promise.all(pending)).filter((v) => v > 0);
    assert.ok(totals.length > 0, "no completed positive handler snapshots");
    const { visible, expected } = await page.evaluate((values) => {
      const fmt = new Intl.NumberFormat();
      return {
        visible: document.getElementById("total").textContent,
        expected: values.map((n) => fmt.format(n)),
      };
    }, totals);
    assert.ok(expected.includes(visible), "displayed count " + visible + " differs from " + expected.join(", "));
  };
}

async function waitForHandled(page) {
  await page.waitForFunction(() => {
    const value = document.getElementById("total")?.textContent;
    return value && value !== "—" && value !== new Intl.NumberFormat().format(0);
  });
}

// Keep the grouping boundary deterministic even when a short run has only
// processed a few records. This extra page leaves the live checks intact.
async function groupedCount(browser, origin, engine) {
  const page = await browser.newPage({
    locale: { chromium: "de-DE", firefox: "fr-FR", webkit: "en-US" }[engine],
    viewport: { width: 320, height: 740 },
  });
  try {
    page.setDefaultTimeout(7500);
    const check = sampleCounts(page, origin);
    const response = await fetch(origin + "/api/handlers");
    assert.equal(response.status, 200);
    const rows = await response.json();
    assert.ok(rows.length > 0);
    rows.forEach(({ stats }, i) => { stats.messages_processed = i ? 0 : 1_234_567; });
    await page.route(origin + "/api/handlers", (route) => route.fulfill({ json: rows }));
    await page.goto(origin);
    await waitForHandled(page);
    await page.locator("#pause").click();
    await page.getByText("Paused", { exact: true }).waitFor();
    await check();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 320);
  } finally {
    await page.close();
  }
}

async function dashboard(p, web, reader) {
  const checkCount = sampleCounts(p, web);
  await p.goto(web);
  await p.getByText("Live", { exact: true }).waitFor();
  await waitForHandled(p);
  await p.locator("#pause").click();
  await p.getByText("Paused", { exact: true }).waitFor();
  await checkCount();
  await p.locator("#query").fill("simulator.input");
  assert.equal(await p.locator("details").count(), 1);
  await p.locator("summary").click();
  await p.locator("#pause").click();
  await p.getByText("Live", { exact: true }).waitFor();
  assert.equal(await p.locator("details[open]").count(), 1);
  await p.locator("#query").fill("no such topic");
  await p.locator("#list .empty").filter({hasText:"No matching handlers"}).waitFor();
  await p.getByRole("link", { name: "Live flow" }).click();
  await p.locator("#token").fill(reader);
  await p.getByRole("button", { name: "Unlock", exact: true }).click();
  await p.locator("#events .event").filter({ hasText: "simulator.input" }).first().waitFor();
  assert.equal(await p.locator("#access").textContent(), "Read only");
  await p.locator("#lock").click();
  assert.equal(await p.locator("#events").innerText(), "");
  assert.equal((await p.content()).includes(reader), false);
}

// Serve a separate test page on the explicitly allowed origin. The operator
// dashboard itself has a same-origin-only connect policy. All API traffic
// still goes to the generated server and through the browser's real CORS checks.
async function frontend(p, api, token, frontendOrigin) {
  await p.goto(frontendOrigin);
  const result = await p.evaluate(async ({ api, token }) => {
    const headers = { Authorization: "Bearer " + token, "Content-Type": "application/json" };
    const denied = await fetch(api + "/tickets");
    const placed = await fetch(api + "/orders", {
      method: "POST", headers,
      body: JSON.stringify({ sku: "clay", quantity: 3, unit_price_cents: 1299 }),
    });
    const created = await fetch(api + "/tickets", {
      method: "POST", headers, body: JSON.stringify({ title: "Frontend" }),
    });
    const id = (await created.json()).id;
    const record = api + "/tickets/" + encodeURIComponent(id);
    const read = await fetch(record, { headers });
    const etag = read.headers.get("ETag");
    const updated = await fetch(record, {
      method: "PUT", headers: { ...headers, "If-Match": etag },
      body: JSON.stringify({ title: "Edited" }),
    });
    return {
      denied: denied.status,
      receipt: placed.headers.get("Location"),
      requestID: placed.headers.get("X-Request-ID"),
      event: placed.headers.get("Hatch-Event"),
      etag,
      updated: updated.status,
    };
  }, { api, token });
  assert.equal(result.denied, 401);
  assert.match(result.requestID, /^[0-9A-Z]{26}$/);
  assert.equal(result.event, "published");
  assert.match(result.receipt, /^\/orders\/[^/]+$/);
  assert.equal(result.etag, '"1"');
  assert.equal(result.updated, 200);
}

// Match a receipt to the submitting request across two real listeners.
// A public request ID can preselect a timeline. Only a separate read key
// unlocks that dashboard, and neither listener should receive the other key.
async function openFlow(p, web, id, reader, apiToken, width) {
  const jump = p.locator("#open-flow");
  assert.equal(await jump.getAttribute("href"), web + "/#stream/" + id);
  const [flow] = await Promise.all([p.context().waitForEvent("page"), jump.click()]);
  try {
    flow.setDefaultTimeout(7500);
    const problems = [];
    flow.on("pageerror", () => problems.push("dashboard page error"));
    flow.on("request", r => {
      if (new URL(r.url()).origin !== web || r.url().includes(reader) || r.url().includes(apiToken) ||
          r.method() !== "GET" || r.headers().authorization?.includes(apiToken)) problems.push("unexpected flow request");
    });
    await flow.locator("#gate-title").filter({hasText:"this request"}).waitFor();
    assert.equal(flow.url(), web + "/#stream");
    assert.equal(await flow.evaluate(() => window.opener === null && document.referrer === ""), true);
    assert.ok(await flow.locator("#stream").isHidden());
    assert.equal(await flow.locator("#token").inputValue(), "");
    await flow.locator("#token").fill(reader);
    const response = flow.waitForResponse(r => r.url().startsWith(web + "/api/events?"));
    await flow.locator("#unlockForm button").click();
    const res = await response;
    assert.equal(res.status(), 200);
    assert.equal(new URL(res.url()).searchParams.get("correlation_id"), id);
    assert.ok(res.request().headers().authorization === "Bearer " + reader);
    const events = (await res.json()).items;
    assert.ok(events.length && events.every(e => e.correlation_id === id));
    await flow.locator("#tracing .lane").filter({hasText:"orders.created"}).waitFor();
    assert.equal(await flow.locator("#trace").inputValue(), id);
    assert.equal(await flow.evaluate(() => document.documentElement.scrollWidth), width);
    await flow.locator("#lock").click();
    assert.equal(await flow.locator("#trace").inputValue(), "");
    assert.equal(await flow.locator("#events").innerText(), "");
    assert.deepEqual(problems, []);
  } finally { await flow.close(); }
}

async function explorer(p, api, width, token, hatch, cwd, web, reader) {
  // Keep the copied example inside the isolated page and off the user's clipboard.
  await p.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async (text) => { window.copiedExample = text; } },
    });
  });
  await p.goto(api + "/info/openapi.html");
  const wait = async (s) =>
    p.waitForFunction((s) => document.getElementById("status").innerText.startsWith(s), String(s));
  const select = async (name) => {
    if (width < 800) await p.locator("#picker").selectOption({ label: name });
    else await p.getByRole("button", { name, exact: true }).click();
  };
  const send = async (code) => {
    await p.locator("#send").click();
    await wait(code);
  };
  await p.locator("#workspace").waitFor();
  // The console uses these two markers to distinguish this project's explorer.
  assert.equal(await p.title(), (await p.locator("#project").innerText()) + " · API explorer");
  assert.ok(await p.locator("html[data-hatch]").count());
  const onScreen = async selector =>
    assert.ok(await p.locator(selector).evaluate(el => {
      const area = el.getBoundingClientRect();
      return area.height > 0 && area.top >= 0 && area.bottom <= innerHeight;
    }), selector + " is off screen after submit");
  assert.equal(JSON.parse(await p.locator("#body").inputValue()).quantity, 3);
  const input = p.locator("#token");
  assert.equal(await input.getAttribute("type"), "password");
  await p.locator("#send").click();
  assert.match(await p.locator("#feedback").innerText(), /HATCH_API_TOKEN/);
  await input.fill("wrong-token");
  await send(401);
  await onScreen("#token");
  await onScreen("#feedback");
  assert.equal(await p.evaluate(() => document.activeElement.id), "token");
  const rejection = JSON.parse(await p.locator("#output").innerText());
  assert.equal(rejection.status, 401);
  assert.ok(rejection.traceId && (await p.locator("#headers").innerText()).includes(rejection.traceId));
  await input.fill(token);
  await p.locator("#client-tools summary").click();
  await p.locator("#copy").click();
  await p.waitForFunction(() => window.copiedExample?.includes("$HATCH_API_TOKEN"));
  const copied = await p.evaluate(() => window.copiedExample);
  assert.ok(!copied.includes(token), "curl example exposed the secret");
  await p.locator("#send").evaluate(el => el.scrollIntoView({block: "end"}));
  await send(202);
  await onScreen("#status");
  await onScreen("#follow");
  await onScreen("#open-flow");
  assert.equal(await p.evaluate(() => document.activeElement.id), "response-title");
  const headers = await p.locator("#headers").innerText();
  const requestID = headers.match(/X-Request-ID ([0-9A-Z]{26})/)?.[1];
  assert.ok(requestID, "no request ID on accepted order");
  assert.match(headers, /Hatch-Event published/);
  const trace = p.locator("#trace-command");
  assert.equal(await trace.textContent(), "hatch trace " + requestID);
  assert.equal(await p.locator("#open-flow").getAttribute("href"), web + "/#stream/" + requestID);
  // Make delivery visibly asynchronous even on a fast in-memory transport.
  // Only delay the first GET. The submission and final receipt are real.
  await p.route(api + "/orders/*", route => {
    assert.equal(route.request().method(), "GET");
    return route.fulfill({ status: 404, json: { status: 404, title: "Not ready" } });
  }, { times: 1 });
  await p.locator("#follow").click();
  await wait(200);
  assert.match(await p.locator("#delivery").innerText(), /matches the original request ID/);
  const receipt = JSON.parse(await p.locator("#output").innerText());
  assert.equal(receipt.total_cents, 3897);
  assert.equal(receipt.correlation_id, requestID);
  await openFlow(p, web, requestID, reader, token, width);
  await p.locator("#copy-trace").click();
  const command = await p.evaluate(() => window.copiedExample);
  assert.equal(command, "hatch trace " + requestID, "the trace must use the submission ID");
  if (width > 800) {
    // Execute the copied arguments with the built binary, without a shell.
    // The local .env supplies only the read credential to the dashboard.
    const snapshot = JSON.parse(execFileSync(hatch, [...command.split(" ").slice(1), "--json"], {cwd, encoding:"utf8",timeout:15000}));
    const items = snapshot.items;
    assert.ok(items.length >= 3 && items.every(e=>e.correlation_id === requestID));
    assert.ok(items.some(e=>e.topic === "orders.created" && e.kind === "published"));
    assert.ok(items.some(e=>e.topic === "orders.priced" && e.kind === "published"));
    assert.ok(!JSON.stringify(snapshot).includes(token));
  }
  const previous = await p.locator("#headers").innerText();
  assert.ok(!previous.includes(requestID), "receipt read reused the submission ID");
  const origin = p.locator("#topic-link");
  assert.equal(await origin.isVisible(), true);
  assert.match(await origin.innerText(), /Originating event/);
  assert.equal(await origin.evaluate((a) => a.href), api + "/info/asyncapi.html#orders.created");
  // A manual retry must carry the original POST's identity, even though
  // every receipt read has a different request ID.
  await p.locator("#send").click();
  await p.waitForFunction((before) =>
    document.getElementById("headers").innerText !== before &&
    document.getElementById("status").innerText.startsWith("200") &&
    document.getElementById("delivery").innerText.includes("matches the original request ID"), previous);
  assert.equal(JSON.parse(await p.locator("#output").innerText()).correlation_id, requestID);
  await p.locator("#params input").first().fill("another-order");
  assert.equal(await origin.isVisible(), false);
  assert.equal(await trace.isVisible(), false);
  assert.equal(await p.locator("#open-flow").getAttribute("href"), null);
  assert.equal(await p.locator("#delivery").isVisible(), false);
  if (width > 800) {
    await p.locator("#filter").fill("tickets");
    assert.equal(await p.locator("#routes button").count(), 5);
    await p.locator("#filter").fill("");
  }
  await select("POST /tickets");
  await p.locator("#show-json").click();
  await p.locator("#body").fill('{"');
  await p.locator("#send").click();
  assert.match(await p.locator("#feedback").innerText(), /valid JSON/);
  await onScreen("#feedback");
  assert.equal(await p.evaluate(() => document.activeElement.id), "body");
  await p.locator("#body").fill("{}");
  await send(400);
  await p.locator("#reset").click();
  await send(201);
  const ticket = JSON.parse(await p.locator("#output").innerText());
  assert.equal(ticket.revision, 1);
  await select("PUT /tickets/{id}");
  await p.locator("#params input").nth(0).fill(ticket.id);
  await p.locator("#params input").nth(1).fill('"1"');
  await p.locator("#show-json").click();
  await p.locator("#body").fill('{"title":"Updated ticket","priority":2}');
  await send(200);
  assert.equal(JSON.parse(await p.locator("#output").innerText()).revision, 2);
  await send(412);
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), width);
  await select("DELETE /tickets/{id}");
  await p.locator("#params input").nth(0).fill(ticket.id);
  p.once("dialog", (d) => d.accept());
  await send(204);
  await select("GET /tickets/{id}");
  await p.locator("#params input").first().fill(ticket.id);
  await send(404);

  await select("PUT /kv/{key}");
  assert.equal(await p.locator("#params input").first().inputValue(), "greeting");
  assert.equal(JSON.parse(await p.locator("#body").inputValue()).value, "hello");
  await send(204);
  await select("GET /kv/{key}");
  await send(200);
  assert.deepEqual(JSON.parse(await p.locator("#output").innerText()), {key: "greeting", value: "hello"});
  await select("DELETE /kv/{key}");
  assert.equal(await p.locator("#params input").first().inputValue(), "");
  await p.locator("#params input").first().fill("greeting");
  p.once("dialog", (d) => d.accept());
  await send(204);
  await select("GET /kv/{key}");
  await send(404);
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), width);
}

async function events(p, api, width) {
  await p.goto(api + "/info/openapi.html#createOrder");
  await p.locator("#topic-link").filter({ hasText: "orders.created" }).click();
  await p.waitForURL(api + "/info/asyncapi.html#orders.created");
  await p.locator("#channels button").first().waitFor();
  assert.equal(await p.locator("#open-spec").evaluate((a) => a.href), api + "/info/asyncapi.json");
  assert.equal(await p.locator("#address").innerText(), "orders.created");
  assert.equal(await p.locator("#messages a").first().evaluate((a) => a.href), api + "/info/openapi.html#createOrder");
  await p.locator("#local button").click();
  await p.waitForFunction(() => window.copiedExample === "hatch try orders.created --example");
  await p.locator("#journey a").filter({ hasText: "orders.priced" }).click();
  await p.locator("#address").filter({ hasText: "orders.priced" }).waitFor();
  await p.locator("#journey a").filter({ hasText: "orders.created" }).click();
  await p.locator("#address").filter({ hasText: "orders.created" }).waitFor();
  await p.locator("#filter").fill("orders.priced");
  const matches = p.locator("#channels button:visible");
  assert.equal(await matches.count(), 1);
  await matches.first().click();
  assert.equal(await p.locator("#address").innerText(), "orders.priced");
  assert.match(await p.locator("#messages").textContent(), /total_cents/);
  await p.reload();
  await p.locator("#address").filter({ hasText: "orders.priced" }).waitFor();
  await p.locator("#filter").fill("nothing matches");
  assert.equal(await matches.count(), 0);
  await p.locator("#filter").fill("simulator.input");
  await matches.first().click();
  assert.equal(await p.locator("#address").innerText(), "simulator.input");
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), width);
  await p.locator("#http-link").click();
  await p.waitForURL(api + "/info/openapi.html*");
  await p.locator("#workspace").waitFor();
}

async function warehouse(p, {api, token, web}, scope) {
  // Unlike the quote explorer tests, both the journal and the worker are
  // running. Use an isolated warehouse for each engine and viewport.
  const key = p.locator("#idempotency-key");
  const delivery = p.locator("#delivery");
  const follow = p.locator("#follow");
  const route = `/warehouses/${scope}/commands`;
  const url = api + route;
  const send = async (code) => {
    const reply = p.waitForResponse(r => r.url() === url && r.request().method() === "POST");
    await p.locator("#send").click();
    const response = await reply;
    assert.equal(response.status(), code);
    await p.waitForFunction(code => document.getElementById("status").innerText.startsWith(code), String(code));
    return response;
  };
  await p.goto(api + "/info/openapi.html#submitCommand");
  await key.waitFor();
  await p.locator("#token").fill(token);
  await p.locator("#params input").first().fill(scope);
  const first = await key.inputValue();
  const original = JSON.parse(await p.locator("#body").inputValue());
  assert.equal(original.action, "receive");
  const accepted = await send(202);
  const submission = accepted.headers()["x-request-id"];
  const location = accepted.headers().location;
  assert.match(location, /^\/operations\/[a-zA-Z0-9._-]+$/);
  assert.equal(accepted.headers()["hatch-submission-id"], submission);
  const replay = await send(200);
  assert.equal(replay.headers().location, location);
  assert.equal(replay.headers()["idempotency-replayed"], "true");
  assert.notEqual(replay.headers()["x-request-id"], submission);
  assert.equal(await p.locator("#trace-command").textContent(),"hatch trace "+submission);
  assert.equal(await p.locator("#open-flow").getAttribute("href"), web + "/#stream/" + submission);
  await follow.click();
  await delivery.filter({ hasText: "matches the original request ID" }).waitFor();
  const receipt = JSON.parse(await p.locator("#output").innerText());
  assert.equal(receipt.correlation_id, submission);
  assert.equal(await p.locator("#trace-command").textContent(),"hatch trace "+submission);
  assert.equal(await p.locator("#open-flow").getAttribute("href"), web + "/#stream/" + submission);
  assert.equal(receipt.state, "applied");
  assert.equal(receipt.scope, scope);
  assert.equal(await p.locator("#topic-link").getAttribute("href"), api + "/info/asyncapi.html#inventory.commands");

  await p.evaluate(() => { location.hash="submitCommand"; });
  await key.waitFor();
  assert.equal(await key.inputValue(), first);
  await p.locator("#params input").first().fill(scope);
  // Edit the receive example as a developer would. Keep the original key
  // until the service confirms a different command cannot reuse it.
  const field = name => p.getByLabel(name, { exact: true });
  await field("action").selectOption("hold");
  await field("Include receipt_id").uncheck();
  await field("Include reservation_id").check();
  await field("reservation_id").fill("SO-10");
  await p.getByRole("button", { name: "Remove item 2 from items" }).click();
  await field("sku").fill("HUB-4");
  await field("quantity").fill("21");
  await p.locator("#show-json").click();
  assert.deepEqual(JSON.parse(await p.locator("#body").inputValue()), {
    action: "hold", reservation_id: "SO-10", items: [{sku: "HUB-4", quantity: 21}],
  });
  await p.locator("#show-fields").click();
  await send(409);
  assert.match(await delivery.innerText(), /different command/);
  await p.locator("#new-key").click();
  assert.notEqual(await key.inputValue(), first);
  await send(202);
  await follow.click();
  await delivery.filter({ hasText: "Command rejected" }).waitFor();
  assert.match(await delivery.innerText(), /matches the original request ID/);
  const denied = JSON.parse(await p.locator("#output").innerText());
  assert.equal(denied.sequence, 2);
  assert.equal(denied.state, "rejected");
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), p.viewportSize().width);

  const snapshot = await fetch(api + "/warehouses/" + scope, {headers: {Authorization: "Bearer " + token}});
  assert.equal(snapshot.status, 200);
  const state = await snapshot.json();
  assert.equal(state.processed, 2);
  assert.equal(state.data.stock["HUB-4"].available, 20);
  assert.equal(state.data.stock["HUB-4"].held, 0);
  assert.ok(!JSON.stringify(await p.evaluate(() => [localStorage,sessionStorage])).includes(token));
}

test("generated monitoring and API pages", async (t) => {
  const { api, web, token, reader, frontendOrigin, hatch, cwd } = await startService(t);
  const inventory = await startService(t, true);
  const starter = join(cwd, "..", "starter.html");
  if (process.env.HATCH_TEST_STARTER_HTML) {
    // Test a verified release asset in the same isolated directory as local builds.
    await copyFile(process.env.HATCH_TEST_STARTER_HTML, starter);
  } else {
    await buildStarter(starter);
  }
  const unlisted = await fetch(api + "/orders", {
    method: "OPTIONS",
    headers: { Origin: "https://other.invalid", "Access-Control-Request-Method": "POST" },
  });
  assert.equal(unlisted.status, 403);
  assert.equal(unlisted.headers.get("Access-Control-Allow-Origin"), null);
  for (const path of ["/orders/order", "/tickets", "/kv/key"]) {
    const response = await fetch(api + path);
    assert.equal(response.status, 401, path);
    await response.text();
  }
  for (const name of (process.env.HATCH_TEST_BROWSER || "chromium").split(",")) {
    await t.test(name, async (t) => {
      if (name === "webkit" && !canLaunchWebKit()) {
        t.skip("WebKit requires the normal login home and default keychain");
        return;
      }
      assert.ok(engines[name], "unsupported browser");
      // In an Actions job container the mounted HOME belongs to the host runner.
      // Firefox needs its own account's home. Keep every other launch unchanged.
      const options = { headless: true };
      if (name === "firefox" && process.platform === "linux" && process.env.GITHUB_ACTIONS) {
        options.env = { ...process.env, HOME: userInfo().homedir };
      }
      const browser = await engines[name].launch(options);
      t.after(() => browser.close());
      await t.test("Editor before the download completes", (t) => testStreaming(t, browser, starter));
      await t.test("Starter saves theme choices and works with storage denied", (t) => testStarterTheme(t, browser, starter));
      await t.test("Offline source generator", (t) => testStarter(t, browser, hatch, starter));
      for (const width of [1440,320]) {
        await t.test("Studio "+width+"px", t=>testStudio(t,browser,hatch,name,width));
      }
      for (const [width, height, colorScheme] of screens) {
        await t.test(width + "px " + colorScheme, async (t) => {
          const ctx = await browser.newContext({
            viewport: { width, height },
            colorScheme,
            deviceScaleFactor: 1,
          });
          t.after(() => ctx.close());
          const p = await ctx.newPage();
          p.setDefaultTimeout(7500);
          const errors = [];
          p.on("pageerror", (err) => errors.push(err.message));
          await p.route("**/*", (route) => {
            const url = new URL(route.request().url());
            if ([api, web, inventory.api, frontendOrigin].includes(url.origin)) return route.continue();
            errors.push("external request " + url.origin);
            return route.abort();
          });
          if (width === 320) await groupedCount(browser, web, name);
          await dashboard(p, web, reader);
          assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), width);
          if (width > 800) await frontend(p, api, token, frontendOrigin);
          await explorer(p, api, width, token, hatch, cwd, web, reader);
          const retained = await p.evaluate(() => JSON.stringify([localStorage, sessionStorage]));
          assert.ok(!retained.includes(token), "token persisted in browser storage");
          await p.reload();
          assert.ok(!(await p.locator("#token").inputValue()), "token persisted after reload");
          await events(p, api, width);
          await warehouse(p, inventory, `engine-${name}-${width}`);
          assert.deepEqual(errors, []);
        });
      }
    });
  }
});

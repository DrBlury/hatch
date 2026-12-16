// Start the real CLI with a private pipe. Invitations and credentials are
// asserted in memory, never printed, persisted as traces or sent as query data.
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
} from "node:fs/promises";
import { tmpdir } from "node:os";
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
    fullPage: true,
  });
}
const bearer = (token) => ({ Authorization: "Bearer " + token });
async function startDispatch(t, hatch, dir, webPage, allow, keys, tag) {
  const exe = join(
    dir,
    process.platform === "win32" ? "service.exe" : "service",
  );
  const cfg = JSON.parse(
    execFileSync(hatch, ["config", "--json"], {
      cwd: dir,
      env,
      encoding: "utf8",
    }),
  );
  const api = "http://127.0.0.1:" + cfg.ports.api,
    web = "http://127.0.0.1:" + cfg.ports.dashboard;
  allow.add(web);
  allow.add(api);
  execFileSync(hatch, ["contracts"], { cwd: dir, env });
  execFileSync("go", ["build", "-mod=readonly", "-o", exe, "."], {
    cwd: dir,
    env,
  });
  const app = child(exe, [], dir);
  t.after(app.close);
  await waitFor(async () => {
    if (app.p.exitCode !== null) throw Error("generated service exited");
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

function generatedKeys(raw) {
  return Object.fromEntries(
    [...raw.matchAll(/^([A-Z_]+)=([0-9a-f]{64})$/gm)].map(([, k, v]) => [k, v]),
  );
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
  await ready();
  assert.ok(p.url() === studio.origin + "/", "invitation still in address bar");
  await capture(p, tag, "start");
  await p.locator("#theme").click();
  await p.locator("#theme").click();
  await p.locator("#help").click();
  await p.locator("#dialog").waitFor();
  await p.keyboard.press("Escape");
  await checkStudioChoices(p, click, ready);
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
  await p.locator("#routes-0-publish").fill("stock.reserve, orders.shop");
  await p.locator("#note").filter({ hasText: "loop" }).waitFor();
  await p.locator("#routes-0-publish").fill("stock.reserve, audit.orders");
  await ready();
  await click("next");
  const queue = p.locator("#runtime-settings-poison-queue");
  await p.locator("#active-settings summary").click();
  assert.ok(await queue.isDisabled());
  await p.locator("#runtime-operations").selectOption("read");
  await queue.fill("orders.failed");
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
      original.replace("LOGGER_LEVEL=info", "LOGGER_LEVEL=debug"),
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
  if (live) await startDispatch(t, hatch, dir, p, allow, keys, tag);
  await clean();
}

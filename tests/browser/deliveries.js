// Invoked by TestNamedHTTPSStack with throwaway endpoints, local TLS and a
// reviewed delivery. No provider URLs, keys or session values in test output.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { userInfo } from "node:os";
import { chromium, firefox, webkit } from "playwright";

const [, , engine, origin, issuer, submission] = process.argv;
const engines = { chromium, firefox, webkit };
assert.ok(Object.hasOwn(engines, engine));
assert.match(origin, issuer ? /^https:\/\/localhost:\d+$/ : /^http:\/\/127\.0\.0\.1:\d+$/);
if (issuer) assert.match(issuer, /^https:\/\/127\.0\.0\.1:\d+$/);
if (engine === "webkit" && process.platform === "darwin") {
  if (process.env.HOME !== userInfo().homedir || process.env.CFFIXED_USER_HOME) process.exit(12);
  try {
    const keychain = execFileSync("/usr/bin/security", ["default-keychain", "-d", "user"], { encoding: "utf8" });
    if (!keychain.trim()) process.exit(12);
  } catch {
    process.exit(12);
  }
}
let reader = "";
for await (const chunk of process.stdin) reader += chunk;
const topic = "orders.ship.pfsub.documents";
const width = { chromium: 1280, firefox: 820, webkit: 320 }[engine];
const browser = await engines[engine].launch({ headless: true });
let phase = "launch";
try {
  const context = await browser.newContext({
    viewport: { width, height: 840 },
    ignoreHTTPSErrors: !!issuer,
    colorScheme: engine === "chromium" ? "light" : "dark",
  });
  const errors = [];
  context.on("request", (req) => {
    const dest = new URL(req.url());
    if (dest.origin !== origin && dest.origin !== issuer) errors.push("external request");
    if (issuer && req.headers().authorization) errors.push("unexpected bearer");
    if (dest.origin === issuer && req.headers()["x-protoflow-binding"]) errors.push("binding sent to issuer");
    if (reader && dest.href.includes(reader)) errors.push("key in URL");
    if (dest.href.includes(submission)) errors.push("cleartext request ID in URL");
  });
  const page = await context.newPage();
  page.setDefaultTimeout(11000);
  page.on("pageerror", (e) => errors.push(e.name));
  page.on("console", (message) => {
    if (/content security policy|script-src|style-src/i.test(message.text())) errors.push("CSP");
  });
  const get = (id) => page.locator("#" + id);
  const inspect = async () => {
    await get("topic").selectOption(topic);
    const row = page.locator("#records button").filter({ hasText: "held" }).first();
    await row.click();
    await get("detail").waitFor();
    assert.equal(await get("state").innerText(), "held");
    assert.match(await get("metadata").innerText(), /pf1_[a-f0-9]{64}/);
    assert.ok(!(await page.locator("body").innerText()).includes("station-9"));
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    assert.equal(await page.evaluate(() => localStorage.length + sessionStorage.length), 0);
  };
  if (!issuer) {
    phase = "read key";
    await page.goto(origin + "/deliveries");
    await get("key").fill(reader);
    await get("unlock").getByRole("button").click();
    await inspect();
    assert.equal(await get("key").inputValue(), "");
    assert.ok(await get("readOnly").isVisible());
    phase = "find request";
    await get("filterTitle").click();
    await get("correlation").fill("unrelated-test-id");
    await get("correlation").press("Enter");
    await get("count").filter({hasText: "No matching"}).waitFor();
    await get("correlation").fill(submission);
    await get("correlation").press("Enter");
    await page.locator("#records button").filter({hasText: "held"}).waitFor();
    assert.equal(await get("correlation").inputValue(), "");
    assert.ok(!(await get("waiting").isChecked()));
    assert.ok(await get("review").isHidden());
    await get("lock").click();
    assert.equal(await get("metadata").textContent(), "");
    assert.equal(await get("records").textContent(), "");
    assert.equal(await get("topic").textContent(), "");
  } else {
    phase = "sign in";
    await page.goto(origin + "/");
    await get("signin").click();
    await get("extraLink").waitFor();
    assert.equal(await get("extraLink").getAttribute("href"), "/deliveries");
    await get("extraLink").click();
    await get("identity").filter({ hasText: "hatch-riley" }).waitFor();
    assert.ok(await get("unlock").isHidden());
    assert.equal(await page.locator("#topic option").count(), 1);
    phase = "topic grant";
    await inspect();
    assert.equal(await page.evaluate(() => document.cookie), "");
    const blocked = await page.evaluate(async () => {
      const r = await fetch("/api/hatch/deliveries/orders.ship.pfsub.carrier", {
        headers: { "X-Protoflow-Session": "1" },
      });
      return r.status;
    });
    assert.equal(blocked, 403);
    const decide = async (status) => {
      await page.locator('[name=action][value=retry]').check();
      await get("ticket").fill("OPS-48");
      await get("verified").check();
      await page.locator('[name=action][value=confirm]').check();
      assert.ok(await get("submit").isDisabled());
      await get("verified").check();
      const response = page.waitForResponse((r) =>
        r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/review"));
      await get("submit").click();
      const res = await response;
      assert.equal(res.status(), status);
      const req = res.request();
      assert.ok(/^[\w-]{43}$/.test(req.headers()["x-protoflow-binding"] || ""));
      assert.equal(req.headers()["x-protoflow-session"], "1");
      assert.equal(await req.headerValue("origin"), origin);
      const sent = req.postDataJSON();
      assert.deepEqual(Object.keys(sent).sort(), ["action", "revision", "ticket"]);
      assert.equal(sent.action, "confirm");
      assert.match(sent.revision, /^[a-f0-9]{64}$/);
    };
    phase = "session swap";
    const second = await context.newPage();
    second.setDefaultTimeout(11000);
    await second.goto(origin + "/#stream");
    await second.locator("#access").filter({ hasText: "hatch-riley" }).waitFor();
    await second.locator("#lock").click();
    await second.locator("#signin").click();
    await second.locator("#access").filter({ hasText: "hatch-riley" }).waitFor();
    await second.close();
    phase = "reject a stale browser decision";
    await decide(403);
    await get("access").waitFor();
    assert.equal(await get("metadata").textContent(), "");
    assert.equal(await get("ticket").inputValue(), "");
    phase = "fresh decision";
    await get("session").click();
    await inspect();
    await decide(200);
    await get("notice").filter({ hasText: "Acceptance confirmed" }).waitFor();
    assert.equal(await get("review").isHidden(), true);
    await get("waiting").uncheck();
    await page.locator("#records button").filter({ hasText: "accepted" }).first().click();
    await get("events").filter({ hasText: "OPS-48" }).waitFor();
    assert.ok(await get("review").isHidden());
  }
  assert.deepEqual(errors, []);
  await context.close();
} catch (error) {
  console.error("Delivery review failed during " + phase + " (" + error.name + ")");
  console.error(error.stack?.split("\n").filter((line) => / at .*deliveries\.js:\d+:\d+/.test(line)).join("\n"));
  process.exitCode = 1;
} finally {
  await browser.close();
}

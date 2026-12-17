// Start with an empty browser, no server and no example recipe. Compare
// every file in the page's ZIP to an independent native replay.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL, fileURLToPath } from "node:url";
import { unzipSync } from "fflate";
import { load } from "js-yaml";
import { once } from "node:events";
import { createServer } from "node:http";
import { starterModule } from "./build-starter.js";
import { keyboardReview, reopenRequest } from "./onboarding.js";
import { reviewInventory } from "./api-import.js";

const go = "go run " + starterModule;

const env = { ...process.env, GOWORK: "off" };
async function compare(hatch, dir, file, recipe) {
  const tree = unzipSync(file);
  const name = load(recipe.toString("utf8")).name;
  assert.match(name, /^[a-z][a-z-]+$/);
  assert.equal(tree[name + "/.env"], undefined);
  assert.ok(tree[name + "/go.sum"]?.length > 0);
  const bytes = (key) => Buffer.from(tree[name + "/" + key]);
  assert.deepEqual(bytes("hatch.yaml"), recipe);
  assert.doesNotMatch(
    bytes(".env.example").toString("utf8"),
    /^[A-Z_]*TOKEN=.+$/m,
  );
  const input = join(dir, name + ".yaml");
  await writeFile(input, recipe);
  execFileSync(hatch, ["init", "--from", input], {
    cwd: dir,
    env,
  });
  const cwd = join(dir, name);
  const keys = [];
  for (const item of await readdir(cwd, {
    recursive: true,
    withFileTypes: true,
  })) {
    if (item.isDirectory()) continue;
    const full = join(item.parentPath, item.name);
    const rel = full.slice(cwd.length + 1).replaceAll("\\", "/");
    if (rel === ".env") continue;
    keys.push(name + "/" + rel);
    const data = bytes(rel);
    assert.ok(
      !data.includes("private-test-value"),
      "source contained a sample value",
    );
    assert.deepEqual(
      data,
      await readFile(full),
      "native file disagrees with WebAssembly: " + rel,
    );
  }
  assert.deepEqual(Object.keys(tree).sort(), keys.sort());
  return bytes("README.md").toString("utf8");
}

// Send only the HTML and editor first. The heavy engine may still be in
// flight when someone on a slower connection reaches the second step.
export async function testStreaming(t, browser, pagePath) {
  const page = await readFile(pagePath);
  const split = page.indexOf('<script id="runtime"');
  assert(
    split > 0 && split < page.length / 10,
    "editor is too far into the page",
  );
  assert(page.indexOf("</script>") < split, "engine blocks the editor");
  const ctx = await browser.newContext({
    viewport: { width: 360, height: 640 },
    reducedMotion: "reduce",
  });
  const errors = [];
  let release;
  const server = createServer((req, res) => {
    if (req.url !== "/" || req.method !== "GET") {
      res.writeHead(404).end();
      return;
    }
    res.writeHead(200, {
      "Content-Type": "text/html; charset=utf-8",
      "Content-Length": page.length,
    });
    res.write(page.subarray(0, split));
    release = () => res.end(page.subarray(split));
  });
  t.after(async () => {
    await ctx.close();
    server.closeAllConnections();
    server.close();
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const p = await ctx.newPage();
  p.setDefaultTimeout(15000);
  p.on("pageerror", (e) => errors.push(e.message));
  p.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text().slice(0, 130));
  });
  await p.goto("http://127.0.0.1:" + server.address().port + "/#request", {
    waitUntil: "commit",
  });
  const l = (s) => p.locator(s);
  await l("#q-source:focus").waitFor();
  assert.equal(await l("#q-source").inputValue(), "");
  assert.equal(await l("#runtime").count(), 0);
  await p.keyboard.press("Escape");
  await l('[data-quick="start-request"]:focus').waitFor();
  await l("#q-name").fill("Workshop Logs");
  await l("#q-next").click();
  await l("#f-name-0").fill("part");
  assert.equal(await l("#runtime").count(), 0);
  await l("#q-next").click();
  await l("#resume-edit").click();
  await l("#q-next:focus").waitFor();
  assert.equal(await l("#f-name-0").inputValue(), "part");
  await l("#f-name-0").fill("part_name");
  await l("#q-next").click();
  await l("#preparing[open]").waitFor();
  release();
  await l("#q-next").filter({ hasText: "Download ZIP" }).waitFor();
  assert.match(await l(".q-review").innerText(), /part_name/);
  assert.deepEqual(errors, []);
}

export async function testStarterTheme(t, browser, pagePath) {
  const page = await readFile(pagePath);
  const server = createServer((req, res) => {
    if (req.url !== "/" || req.method !== "GET") {
      res.writeHead(404).end();
      return;
    }
    res.writeHead(200, {
      "Content-Type": "text/html; charset=utf-8",
      "Content-Length": page.length,
    });
    res.end(page);
  });
  t.after(() => {
    server.closeAllConnections();
    server.close();
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const origin = "http://127.0.0.1:" + server.address().port;
  const checkTheme = async (p, value) => {
    await p.locator('html[data-theme="' + value + '"]').waitFor();
    assert.equal(
      await p.getByRole("button", { name: "Toggle color theme" }).getAttribute(
        "aria-pressed",
      ),
      String(value === "dark"),
    );
    assert.equal(
      await p.locator("html").evaluate((root) => getComputedStyle(root).colorScheme),
      value,
    );
  };
  const ctx = await browser.newContext({ colorScheme: "dark" });
  t.after(() => ctx.close());
  const p = await ctx.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  p.on("request", (r) => {
    if (/^https?:/.test(r.url()) && !r.url().startsWith(origin + "/"))
      errors.push("unexpected network");
  });
  await p.goto(origin);
  await checkTheme(p, "dark");
  await p.emulateMedia({ colorScheme: "light" });
  await checkTheme(p, "light");
  await p.getByRole("button", { name: "Toggle color theme" }).click();
  await checkTheme(p, "dark");
  await p.reload();
  await checkTheme(p, "dark");
  await p.emulateMedia({ colorScheme: "dark" });
  await p.getByRole("button", { name: "Toggle color theme" }).click();
  await p.emulateMedia({ colorScheme: "light" });
  await p.emulateMedia({ colorScheme: "dark" });
  await checkTheme(p, "light");
  await p.reload();
  await checkTheme(p, "light");
  await p.evaluate(() => localStorage.setItem("hatch.starter.theme", "invalid"));
  await p.reload();
  await checkTheme(p, "dark");

  const offline = await browser.newContext({ colorScheme: "dark", offline: true });
  t.after(() => offline.close());
  await offline.addInitScript(() => {
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new DOMException("Test blocked storage", "SecurityError");
      },
    });
  });
  const file = await offline.newPage();
  file.on("pageerror", (e) => errors.push(e.message));
  file.on("request", (r) => {
    if (/^https?:/.test(r.url())) errors.push("unexpected network");
  });
  await file.goto(pathToFileURL(pagePath).href);
  await checkTheme(file, "dark");
  await file.getByRole("button", { name: "Toggle color theme" }).click();
  await checkTheme(file, "light");
  await file.reload();
  await checkTheme(file, "dark");
  assert.deepEqual(errors, []);
}

export async function testStarter(t, browser, hatch, pagePath) {
  const dir = await mkdtemp(join(tmpdir(), "hatch-source-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const ctx = await browser.newContext({
    viewport: { width: 320, height: 780 },
    reducedMotion: "reduce",
    colorScheme: "dark",
    offline: true,
  });
  t.after(() => ctx.close());
  const p = await ctx.newPage();
  const errors = [];
  p.on("pageerror", (err) => errors.push(err.message));
  p.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text().slice(0, 125));
  });
  ctx.on("request", (r) => {
    if (/^https?:/.test(r.url())) errors.push("unexpected network");
  });
  p.setDefaultTimeout(20000);
  await p.goto(pathToFileURL(pagePath).href);
  const l = (s) => p.locator(s);
  const choose = (s) => l('[data-quick="' + s + '"]').click();
  const width = async () =>
    assert.equal(
      await p.evaluate(() => document.documentElement.scrollWidth),
      p.viewportSize().width,
    );
  const download = async (button, filename) => {
    const [file] = await Promise.all([
      p.waitForEvent("download"),
      choose(button),
    ]);
    assert.equal(file.suggestedFilename(), filename);
    return readFile(await file.path());
  };
  assert.equal(await l("#quick input:visible").count(), 1);
  await reopenRequest(p, '[data-quick="help"]');
  // A standalone HTML build uses fixed public chapters. The developer kit
  // is exercised separately with its adjacent first-request.html.
  const checkLink = async (container, chapter = "") => {
    const link = l(container + " .q-walkthrough");
    assert.equal(
      await link.getAttribute("href"),
      "https://csr.sh/hatch/guide" + chapter,
    );
    assert.equal(await link.getAttribute("target"), "_blank");
    assert.equal(await link.getAttribute("rel"), "noopener noreferrer");
    assert.ok(!(await link.evaluate((a) => a === document.activeElement)));
  };
  await choose("help");
  await l("#launch-studio").waitFor();
  await checkLink("#modal");
  assert.match(
    starterModule,
    /^github\.com\/drblury\/hatch\/cmd\/hatch@v\d+\.\d+\.\d+$/,
  );
  for (const name of [
    "README.md",
    "docs/STUDIO.md",
    "docs/GETTING_STARTED.md",
    "docs/WORKFLOW.md",
  ]) {
    const guide = await readFile(
      new URL("../../" + name, import.meta.url),
      "utf8",
    );
    assert.ok(
      guide.includes("go install " + starterModule),
      name + " install differs from Starter",
    );
    if (name === "docs/STUDIO.md")
      assert.ok(guide.includes(go + " dev"), "Studio docs use a different CLI");
  }
  assert.equal(await l("#launch-studio").textContent(), go + " studio");
  assert.ok(
    (await readFile(pagePath, "utf8")).includes("<pre>" + go + " studio</pre>"),
  );
  await width();
  await l("#dismiss").click();
  await choose("start-request");
  await l("#q-find-request summary").click();
  assert.match(await l("#q-find-request").innerText(), /Copy as cURL/);
  await checkLink("#q-find-request", "#paste");
  const postFile = (name, headers = "") => ({
    name,
    mimeType: "text/plain",
    buffer: Buffer.from(
      "### Create a shift\r\nPOST /sites/shifts HTTP/1.1\r\nHost: test.invalid\r\n" +
        headers +
        'Content-Type: application/json\r\n\r\n{"start":10,"operator":"private-test-value"}',
    ),
  });
  const drop = (files) => l("#q-source").drop({ files });
  await l("#close").click();
  await l("#q-name").fill("My shifts");
  const homeDrop = (files) => l(".q-goals").drop({ files });
  await homeDrop(postFile("unrelated.zip"));
  await l("#q-failed").filter({ hasText: "Open recipe or ZIP" }).waitFor();
  assert.equal(await l("#q-source").inputValue(), "");
  // A project ZIP, split spec and client template all require different
  // next steps. Dropping a literal APIWeaver export finally yields a path.
  assert.match(await l("#q-failed").innerText(), /hatch\.yaml.*extracted/i);
  const textFile = (name, data) => ({
    name,
    mimeType: "text/plain",
    buffer: Buffer.from(data),
  });
  await drop(textFile("notes.sh", "echo leave-this-out"));
  await l("#q-failed").filter({ hasText: "single saved cURL POST" }).waitFor();
  assert.equal(await l("#q-source").inputValue(), "");
  await drop(
    textFile(
      "api.yml",
      'openapi: 3.0.3\npaths:\n  $ref: "./resources/_index.yml"',
    ),
  );
  await l("#q-failed").filter({ hasText: "combined OpenAPI" }).waitFor();
  const client =
    "curl -q -i --globoff --max-time 35 -X POST 'http://example.invalid/pickup' -H 'Content-Type: application/json' --data-raw '<JSON_BODY>' -H \"Authorization: Bearer $HATCH_API_TOKEN\"";
  await drop(textFile("request.sh", client));
  await l("#q-failed").filter({ hasText: "Include request data" }).waitFor();
  await drop(
    textFile(
      "request.sh",
      client.replace("<JSON_BODY>", '{"count":0,"loaded":false}'),
    ),
  );
  await l("#q-proposal").filter({ hasText: "POST /pickup" }).waitFor();
  assert.match(await l("#q-shape").innerText(), /required fields and limits/);
  assert.doesNotMatch(
    await l("#q-shape").innerText(),
    /HATCH_API_TOKEN|example.invalid/,
  );
  await l("#close").click();
  assert.equal(await l("#q-name").inputValue(), "My shifts");
  await homeDrop(postFile("unrelated.zip"));
  await l("#q-failed").filter({ hasText: "Open recipe or ZIP" }).waitFor();
  await drop(postFile("settings.env"));
  await l("#q-failed").filter({ hasText: "text file" }).waitFor();
  assert.equal(await l("#q-source").inputValue(), "");
  await l("#close").click();
  await homeDrop(postFile("file.http"));
  await l("#q-use").click();
  assert.equal(await l("#q-name").inputValue(), "My shifts");
  assert.equal(await l("#q-path").inputValue(), "/sites/shifts");
  await choose("restore");
  assert.equal(await l("#q-name").inputValue(), "My shifts");
  await l("#q-name").fill("");
  await homeDrop([postFile("one.rest"), postFile("two.http")]);
  await l("#q-failed").filter({ hasText: "one file" }).waitFor();
  await drop(
    postFile("blocked.http", "Authorization: Bearer private-test-value\r\n"),
  );
  await l("#q-failed").filter({ hasText: "Remove credentials" }).waitFor();
  assert.doesNotMatch(await l("#q-failed").innerText(), /private-test-value/);
  await drop(postFile("request.http", "Pragma: no-cache\r\n"));
  await l("#q-use").waitFor();
  assert.match(await l("#q-proposal").innerText(), /POST \/sites\/shifts/);
  await l("#q-edit-source").click();
  await l("#q-add-example").click();
  await l("#q-another").fill('{"start":9}');
  await l("#q-inspect").click();
  assert.match(await l("#q-shape").innerText(), /operator · Text · optional/);
  await l("#q-use").click();
  assert.equal(await l("#q-path").inputValue(), "/sites/shifts");
  await keyboardReview(p, "Download ZIP");
  assert.match(await l("#q-checks").innerText(), /Both examples fit/);
  await choose("back");
  assert.doesNotMatch(
    await l("#quick").innerText(),
    /private-test-value|test.invalid/,
  );
  // A generated test can pass even though a client example fails. Check the
  // imported bodies before download without putting either in the page.
  await l('[data-row="0"] summary').click();
  await l("#f-min-0").fill("10");
  await l("#f-min-0").press("Control+Enter");
  await l("#q-fix-import").waitFor();
  assert.match(await l("#q-checks").innerText(), /Example 2 conflicts/);
  assert.match(await l("#q-checks").innerText(), /start needs at least 10/);
  assert.doesNotMatch(
    await l("#quick").innerText(),
    /private-test-value|test.invalid/,
  );
  await width();
  await l("#q-try summary").click();
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  await l("#q-check-related")
    .filter({ hasText: "Example 2 conflicts" })
    .click();
  await l("#q-fix-import:focus").waitFor();
  await l("#q-fix-import").press("Enter");
  await l("#f-min-0:focus").waitFor();
  await l("#f-min-0").press("9");
  assert.equal(await l("#f-min-0").inputValue(), "9");
  await choose("next");
  await l("#q-checks").filter({ hasText: "Both examples fit" }).waitFor();
  await l("#q-try summary").click();
  await choose("check");
  assert.equal(await l("#q-check-related").isHidden(), true);
  await l("#q-forget-import").click();
  assert.equal(await l("#q-checks").isHidden(), true);
  await choose("back");
  await choose("next");
  await l("#q-next").filter({ hasText: "Download ZIP" }).waitFor();
  assert.equal(await l("#q-checks").isHidden(), true);
  await choose("back");
  await choose("restore");
  await choose("start-request");
  await l("#q-source").fill('{"operator":"private-test-value"}');
  await l("#q-inspect").click();
  await l("#q-use").click();
  assert.equal(await l("#q-name").inputValue(), "incoming-events");
  await l("#q-name").fill("Shifts");
  assert.equal(await l("#q-path").getAttribute("placeholder"), "/shifts");
  await width();
  await choose("restore");
  assert.equal(await l("#q-name").inputValue(), "");
  await choose("start-request");
  const properties = Object.fromEntries(
    Array.from({ length: 10 }, (_, i) => [
      "description" + i,
      { type: "string", minLength: 1024 },
    ]),
  );
  const schema = {
    type: "object",
    properties,
    required: Object.keys(properties),
  };
  const post = { requestBody: { content: { "application/json": { schema } } } };
  await l("#q-source").fill(
    JSON.stringify({ openapi: "3.0.3", paths: { "/reports": { post } } }),
  );
  await l("#q-inspect").click();
  await l("#q-use").click();
  await choose("next");
  await l("#q-next").filter({ hasText: "Download ZIP" }).waitFor();
  assert.equal(await l("#q-checks").isHidden(), true);
  assert.equal(
    await l("#quick pre").textContent(),
    "hatch request POST /reports -i --sample",
  );
  assert.ok((await l("#q-body").inputValue()).length > 8192);
  await choose("back");
  await choose("restore");
  await l("#q-name").fill("CON");
  await choose("next");
  await l("#q-name:focus[aria-invalid=true]").waitFor();
  await l("#q-name").fill("Log");
  await l("#q-name").press("Enter");
  assert.equal(
    await l("#q-module").getAttribute("placeholder"),
    "example.com/log-service",
  );
  await width();
  await choose("next");
  await l("#q-next").filter({ hasText: "Download ZIP" }).waitFor();
  await width();
  let recipe = await download("recipe", "hatch.yaml");
  let file = await download("next", "log.zip");
  await checkLink("#modal", "#run");
  assert.equal(await l("#run-shutdown, #run-cluster").count(), 0);
  // A soft wrap on a phone must not introduce a newline into the terminal.
  // Exercise both copy paths without reading or changing the system clipboard.
  const copy = l('[data-copy="run-local"]');
  await p.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: async (value) => {
          window.copiedForTest = value;
        },
      },
    });
  });
  await copy.click();
  await l("#copy-message").filter({ hasText: "Copied" }).waitFor();
  assert.equal(await p.evaluate(() => window.copiedForTest), go + " dev");
  await p.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", { value: undefined });
  });
  await copy.click();
  await l("#copy-message").filter({ hasText: "Text selected" }).waitFor();
  assert.equal(await p.evaluate(() => getSelection().toString()), go + " dev");
  await p.evaluate(() => {
    getSelection().removeAllRanges();
    delete navigator.clipboard;
    delete window.copiedForTest;
  });
  assert.ok(await l("#run-ports").isHidden());
  await l("details:has(#run-ports) summary").click();
  assert.equal(await l("#run-ports").innerText(), go + " setup --auto-ports");
  await width();
  assert.ok(await l("#runner-hint").isHidden());
  assert.equal(await l("#run-local").textContent(), go + " dev");
  assert.ok(
    (await l("#run-test").textContent()).startsWith(
      go + " request POST /log -i ",
    ),
  );
  await l("#installed").check();
  assert.ok(await l("#runner-hint").isVisible());
  assert.equal(await l("#run-local").textContent(), "hatch dev");
  assert.equal(await l("#run-ports").innerText(), "hatch setup --auto-ports");
  await l("details:has(#run-ports) summary").click();
  assert.match(await l(".q-first").innerText(), /HTTP 201/);
  assert.match(
    await l(".q-first").innerText(),
    /o\s+Open the API explorer.*log.*HATCH_API_TOKEN/,
  );
  assert.ok(await l("#run-test").isHidden());
  await l("details:has(#run-test) summary").click();
  assert.ok(await l("#run-test").isVisible());
  const first = await l("#run-test").textContent();
  assert.match(first, /hatch request POST \/log -i/);
  assert.ok((await compare(hatch, dir, file, recipe)).includes(first));
  await l("#installed").uncheck();
  assert.equal(await l("#run-local").textContent(), go + " dev");
  assert.equal(
    await l("#run-test").textContent(),
    first.replace(/^hatch /, go + " "),
  );
  assert.equal(await l("#run-ports").textContent(), go + " setup --auto-ports");
  assert.ok(await l("#runner-hint").isHidden());
  await width();
  await l("#close").click();
  await choose("back");
  await choose("back");
  await p.setViewportSize({ width: 1280, height: 840 });
  // Keep the action row visible even with a small on-screen keyboard.
  await p.setViewportSize({ width: 320, height: 380 });
  const actionVisible = (id) =>
    l(id).evaluate((b) => {
      const { left, top, width, height, bottom } = b.getBoundingClientRect();
      const target = document.elementFromPoint(
        left + width / 2,
        top + height / 2,
      );
      return height >= 40 && bottom <= innerHeight && b.contains(target);
    });
  await l("#q-name").fill("Flight delays");
  await choose("start-request");
  await l("#q-source").fill(
    `curl -X POST https://edge.invalid/v1/delays --json '{"reason":"private-test-value","minutes":3,"diverted":false}'`,
  );
  assert.ok(await actionVisible("#q-inspect"));
  await l("#q-inspect").click();
  assert.ok(await actionVisible("#q-use"));
  assert.ok(await actionVisible("#close"));
  await l("#q-use").click();
  await p.setViewportSize({ width: 1280, height: 840 });
  assert.equal(await l("#q-path").inputValue(), "/v1/delays");
  assert.equal(await l("#q-name").inputValue(), "Flight delays");
  // A sample cannot tell us whether whitespace is allowed or how large
  // a body the service accepts. Keep these checks explicit and optional.
  await l('[data-row="0"] summary').click();
  await l("#f-nonblank-0").check();
  await l("#f-max-0").fill("0");
  await choose("next");
  await l("#f-max-0:focus[aria-invalid=true]").waitFor();
  await l("#f-max-0").fill("");
  await l("#q-extra summary").click();
  await l("#q-limit").fill("65537");
  await choose("next");
  await l("#q-limit:focus[aria-invalid=true]").waitFor();
  await l("#q-limit").fill("1");
  await l("#f-min-0").fill("1024");
  await choose("next");
  await l("#q-limit:focus[aria-invalid=true]").waitFor();
  await l("#q-inline-error")
    .filter({ hasText: "first test request" })
    .waitFor();
  await l("#f-min-0").fill("");
  await l("#q-limit").fill("16");
  await l("#q-module").fill("vendor");
  await choose("next");
  await l("#q-module:focus[aria-invalid=true]").waitFor();
  await l("#q-module").fill("example.org/airport/delays");
  await l("#q-forward").fill("gate.display, dispatch.sync");
  await choose("next");
  await l("#q-next").filter({ hasText: "Download ZIP" }).waitFor();
  await l("#q-try summary").click();
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  await l("#q-body").fill('{"reason":"  ","minutes":1,"diverted":false}');
  assert.equal(await l("#q-feedback").textContent(), "");
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /reason.*whitespace/);
  assert.equal(await l("#q-body").getAttribute("aria-invalid"), "true");
  await choose("reset-body");
  assert.equal(await l("#q-body").getAttribute("aria-invalid"), null);
  await l("#q-body").fill(
    '{"reason":"private-test-value","minutes":1,"diverted":false}',
  );
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  recipe = await download("recipe", "hatch.yaml");
  file = await download("next", "flight-delays.zip");
  const project = load(recipe.toString());
  assert.equal(project.handlers.length, 3);
  assert.equal(project.runtime.settings["body-limit"], "16384");
  assert.match(recipe.toString(), /reason:string:required:nonblank/);
  assert.match(
    Buffer.from(unzipSync(file)["flight-delays/.env.example"]).toString(),
    /^APP_SERVER_BODY_LIMIT=16384$/m,
  );
  assert.equal(project.module, "example.org/airport/delays");
  assert.equal(project.endpoints[0].path, "/v1/delays");
  assert.equal(await l("#run-local").textContent(), go + " dev");
  await compare(hatch, dir, file, recipe);
  await l("#close").click();

  await p.reload();
  await choose("goal:records");
  await choose("start-request");
  await l("#q-source").fill('{"service":"overnight"}');
  await l("#q-inspect").click();
  assert.equal(await l("#q-goal").inputValue(), "records");
  await l("#q-use").click();
  await choose("restore");
  await l("#q-name").fill("statuses");
  await choose("next");
  await l('[data-row="0"] .q-limits summary').click();
  await l("#f-choices-0").fill("draft, active, closed");
  await choose("back");
  await choose("goal:webhook");
  await choose("next");
  assert.equal(await l("#f-choices-0").inputValue(), "draft, active, closed");
  await l("#f-type-0").selectOption("integer");
  await l("#f-type-0").selectOption("string");
  assert.equal(await l("#f-choices-0").inputValue(), "");
  await p.reload();
  await choose("start-request");
  await l("#q-file").setInputFiles(
    fileURLToPath(new URL("./testdata/shipping.yaml", import.meta.url)),
  );
  await l("#q-shape .q-structure > summary").click();
  assert.match(await l("#q-shape").innerText(), /items\[\]\.quantity/);
  await l("#q-use").click();
  assert.equal(await l("#q-name").inputValue(), "shipments-intake");
  assert.equal(await l("#f-type-2").inputValue(), "objects");
  assert.equal(
    await l("#f-choices-0").inputValue(),
    "ground, priority, overnight",
  );
  await l('[data-row="0"] .q-limits summary').click();
  await l("#f-choices-0").fill("");
  await l("#f-choices-0").fill("ground, priority, overnight");
  await l("#f-in-1 > summary").click();
  await l("[data-nested='1-1'] summary").click();
  await l("#f-choices-1-1").fill("Berlin, ,Paris");
  await l("#f-in-1 > summary").click();
  await choose("next");
  await l("#f-choices-1-1:focus").waitFor();
  await l("#f-choices-1-1").fill("");
  await l("#f-in-1 > summary").click();
  await l("#f-in-2 > summary").click();
  assert.equal(await l("#f-required-2-2").isChecked(), false);
  await l("#f-required-2-2").check();
  await l("#f-in-2 [data-nested='2-1'] summary").click();
  await l("#f-min-2-1").fill("1001");
  await l("#f-in-2 > summary").click();
  await choose("next");
  await l("#f-max-2-1:focus").waitFor();
  await l("#f-min-2-1").fill("2");
  await width();
  await choose("next");
  await l("#q-try summary").click();
  const draft = JSON.parse(await l("#q-body").inputValue());
  assert.equal(draft.items[0].quantity, 2);
  assert.equal(draft.service, "ground");
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  draft.items.push({ quantity: 1, sku: "private-test-value" });
  await l("#q-body").fill(JSON.stringify(draft));
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /items\[1\].quantity.*2/);
  assert.match(
    await l("#q-feedback").innerText(),
    /items\[1\].fragile is required/,
  );
  const jump = l("#q-feedback button");
  assert.equal(await jump.count(), 2);
  assert.equal(await jump.first().innerText(), "Go to item 2");
  await jump.last().click();
  assert.ok(await l("#q-body:focus").count());
  await l("#q-body").press("End");
  await jump.last().press("Enter");
  await l("#q-body").pressSequentially(',"fragile":true');
  await choose("check");
  assert.equal(await jump.count(), 1);
  await jump.first().click();
  assert.equal(
    await l("#q-body").evaluate((el) =>
      el.value.slice(el.selectionStart, el.selectionEnd),
    ),
    "1",
  );
  await l("#q-body").press("2");
  draft.items[1].quantity = 2;
  draft.items[1].fragile = true;
  assert.deepEqual(JSON.parse(await l("#q-body").inputValue()), draft);
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  // A correct selection can still be far outside the visible textarea.
  draft.items = Array.from({ length: 12 }, () => ({ ...draft.items[1] }));
  draft.items[11].quantity = 0;
  await l("#q-body").fill(JSON.stringify(draft, null, 2));
  await l("#q-body").evaluate((el) => {
    el.setSelectionRange(0, 0);
    el.scrollTop = 0;
  });
  await choose("check");
  assert.equal(await jump.innerText(), "Go to item 12");
  await jump.click();
  const shown = await l("#q-body").evaluate((el) => ({
    selected: el.value.slice(el.selectionStart, el.selectionEnd),
    below: el.scrollHeight - el.clientHeight - el.scrollTop,
  }));
  assert.equal(shown.selected, "0");
  assert.ok(shown.below < 120, "item 12 should be in view");
  assert.equal(await l(".q-measure").count(), 0);
  await l("#q-body").press("2");
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  // A body the client accepts can be stricter than the user's first
  // request suggested. Recheck the exact string, including whitespace,
  // and focus the matching control inside the list.
  await p.setViewportSize({ width: 320, height: 568 });
  const retry = JSON.stringify(draft, null, 2).replace(
    '"quantity": 0',
    '"quantity": 1',
  );
  await l("#q-body").fill(retry);
  await choose("check");
  assert.equal(await l("#q-mismatch").innerText(), "My app accepts this");
  await l("#q-mismatch").press("Enter");
  await l("#q-target:focus").waitFor();
  await checkLink("#q-adjust", "#compare");
  assert.equal(
    await l("#q-target option:checked").textContent(),
    "items[].quantity",
  );
  await width();
  await l("#q-edit-rule").press("Enter");
  await l("#f-min-2-1:focus").waitFor();
  assert.match(await l("#q-next").innerText(), /Review and retest/);
  await choose("next");
  await l("#q-feedback:focus").waitFor();
  assert.match(await l("#q-feedback").innerText(), /Still rejected/);
  await l("#q-mismatch").click();
  await l("#q-edit-rule").click();
  await l("#f-min-2-1").fill("1");
  await choose("next");
  await l("#q-feedback:focus").waitFor();
  assert.equal(await l("#q-body").inputValue(), retry);
  assert.match(await l("#q-feedback").innerText(), /Accepted as expected/);
  await l("#q-finish").click();
  assert.doesNotMatch(await l("#q-body").inputValue(), /private-test-value/);
  await l("#q-body").fill("[");
  await choose("check");
  assert.ok(await l("#q-mismatch").isHidden());
  await l("#q-body").fill(retry);
  await choose("check");
  await l("#q-mismatch").click();
  await l("#q-target").selectOption({ label: "items[].quantity" });
  await l("#q-edit-rule").click();
  await l("#f-min-2-1").fill("2");
  await choose("next");
  await l("#q-feedback:focus").waitFor();
  assert.match(await l("#q-feedback").innerText(), /Rejected as expected/);
  assert.equal(await l("#q-body").inputValue(), retry);
  await width();
  await p.setViewportSize({ width: 1280, height: 840 });
  recipe = await download("recipe", "hatch.yaml");
  assert.doesNotMatch(recipe.toString(), /private-test-value/);
  const fields = load(recipe.toString()).schemas[0].fields;
  assert.deepEqual(fields[0].choices, ["ground", "priority", "overnight"]);
  assert.equal(fields[2].fields[2].required, true);
  file = await download("next", "shipments-intake.zip");
  await compare(hatch, dir, file, recipe);
  assert.equal(await l("#run-local").textContent(), go + " dev");
  // Validate both the checkout and an independent module download. Before
  // tagging, CI can select the exact public candidate for the second check.
  // Never substitute that commit into the page or fall back on download errors.
  if (browser.browserType().name() === "chromium") {
    const options = {
      cwd: join(dir, "shipments-intake"),
      env,
      timeout: 240_000,
      stdio: ["ignore", "pipe", "pipe"],
    };
    execFileSync(hatch, ["validate"], options);
    const commit = env.HATCH_TEST_STARTER_COMMIT;
    if (commit) assert.match(commit, /^[0-9a-f]{40}$/);
    const cli = commit
      ? starterModule.split("@")[0] + "@" + commit
      : starterModule;
    console.log("Validating downloaded project with " + cli);
    execFileSync("go", ["run", cli, "validate"], options);
  }
  await l("#close").click();

  await p.reload();
  await choose("goal:worker");
  await l("#q-name").fill("Sorter");
  await choose("next");
  await l("#q-topics").fill("sort.north,sort.east");
  await l("#q-forward").fill("tracking.scan,stock.arrived");
  await l("#q-extra summary").click();
  await l("#q-limit").fill("9");
  await l("#q-bridge").uncheck();
  assert.ok(await l("#q-limit").isHidden());
  await choose("next");
  await l("#q-next").filter({ hasText: "Download ZIP" }).waitFor();
  recipe = await download("recipe", "hatch.yaml");
  file = await download("next", "sorter.zip");
  assert.match(await l("#run-test").textContent(), /try sort\.north/);
  assert.equal(load(recipe.toString()).features.api, false);
  assert.equal(
    load(recipe.toString()).runtime.settings?.["body-limit"],
    undefined,
  );
  await compare(hatch, dir, file, recipe);

  // Try a new service from a caller's own request. No starter or saved recipe.
  await p.reload();
  await l("#q-name").fill("Parcel intake");
  await choose("start-request");
  await l("#q-source").fill(
    `curl -X POST https://test.invalid/v3/scans --json '{"dock_id":"private-test-value","checkpoints":[{"sku":"private-test-value","packages":3}],"priority":true}'`,
  );
  await l("#q-inspect").click();
  await l("#q-use").click();
  assert.ok(await l("#q-target-local").isChecked());
  assert.ok(await l("#q-scaling").isHidden());
  await l("#q-target-kubernetes").check();
  assert.equal(await l("#q-scaling").inputValue(), "fixed");
  assert.equal(await l("#q-badge").textContent(), "Kubernetes");
  assert.match(await l("#q-pool-size").textContent(), /2 API pods · 3 workers · up to 40/);
  await l("#q-pool summary").click();
  assert.match(await l("#q-pool-note").innerText(), /Reserve 16 more/);
  const budget = l("#q-budget");
  await budget.fill("-3");
  assert.equal(await budget.getAttribute("aria-invalid"), "true");
  await budget.fill("29");
  assert.match(await l("#q-budget-result").innerText(), /at least 30/);
  assert.ok(await l("#q-budget-flag").isHidden());
  await budget.fill("48");
  await budget.press("Enter");
  assert.equal(await l("#q-budget-flag").innerText(), "--set worker.replicas=2");
  await budget.fill("56");
  assert.match(await l("#q-budget-result").innerText(), /limits fit/);
  assert.ok(await l("#q-budget-flag").isHidden());
  await budget.fill("40");
  assert.match(await l("#q-scale-hint").innerText(), /three workers/i);
  await l("#q-scaling").selectOption("idle");
  assert.match(await l("#q-scale-hint").innerText(), /KEDA/);
  assert.match(await l("#q-pool-size").textContent(), /0–8 workers · up to 80/);
  assert.equal(await l("#q-budget-flag").innerText(),
    "--set connections.application=2,connections.queue=3,worker.scaling.maxReplicas=4");
  assert.ok(!(await l("#q-replay").isChecked()));
  await l("#q-runtime summary").click();
  assert.ok(await l("#q-interruptions").isDisabled());
  assert.equal(await l("#q-interruptions").inputValue(), "0");
  assert.ok(!(await l("#q-workflows").isChecked()));
  await l("#q-replay").check();
  await l("#q-interruptions").selectOption("3");
  assert.match(await l("#q-loss-note").innerText(), /3 consecutive expired leases/);
  await l("#q-replay").uncheck();
  assert.ok(await l("#q-interruptions").isDisabled());
  assert.equal(await l("#q-interruptions").inputValue(), "0");
  await l("#q-replay").check();
  await l("#q-interruptions").selectOption("5");
  await l("#q-workflows").check();
  assert.match(await l("#q-clock-note").innerText(), /polling and startup/);
  await l("#q-extra summary").click();
  await l("#q-topics").fill("parcels.scanned");
  await l("#q-forward").fill("parcels.audit,parcels.stock");
  await p.setViewportSize({ width: 320, height: 740 });
  await width();
  await choose("next");
  await l(".q-decision").waitFor();
  await width();
  assert.match(await l(".q-decision").innerText(), /Idempotency-Key/);
  assert.doesNotMatch(await l(".q-review").innerText(), /in-process|no Docker/i);
  recipe = await download("recipe", "hatch.yaml");
  file = await download("next", "parcel-intake.zip");
  assert.equal(await l("#run-local").textContent(), go + " dev --deps");
  for (const [id, cmd] of [["shutdown", "down"], ["cluster", "cluster"]]) {
    const code = l("#run-" + id);
    await l("details").filter({ has: code }).locator("summary").click();
    assert.ok(await code.isVisible());
    assert.equal(await code.textContent(), go + " " + cmd);
    await l("#installed").check();
    assert.equal(await code.textContent(), "hatch " + cmd);
    await l("#installed").uncheck();
    assert.equal(await code.textContent(), go + " " + cmd);
    await width();
    assert.ok(await l("#modal").evaluate((el) => el.scrollWidth <= el.clientWidth + 1));
  }
  assert.match(await l("#run-test").textContent(), /POST \/v3\/scans --key/);
  const deployed = load(recipe.toString());
  assert.equal(deployed.target, "kubernetes");
  assert.equal(deployed.scaling, "idle");
  assert.ok(!recipe.toString().includes("budget"));
  assert.equal(deployed.runtime.operations, "replay");
  assert.equal(deployed.runtime.settings["max-interruptions"], "5");
  assert.equal(deployed.features.workflows, true);
  assert.equal(deployed.transport, "postgres");
  const chart = unzipSync(file);
  assert.ok(chart["parcel-intake/deploy/helm/Chart.yaml"]);
  assert.match(Buffer.from(chart["parcel-intake/deploy/helm/values.yaml"]).toString(), /maxInterruptions: 5/);
  assert.match(Buffer.from(chart["parcel-intake/deploy/helm/templates/_inputs.tpl"]).toString(), /pf\.clock\.parcel-intake/);
  assert.match(Buffer.from(chart["parcel-intake/deploy/helm/templates/_inputs.tpl"]).toString(), /parcels\.audit.*parcels\.scanned.*parcels\.stock/);
  await compare(hatch, dir, file, recipe);

  await p.reload();
  await choose("goal:worker");
  await l("#q-name").fill("Multi worker");
  await choose("next");
  await l("#q-topics").fill("jobs.east,jobs.west");
  await l("#q-bridge").uncheck();
  await l("#q-forward").fill("queue.other");
  assert.ok(await l("#q-owner").isHidden());
  await l("#q-target-shared").check();
  await l("#q-owner").selectOption("other");
  assert.match(await l("#q-owner-help").innerText(),/stay pending/i);
  assert.ok(await l("#q-scaling").isHidden());
  await choose("next");
  await l(".q-decision").waitFor();
  recipe = await download("recipe", "hatch.yaml");
  file = await download("next", "multi-worker.zip");
  assert.equal(load(recipe.toString()).target, "shared");
  assert.equal(await l("#run-shutdown").textContent(), go + " down");
  assert.equal(await l("#run-cluster").count(), 0);
  assert.equal(load(recipe.toString()).features.api, false);
  assert.equal(unzipSync(file)["multi-worker/deploy/helm/Chart.yaml"], undefined);
  assert.equal(load(recipe.toString()).handlers.length, 1);
  assert.equal(load(recipe.toString()).handlers[0].publish,"queue.other");
  await compare(hatch, dir, file, recipe);

  await p.reload();
  await choose("goal:worker");
  await l("#q-name").fill("Fulfil parcels");
  await choose("next");
  await l("#q-topics").fill("warehouse.ready");
  await l("#q-target-kubernetes").check();
  await l("#q-forward").fill("carrier.notify,carrier.book");
  await l("#q-owner").selectOption("https");
  await choose("next");
  assert.match(await l("#q-issue").innerText(),/one destination/i);
  await l("#q-forward").fill("carrier.notify");
  await choose("next");
  assert.match(await l("#q-issue").innerText(),/deduplicates/i);
  await l("#q-keyed").check();
  await l("#q-forward").fill("carrier.notify2");
  assert.ok(!(await l("#q-keyed").isChecked()));
  await l("#q-forward").fill("carrier.notify");
  await l("#q-keyed").check();
  await l("#q-bridge").uncheck();
  assert.match(await l("#q-pool-size").textContent(), /0 API pods · 3 workers · up to 24/);
  await l("#q-pool summary").click();
  await budget.fill("24");
  assert.equal(await l("#q-budget-flag").innerText(), "--set worker.replicas=2");
  await l("#q-bridge").check();
  await width();
  await choose("next");
  await l(".q-decision").waitFor();
  assert.match(await l(".q-decision").innerText(),/hatch-recipient/);
  recipe = await download("recipe","hatch.yaml");
  file = await download("next","fulfil-parcels.zip");
  assert.ok(load(recipe.toString()).handlers[1].deliver_http);
  const shipped = unzipSync(file);
  assert.ok(shipped["fulfil-parcels/internal/delivery/http.go"]);
  assert.match(Buffer.from(shipped["fulfil-parcels/handlers/destination1.go"]).toString(),/delivery.Configured/);
  await compare(hatch,dir,file,recipe);

  await p.reload();
  await choose("goal:worker");
  await l("#q-name").fill("Parcel billing");
  await choose("next");
  await l("#q-topics").fill("orders.created");
  await l("#q-target-kubernetes").check();
  await l("#q-forward").fill("orders.bill,orders.ship");
  await l("#q-owner").selectOption("named");
  await l("#q-recipient-0").fill("billing");
  await l("#q-projection-0").fill("id=order_id,total=price.cents");
  await l("#q-retry-0").check();
  await l("#q-recipient-0").fill("finance");
  assert.ok(!(await l("#q-retry-0").isChecked()));
  await l("#q-retry-0").check();
  await l("#q-recipient-1").fill("bad name");
  await choose("next");
  assert.match(await l("#q-issue").innerText(), /lowercase letter/i);
  await l("#q-recipient-1").fill("carrier");
  await l("#q-projection-1").fill("id=order_id,sku=item.sku");
  await l("#q-forward").fill("orders.ship,orders.bill");
  assert.equal(await l("#q-recipient-0").inputValue(), "carrier");
  assert.equal(await l("#q-projection-0").inputValue(), "id=order_id,sku=item.sku");
  assert.ok(!(await l("#q-retry-0").isChecked()));
  assert.ok(await l("#q-retry-1").isChecked());
  await l("#q-replay").check();
  await width();
  await choose("next");
  await l(".q-decision").waitFor();
  assert.match(await l(".q-decision").innerText(), /carrier, finance/);
  recipe = await download("recipe", "hatch.yaml");
  file = await download("next", "parcel-billing.zip");
  const handlers = load(recipe.toString()).handlers;
  assert.equal(handlers[1].recipient, "carrier");
  assert.equal(handlers[1].delivery_policy, "review");
  assert.equal(handlers[2].recipient, "finance");
  assert.equal(handlers[2].delivery_policy, "idempotent");
  assert.equal(handlers[2].delivery_fields, "id=order_id,total=price.cents");
  const distributed = unzipSync(file);
  assert.ok(distributed["parcel-billing/internal/delivery/ledger.go"]);
  assert.match(Buffer.from(distributed["parcel-billing/deploy/helm/templates/_inputs.tpl"]).toString(), /carrier,finance/);
  await compare(hatch, dir, file, recipe);

  await p.reload();
  await reviewInventory(p, true, width);
  recipe = await download("recipe", "hatch.yaml");
  file = await download("next", "inventory-api.zip");
  assert.doesNotMatch(recipe.toString(), /private-sentinel|warehouse-session/i);
  assert.match(await l(".q-first").innerText(), /Hatch-Contract: preview/);
  const imported = await compare(hatch, dir, file, recipe);
  assert.match(imported, /hatch request --operation findInventory -i/);
  assert.deepEqual(errors, []);
}

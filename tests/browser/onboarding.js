// Start without a recipe. Test the guide before the explicit template and
// handoff journeys. All customer values below are synthetic leak sentinels.
import assert from "node:assert/strict";
import { readFile, readdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { dump } from "js-yaml";
import { execFileSync } from "node:child_process";

function controls(p) {
  const l = (s) => p.locator(s);
  const choose = (name) => l('[data-quick="' + name + '"]').click();
  const value = (id) => l("#" + id).inputValue();
  const fill = (id, val) => l("#" + id).fill(val);
  const review = async () => {
    await choose("next");
    await l("#q-next").filter({ hasText: "Create service" }).waitFor();
  };
  return { l, choose, value, fill, review };
}

// Native dialog.close() queues its close event. Force the next paste in
// the same turn so the previous panel cannot silently erase the new one.
export async function reopenRequest(p, previous) {
  const result = await p.evaluate(async (previous) => {
    const modal = document.getElementById("dialog");
    const text = 'POST /work HTTP/1.1\n\n{"permit":"synthetic"}';
    const close = () => {
      if (!modal.open) throw Error("The requested panel did not open");
      const closed = new Promise((resolve) =>
        modal.addEventListener("close", resolve, { once: true }),
      );
      modal.close();
      return closed;
    };
    const paste = () => {
      const event = new Event("paste", { bubbles: true, cancelable: true });
      Object.defineProperty(event, "clipboardData", {
        value: { getData: (type) => (type === "text/plain" ? text : "") },
      });
      document.getElementById("q-name").dispatchEvent(event);
      return document.getElementById("q-source");
    };
    document.querySelector(previous).click();
    const closed = close();
    const first = paste();
    await closed;
    const kept =
      modal.open && first?.value === text && first === document.activeElement;
    const dismissed = close();
    const second = paste();
    await dismissed;
    const replaced =
      !first?.isConnected &&
      first?.value === "" &&
      second?.value === text &&
      second === document.activeElement;
    await close();
    return {
      kept,
      replaced,
      cleared: !second?.isConnected && second?.value === "",
    };
  }, previous);
  assert.deepEqual(result, { kept: true, replaced: true, cleared: true });
}

// The first Tab from the second step can take a borrowed shape straight
// to preview. Leave every field reachable to someone who keeps tabbing.
export async function keyboardReview(p, action) {
  const name = p.context().browser().browserType().name();
  const tab =
    name === "webkit" && process.platform === "darwin" ? "Alt+Tab" : "Tab";
  const visible = (el) => {
    const b = el.getBoundingClientRect();
    return (
      b.top >= 0 &&
      b.bottom <= innerHeight &&
      el.contains(
        document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2),
      )
    );
  };
  await p.locator("#q-heading:focus").waitFor();
  const review = p.getByRole("button", { name: "Review service", exact: true });
  assert.equal(
    await review.getAttribute("aria-keyshortcuts"),
    "Control+Enter Meta+Enter",
  );
  assert.ok(
    await review.evaluate(visible),
    "Review service is outside the viewport",
  );
  await p.keyboard.press(tab);
  const skip = p.getByRole("button", { name: "Skip to review" });
  assert.ok(
    await skip.evaluate((el) => el === document.activeElement),
    "Tab must offer review without traversing each input",
  );
  assert.ok(
    await skip.evaluate(visible),
    "The focused shortcut must be visible",
  );
  await p.keyboard.press("Enter");
  await p.locator("#q-next").filter({ hasText: action }).waitFor();
  assert.equal(await skip.count(), 0);
  assert.equal(
    await p.locator("#q-next").getAttribute("aria-keyshortcuts"),
    null,
  );
}

export async function guidedStart(p, click, ready, capture) {
  const { l, choose, value, fill, review } = controls(p);
  // One required decision beyond the initial goal. No options or syntax
  // borrowed from the warehouse example should leak into this service.
  assert.equal(await l("#quick input:visible").count(), 1);
  assert.equal(await l("#quick .option").count(), 3);
  assert.equal(
    await l("#quick [aria-pressed=true]")
      .innerText()
      .then((s) => s.split("\n")[0]),
    "Save and edit records",
  );
  // A default form can contain an empty list. Ask for its type and allow
  // a second real request to explain the items without editing the first.
  const initial = {
    name: "first.json",
    mimeType: "application/json",
    buffer: Buffer.from('{"equipment":"private-synthetic","n":1}'),
  };
  await l("#q-name").fill("Site Checks");
  // A full request pasted in the obvious first input must reach the local
  // review intact. The name input alone would discard newlines and cap it.
  const pasted =
    'POST /work HTTP/1.1\nContent-Type: application/json\n\n{"permit":"' +
    "x".repeat(140) +
    '"}';
  const paste = (value) =>
    l("#q-name").evaluate((name, text) => {
      const event = new Event("paste", { bubbles: true, cancelable: true });
      Object.defineProperty(event, "clipboardData", {
        value: { getData: (type) => (type === "text/plain" ? text : "") },
      });
      return name.dispatchEvent(event);
    }, value);
  assert.equal(await paste("Post Office"), true);
  assert.equal(await paste(pasted), false);
  await l("#q-source:focus").waitFor();
  assert.equal(await value("q-source"), pasted);
  assert.equal(await value("q-name"), "Site Checks");
  await l("#q-inspect").click();
  await l("#q-proposal").filter({ hasText: "POST /work" }).waitFor();
  await l("#close").click();
  await l("#q-name").drop({ files: initial });
  await l("#q-use").waitFor();
  assert.equal(await value("q-goal"), "webhook");
  await p.keyboard.press("Escape");
  await l('[data-quick="start-request"]:focus').waitFor();
  assert.equal(await value("q-name"), "Site Checks");
  await l("#q-name").fill("");
  await l(".q-goals").drop({
    files: { ...initial, name: "hatch.yaml", mimeType: "application/yaml" },
  });
  await l("#q-failed").filter({ hasText: "Open recipe or ZIP" }).waitFor();
  assert.equal(await value("q-source"), "");
  await l("#close").click();
  await choose("start-request");
  const original = '{"extras":[],"service":"private-synthetic"}';
  await fill("q-source", original);
  await l("#q-inspect").click();
  await l("#q-text-lists:focus").waitFor();
  assert.match(await l("#q-failed").innerText(), /extras/);
  await l("#q-text-lists").click();
  await l("#q-shape").filter({ hasText: "List of text" }).waitFor();
  await l("#q-edit-source").click();
  assert.equal(await value("q-source"), original);
  await l("#q-add-example").click();
  await l("#q-another:focus").waitFor();
  await l("#q-inspect").click();
  assert.match(await l("#q-failed").innerText(), /Remove/);
  await fill("q-another", '{"extras":[{"secret":"not accepted"}]}');
  await l("#q-inspect").click();
  assert.match(await l("#q-failed").innerText(), /credentials/);
  assert.equal(await l("#q-use").count(), 0);
  await l("#q-remove-example").click();
  assert.equal(await value("q-another"), "");
  await l("#q-inspect").click();
  await l("#q-text-lists").waitFor();
  await l("#q-add-example").click();
  await fill(
    "q-another",
    '{"extras":[{"sku":"synthetic-other","gift":true},{"sku":"test"}]}',
  );
  await l("#q-inspect").click();
  await l("#q-shape").filter({ hasText: "Compared two requests" }).waitFor();
  await l("#q-use").click();
  assert.equal(await value("f-type-0"), "objects");
  assert.equal(await l("#f-required-0-1").isChecked(), false);
  assert.equal(await l("#f-required-1").isChecked(), false);
  await keyboardReview(p, "Create service");
  assert.match(await l("#q-checks").innerText(), /Both examples fit/);
  await choose("back");
  // The second list item omits gift. Requiring it would reject that client.
  await l("#f-in-0 > summary").click();
  await l("#f-required-0-1").check();
  await review();
  assert.match(await l("#q-checks").innerText(), /Example 2 conflicts/);
  assert.match(
    await l("#q-checks").innerText(),
    /extras\[1\]\.gift is required/,
  );
  await l("#q-fix-import").click();
  await l("#f-required-0-1:focus").waitFor();
  await l("#f-required-0-1").uncheck();
  await review();
  assert.match(await l("#q-checks").innerText(), /Both examples fit/);
  assert.doesNotMatch(
    await l("#quick").innerText(),
    /private-synthetic|synthetic-other/,
  );
  await choose("back");
  await choose("restore");
  await choose("start-request");
  assert.equal(await value("q-another"), "");
  assert.equal(await value("q-source"), "");
  await l("#close").click();
  await l("#q-import").waitFor({ state: "detached" });
  // A larger request starts as a concise list. Edits update the summary.
  // Validation can open both the field and the specific limits under it.
  await choose("start-request");
  await fill(
    "q-source",
    '{"service":"estimate","scope":"release","start":"new","ai":true,"integrations":0,"extras":[]}',
  );
  await l("#q-inspect").click();
  await l("#q-text-lists").click();
  assert.equal(await value("q-goal"), "webhook");
  assert.match(await l("#q-proposal").innerText(), /incoming-events/);
  await l("#q-goal").selectOption("records");
  assert.match(await l("#q-proposal").innerText(), /saved-records/);
  assert.match(await l("#q-response").innerText(), /HTTP 201/);
  await l("#q-use").click();
  assert.ok(await l("#q-keep").isChecked());
  assert.equal(await value("q-name"), "saved-records");
  const cap = (i) => l('[data-row="' + i + '"] > summary');
  assert.equal(await l("details.q-row").count(), 6);
  assert.equal(await l("#q-rows input:visible").count(), 0);
  assert.match(await cap(5).innerText(), /List of text/);
  await cap(4).click();
  await l("#f-required-4").uncheck();
  await l("#f-type-4").selectOption("number");
  await l("#f-type-4:focus").waitFor();
  assert.ok(
    await p.evaluate(
      () =>
        document.activeElement.getBoundingClientRect().bottom <=
        document.querySelector("#quick .actions").getBoundingClientRect().top +
          1,
    ),
  );
  assert.match(await cap(4).innerText(), /Decimal · optional/);
  await l('[data-row="4"] .q-limits summary').click();
  await fill("f-min-4", "3");
  await fill("f-max-4", "1");
  await cap(4).click();
  await choose("next");
  await l("#f-max-4:focus[aria-invalid=true]").waitFor();
  await fill("f-max-4", "7");
  await cap(2).click();
  await choose("remove:2");
  assert.ok(await l("#f-max-3").isVisible());
  assert.equal(await value("f-max-3"), "7");
  await choose("add");
  await l("#f-name-5:focus").waitFor();
  await fill("f-name-5", "option");
  assert.match(await cap(5).innerText(), /option/);
  await review();
  assert.match(await l(".q-review").innerText(), /HTTP 201/);
  await choose("back");
  await choose("restore");
  // A newcomer can start with one real request, before naming the service.
  // Undo must also restore the initial goal and empty folder field.
  await choose("start-request");
  await fill(
    "q-source",
    '{"contact":{"id":"a"},"lines":[{"code":"x","count":1},{"code":"b"}]}',
  );
  await l("#q-inspect").click();
  await l("#q-use").click();
  await l("#f-in-1 > summary").click();
  assert.equal(await l("#f-required-1-1").isChecked(), false);
  await l("#f-required-1-1").check();
  await choose("advanced");
  await ready();
  await click("step:2");
  await l("#form .q-structure > summary").first().click();
  assert.match(
    await l("#form .q-structure").first().innerText(),
    /lines\[\]\.count/,
  );
  await click("guided");
  await l("#f-in-1 > summary").click();
  assert.equal(await l("#f-required-1-1").isChecked(), true);
  await choose("restore");
  await choose("start-request");
  await fill(
    "q-source",
    `curl https://example.invalid/v2/repairs --json '{"owner":"private-synthetic","urgent":false}'`,
  );
  await l("#q-inspect").click();
  assert.match(await l("#q-shape").innerText(), /repairs-intake/);
  await l("#q-use").click();
  assert.equal(await value("q-name"), "repairs-intake");
  assert.equal(await value("q-path"), "/v2/repairs");
  assert.equal(await value("f-type-1"), "boolean");
  await fill("q-name", "Service Desk");
  assert.equal(
    await l("#q-topics").getAttribute("placeholder"),
    "service-desk.in",
  );
  await review();
  assert.match(await l(".q-review").innerText(), /HTTP 202/);
  assert.match(await l("#q-checks").innerText(), /Your example fits/);
  assert.doesNotMatch(await l("#quick").innerText(), /private-synthetic/);
  await choose("back");
  await choose("restore");
  assert.equal(await value("q-name"), "");
  assert.ok(
    await l('[data-quick="goal:records"][aria-pressed=true]').isVisible(),
  );
  await choose("next");
  await l("#q-name:focus[aria-invalid=true]").waitFor();
  await fill("q-name", "../outside");
  await choose("next");
  await l("#q-inline-error").filter({ hasText: "letters" }).waitFor();
  await fill("q-name", "Building Notes");
  await l("#q-name").press("Enter");
  assert.equal(
    await l("#q-path").getAttribute("placeholder"),
    "/building-notes",
  );
  assert.ok(await l("#q-keep").isChecked());
  assert.equal(await value("f-name-0"), "title");
  assert.ok(await l("#q-module").isHidden());
  await review();
  assert.match(
    await l("#quick pre").textContent(),
    /hatch request POST \/building-notes -i --data .*title/,
  );
  await choose("back");
  await l("#q-keep").uncheck();
  await choose("add");
  await fill("f-name-1", "title");
  await choose("next");
  await l("#f-name-1:focus[aria-invalid=true]").waitFor();
  await fill("f-name-1", "level");
  await l("#f-type-1").selectOption("integer");
  await l('[data-row="1"] summary').click();
  await fill("f-min-1", "3");
  await fill("f-max-1", "1");
  await choose("next");
  await l("#f-max-1:focus[aria-invalid=true]").waitFor();
  await fill("f-max-1", "10");
  assert.match(await l('[data-row="1"] summary').innerText(), /3 to 10/);
  await l("#f-required-1").uncheck();
  await l('[data-row="0"] .q-limits summary').click();
  await fill("f-choices-0", "Arrival, Arrival");
  await l('[data-row="0"] .q-limits summary').click();
  await choose("next");
  await l("#f-choices-0:focus").waitFor();
  assert.match(await l("#q-inline-error").innerText(), /only once/);
  await fill("f-choices-0", "Arrival, Safety check, Other");
  await fill("f-max-0", "4");
  await choose("next");
  await l("#f-max-0:focus").waitFor();
  await fill("f-max-0", "");
  await review();
  assert.match(await l("#quick pre").textContent(), /"level":3/);
  assert.match(await l("#quick pre").textContent(), /"title":"Arrival"/);
  await l("#q-try summary").click();
  await fill("q-body", '{"title":"Unexpected"}');
  await choose("check");
  assert.match(
    await l("#q-feedback").innerText(),
    /Arrival, Safety check, Other/,
  );
  await choose("back");
  await choose("import");
  for (const [text, why] of [
    ["[]", "one JSON object"],
    ['{"a":2,"\\u0061":1}', "twice"],
    ['{"key":null}', "null"],
    ['{"apiKey":"private-synthetic"}', "credentials"],
    ['{"id":9007199254740993}', "identifiers"],
    ['{"name":["a",5]}', "strings"],
  ]) {
    await fill("q-source", text);
    await l("#q-inspect").click();
    await l("#q-failed").filter({ hasText: why }).waitFor();
    assert.ok(!(await l("#q-use").count()));
  }
  await fill(
    "q-source",
    '{"owner":"private-synthetic","active":false,"zones":["west"]}',
  );
  await l("#q-inspect").click();
  assert.ok(await l("#q-source").isHidden());
  await l("#q-edit-source").click();
  assert.match(await value("q-source"), /private-synthetic/);
  await l("#q-inspect").click();
  await l("#q-use").click();
  assert.equal(await value("f-name-0"), "owner");
  assert.equal(await value("f-type-1"), "boolean");
  assert.equal(await value("f-type-2"), "array");
  await choose("restore");
  assert.equal(await value("f-min-1"), "3");
  assert.equal(await value("f-type-1"), "integer");
  assert.equal(await l("#f-required-1").isChecked(), false);
  await l("#f-type-1").selectOption("boolean");
  assert.equal(await l("#f-min-1").count(), 0);
  await choose("remove:1");
  await choose("back");
  await choose("goal:worker");
  await choose("next");
  await fill("q-topics", "audit.web, audit.app");
  await fill("q-forward", "audit.web");
  await l("#q-forward").press("Control+Enter");
  await l("#q-forward:focus[aria-invalid=true]").waitFor();
  await fill("q-forward", "alerts.send, history.store");
  await l("#q-forward").press("Meta+Enter");
  await l("#q-next").filter({ hasText: "Create service" }).waitFor();
  assert.match(
    await l("#quick pre").textContent(),
    /hatch request POST \/events\/audit.web /,
  );
  assert.match(await l(".q-review").innerText(), /POST \/events\/audit.app/);
  assert.doesNotMatch(
    await l(".q-review").innerText(),
    /POST \/events\/history.store/,
  );
  await capture("worker-review");
  await choose("back");
  await l("#q-bridge").uncheck();
  await review();
  assert.match(await l("#quick pre").textContent(), /hatch try audit.web /);
  await choose("back");
  await l("#q-bridge").check();
  await review();
  await choose("advanced");
  await ready();
  await click("step:2");
  assert.match(await value("routes-0-consume"), /audit\.app/);
  assert.equal(await value("routes-2-consume"), "history.store");
  await click("guided");
  await l("#q-heading").filter({ hasText: "Review" }).waitFor();
  await choose("back");
  await choose("back");
  // Loading and undoing a sample must restore the developer's own draft.
  await choose("library");
  await l("#sampleList button").first().click();
  await l("#useRecipe").click();
  await ready();
  await click("undo");
  assert.equal(await value("q-name"), "Building Notes");
  await fill("q-name", "");
  await choose("advanced");
  await ready();
  assert.equal(await value("name"), "my-service");
  await fill("name", "parcel-desk");
  await click("tab:cases");
  await click("starter:inventory");
  await ready();
}
const post = (schema) => ({
  post: {
    requestBody: { content: { "application/json": { schema } } },
    responses: { 200: { description: "Existing application response" } },
  },
});
const previous = {
  openapi: "3.0.3",
  info: { title: "Facilities", version: "1.0" },
  paths: {
    "/machinery/{machine}": post({
      type: "object",
      properties: { title: { type: "string" } },
    }),
    "/machinery": post({
      type: "object",
      properties: { title: { type: "string" } },
    }),
    "/v2/repairs": post({ $ref: "#/components/schemas/Repair" }),
    "/unavailable": post({ $ref: "https://example.invalid/repair.json" }),
  },
  components: {
    schemas: {
      Repair: {
        type: "object",
        required: ["machine", "hours"],
        properties: {
          machine: {
            type: "string",
            minLength: 2,
            example: "private-synthetic",
          },
          hours: { type: "integer", minimum: 2, maximum: 6 },
          urgent: { type: "boolean" },
        },
      },
    },
  },
};
export async function originalService(dir) {
  const files = {
    "go.mod": "module example.org/facilities\n\ngo 1.26\n",
    "main.go": await readFile(
      join(import.meta.dirname, "testdata/caller.go"),
      "utf8",
    ),
    "api.json": JSON.stringify(previous),
  };
  for (const [name, value] of Object.entries(files))
    await writeFile(join(dir, name), value);
  return async () => {
    for (const [name, value] of Object.entries(files))
      assert.equal(
        await readFile(join(dir, name), "utf8"),
        value,
        "changed the existing module",
      );
    assert.deepEqual(
      (await readdir(dir)).sort(),
      [...Object.keys(files), "repair-desk"].sort(),
    );
  };
}

// Keep the app's first request when someone adds a cache, SQL and a broker.
// Generation is offline. No external service or container is needed here.
export async function expandedStack(p, click, ready) {
  const { l, choose, fill } = controls(p);
  await fill("q-name", "Estimate Plans");
  await choose("start-request");
  await fill("q-source", '{"scope":"release","extras":[]}');
  await l("#q-add-example").click();
  await fill("q-another", '{"scope":"release","extras":["accounts"]}');
  await l("#q-inspect").click();
  await l("#q-goal").selectOption("records");
  await l("#q-use").click();
  await l("#q-extra summary").click();
  await l("#q-offline").check();
  await choose("advanced");
  await ready();
  for (const [key, value] of Object.entries({
    transport: "rabbitmq",
    database: "postgres",
    kv: "redis",
  })) {
    await l("#" + key).selectOption(value);
    await ready();
  }
  await l("#features-kv_api").check();
  await ready();
  await click("step:4");
  const review = await l("#form").innerText();
  for (const label of ["RabbitMQ", "PostgreSQL", "Redis"])
    assert.ok(review.includes(label), label);
  await click("apply");
  await l("#heading").filter({ hasText: "estimate-plans is ready" }).waitFor();
  const tip = await l("#form .q-tip").innerText();
  assert.match(tip, /POST \/estimate-plans.*HTTP 201/);
  assert.doesNotMatch(tip, /HTTP 202/);
  const steps = await l("#form .code pre").allTextContents();
  assert.match(steps[0], /go mod tidy\nhatch dev --deps/);
  assert.match(
    steps[1],
    /hatch request POST \/estimate-plans -i --data .*"extras"/,
  );
  assert.doesNotMatch(steps[1], /accounts|release/);
  assert.match(
    await l(".service-links a").first().getAttribute("href"),
    /#createEntry$/,
  );
}

export async function companion(p, dir, hatch, live, shot) {
  const { l, choose, fill, value, review } = controls(p);
  await l(".q-module").filter({ hasText: "Go module found" }).waitFor();
  let leaked = false;
  const inspect = (r) => {
    if (r.postData()?.includes("private-synthetic")) leaked = true;
  };
  p.on("request", inspect);
  await choose("goal:webhook");
  await fill("q-name", "Repair Desk");
  await choose("next");
  await choose("import");
  const chooser = p.waitForEvent("filechooser");
  await l("#q-choose").click();
  const file = await chooser;
  if (p.viewportSize().width <= 600)
    await file.setFiles({
      name: "facilities.yaml",
      mimeType: "application/yaml",
      buffer: Buffer.from(dump(previous)),
    });
  else await file.setFiles(join(dir, "api.json"));
  await l("#q-operation").selectOption({ label: "POST /v2/repairs" });
  assert.equal(await l("#q-operation option:disabled").count(), 2);
  assert.match(await l("#q-shape").innerText(), /HTTP 200.*HTTP 202/);
  await shot("own-service");
  await l("#q-use").click();
  await l("#q-source").waitFor({ state: "detached" });
  assert.equal(await value("q-path"), "/v2/repairs");
  assert.equal(await value("f-min-1"), "2");
  assert.equal(await l("#f-required-2").isChecked(), false);
  await l("#q-extra summary").click();
  assert.ok(await l("#f-nonblank-0").isHidden());
  await l('[data-row="0"] summary').click();
  await l("#f-nonblank-0").check();
  assert.match(await l('[data-row="0"] summary').innerText(), /nonblank/);
  await fill("q-limit", "16");
  await fill("q-module", "example.org/facilities/companion");
  await fill("q-topics", "repairs.queue");
  await fill("q-forward", "repairs.audit,repairs.notify");
  if (!live) await l("#q-offline").check();
  await review();
  assert.match(await l(".q-review").innerText(), /HTTP 200.*HTTP 202/);
  assert.match(await l(".q-review").innerText(), /16 KiB/);
  await l("#q-try summary").click();
  await fill("q-body", '{"machine":"private-synthetic","hours":1}');
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /hours.*at least 2/);
  await l("#q-feedback button").press("Enter");
  await l("#q-body:focus").waitFor();
  await l("#q-body").press("3");
  assert.equal(
    await l("#q-body").inputValue(),
    '{"machine":"private-synthetic","hours":3}',
  );
  assert.equal(await l("#q-feedback").textContent(), "");
  await choose("reset-body");
  await choose("check");
  assert.match(await l("#q-feedback").innerText(), /matches/);
  const integrationCase = '{"machine":"private-synthetic","hours":3}';
  await fill("q-body", integrationCase);
  await choose("check");
  assert.equal(await l("#q-mismatch").innerText(), "My app rejects this");
  await l("#q-mismatch").click();
  await l("#q-target").selectOption({ label: "hours" });
  await l("#q-edit-rule").click();
  await l("#f-min-1:focus").waitFor();
  await fill("f-max-1", "2");
  await review();
  await l("#q-feedback:focus").waitFor();
  assert.match(await l("#q-feedback").innerText(), /Rejected as expected/);
  assert.match(await l("#q-feedback").innerText(), /hours allows at most 2/);
  assert.equal(await value("q-body"), integrationCase);
  // A fresh check has no inherited expectation. Focus the upper bound.
  await l("#q-finish").click();
  await fill("q-body", integrationCase);
  await choose("check");
  await l("#q-mismatch").click();
  await l("#q-edit-rule").click();
  await l("#f-max-1:focus").waitFor();
  await fill("f-max-1", "");
  await review();
  await l("#q-feedback:focus").waitFor();
  assert.match(await l("#q-feedback").innerText(), /Accepted as expected/);
  assert.equal(await value("q-body"), integrationCase);
  assert.equal((await readdir(dir)).length, 3);
  const command = await l("#quick pre").textContent();
  assert.match(
    command,
    /hatch request POST \/v2\/repairs -i --data .*"hours":2/,
  );
  await choose("next");
  await l("#heading")
    .filter({ hasText: "repair-desk is ready" })
    .waitFor({ timeout: 150000 });
  assert.equal(
    await l("#form .code pre").nth(1).textContent(),
    "cd repair-desk\n" + command,
  );
  assert.match(
    await l("#form .q-tip").innerText(),
    /POST \/v2\/repairs.*HTTP 202/,
  );
  await shot("own-created");
  const cwd = join(dir, "repair-desk"),
    read = (name) => readFile(join(cwd, name), "utf8");
  const manifest = await read("hatch.yaml");
  assert.match(manifest, /module: example\.org\/facilities\/companion/);
  assert.match(manifest, /publish: repairs\.audit,repairs\.notify/);
  assert.ok(!manifest.includes("private-synthetic"));
  const links = await l(".service-links a").evaluateAll((anchors) =>
    anchors.map((a) => a.href),
  );
  const ports = JSON.parse(
    execFileSync(hatch, ["config", "--json"], { cwd, encoding: "utf8" }),
  ).ports;
  assert.equal(links.length, 3);
  assert.ok(
    links[0].startsWith(
      "http://127.0.0.1:" + ports.api + "/info/openapi.html#",
    ),
  );
  assert.equal(links[1], "http://127.0.0.1:" + ports.dashboard + "/#stream");
  assert.equal(
    links[2],
    "http://127.0.0.1:" + ports.api + "/info/asyncapi.html",
  );
  assert.ok((await read("README.md")).includes(command));
  assert.match(manifest, /auth: bearer/);
  assert.match(manifest, /operations: read/);
  assert.match(manifest, /auto_ports: true/);
  assert.match(manifest, /machine:string:required:nonblank:min=2/);
  assert.match(await read(".env"), /^APP_SERVER_BODY_LIMIT=16384$/m);
  if (live) {
    const env = { ...process.env, GOWORK: "off" };
    execFileSync(hatch, ["contracts"], { cwd, env });
    execFileSync("go", ["test", "-mod=readonly", "./..."], { cwd, env });
  }
  p.off("request", inspect);
  assert.ok(
    !leaked,
    "pasted or imported sample values reached the Studio server",
  );
}

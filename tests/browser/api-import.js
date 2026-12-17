import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { load } from "js-yaml";

// Exercise the same selection in local Studio and the offline Starter.
export async function reviewInventory(p, portable, capture = async () => {}) {
  const l = (s) => p.locator(s);
  const choose = (name) => l('[data-quick="' + name + '"]').click();
  const posted = [];
  const record = (r) => {
    if (r.postData()) posted.push(r.postData());
  };
  p.on("request", record);
  const file = await readFile(
    join(import.meta.dirname, "testdata/versioned-inventory.yaml"),
    "utf8",
  );
  const source = load(file);
  source.paths["/warehouse-session"] = {
    get: {
      parameters: [
        {
          name: "session",
          in: "cookie",
          required: true,
          schema: { type: "string" },
        },
      ],
      responses: { 200: { description: "Active" } },
    },
  };
  await choose("start-request");
  await l("#q-file").setInputFiles({
    name: "warehouse.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify(source)),
  });
  await l("#q-api-heading").waitFor();
  assert.equal(await l(".q-api-disabled").count(), 1);
  assert.match(await l(".q-api-disabled").innerText(), /cookies/);
  assert.equal(await l(".q-api-row input:checked").count(), 5);
  await capture("api-picker");
  await l("#q-pick-none").click();
  assert.ok(await l("#q-use-routes").isDisabled());
  await l("#q-pick-all").click();
  await l("#q-action-1").selectOption("202");
  await l("#q-action-4").selectOption("queue");
  await l("#q-dest-4").fill("bad topic");
  await l("#q-use-routes").click();
  await l("#q-route-error").filter({ hasText: "topic" }).waitFor();
  await l("#q-dest-4").fill("inventory.scans");
  await l("#q-use-routes").click();
  await l("#q-name").fill("inventory-api");
  await choose("edit-contracts");
  assert.equal(await l("#q-action-1").inputValue(), "202");
  assert.equal(await l("#q-dest-4").inputValue(), "inventory.scans");
  await l("#q-action-1").selectOption("201");
  await l("#q-use-routes").click();
  await l("#q-target-kubernetes").check();
  await l("#q-contract-note").filter({ hasText: "501" }).waitFor();
  await l("#q-target-local").check();
  await l("#q-contract-note").filter({ hasText: "synthetic" }).waitFor();
  await capture("api-configure");
  await choose("next");
  await l("#q-next")
    .filter({ hasText: portable ? "Download ZIP" : "Create service" })
    .waitFor();
  const text = await l(".q-review").innerText();
  assert.match(text, /GET \/v2\/\{tenant\}\/inventory/);
  assert.match(text, /Preview · HTTP 201/);
  assert.match(text, /Queue · inventory\.scans/);
  assert.doesNotMatch(text, /warehouse-session|private-sentinel/i);
  await l(".q-extra")
    .filter({ hasText: "Preview the first test" })
    .locator("summary")
    .click();
  await l("#quick pre")
    .filter({ hasText: "hatch request --operation findInventory -i" })
    .waitFor();
  assert.doesNotMatch(posted.join(""), /private-sentinel|warehouse-session/i);
  p.off("request", record);
  await capture("api-review");
}

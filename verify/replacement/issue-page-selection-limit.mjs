import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const [origin, path] = process.argv.slice(2);
const state = JSON.parse(await readFile(path, "utf8"));
const dsn = new URL(state.dsn);
assert.equal(origin, "http://127.0.0.1:" + dsn.port);
assert.equal(dsn.hostname, "127.0.0.1");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(12000);
  await page.goto(origin + "/login");
  await page.locator("input[name=identity]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  await page.goto(origin + "/projects/" + state.project);
  const all = page.getByRole("checkbox", { name: "Select all visible issues", exact: true });
  const rows = page.locator("input[name=id]");
  const actions = page.locator("[data-set-status], [data-open-merge], [data-open-delete]");
  await all.press("Space");
  await page.getByText("51 of 51 visible issues selected. Standard actions are limited to 50 issues.", { exact: true }).waitFor();
  assert.equal(await actions.count(), 5);
  assert.equal(await actions.and(page.locator(":enabled")).count(), 0);
  await rows.first().press("Space");
  const selected = rows.and(page.locator(":checked"));
  const ids = await selected.evaluateAll(inputs => inputs.map(input => input.value).sort());
  assert.equal(ids.length, 50);
  assert.equal(await actions.and(page.locator(":enabled")).count(), 5);
  let sent;
  await page.route("**/issues/?*", async route => {
    assert.equal(route.request().method(), "PUT");
    sent = new URL(route.request().url()).searchParams.getAll("id").sort();
    await route.fulfill({ status: 503, json: { detail: "Selection test unavailable" } });
  }, { times: 1 });
  const resolve = page.getByRole("button", { name: "Mark resolved", exact: true });
  await resolve.click();
  await page.getByText("Selection test unavailable", { exact: true }).waitFor();
  assert.deepEqual(sent, ids);
  assert.deepEqual(await selected.evaluateAll(inputs => inputs.map(input => input.value).sort()), ids);
  assert.ok(await resolve.isEnabled());
  await all.press("Space");
  await all.press("Space");
  assert.equal(await selected.count(), 0);
  assert.equal(await actions.and(page.locator(":enabled")).count(), 0);
  console.log("Verified visible selection limit, 50 exact IDs after HTTP 503 and keyboard reset.");
} finally {
  await browser.close();
}

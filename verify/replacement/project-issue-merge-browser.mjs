import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work, sourceID, targetID] = process.argv.slice(2);
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
assert.ok(side === "reference" || side === "candidate");
assert.equal(new URL(origin).hostname, "127.0.0.1");
assert.equal(new URL(state.dsn).port, new URL(origin).port);
assert.ok([sourceID, targetID].every(id => /^\d+$/.test(id)));
const projectID = new URL(state.dsn).pathname.slice(1);
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  await page.goto(origin + "/login");
  await page.locator(side === "reference" ? "input[type=email]" : "input[name=identity]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login", { timeout: 10000 });

  const list = side === "reference" ? `/${state.org}/issues` : `/projects/${projectID}`;
  await page.goto(origin + list);
  const row = id => page.getByRole("row").filter({
    has: page.locator(`a[href$="/${id}"], a[href*="/${id}?"]`),
  });
  await row(sourceID).getByRole("checkbox").click();
  await row(targetID).getByRole("checkbox").click();
  await page.getByRole("button", { name: side === "reference" ? "Merge" : "Merge selected", exact: true }).click();
  const route = /^\/api\/0\/organizations\/\d+\/issues\/$/;
  const [reply] = await Promise.all([
    page.waitForResponse(response => response.request().method() === "PUT" && route.test(new URL(response.url()).pathname)),
    page.getByRole("dialog").getByRole("button", { name: "Merge", exact: true }).click(),
  ]);
  assert.equal(reply.status(), 200);
  const selected = new URL(reply.url()).searchParams.getAll("id").flatMap(value => value.split(","));
  assert.deepEqual(selected.sort(), [sourceID, targetID].sort());
  assert.deepEqual(reply.request().postDataJSON(), { merge: 1 });
  // The candidate reloads immediately after success, so Chromium may drop the response body.
  if (side === "reference") {
    assert.deepEqual(await reply.json(), { status: null, status_details: null, merge: 1, assigned_to: null });
  }
  await row(sourceID).waitFor({ state: "detached" });
  await row(targetID).waitFor();
  if (side === "candidate") {
    await row(targetID).getByRole("link").click();
    await page.getByText("Keep the destination investigation note", { exact: true }).waitFor();
  }
  console.log(JSON.stringify({ side, path: new URL(reply.url()).pathname, selected, status: reply.status(), survivorVisible: targetID }));
} finally {
  await browser.close();
}

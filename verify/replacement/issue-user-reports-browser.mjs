import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work] = process.argv.slice(2);
assert.ok(["reference", "candidate", "return"].includes(side));
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
const proof = JSON.parse(await readFile(join(work, "reports-proof.json"), "utf8"));
const dsn = new URL(state.dsn);
const base = new URL(origin);
assert.equal(base.origin, `http://127.0.0.1:${dsn.port}`);
const candidate = side === "candidate";
const expected = side === "reference"
  ? ["referencesecond", "referencefirst"] : ["candidate", "referencesecond", "referencefirst"];
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage({ viewport: { width: 1320, height: 880 } });
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  const detail = candidate
    ? `/projects${dsn.pathname}/issues/${proof.issue}`
    : `/${state.org}/issues/${proof.issue}`;
  await page.goto(origin + detail);
  await page.locator('a[href$="/user-reports"]').click();
  await page.waitForURL(url => url.pathname.endsWith("/user-reports"));
  const reportsPath = new URL(page.url()).pathname;
  await page.getByText(`goodsentry feedback ${expected[0]} legacy`, { exact: true }).waitFor();
  const visible = await page.getByText(/^goodsentry feedback .* legacy$/).allTextContents();
  assert.deepEqual(visible.map(text => text.trim()), expected.map(marker => `goodsentry feedback ${marker} legacy`));
  assert.equal(await page.getByText(/reporter@example\.com/).count(), expected.length);
  if (candidate) {
    await page.goto(origin + reportsPath + "?limit=1");
    await page.getByText("goodsentry feedback candidate legacy", { exact: true }).waitFor();
    await page.getByRole("link", { name: "Next page" }).click();
    await page.getByText("goodsentry feedback referencesecond legacy", { exact: true }).waitFor();
    await page.getByRole("link", { name: "Previous page" }).click();
    await page.getByText("goodsentry feedback candidate legacy", { exact: true }).waitFor();
    await page.getByRole("link", { name: "View reported event" }).click();
    await page.waitForURL(url => url.pathname === `${detail}/events/${proof.candidate}`);
    await page.getByText(/synthetic backend exception/).first().waitFor();
  }
  console.log(JSON.stringify({ side, reportsPath, reportsNewestFirst: expected, pagedAndOpenedEvent: candidate }));
} finally {
  await browser.close();
}

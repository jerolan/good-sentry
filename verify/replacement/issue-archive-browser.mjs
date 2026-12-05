import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work] = process.argv.slice(2);
assert.ok(["reference", "candidate", "return", "mixed"].includes(side));
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
const proof = JSON.parse(await readFile(join(work, "archive-proof.json"), "utf8"));
const dsn = new URL(state.dsn);
assert.equal(dsn.hostname, "127.0.0.1");
assert.equal(origin, `http://127.0.0.1:${dsn.port}`);
const candidate = side === "candidate" || side === "mixed";
const detail = candidate
  ? `/projects${dsn.pathname}/issues/${proof.issue}`
  : `/${state.org}/issues/${proof.issue}`;
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});

try {
  const page = await browser.newPage({ viewport: { width: 1320, height: 880 } });
  page.setDefaultTimeout(9000);
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  await page.goto(origin + detail);

  if (candidate) {
    if (side === "mixed") {
      const hot = page.locator(`a[href="${detail}/events/${proof.hotEvent}"]`);
      await hot.waitFor();
      assert.equal(await page.getByText("Archived", { exact: true }).count(), 0);
      await page.goto(origin + detail + "/events/" + proof.serverEvent);
    } else {
      await page.getByText("Archived", { exact: true }).waitFor();
      await page.locator(`a[href="${detail}/events/${proof.serverEvent}"]`).click();
      await page.waitForURL(url => url.pathname === detail + "/events/" + proof.serverEvent);
    }
    await page.getByText("Archived", { exact: true }).waitFor();
    await page.getByText(proof.sdkEvent, { exact: true }).waitFor();
    await page.reload();
    await page.getByText("Archived", { exact: true }).waitFor();
  } else {
    const shown = side === "reference" ? proof.serverEvent : proof.hotServer;
    assert.ok(shown);
    await page.getByText(shown, { exact: true }).first().waitFor();
    const api = `${origin}/api/0/organizations/${state.org}/issues/${proof.issue}/events/`;
    const archived = await page.request.get(api + proof.serverEvent + "/");
    assert.equal(archived.status(), 200);
    const stored = await archived.json();
    assert.equal(stored.eventID, proof.sdkEvent);
    assert.equal(String(stored.groupID), proof.issue);
    assert.match(JSON.stringify(stored.entries), /captureSyntheticException/);
  }
  await page.getByText(/synthetic backend exception/).first().waitFor();
  await page.getByText(/captureSyntheticException/).first().waitFor();
  console.log(JSON.stringify({ side, detail, archive: proof.serverEvent, sdkEvent: proof.sdkEvent }));
} finally {
  await browser.close();
}

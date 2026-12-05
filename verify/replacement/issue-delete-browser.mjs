import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work] = process.argv.slice(2);
assert.ok(["reference", "candidate", "return"].includes(side));
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
const proof = JSON.parse(await readFile(join(work, "delete-proof.json"), "utf8"));
const dsn = new URL(state.dsn);
assert.equal(dsn.hostname, "127.0.0.1");
assert.equal(origin, `http://127.0.0.1:${dsn.port}`);
const candidate = side === "candidate";
const project = candidate ? `/projects${dsn.pathname}` : `/${state.org}/issues?project=${dsn.pathname.slice(1)}&query=`;
const pairs = {
  reference: ["erase-reference-east", "erase-reference-west"],
  candidate: ["erase-candidate-east", "erase-candidate-west"],
};
const survivor = "erase-untouched";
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

  const title = marker => page.getByRole("link").filter({ hasText: marker });
  const checkbox = marker => page.getByRole("row").filter({ has: title(marker) }).getByRole("checkbox");
  const issueURL = marker => `${origin}/api/0/organizations/${state.org}/issues/${proof[marker].issue}/`;
  const eventURL = marker => `${origin}/api/0/projects/${state.org}/synthetic-backend/events/${proof[marker].event}/`;
  const isDelete = req => candidate
    ? req.method() === "POST" && new URL(req.url()).pathname.endsWith("/delete-selected")
    : req.method() === "DELETE" && new URL(req.url()).pathname.endsWith("/issues/");
  const observed = [];

  async function verifyKept(markers) {
    for (const marker of markers) {
      await title(marker).waitFor();
      const result = await page.request.get(eventURL(marker));
      assert.equal(result.status(), 200);
      const event = await result.json();
      assert.equal(String(event.groupID), proof[marker].issue);
      assert.equal(event.eventID, proof[marker].event);
    }
  }
  async function verifyDeleted(markers) {
    for (const marker of markers) {
      await title(marker).waitFor({ state: "hidden" });
      for (const url of [issueURL(marker), eventURL(marker)]) {
        let status;
        for (let attempt = 0; attempt < 30; attempt++) {
          status = (await page.request.get(url)).status();
          if (status === 404) break;
          await new Promise(resolve => setTimeout(resolve, 200));
        }
        assert.equal(status, 404);
      }
      observed.push(proof[marker].issue);
    }
  }

  await page.goto(origin + project);
  await verifyKept([survivor]);
  if (side !== "reference") await verifyDeleted(pairs.reference);
  if (side !== "return") {
    const selected = pairs[side];
    await verifyKept(selected);
    const remove = page.getByRole("button", { name: candidate ? "Delete selected" : "Delete", exact: true });
    assert.equal(await remove.isDisabled(), true);
    for (const marker of selected) {
      const input = checkbox(marker);
      await input.press("Space");
      await input.and(page.locator("input:checked")).waitFor();
    }
    assert.equal(await checkbox(survivor).isChecked(), false);
    let requests = 0;
    page.on("request", request => { if (isDelete(request)) requests++; });
    await remove.click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText(/\b2\b/).first().waitFor();
    await dialog.getByText(/permanent/i).first().waitFor();
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await dialog.waitFor({ state: "hidden" });
    await verifyKept([...selected, survivor]);
    assert.equal(requests, 0);

    await remove.click();
    const responsePromise = page.waitForResponse(response => isDelete(response.request()));
    const refreshed = candidate ? page.waitForEvent("load") : null;
    await dialog.getByRole("button", { name: "Delete", exact: true }).click();
    const response = await responsePromise;
    if (refreshed) await refreshed;
    assert.equal(response.ok(), true);
    assert.equal(requests, 1);
    assert.deepEqual(new URL(response.url()).searchParams.getAll("id").sort(),
      selected.map(marker => proof[marker].issue).sort());
    await verifyDeleted(selected);
    if (!candidate) await verifyKept(pairs.candidate);
  } else {
    await verifyDeleted(pairs.candidate);
  }
  await verifyKept([survivor]);
  console.log(JSON.stringify({ side, deletedIssueIDs: observed, preservedIssue: proof[survivor].issue }));
} finally {
  await browser.close();
}

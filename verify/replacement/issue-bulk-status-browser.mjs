import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work] = process.argv.slice(2);
assert.ok(["reference", "candidate", "return"].includes(side));
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
const fixtures = JSON.parse(await readFile(join(work, "bulk-status-proof.json"), "utf8"));
const dsn = new URL(state.dsn);
assert.equal(dsn.hostname, "127.0.0.1");
assert.equal(origin, `http://127.0.0.1:${dsn.port}`);
const candidate = side === "candidate";
const listPath = candidate ? `/projects${dsn.pathname}` : `/${state.org}/issues?project=${dsn.pathname.slice(1)}&query=`;
const eventPath = `/api/0/projects/${state.org}/synthetic-backend/events/`;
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
  const row = marker => page.getByRole("row").filter({ has: title(marker) });
  const checkbox = marker => row(marker).getByRole("checkbox");
  async function loadList() {
    await page.goto(origin + listPath);
    await title("triage-untouched").waitFor();
  }
  async function readIssue(marker) {
    const id = fixtures[marker].issue;
    const response = await page.request.get(origin + `/api/0/organizations/${state.org}/issues/${id}/`);
    assert.equal(response.status(), 200);
    const issue = await response.json();
    assert.equal(issue.id, id);
    assert.match(issue.title, new RegExp(marker));
    return issue.status;
  }
  async function readEvent(marker, groupID = fixtures[marker].issue) {
    const { event } = fixtures[marker];
    const response = await page.request.get(origin + eventPath + event + "/");
    assert.equal(response.status(), 200);
    const occurrence = await response.json();
    assert.equal(occurrence.eventID, event);
    assert.equal(String(occurrence.groupID), groupID);
    assert.match(occurrence.title, new RegExp(marker));
  }
  const observed = [];
  async function verifySelectedStatus(expected) {
    const statuses = await Promise.all(["triage-alpha", "triage-beta", "triage-untouched"].map(readIssue));
    assert.deepEqual(statuses, [expected, expected, "unresolved"]);
    if (candidate) {
      const label = expected[0].toUpperCase() + expected.slice(1);
      for (const marker of ["triage-alpha", "triage-beta"]) {
        await row(marker).getByRole("cell", { name: label, exact: true }).waitFor();
      }
    }
    observed.push(statuses);
  }
  async function apply(label, expected) {
    await loadList();
    for (const marker of ["triage-alpha", "triage-beta"]) {
      const input = checkbox(marker);
      await input.press("Space");
      await input.and(page.locator("input:checked")).waitFor();
    }
    assert.equal(await checkbox("triage-untouched").isChecked(), false);
    const responsePromise = page.waitForResponse(response =>
      response.request().method() === "PUT" && new URL(response.url()).pathname.endsWith("/issues/"));
    const refreshed = candidate ? page.waitForEvent("load") : null;
    await page.getByRole("button", { name: label, exact: true }).click();
    const response = await responsePromise;
    if (refreshed) await refreshed;
    assert.equal(response.ok(), true);
    const request = response.request();
    const params = new URL(request.url()).searchParams;
    assert.deepEqual(params.getAll("id").sort(), [fixtures["triage-alpha"].issue, fixtures["triage-beta"].issue].sort());
    if (candidate) {
      assert.equal(new URL(request.url()).pathname.endsWith("/synthetic-backend/issues/"), true);
      assert.equal(request.postDataJSON().status, expected);
    }
    await verifySelectedStatus(expected);
  }

  await loadList();
  if (side !== "return") {
    const resolve = page.getByRole("button", { name: "Mark resolved", exact: true });
    assert.equal(await resolve.isDisabled(), true);
    if (side === "reference" && await readIssue("triage-alpha") !== "unresolved") {
      await apply("Mark unresolved", "unresolved");
    }
    await verifySelectedStatus(side === "reference" ? "unresolved" : "ignored");
    await apply("Mark resolved", "resolved");
    await apply("Mark unresolved", "unresolved");
    await apply("Mark ignored", "ignored");
  }
  if (candidate) {
    await apply("Mark resolved", "resolved");
    await loadList();
    assert.equal(await readIssue("triage-merge-east"), "unresolved");
    assert.equal(await readIssue("triage-merge-west"), "unresolved");
    await checkbox("triage-merge-east").check();
    await checkbox("triage-merge-west").check();
    await page.getByRole("button", { name: "Merge selected", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await dialog.waitFor({ state: "hidden" });
    await title("triage-merge-east").waitFor();
    await title("triage-merge-west").waitFor();
    await page.getByRole("button", { name: "Merge selected", exact: true }).click();
    const responsePromise = page.waitForResponse(response =>
      response.request().method() === "PUT" && new URL(response.url()).pathname.endsWith("/issues/"));
    const refreshed = page.waitForEvent("load");
    await dialog.getByRole("button", { name: "Merge", exact: true }).click();
    const response = await responsePromise;
    await refreshed;
    assert.equal(response.ok(), true);
    assert.equal(response.request().postDataJSON().merge, 1);
    assert.deepEqual(new URL(response.url()).searchParams.getAll("id").sort(),
      [fixtures["triage-merge-east"].issue, fixtures["triage-merge-west"].issue].sort());
  }
  if (side !== "reference") {
    await loadList();
    await title("triage-merge-east").waitFor({ state: "hidden" });
    await title("triage-merge-west").waitFor();
    await readEvent("triage-merge-east", fixtures["triage-merge-west"].issue);
    await readEvent("triage-merge-west");
    await verifySelectedStatus("resolved");
    assert.equal(await readIssue("triage-merge-west"), "unresolved");
  }

  for (const marker of ["triage-alpha", "triage-beta", "triage-untouched"]) {
    await readEvent(marker);
  }
  console.log(JSON.stringify({ side, statuses: observed, mergeReadback: side !== "reference" }));
} finally {
  await browser.close();
}

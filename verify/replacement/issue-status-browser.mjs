import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work] = process.argv.slice(2);
assert.ok(["reference", "candidate", "same-release", "return", "reopened"].includes(side));
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
const proof = JSON.parse(await readFile(join(work, "status-proof.json"), "utf8"));
const dsn = new URL(state.dsn);
assert.equal(dsn.hostname, "127.0.0.1");
assert.equal(origin, `http://127.0.0.1:${dsn.port}`);

const candidate = ["candidate", "same-release"].includes(side);
const detail = candidate
  ? `/projects${dsn.pathname}/issues/${proof.issue}`
  : `/${state.org}/issues/${proof.issue}`;
const issueAPI = `/api/0/organizations/${state.org}/issues/${proof.issue}/`;
const release = "goodsentry-reference-fixture@1";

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

  const headingStatus = candidate
    ? page.locator("[data-issue-status]")
    : page.getByRole("button", { name: /^(Unresolved|Resolved|Ignored)\b/ });
  const observed = [];
  async function verifyStatus(expected, anchored = false) {
    const label = expected[0].toUpperCase() + expected.slice(1);
    const display = candidate
      ? headingStatus.filter({ hasText: label })
      : page.getByRole("button", { name: new RegExp("^" + label + "\\b") });
    await display.waitFor();
    const response = await page.request.get(origin + issueAPI);
    assert.equal(response.status(), 200);
    const issue = await response.json();
    assert.equal(issue.id, proof.issue);
    assert.equal(issue.status, expected);
    assert.equal(issue.statusDetails?.inRelease, anchored ? release : undefined);
    if (candidate && anchored) {
      await page.getByText(`Resolved in ${release}`, { exact: true }).waitFor();
    }
    observed.push([issue.status, issue.statusDetails?.inRelease || null]);
  }
  async function choose(label, value, expected, anchored = false) {
    if (candidate) {
      await page.getByLabel("Change status").selectOption(value);
      await page.getByRole("button", { name: "Save status", exact: true }).click();
    } else {
      await headingStatus.click();
      await page.getByRole("menuitem", { name: new RegExp("\\b" + label + "$", "i") }).click();
    }
    await verifyStatus(expected, anchored);
  }
  if (side === "reference" || side === "candidate") {
    await verifyStatus(side === "reference" ? "unresolved" : "resolved", candidate);
    if (candidate) await choose("Unresolved", "unresolved", "unresolved");
    await choose("Resolved", "resolved", "resolved");
    await choose("Ignored", "ignored", "ignored");
    await choose("Unresolved", "unresolved", "unresolved");
    await choose("Resolve in next release", "resolvedInNextRelease", "resolved", true);
    await page.reload();
    await verifyStatus("resolved", true);
  } else {
    await verifyStatus(side === "reopened" ? "unresolved" : "resolved", side !== "reopened");
  }
  console.log(JSON.stringify({ side, issue: proof.issue, statuses: observed }));
} finally {
  await browser.close();
}

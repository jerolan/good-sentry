import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH);
const [phase, origin, path] = process.argv.slice(2);
const state = JSON.parse(await readFile(path, "utf8"));
const dsn = new URL(state.dsn);
assert.equal(new URL(origin).origin, `http://127.0.0.1:${dsn.port}`);
assert.equal(dsn.pathname, `/${state.project}`);
const isCandidate = phase === "candidate";
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});

async function login(identity) {
  const page = await browser.newPage();
  page.setDefaultTimeout(12000);
  await page.goto(origin + "/login");
  await page.locator(isCandidate ? "input[name=identity]" : "input[type=email]").fill(identity.email);
  await page.locator("input[type=password]").fill(identity.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  return page;
}

function publicLink(org, issue) { return `/${org}/issues/${issue}`; }

try {
  const page = await login(state.login);
  for (const period of ["24h", "14d"]) {
    const query = new URLSearchParams({ statsPeriod: period });
    const expected = (state.after ?? state.before)[period];
    for (const id of Object.keys(expected)) query.append("groups", id);
    const response = await page.request.get(origin + "/api/0/organizations/" + state.org + "/issues-stats/?" + query);
    assert.equal(response.status(), 200);
    const rows = await response.json();
    assert.equal(rows.length, Object.keys(expected).length);
    assert.deepEqual(Object.fromEntries(rows.map(row => [row.id, row])), expected);
  }
  console.log(phase + " read the same hourly and daily issue statistics with the signed-in session.");
  const originalLink = publicLink(state.org, state.original.issue);
  for (const [key, event] of Object.entries({ original: state.original, replacement: state.replacement })) {
    if (!event) continue;
    const original = publicLink(state.org, event.issue);
    const response = await page.goto(origin + original);
    assert.equal(response.status(), 200);
    const finalPath = isCandidate ? `/projects/${state.project}/issues/${event.issue}` : original;
    assert.equal(new URL(page.url()).pathname, finalPath);
    await page.getByText(/synthetic backend exception/).first().waitFor();
    const text = await page.locator("body").innerText();
    assert.equal(text.includes("distinct synthetic backend exception"), key === "replacement");
    console.log(`${phase} opened the original organization issue link for ${key} SDK event ${event.id}.`);
  }
  if (isCandidate) {
    const outsider = await login(state.outsider);
    const foreign = await outsider.goto(origin + originalLink);
    assert.equal(foreign.status(), 404);
    const wrongOrg = await page.goto(origin + publicLink(state.other, state.original.issue));
    assert.equal(wrongOrg.status(), 404);
    const trailing = await page.goto(origin + originalLink + "/");
    assert.equal(trailing.status(), 200);
    assert.equal(new URL(page.url()).pathname, `/projects/${state.project}/issues/${state.original.issue}`);
    console.log("The candidate maintained organization scope and accepted the trailing-slash form.");
  }
} finally {
  await browser.close();
}

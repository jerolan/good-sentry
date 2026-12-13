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
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto(origin + (isCandidate ? "/projects/" + state.project : "/" + state.org + "/issues"));
  const row = id => page.getByRole("row").filter({
    has: page.locator(`a[href$="/${id}"], a[href*="/${id}?"]`),
  });
  const first = row(state.original.issue);
  await first.waitFor();
  await page.getByText("Trend", { exact: true }).waitFor();
  const selected = first.getByRole("checkbox");
  await selected.click();
  for (const [step, period] of ["24h", "14d", "24h"].entries()) {
    const toggle = page.getByText(period, { exact: true }).first();
    await toggle.waitFor();
    if (step > 0) await toggle.click();
    const expected = (state.after ?? state.before)[period];
    for (const [id, document] of Object.entries(expected)) {
      const points = document.stats[period];
      if (isCandidate) {
        const cell = row(id).locator("[data-trend-id]");
        const count = Number(document.count);
        const label = count + (count === 1 ? " event" : " events") + " · " + period;
        const summary = cell.locator("summary").filter({ hasText: label });
        await summary.waitFor();
        assert.equal(await cell.locator("rect").count(), period === "24h" ? 24 : 14);
        await summary.press("Enter");
        await cell.locator("li").first().waitFor();
        for (const [stamp, value] of points) {
          const date = new Date(stamp * 1000);
          const when = period === "14d" ? date.toISOString().slice(0, 10) + " UTC" :
            new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", hour: "numeric",
              minute: "numeric", timeZoneName: "short" }).format(date);
          const detail = when + " · " + value + (value === 1 ? " event" : " events");
          await cell.locator("ul").getByText(detail, { exact: true }).first().waitFor();
          assert.ok((await cell.locator("rect title").allTextContents()).includes(detail));
        }
        await summary.press("Enter");
      } else {
        for (const [stamp, value] of points) {
          await row(id).locator(`gt-issue-chart [role=img][aria-label="${stamp * 1000} ${value}"]`).waitFor();
        }
      }
    }
    assert.ok(await selected.isChecked());
    console.log(phase, period, "verified chart buckets and retained selection", Object.keys(expected));
  }
  if (isCandidate) {
    await page.route("**/issues-stats/**", route => route.fulfill({ status: 503 }), { times: 1 });
    await page.getByText("14d", { exact: true }).first().click();
    await page.getByText("Could not load trends.", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Retry trends" }).click();
    await first.locator("summary").filter({ hasText: "14d" }).waitFor();
    assert.ok(await selected.isChecked());
    console.log("Candidate recovered from a failed chart request without losing selection.");
    await page.setViewportSize({ width: 390, height: 844 });
    const daily = page.getByRole("radio", { name: "14d" });
    await daily.press("ArrowLeft");
    const summary = first.locator("summary").filter({ hasText: "24h" });
    await summary.waitFor();
    await summary.press("Enter");
    await first.locator("li").first().waitFor();
    assert.ok(await selected.isChecked());
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
    assert.ok(await first.locator("svg").evaluate(svg => svg.getBoundingClientRect().width >= 150));
    await summary.press("Enter");
    await page.setViewportSize({ width: 1600, height: 900 });
    console.log("Keyboard period toggle and detail passed at 390px with selection retained.");
  }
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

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

async function checkPageSelection(page, row) {
  const path = isCandidate ? "/projects/" + state.project + "?query=" :
    "/" + state.org + "/issues?project=" + state.project + "&query=";
  const all = isCandidate ? page.getByRole("checkbox", { name: "Select all visible issues", exact: true }) :
    page.locator('[data-cy="selectAll"] input');
  const checked = (input, value) => input.and(page.locator(value ? "input:checked" : "input:not(:checked)")).waitFor();
  const original = row(state.original.issue).getByRole("checkbox");
  const alternate = state.replacement && row(state.replacement.issue).getByRole("checkbox");
  const button = name => page.getByRole("button", { name, exact: true });
  const open = async (suffix = "") => {
    await page.goto(origin + path + suffix);
    await original.waitFor();
    await all.waitFor();
    await checked(all, false);
  };
  const checkStatus = async (id, expected) => {
    const response = await page.request.get(origin + "/api/0/organizations/" + state.org + "/issues/" + id + "/");
    assert.equal(response.status(), 200);
    assert.equal((await response.json()).status, expected);
  };
  if (isCandidate) await page.setViewportSize({ width: 390, height: 844 });
  await open();
  await all.press("Space");
  await checked(original, true);
  if (alternate) {
    await checked(alternate, true);
    await alternate.press("Space");
    await checked(all, false);
    await checked(original, true);
    if (isCandidate) {
      assert.ok(await all.evaluate(input => input.indeterminate));
      await page.getByText("1 of 2 visible issues selected", { exact: true }).waitFor();
      assert.ok(await button("Merge selected").isDisabled());
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
    }
    await all.press("Space");
    await checked(alternate, true);
    if (isCandidate) {
      await page.getByText("2 of 2 visible issues selected", { exact: true }).waitFor();
      assert.ok(await button("Merge selected").isEnabled());
    }
  }
  await all.press("Space");
  await checked(original, false);
  if (alternate) await checked(alternate, false);
  assert.ok(await button("Mark resolved").isDisabled());
  for (const [action, expected] of [["Mark ignored", "ignored"], ["Mark unresolved", "unresolved"]]) {
    await open("&environment=stage");
    if (alternate) assert.equal(await alternate.count(), 0);
    await all.press("Space");
    await checked(original, true);
    const request = page.waitForResponse(r => r.request().method() === "PUT" && new URL(r.url()).pathname.endsWith("/issues/"));
    const loaded = isCandidate && page.waitForEvent("load");
    await button(action).click();
    const response = await request;
    assert.equal(response.status(), 200);
    assert.deepEqual(new URL(response.url()).searchParams.getAll("id"), [state.original.issue]);
    if (loaded) await loaded;
    await checkStatus(state.original.issue, expected);
    if (alternate) await checkStatus(state.replacement.issue, "unresolved");
  }
  if (isCandidate) await page.setViewportSize({ width: 1600, height: 900 });
  console.log(phase, "selected and cleared visible issues, changed only the stage row", state.original.id);
}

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
      // A rolling 14-day API window can span 15 UTC calendar dates.
      const start = Math.floor(Date.now() / 86400000) * 86400 - 13 * 86400;
      const series = document.stats[period];
      const points = series.filter(([stamp]) => period === "24h" || stamp >= start);
      if (isCandidate) {
        const cell = row(id).locator("[data-trend-id]");
        const count = points.reduce((sum, [, value]) => sum + value, 0);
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
      if (id === state.history) {
        for (const [stamp, value] of series.filter(point => !points.includes(point))) {
          if (isCandidate) {
            const date = new Date(stamp * 1000).toISOString().slice(0, 10);
            const titles = await row(id).locator("rect title").allTextContents();
            assert.ok(!titles.some(title => title.startsWith(date)));
          } else {
            assert.equal(await row(id).locator(`gt-issue-chart [role=img][aria-label="${stamp * 1000} ${value}"]`).count(), 0);
          }
        }
        const total = data => data.reduce((sum, [, value]) => sum + value, 0);
        console.log(phase, period, "history totals", document.count, total(series), total(points));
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
  if (process.env.GOODSENTRY_TEST_ISSUE_HISTORY !== "1") await checkPageSelection(page, row);
  async function checkFrameOrder(file) {
    if (process.env.GOODSENTRY_TEST_FRAME_ORDER !== "1") return;
    const section = page.locator(isCandidate ? "[data-exception]" : "gt-entry-exception");
    await section.locator("button").filter({ hasText: "Raw" }).click({ timeout: 5000 });
    const plain = section.locator(isCandidate ? "pre" : "gt-raw-stacktrace");
    await plain.waitFor({ timeout: 5000 });
    const trace = await plain.innerText();
    assert.match(trace, /CatalogError\s*:\s*record unavailable/);
    assert.ok(trace.includes("samples/" + file));
    assert.match(trace, /line 42[\s,]+in readCatalog/);
    assert.match(trace, /readCatalog[\s\S]*synthetic backend exception[\s\S]*captureSyntheticException[\s\S]*in main\b/);
    await section.locator("button").filter({ hasText: "Full" }).click();
    await plain.waitFor({ state: "hidden" });
    console.log(phase, "verified plain stack text", file);
    for (const [step, order] of ["first", "last", "first"].entries()) {
      const toggle = page.getByRole("button", { name: new RegExp("most recent call\\s*" + order, "i") });
      await toggle.waitFor({ timeout: 5000 });
      const content = await page.locator("body").innerText();
      const leaf = content.indexOf("captureSyntheticException");
      const root = isCandidate ? content.search(/\bmain\s*\n/) : content.indexOf(" in main at line");
      assert.ok(root >= 0 && leaf >= 0, "Missing SDK call frames");
      assert.equal(leaf < root, order === "first");
      assert.ok(content.includes("readCatalog") && content.indexOf("readCatalog") < Math.min(root, leaf));
      if (step === 2) break;
      await toggle.click();
    }
    console.log(phase, "verified reversible stack order");
  }
  for (const [key, event] of Object.entries({ original: state.original, replacement: state.replacement })) {
    if (!event) continue;
    const original = publicLink(state.org, event.issue);
    const response = await page.goto(origin + original);
    assert.equal(response.status(), 200);
    const finalPath = isCandidate ? `/projects/${state.project}/issues/${event.issue}` : original;
    assert.equal(new URL(page.url()).pathname, finalPath);
    await page.getByText(/synthetic backend exception/).first().waitFor();
    if (process.env.GOODSENTRY_FIXTURE_CHAIN === "1") {
      await page.getByText("CatalogError", { exact: true }).first().waitFor({ timeout: 8000 });
    }
    const text = await page.locator("body").innerText();
    assert.equal(text.includes("distinct synthetic backend exception"), key === "replacement");
    if (process.env.GOODSENTRY_FIXTURE_CHAIN === "1") {
      const file = key === "original" ? "orchid.go" : "dahlia.go";
      assert.ok(text.includes("CatalogError"), "Missing cause type");
      assert.ok(text.includes("record unavailable"), "Missing cause message");
      assert.ok(text.includes("readCatalog"), "Missing cause function");
      assert.ok(text.includes(file), "Missing cause file");
      assert.match(text, /\b42\b/);
      assert.ok(!text.includes(key === "original" ? "dahlia.go" : "orchid.go"));
      await checkFrameOrder(file);
      if (isCandidate) {
        await page.locator('a.table-link[href*="/events/"]').first().click();
        await page.getByText("CatalogError", { exact: true }).waitFor();
        await checkFrameOrder(file);
        const stack = await page.locator('[aria-labelledby="stack-heading"]').innerText();
        assert.ok(stack.includes(file) && stack.includes("readCatalog"));
        assert.match(stack, /record unavailable[\s\S]*synthetic backend exception/);
      }
      console.log(phase, "displayed chained exception and frame for", key, file);
    }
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

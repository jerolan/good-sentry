import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const [phase, origin, path] = process.argv.slice(2);
const state = JSON.parse(await readFile(path, "utf8"));
const candidate = phase === "candidate";
const dsn = new URL(state.keys.public);
assert.equal(origin, "http://127.0.0.1:" + dsn.port);
assert.equal(dsn.hostname, "127.0.0.1");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage({ timezoneId:"UTC", viewport: { width: 1360, height: 850 } });
  page.setDefaultTimeout(12000);
  await page.route("**/*", route => new URL(route.request().url()).origin === origin ? route.continue() : route.abort());
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  const root = "/" + state.org + "/performance/transaction-groups";
  if (process.env.VERIFY_PERFORMANCE_PROJECTS === "1") {
    await page.goto(origin + root);
    const selected = Object.keys(state.projects).filter(id => state.projects[id] !== "warehouse");
    const entries = page.locator("tbody a[href*='/transaction-groups/']");
    await entries.nth(state.records.length - 1).waitFor();
    const waitForProjects = () => page.waitForResponse(reply => {
      const url = new URL(reply.url());
      return url.pathname.endsWith("/transaction-groups/") && url.searchParams.getAll("project").length === 2;
    });
    let filtered;
    if (process.env.VERIFY_PROJECT_SEARCH === "1") {
      if (!candidate) await page.getByRole("combobox", {name:"Projects",exact:true}).click();
      const search = candidate ? page.getByLabel("Search projects", {exact:true})
                               : page.getByPlaceholder("Search", {exact:true});
      await search.pressSequentially("absentproject");
      await page.getByText("No projects found", {exact:true}).waitFor();
      await search.press("Control+a");
      await search.press("P");
      await page.getByText("No projects found", {exact:true}).waitFor({state:"hidden"});
      if (candidate) {
        await page.getByRole("button", {name:"Select matches"}).press("Enter");
        filtered = waitForProjects();
        await page.getByRole("button", {name:"Apply"}).click();
      } else {
        const panel = page.getByRole("listbox");
        // The reference exposes the search row as aria-disabled. Use the
        // visible checkbox and dismiss the panel outside the dropdown.
        const toggle = await panel.getByRole("checkbox").boundingBox();
        await page.mouse.click(toggle.x + toggle.width / 2, toggle.y + toggle.height / 2);
        await panel.getByRole("option", {selected:true}).nth(1).waitFor();
        filtered = waitForProjects();
        await page.mouse.click(8, 8);
      }
      console.log(phase, "selected both matches after an empty project search");
    } else if (candidate) {
      filtered = waitForProjects();
      await page.getByRole("listbox", {name:"Project"}).selectOption(selected);
      await page.getByRole("button", {name:"Apply"}).click();
    } else {
      await page.getByRole("combobox", {name:"Projects",exact:true}).click();
      filtered = waitForProjects();
      for (const id of selected) await page.getByRole("option", {name:state.projects[id], exact:true}).click();
      await page.keyboard.press("Escape");
    }
    const expected = state.records.filter(r => selected.includes(String(r.project))).map(r => String(r.id)).sort();
    const rows = await (await filtered).json();
    assert.deepEqual(rows.map(r => String(r.id)).sort(), expected);
    await entries.nth(expected.length).waitFor({state:"hidden"});
    const ids = () => entries.evaluateAll(nodes => nodes.map(a => new URL(a.href).pathname.split("/").pop()).sort());
    assert.deepEqual(await ids(), expected);
    await entries.first().press("Enter");
    await page.getByText("No span data").first().waitFor();
    assert.deepEqual(new URL(page.url()).searchParams.getAll("project").sort(), selected.sort());
    await page.goBack();
    await entries.nth(expected.length - 1).waitFor();
    assert.deepEqual(await ids(), expected);
    if (candidate) {
      assert.deepEqual(await page.locator("#project").evaluate(e => [...e.selectedOptions].map(o => o.value).sort()), selected);
      await page.getByRole("button", {name:"All projects"}).click();
      await entries.nth(state.records.length - 1).waitFor();
      assert.ok(!new URL(page.url()).searchParams.has("project"));
    }
    console.log(phase, "verified project selection", selected, expected);
  } else if (process.env.VERIFY_HTTP_TRANSACTIONS === "1") {
    await page.goto(origin + root);
    for (const [method, record] of Object.entries(state.methods)) {
      const entry = page.getByRole("link", {name:method + " " + record.transaction, exact:true});
      await entry.waitFor();
      assert.equal(await entry.count(), 1);
      await entry.press("Enter");
      await page.waitForURL(url => url.pathname === root + "/" + record.id);
      await page.getByText("No span data").first().waitFor();
      const detailText = await page.locator("body").innerText();
      assert.ok(detailText.includes(method) && detailText.includes(record.transaction));
      assert.match(detailText, /http\.server/);
      if (candidate && method === "POST" && process.env.PERFORMANCE_SCREENSHOT) {
        await page.screenshot({path: process.env.PERFORMANCE_SCREENSHOT, fullPage:true});
      }
      await page.goBack();
      await entry.waitFor();
      console.log(phase, "verified browser method", method, record.id);
    }
  } else await verifyTasks();

  async function verifyTasks() {
    const group = state.records.find(row => row.transaction === "checkout");
    const detail = root + "/" + group.id;
    if (candidate) {
      await page.goto(origin + "/?organization=" + state.org);
      await page.getByRole("link", {name:"Performance",exact:true}).click();
    } else {
      await page.goto(origin + root);
    }
    const link = name => page.getByRole("link", {name: new RegExp(name,"i")}).first();
    await link("inventory").waitFor();
    await link("checkout").waitFor();
    console.log(phase,"browser list ready");
    await page.goto(origin + root + "?start=now-1d&end=now");
    await link("inventory").waitFor();
    if (candidate) {
      await page.getByLabel("Sort by").selectOption("count");
      await page.getByRole("button", {name:"Apply"}).click();
    } else {
      await page.getByRole("combobox", {name:/Sort by/i}).click();
      await page.getByRole("option", {name:/Least Frequent/i}).click();
    }
    await page.waitForURL(url => url.searchParams.get("sort") === "count");
    const first = page.locator("tbody tr").first();
    await first.getByRole("link", {name:/inventory/i}).waitFor();
    await link("inventory").press("Enter");
    const inventory = state.records.find(row => row.transaction === "inventory");
    await page.waitForURL(url => url.pathname === root + "/" + inventory.id);
    for (const [key, value] of Object.entries({sort:"count", start:"now-1d", end:"now"})) {
      assert.equal(new URL(page.url()).searchParams.get(key), value);
    }
    await page.goBack();
    await first.getByRole("link", {name:/inventory/i}).waitFor();
    if (candidate) assert.equal(await page.locator("#order").inputValue(), "count");
    console.log(phase, "verified least frequent with time range");
    const presets = [["Last hour", "now-1h"], ["Last 24 hours", "now-1d"], ["Last 7 days", "now-7d"],
      ["Last 14 days", "now-14d"], ["Last 30 days", "now-30d"], ["All times", null]];
    for (const [label, start] of presets) {
      const select = page.getByRole("combobox", {name:"Time range"});
      const refresh = page.waitForResponse(reply => {
        const url = new URL(reply.url());
        return url.pathname.endsWith("/transaction-groups/") &&
          url.searchParams.get("start") === start && !url.searchParams.has("end") &&
          url.searchParams.get("sort") === "count";
      });
      if (candidate) {
        await select.selectOption({label});
        await page.getByRole("button", {name:"Apply"}).click();
      } else {
        await select.press("Enter");
        const choice = page.getByRole("option", {name:label, exact:true});
        await choice.click();
        await choice.waitFor({state:"detached"});
      }
      const reply = await refresh;
      assert.equal(reply.status(), 200);
      assert.equal((await reply.json())[0].transaction, "inventory");
      await page.waitForURL(url => url.searchParams.get("start") === start && !url.searchParams.has("end"));
      assert.equal(new URL(page.url()).searchParams.get("sort"), "count");
      await first.getByRole("link", {name:/inventory/i}).waitFor();
      if (candidate) assert.equal(await select.inputValue(), start || "");
      console.log(phase, "verified time range", label);
    }
    const custom = async () => {
      if (candidate) {
        await page.getByRole("button", {name:"Custom range"}).click();
      } else {
        await page.getByRole("combobox", {name:"Time range"}).press("Enter");
        await page.getByRole("option", {name:"Custom range"}).click();
      }
      await page.getByRole("dialog").waitFor();
    };
    const dialog = page.getByRole("dialog");
    const before = page.url();
    await custom();
    await dialog.getByRole("button", {name:"Cancel"}).click();
    await dialog.waitFor({state:"hidden"});
    assert.equal(page.url(), before);
    await custom();
    const day = new Date().toISOString().slice(0,10);
    const since = day + "T00:00:00.000Z";
    const until = day + "T23:59:59.999Z";
    const reload = page.waitForResponse(reply => {
      const url = new URL(reply.url());
      return url.pathname.endsWith("/transaction-groups/") && url.searchParams.get("start") === since &&
        url.searchParams.get("end") === until;
    });
    await dialog.getByRole("button", {name:"Apply"}).click();
    const refreshed = await reload;
    assert.equal(refreshed.status(), 200);
    assert.equal((await refreshed.json())[0].transaction, "inventory");
    await first.getByRole("link", {name:/inventory/i}).waitFor();
    assert.equal(new URL(page.url()).searchParams.get("sort"), "count");
    await custom();
    if (candidate) {
      const startInput = dialog.getByLabel("Start (UTC)");
      const endInput = dialog.getByLabel("End (UTC)");
      assert.equal(await startInput.inputValue(), day + "T00:00");
      assert.equal(await endInput.inputValue(), until.slice(0,-1));
      await startInput.fill("2000-01-01T00:00");
      await endInput.fill("2000-01-02T00:00");
      await dialog.getByRole("button", {name:"Apply"}).click();
      await page.getByText("No matching transactions.").waitFor();
    } else {
      await dialog.getByRole("button", {name:"Cancel"}).click();
    }
    console.log(phase, "verified custom time range", day);
    if (candidate) {
      const catalog = origin + root;
      await page.goto(catalog + "?limit=1");
      await link("checkout").waitFor();
      await link("Next").click();
      await link("inventory").waitFor();
      await link("Previous").click();
      await link("checkout").waitFor();
      await page.goto(catalog + "?query=missing");
      await page.getByText("No matching transactions.").waitFor();
      await page.route("**/transaction-groups/?*", route => route.fulfill({status:503}), {times:1});
      await page.goto(catalog + "?query=checkout");
      await link("Retry").click();
      await link("checkout").waitFor();
      await page.getByLabel("Transaction", {exact:true}).fill("");
      await page.getByLabel("Sort by").selectOption("avg_duration");
      await page.getByRole("button", {name:"Apply"}).click();
      await link("inventory").waitFor();
      assert.match(await page.locator("tbody tr").first().innerText(), /inventory/);
      await page.getByLabel("Transaction", {exact:true}).fill("check");
      await page.getByLabel("Project", {exact:true}).selectOption(dsn.pathname.slice(1));
      await page.getByRole("button", {name:"Apply"}).click();
    } else {
      await page.goto(origin + root + "?query=check");
    }
    await link("checkout").waitFor();
    assert.equal(await link("inventory").count(),0);
    await link("checkout").press("Enter");
    await page.waitForURL(url => url.pathname === detail);
    const archived = process.env.VERIFY_ARCHIVED_SPANS === "1" && phase !== "reference";
    const ready = archived ? /fixture app.render/i : /No span data/i;
    await page.getByText(ready).first().waitFor();
    if (archived) {
      const rows = page.locator("tbody tr").filter({hasText: /fixture /});
      const render = page.getByRole("button", {name: /app.render/i}).first();
      const many = process.env.VERIFY_OTHER_OPERATIONS === "1";
      const expectedRows = many ? 7 : 2;
      await render.waitFor();
      await rows.nth(expectedRows - 1).waitFor();
      assert.equal(await rows.count(), expectedRows);
      if (process.env.VERIFY_SPAN_GROUPS === "1") assert.match(await rows.first().innerText(), /fixture app.render/);
      const unequal = process.env.VERIFY_SPAN_GROUPS === "1";
      assert.match(await render.innerText(), many ? /42%/ : unequal ? /58%/ : /50%/);
      if (many) {
        const text = (await page.locator("body").innerText()).replace(/\s+/g, " ");
        assert.match(text, /Other \(2\)\s*6%\s*·?\s*3\s*ms/);
        for (const op of ["job.finish", "job.write", "job.map"]) {
          await page.getByRole("button", {name: new RegExp(op)}).waitFor();
        }
        assert.equal(await page.getByRole("button", {name: /job.read|job.prepare/}).count(), 0);
        console.log(phase, "verified Other (2) with 6% and 3 ms");
      }
      await render.press("Enter");
      await page.getByRole("button", {name: /Clear filter/i}).waitFor();
      await rows.nth(1).waitFor({state:"hidden"});
      assert.equal(await rows.count(), 1);
      await page.getByRole("button", {name: /Clear filter/i}).click();
      await rows.nth(expectedRows - 1).waitFor();
      assert.equal(await rows.count(), expectedRows);
      if (unequal) {
        const total = page.getByRole("button", {name: /Total time/i}).first();
        await total.click();
        await rows.first().getByText(many ? "fixture job.prepare" : "fixture cache.get").waitFor();
        await total.click();
        await rows.first().getByText("fixture app.render").waitFor();
      }
      console.log(phase, "verified operation shares, filtering and ordering");
    }
    const content = await page.locator("body").innerText();
    assert.match(content.replace(/\s+/g," "), new RegExp(group.count + " transactions"));
    assert.match(content, /114(\.08)?\s*ms/);
    if (phase !== "return") assert.match(content, /100\s*ms/);
    if (candidate) {
      assert.match(content, /1 \(50%\)/);
      if (process.env.PERFORMANCE_SCREENSHOT) {
        await page.screenshot({path: process.env.PERFORMANCE_SCREENSHOT, fullPage:true});
      }
      await page.setViewportSize({width:390,height:844});
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await page.locator("#catalog").click();
      await link("checkout").waitFor();
      assert.equal(await page.locator("#search").inputValue(), "check");
      assert.equal(await page.locator("#project").inputValue(), dsn.pathname.slice(1));
    }
    console.log(phase, "verified count and timing", group.count, group.avgDuration);
    assert.match(content, /checkout/i);
    await page.goto(origin + detail);
    await page.getByText(ready).first().waitFor();
    console.log(phase,"verified transaction browser");
  }
} finally {
  await browser.close();
}

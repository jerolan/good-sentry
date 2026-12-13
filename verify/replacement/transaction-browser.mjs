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
  const page = await browser.newPage({ viewport: { width: 1360, height: 850 } });
  page.setDefaultTimeout(12000);
  await page.route("**/*", route => new URL(route.request().url()).origin === origin ? route.continue() : route.abort());
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  const root = "/" + state.org + "/performance/transaction-groups";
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
  await page.getByText(/No span data/i).first().waitFor();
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
  await page.getByText(/No span data/i).first().waitFor();
  console.log(phase,"verified transaction browser");
} finally {
  await browser.close();
}

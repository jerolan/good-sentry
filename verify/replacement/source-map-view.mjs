import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const [phase, origin, dir] = process.argv.slice(2);
const state = JSON.parse(await readFile(dir + "/sdk.json", "utf8"));
const dsn = new URL(state.dsn);
assert.equal(origin, "http://127.0.0.1:" + dsn.port);
const candidate = phase === "candidate";
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(8000);
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  const cases = [["reference", "reference"]];
  if (phase !== "reference") cases.push(["reference", "candidate"], ["candidate", "candidate"]);
  if (phase === "return") cases.push(["candidate", "reference"]);
  for (const [bundle, writer] of cases) {
    const file = dir + "/" + bundle + "/browser-" + writer + ".log";
    const { event } = JSON.parse(await readFile(file, "utf8"));
    const response = await page.request.get(origin + "/api/0/projects/" + state.org + "/synthetic-backend/events/" + event + "/");
    assert.equal(response.status(), 200);
    const { groupID } = await response.json();
    const root = candidate ? "/projects" + dsn.pathname : "/" + state.org;
    await page.goto(origin + root + "/issues/" + groupID + "/events/" + event);
    const label = page.locator(candidate ? "[data-stack-detail]" : "gt-entry-exception").getByText(/original\.ts/).first();
    await label.waitFor();
    const code = page.getByText(/throw new Error\(marker\)/).last();
    if (!await code.isVisible()) await label.click();
    await code.waitFor();
    const context = page.locator(candidate ? "[data-source-context]" : "gt-frame-expanded").filter({ hasText: "throw new Error" });
    const text = await context.innerText();
    if (candidate) assert.equal(await context.locator("mark").getAttribute("data-line"), "4");
    else assert.equal(await context.locator("pre[data-line]").getAttribute("data-line"), "4");
    assert.ok(text.includes("function sourceMapFailure"));
    assert.ok(text.includes(bundle === "reference" ? "local browser source map" : "fresh browser source map"));
    console.log(phase, "verified visible source", event);
    await label.click();
    await code.waitFor({ state: "hidden" });
    await label.click();
    await code.waitFor();
    console.log(phase, "restored source", event);
  }
} finally {
  await browser.close();
}

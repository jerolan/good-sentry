import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const [phase, origin, path] = process.argv.slice(2);
const state = JSON.parse(await readFile(path, "utf8"));
const source = process.env.GOODSENTRY_TEST_REOPEN_FROM || "unresolved";
const reopening = source !== "unresolved";
const ignoring = process.env.GOODSENTRY_TEST_STATUS_IGNORE === "1";
const action = reopening ? "Reopen" : ignoring ? "Ignore" : "Resolve";
const target = reopening ? "unresolved" : ignoring ? "ignored" : "resolved";
const candidate = phase === "produce";
const dsn = new URL(state.dsn);
assert.equal(origin, "http://127.0.0.1:" + dsn.port);
assert.equal(dsn.hostname, "127.0.0.1");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage({ viewport: { width: 1560, height: 960 } });
  page.setDefaultTimeout(12000);
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  const button = name => page.getByRole("button", { name, exact: true });
  const route = candidate ? "/projects/" + state.project + "?status=" + source :
    "/" + state.org + "/issues?project=" + state.project + "&query=is:" + source;
  const text = process.env.GOODSENTRY_TEST_RESULTS_TEXT === "1" ? "pears" : "";
  const tagged = process.env.GOODSENTRY_TEST_RESULTS_TAG === "1";
  const tag = tagged ? (candidate ? "&tag_key=color&tag_value=green" : "+color:green") : "";
  const filtered = origin + route + tag + (text ? (candidate ? "&query=" : "+") + text : "") + "&environment=reference-test";
  const puts = [];
  page.on("request", r => { if (r.method() === "PUT" && new URL(r.url()).pathname.endsWith("/issues/")) puts.push(r); });
  await page.goto(filtered);
  await page.locator("tbody input[type=checkbox]").first().waitFor();
  const all = candidate ? page.getByRole("checkbox", { name: "Select all visible issues" }) :
    page.locator('[data-cy="selectAll"] input');
  await all.press("Space");
  await page.locator("tbody input:checked").first().waitFor();
  console.log("Visible page size", await page.locator("tbody input:checked").count());
  const select = candidate ? button(action + " all matching issues") : page.locator('[data-cy="bulkUpdateProject"]');
  await select.click();
  if (candidate) {
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("heading", { name: action + " all matching issues?", exact: true }).waitFor();
    if (reopening) await dialog.getByText(source, { exact: true }).waitFor();
    await dialog.getByText(/reference-test/).waitFor();
    if (tagged) await dialog.getByText("color: green", {exact:true}).waitFor();
    if (text) await dialog.getByText(text, {exact:true}).waitFor();
    await button("Cancel").click();
    assert.ok(await all.isChecked());
  } else {
    await button("Undo").click();
    if (!await all.isChecked()) await all.press("Space");
  }
  assert.equal(puts.length, 0);
  await select.click();
  if (candidate) {
    await page.route("**/issues/?*", route => route.fulfill({ status: 503, json: { detail: "Try again" } }), { times: 1 });
    await button(action + " all").click();
    await page.getByRole("dialog").getByText("Try again", { exact: true }).waitFor();
    assert.equal(puts.length, 1);
    puts.length = 0;
    await button("Cancel").click();
    await page.locator("#issue-environment").selectOption("qa");
    if (text) await page.locator("#issue-search").fill("unsaved");
    await select.click();
    await page.getByRole("dialog").getByText(/reference-test/).waitFor();
    if (text) await page.getByRole("dialog").getByText(text, {exact:true}).waitFor();
    console.log("Retry kept the applied environment after HTTP 503 and an unsaved filter edit.");
  }
  const response = page.waitForResponse(r => r.request().method() === "PUT" && new URL(r.url()).pathname.endsWith("/issues/"));
  await button(candidate ? action + " all" : "Mark " + target).click();
  const result = await response;
  assert.equal(result.status(), 200);
  assert.equal(puts.length, 1);
  const params = new URL(result.url()).searchParams;
  assert.deepEqual(params.getAll("id"), []);
  assert.deepEqual(params.getAll("environment"), ["reference-test"]);
  assert.equal(puts[0].postDataJSON().status, target);
  if (candidate) {
    assert.equal(params.get("status"), source);
    assert.equal(params.get("query"), tagged ? ('color:"green" ' + text).trim() : text || null);
    await page.getByText("No issues", { exact: false }).first().waitFor();
  } else {
    assert.equal(params.get("query"), ["is:" + source, tagged && "color:green", text].filter(Boolean).join(" "));
    assert.equal(params.get("project"), state.project);
  }
  console.log(phase, "cancelled then submitted one filtered update without issue IDs", target);
} finally {
  await browser.close();
}

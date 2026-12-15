import assert from "node:assert/strict";
import { withEventPage } from "./event-browser.mjs";

const [phase, origin, run, org] = process.argv.slice(2);
let input = "";
for await (const chunk of process.stdin) input += chunk;
const [session, cases] = JSON.parse(input);
await withEventPage(phase, origin, run, async (page, candidate) => {
  for (const [project, issue, eventID, serverID, expected, request] of cases) {
    const path = candidate ? "/projects/" + project + "/issues/" + issue + "/events/" + eventID
      : "/" + org + "/issues/" + issue + "/events/" + serverID;
    await page.goto(origin + path);
    await page.getByText(candidate ? eventID : serverID, {exact:true}).first().waitFor();
    const panel = page.locator("section").filter({has:page.getByRole("heading", {name:"Additional Data", exact:true})}).last();
    await panel.waitFor();
    const keys = await panel.locator("dt").allInnerTexts();
    const values = await panel.locator("dd").allInnerTexts();
    assert.deepEqual(Object.fromEntries(keys.map((key, i) => [key, JSON.parse(values[i])])), expected);
    await checkRequest(page, candidate, request);
    console.log("Request UI browser", phase, eventID);
    console.log("Extra panel browser", phase, eventID);
  }
}, session);

async function checkRequest(page, candidate, request) {
  const root = page.locator(candidate ? "[data-event-request]" : "gt-entry-request");
  await root.waitFor();
  const location = await root.locator(candidate ? "[data-request-location]" : ".location").innerText();
  const url = new URL(request.url);
  assert.ok([request.method, url.hostname, url.pathname].every(value => location.includes(value)), "Request UI location");
  const rows = async name => {
    const list = root.getByRole("heading", {name, exact:true}).locator("xpath=following::dl[1]");
    const names = await list.locator("dt").allInnerTexts();
    const values = await list.locator("dd").allInnerTexts();
    return names.map((key, i) => [key, values[i]]);
  };
  assert.deepEqual(await rows("Query String"), request.query, "Request UI query");
  assert.deepEqual(await rows("Headers"), request.headers, "Request UI headers");
  assert.deepEqual(Object.fromEntries(await rows("Environment")), request.env, "Request UI environment");
  const fields = Object.fromEntries(Object.entries(request.data).map(([k,v]) => [k, String(v)]));
  assert.deepEqual(Object.fromEntries(await rows("Body")), fields, "Request UI structured");
  await root.getByText("Raw", {exact:true}).click();
  const raw = root.locator("pre").first();
  await raw.waitFor();
  assert.deepEqual(JSON.parse(await raw.textContent()), request.data, "Request UI raw");
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"], {origin});
  await page.evaluate(() => navigator.clipboard.writeText("pending-copy"));
  const copy = root.getByRole("button", {name:"Copy JSON to clipboard"});
  await copy.click();
  await page.waitForFunction(async expected => {
    try {
      const result = JSON.parse(await navigator.clipboard.readText());
      return Object.keys(result).length === Object.keys(expected).length &&
        Object.entries(expected).every(([k,v]) => result[k] === v);
    } catch { return false; }
  }, request.data);
  if (candidate) {
    await page.evaluate(() => Object.defineProperty(navigator, "clipboard", {value:undefined, configurable:true}));
    await copy.click();
    await root.getByText("Copy the selected JSON manually.", {exact:true}).waitFor();
    const selection = await page.evaluate(() => window.getSelection().toString());
    assert.deepEqual(JSON.parse(selection), request.data, "Request UI manual copy");
  }
  await root.getByText("Structured", {exact:true}).click();
  await raw.waitFor({state:"hidden"});
  assert.deepEqual(Object.fromEntries(await rows("Body")), fields, "Request UI restored");
}

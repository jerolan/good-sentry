import assert from "node:assert/strict";
import { withEventPage } from "./event-browser.mjs";

const [phase, origin, run, org] = process.argv.slice(2);
let input = "";
for await (const chunk of process.stdin) input += chunk;
const [session, cases] = JSON.parse(input);
await withEventPage(phase, origin, run, async (page, candidate) => {
  for (const [project, issue, eventID, serverID, expected] of cases) {
    const path = candidate ? "/projects/" + project + "/issues/" + issue + "/events/" + eventID
      : "/" + org + "/issues/" + issue + "/events/" + serverID;
    await page.goto(origin + path);
    await page.getByText(candidate ? eventID : serverID, {exact:true}).first().waitFor();
    const panel = page.locator("section").filter({has:page.getByRole("heading", {name:"Additional Data", exact:true})}).last();
    await panel.waitFor();
    const keys = await panel.locator("dt").allInnerTexts();
    const values = await panel.locator("dd").allInnerTexts();
    assert.deepEqual(Object.fromEntries(keys.map((key, i) => [key, JSON.parse(values[i])])), expected);
    console.log("Extra panel browser", phase, eventID);
  }
}, session);

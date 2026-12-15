import assert from "node:assert/strict";
import { withEventPage } from "./event-browser.mjs";

const [phase, origin, run] = process.argv.slice(2);
let input = "";
for await (const chunk of process.stdin) input += chunk;
const [session, cases] = JSON.parse(input);
await withEventPage(phase, origin, run, async (page, candidate) => {
  for (const [org, project, issue, eventID, serverID, title, secondary] of cases) {
    const path = candidate ? "/projects/" + project + "/issues/" + issue + "/events/" + eventID
      : "/" + org + "/issues/" + issue + "/events/" + serverID;
    await page.goto(origin + path);
    await page.getByText(candidate ? eventID : serverID, {exact:true}).first().waitFor();
    const summary = page.locator(candidate ? "[data-event-user]" : "gt-contexts .wrapper").first();
    await summary.waitFor();
    const primary = summary.locator(candidate ? "strong" : ".body-text-strong");
    assert.equal((await primary.innerText()).trim(), title);
    const detail = summary.locator(candidate ? "span" : ".caption-text");
    assert.deepEqual((await detail.allInnerTexts()).map(text => text.replace(/\s+/g, " ").trim()),
      secondary ? ["ID: " + secondary] : []);
    console.log("User summary browser", phase, eventID);
  }
}, session);

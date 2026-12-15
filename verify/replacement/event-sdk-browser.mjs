import assert from "node:assert/strict";
import { withEventPage } from "./event-browser.mjs";

const [phase, origin, run, org, project, cases] = process.argv.slice(2);
await withEventPage(phase, origin, run, async (page, candidate) => {
  for (const [issue, eventID, serverID, name, version] of JSON.parse(cases)) {
    const path = candidate ? "/projects/" + project + "/issues/" + issue + "/events/" + eventID
      : "/" + org + "/issues/" + issue + "/events/" + serverID;
    await page.goto(origin + path);
    await page.getByText(candidate ? eventID : serverID, {exact:true}).first().waitFor();
    const panel = page.locator("section").filter({has:page.getByRole("heading", {name:"SDK", exact:true})}).last();
    await panel.waitFor();
    const text = await panel.innerText();
    assert.ok(text.includes(name) && text.includes(version), "SDK panel mismatch");
    console.log("SDK panel browser", phase, eventID, name, version);
  }
});

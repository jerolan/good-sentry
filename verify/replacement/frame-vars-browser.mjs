import assert from "node:assert/strict";
import { withEventPage } from "./event-browser.mjs";

const [phase, origin, run, org, project, issue, eventID, serverID] = process.argv.slice(2);
await withEventPage(phase, origin, run, async (page, candidate) => {
  const path = candidate ? "/projects/" + project + "/issues/" + issue + "/events/" + eventID
    : "/" + org + "/issues/" + issue;
  await page.goto(origin + path);
  await page.getByText(candidate ? eventID : serverID, {exact:true}).first().waitFor();
  console.log("Variables UI", phase, "opened");
  const toggle = candidate ? page.locator("[data-stack-frames] summary").filter({hasText:"Local variables"}).first()
    : page.locator("mat-expansion-panel-header").filter({hasText:"captureSyntheticException"}).first();
  await toggle.focus();
  await page.keyboard.press("Enter");
  const panel = page.locator(candidate ? ".frame-variables pre" : ".var-wrapper").first();
  await panel.waitFor({state:"visible"});
  const text = await panel.innerText();
  for (const value of ["checkout", "tenant_code", "pear", "[Filtered]", "[Truncated: 16385 bytes]"]) {
    assert.ok(text.includes(value), "missing visible frame field " + value);
  }
  assert.ok(!text.includes("user@example.test") && !text.includes("sample"));
  if (candidate) {
    await page.setViewportSize({width:390,height:844});
    assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth + 1));
  }
  await toggle.press("Enter");
  await panel.waitFor({state:"hidden"});
  console.log("Variables UI", phase, "passed", eventID);
});

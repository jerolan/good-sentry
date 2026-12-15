import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const [phase, origin, run, org, project, issue, eventID, serverID] = process.argv.slice(2);
assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
const candidate = phase === "candidate";
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(12000);
  await page.route("**/*", route => new URL(route.request().url()).origin === origin
    ? route.continue() : route.abort());
  if (candidate) {
    await page.goto(origin + "/login");
    await page.locator("input[name=identity]").fill("reference@example.com");
    await page.locator("input[type=password]").fill((await readFile(join(run, "admin-password"), "utf8")).trim());
    await page.getByRole("button", {name: /^(log in|login|sign in)$/i}).click();
    await page.waitForURL(url => url.pathname !== "/login");
  } else {
    let session = "";
    for await (const chunk of process.stdin) session += chunk;
    assert.ok(session);
    await page.context().addCookies([{name:"sessionid", value:session, url:origin, httpOnly:true}]);
  }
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
} finally {
  await browser.close();
}

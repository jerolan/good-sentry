import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const [phase, origin, statePath] = process.argv.slice(2);
const state = JSON.parse(await readFile(statePath, "utf8"));
const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH);
const pinned = phase === "reference" || phase === "return";
const label = phase === "reference" ? "Reference" : "GoodSentry";

assert.equal(new URL(origin).hostname, "127.0.0.1");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--disable-background-networking", "--no-sandbox"]
});
let step = "browser launch";
try {
  async function login(role) {
    const page = await browser.newPage({ viewport: { width: 1320, height: 880 } });
    page.setDefaultTimeout(10000);
    await page.goto(origin + "/login");
    await page.locator(pinned ? "input[type=email]" : "input[name=identity]").fill(state[role].email);
    await page.locator("input[type=password]").fill(state[role].password);
    await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
    await page.waitForURL(url => url.pathname !== "/login");
    return page;
  }

  const project = pinned ? `/${state.org.slug}/settings/projects/${state.project.slug}` :
    `/projects/${state.project.id}`;
  const alerts = pinned ? project + "?tab=alerts" : project + "/alerts";
  const creation = pinned ? alerts + "&alert=new" : alerts + "/new";
  const onList = url => pinned ? url.pathname === project && url.searchParams.get("tab") === "alerts" &&
    !url.searchParams.has("alert") : url.pathname === alerts;
  const newLink = page => page.getByRole("link", { name: /New alert/ });
  const save = page => page.getByRole("button", { name: "Create alert", exact: true });
  const name = page => pinned ? page.locator("[data-cy=alert-name]") : page.getByLabel("Name", { exact: true });
  const email = page => page.getByLabel("Email project team members", { exact: true });

  async function openForm(page) {
    await newLink(page).press("Enter");
    await page.waitForURL(origin + creation);
    await page.getByRole("heading", { name: "New alert", exact: true }).waitFor();
    assert.equal(await page.getByLabel("Number of events", { exact: true }).inputValue(), "1");
    assert.equal(await page.getByLabel("Number of minutes", { exact: true }).inputValue(), "1");
    if (pinned) await page.getByRole("button", { name: "Remove", exact: true }).waitFor();
    else assert.equal(await email(page).isChecked(), true);
  }

  step = "open project alerts as owner";
  const owner = await login("owner");
  await owner.goto(origin + alerts);
  if (phase === "return") {
    await owner.getByText("GoodSentry case frequency", { exact: true }).waitFor();
    await owner.getByText("GoodSentry uptime only", { exact: true }).waitFor();
    console.log("Returning GlitchTip displayed both browser-created GoodSentry rules.");
  } else if (phase === "baseline") {
    await owner.getByText("Reference case frequency", { exact: true }).waitFor();
    assert.equal(await newLink(owner).count(), 0);
    const response = await owner.goto(origin + creation);
    assert.equal(response.status(), 404);
    console.log("Exact baseline has no browser alert creation form.");
  } else {
    step = "cancel an unsaved rule";
    if (phase === "reference") await owner.getByText("No alerts", { exact: true }).waitFor();
    if (phase === "candidate") await owner.getByText("Reference case frequency", { exact: true }).waitFor();
    await openForm(owner);
    await name(owner).fill("Cancelled alert");
    await owner.getByRole(pinned ? "button" : "link", { name: "Cancel", exact: true }).click();
    await owner.waitForURL(onList);
    assert.equal(await owner.getByText("Cancelled alert", { exact: true }).count(), 0);

    if (!pinned) {
      step = "reject a stale environment selection";
      const stale = new URLSearchParams({
        name: "Outdated selection", events: "on", quantity: "3", minutes: "10", email: "on"
      });
      stale.append("environment", "production");
      stale.append("environment", "retired-environment");
      const response = await owner.request.post(origin + creation, {
        headers: { "Content-Type": "application/x-www-form-urlencoded", Origin: origin },
        data: stale.toString()
      });
      assert.equal(response.status(), 422);
      assert.match(await response.text(), /environment is no longer available/i);
    }

    step = "create event frequency with default email";
    await openForm(owner);
    await name(owner).fill(label + " case frequency");
    await owner.getByLabel("Number of events", { exact: true }).fill("0");
    await save(owner).click();
    await owner.getByText(/Enter whole numbers/).waitFor();
    await owner.getByLabel("Number of events", { exact: true }).fill("3");
    await owner.getByLabel("Number of minutes", { exact: true }).fill("10");
    if (pinned) {
      await owner.locator("[data-cy=environments]").click();
      await owner.getByRole("option", { name: "production", exact: true }).click();
      await owner.keyboard.press("Escape");
    } else {
      await owner.getByRole("listbox", { name: "Environments", exact: true }).selectOption("production");
    }
    await save(owner).press("Enter");
    await owner.waitForURL(onList);
    await owner.getByText(label + " case frequency", { exact: true }).waitFor();

    step = "validate missing triggers and create uptime without recipients";
    await openForm(owner);
    await name(owner).fill(label + " uptime only");
    const event = pinned ? owner.locator("[data-cy=error-check] input") :
      owner.getByLabel("Event frequency", { exact: true });
    const uptime = pinned ? owner.locator("[data-cy=uptime-check] input") :
      owner.getByLabel("Uptime monitor down", { exact: true });
    await event.uncheck();
    await save(owner).click();
    await owner.getByText(/Select at least one condition/).waitFor();
    await uptime.check();
    if (pinned) await owner.getByRole("button", { name: "Remove", exact: true }).click();
    else await email(owner).uncheck();
    await save(owner).press("Enter");
    await owner.waitForURL(onList);
    await owner.getByText(label + " uptime only", { exact: true }).waitFor();

    step = "read as a project member without creation rights";
    const member = await login("member");
    await member.goto(origin + alerts);
    await member.getByText(label + " case frequency", { exact: true }).waitFor();
    assert.equal(await newLink(member).count(), 0);
    if (!pinned) {
      const denied = await member.goto(origin + creation);
      assert.equal(denied.status(), 403);
    }
    console.log(`${phase} Chromium verified alert creation, the default email, cancellation, validation and member access.`);
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  process.exitCode = 1;
} finally {
  await browser.close();
}

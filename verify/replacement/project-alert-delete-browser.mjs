import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const [phase, origin, statePath] = process.argv.slice(2);
const state = JSON.parse(await readFile(statePath, "utf8"));
const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH);
const pinned = phase === "reference" || phase === "return";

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

  const projectID = new URL(state.dsn).pathname.slice(1);
  const project = pinned ? `/${state.org.slug}/settings/projects/browser-alert-removal-project` :
    `/projects/${projectID}`;
  const alerts = pinned ? project + "?tab=alerts" : project + "/alerts";
  const editor = rule => pinned ? alerts + "&alert=" + rule.id : alerts + "/" + rule.id + "/edit";
  const confirmPath = rule => alerts + "/" + rule.id + "/delete";
  const onAlerts = url => pinned ? url.pathname === project && url.searchParams.get("tab") === "alerts" &&
    !url.searchParams.has("alert") : url.pathname === alerts;
  const control = "Retained rule";
  const name = pinned ? "Reference removal fixture" : "Uptime alert";
  const target = pinned ? state.reference : state.candidate;
  const targetAPIPaths = [state.org.id, state.org.slug].map(org =>
    `/api/0/projects/${org}/browser-alert-removal-project/alerts/${target.id}/`);
  const difference = req => {
    const path = new URL(req.url()).pathname;
    return pinned ? req.method() === "DELETE" && targetAPIPaths.includes(path) :
      req.method() === "POST" && path === confirmPath(target);
  };
  const nameField = page => pinned ? page.locator("[data-cy=alert-name]") : page.getByLabel("Name", { exact: true });

  async function openEditor(page, targetName, rule) {
    await page.getByRole("link", { name: targetName, exact: true }).press("Enter");
    await page.waitForURL(origin + editor(rule));
    await page.getByRole("heading", { name: "Edit alert", exact: true }).waitFor();
  }

  async function openConfirmation(page, targetName) {
    await page.getByRole("button", { name: "Delete alert", exact: true }).press("Enter");
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("heading", { name: `Delete ${targetName}?`, exact: true }).waitFor();
    const selector = pinned ? "[data-cy=dialog-cancel]" : "#cancel-alert-deletion";
    await page.waitForFunction(css => document.activeElement?.matches(css), selector);
    return dialog;
  }

  step = "open project alert list";
  const owner = await login("owner");
  await owner.goto(origin + alerts);
  await owner.getByText(control, { exact: true }).waitFor();
  if (phase === "return") {
    for (const label of ["Reference removal fixture", "Uptime alert"]) {
      assert.equal(await owner.getByText(label, { exact: true }).count(), 0);
    }
    console.log("Returning GlitchTip displayed the retained rule and neither deleted alert.");
  } else if (phase === "baseline") {
    await openEditor(owner, name, target);
    assert.equal(await owner.getByRole("button", { name: "Delete alert", exact: true }).count(), 0);
    assert.equal((await owner.goto(origin + confirmPath(target))).status(), 404);
    console.log("Exact baseline offered no browser alert deletion confirmation.");
  } else {
    if (!pinned) {
      step = "require explicit confirmation and a session";
      const unconfirmed = await owner.request.post(origin + confirmPath(target), {form: {confirm: "no"}});
      assert.equal(unconfirmed.status(), 400);
      const anonymous = await browser.newPage();
      const unauthenticated = await anonymous.request.post(origin + confirmPath(target), {form: {confirm: "yes"}});
      assert.equal(unauthenticated.status(), 401);
      await anonymous.close();
    }
    let mutations = 0;
    owner.on("request", req => {
      if (difference(req)) mutations++;
    });
    step = "cancel the first deletion confirmation";
    await openEditor(owner, name, target);
    await nameField(owner).fill("Unsaved alert text");
    const first = await openConfirmation(owner, name);
    const cancel = first.getByRole("button", { name: "Cancel", exact: true });
    await cancel.press("Enter");
    await owner.waitForURL(origin + editor(target));
    await first.waitFor({ state: "hidden" });
    await owner.getByRole("heading", { name: "Edit alert", exact: true }).waitFor();
    assert.equal(await nameField(owner).inputValue(), "Unsaved alert text");
    assert.equal(mutations, 0);
    await owner.getByText(/Email/).first().waitFor();

    step = "confirm removal of the selected alert";
    const second = await openConfirmation(owner, name);
    const request = owner.waitForResponse(response => difference(response.request()));
    await second.getByRole("button", { name: pinned ? "Delete" : "Delete alert", exact: true }).click();
    assert.equal((await request).status(), pinned ? 204 : 303);
    await owner.waitForURL(onAlerts);
    await owner.getByText(control, { exact: true }).waitFor();
    await owner.getByText(name, { exact: true }).waitFor({ state: "hidden" });
    assert.equal(mutations, 1);

    step = "check member and organization limits";
    const member = await login("member");
    await member.goto(origin + alerts);
    await member.getByText(control, { exact: true }).waitFor();
    assert.equal(await member.getByRole("link", { name: control, exact: true }).count(), 0);
    if (!pinned) {
      const confirm = {form: {confirm: "yes"}};
      assert.equal((await member.request.post(origin + confirmPath(state.control), confirm)).status(), 403);
      const outsider = await login("outside_login");
      assert.equal((await outsider.request.post(origin + confirmPath(state.control), confirm)).status(), 404);
      assert.equal((await owner.request.post(origin + confirmPath(target), confirm)).status(), 404);
    }
    console.log(`${phase} Chromium verified cancellation, requested removal once, and kept the neighboring rule.`);
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  if (Number.isInteger(error.actual) && Number.isInteger(error.expected)) {
    console.error("Observed", error.actual, "expected", error.expected);
  }
  process.exitCode = 1;
} finally {
  await browser.close();
}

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

  const project = pinned ? `/${state.org.slug}/settings/projects/${state.project.slug}` :
    `/projects/${state.project.id}`;
  const alerts = pinned ? project + "?tab=alerts" : project + "/alerts";
  const editor = rule => pinned ? alerts + "&alert=" + rule.id : alerts + "/" + rule.id + "/edit";
  const onList = url => pinned ? url.pathname === project && url.searchParams.get("tab") === "alerts" &&
    !url.searchParams.has("alert") : url.pathname === alerts;
  const ruleLink = (page, label) => page.getByRole("link", { name: label, exact: true });
  const save = page => page.getByRole("button", { name: "Save alert", exact: true });
  const name = page => pinned ? page.locator("[data-cy=alert-name]") : page.getByLabel("Name", { exact: true });
  const email = page => page.getByLabel("Email project team members", { exact: true });

  async function openEditor(page, rule, label) {
    await ruleLink(page, label).press("Enter");
    await page.waitForURL(origin + editor(rule));
    await page.getByRole("heading", { name: "Edit alert", exact: true }).waitFor();
    assert.equal(await name(page).inputValue(), label);
  }

  step = "open project alerts as owner";
  const owner = await login("owner");
  await owner.goto(origin + alerts);
  if (phase === "return") {
    await owner.getByText("GoodSentry edited rule", { exact: true }).waitFor();
    await owner.getByText("GoodSentry edited availability", { exact: true }).waitFor();
    await owner.getByText("Existing webhook rule", { exact: true }).waitFor();
    console.log("Returning GlitchTip displayed both browser-edited GoodSentry rules and the original webhook rule.");
  } else if (phase === "baseline") {
    await owner.getByText("Reference edited rule", { exact: true }).waitFor();
    assert.equal(await ruleLink(owner, "Reference edited rule").count(), 0);
    const response = await owner.goto(origin + editor(state.primary));
    assert.equal(response.status(), 404);
    console.log("Exact baseline has no browser alert editing form.");
  } else {
    const oldName = pinned ? "Stored rule" : "Reference edited rule";
    const savedName = pinned ? "Reference edited rule" : "GoodSentry edited rule";
    step = "open and cancel the editor";
    await openEditor(owner, state.primary, oldName);
    assert.equal(await owner.getByLabel("Number of events", { exact: true }).inputValue(), pinned ? "3" : "4");
    assert.equal(await owner.getByLabel("Number of minutes", { exact: true }).inputValue(), "10");
    if (pinned) {
      await owner.locator("[data-cy=environments]").click();
      assert.equal(await owner.getByRole("option", { name: "retired", exact: true }).getAttribute("aria-selected"), "true");
      await owner.keyboard.press("Escape");
      await owner.getByRole("button", { name: "Remove", exact: true }).waitFor();
    } else {
      assert.deepEqual(await owner.getByRole("listbox", { name: "Environments", exact: true })
        .locator("option:checked").evaluateAll(nodes => nodes.map(node => node.value)), ["production", "retired"]);
      assert.equal(await email(owner).isChecked(), true);
    }
    await name(owner).fill("Discarded change");
    await owner.getByRole(pinned ? "button" : "link", { name: "Cancel", exact: true }).click();
    await owner.waitForURL(onList);
    await owner.getByText(oldName, { exact: true }).waitFor();
    assert.equal(await owner.getByText("Discarded change", { exact: true }).count(), 0);

    step = "save an existing rule and retain its standard email";
    await openEditor(owner, state.primary, oldName);
    await name(owner).fill(savedName);
    await owner.getByLabel("Number of events", { exact: true }).fill(pinned ? "4" : "6");
    if (!pinned) await owner.getByLabel("Uptime monitor down", { exact: true }).check();
    await save(owner).press("Enter");
    await owner.waitForURL(onList);
    await owner.getByText(savedName, { exact: true }).waitFor();

    step = "open a historical rule with a zero threshold";
    await openEditor(owner, state.secondary, "Stored availability rule");
    assert.equal(await owner.getByLabel("Number of events", { exact: true }).inputValue(), "1");
    assert.equal(await owner.getByLabel("Number of minutes", { exact: true }).inputValue(), "5");
    if (pinned) {
      await owner.getByRole("button", { name: "Cancel", exact: true }).click();
      await owner.waitForURL(onList);
    } else {
      step = "edit a rule with no recipient";
      assert.equal(await email(owner).isChecked(), false);
      await email(owner).check();
      await name(owner).fill("GoodSentry edited availability");
      await save(owner).press("Enter");
      await owner.waitForURL(onList);
      await owner.getByText("GoodSentry edited availability", { exact: true }).waitFor();
      step = "the saved webhook opens the test page and stays outside the email editor";
      const webhook = ruleLink(owner, "Existing webhook rule");
      assert.equal(await webhook.getAttribute("href"), alerts + "/" + state.unsupported.id + "/webhook");
      const blocked = await owner.goto(origin + editor(state.unsupported));
      assert.equal(blocked.status(), 422);
    }

    step = "check project member cannot edit";
    const member = await login("member");
    await member.goto(origin + alerts);
    await member.getByText(savedName, { exact: true }).waitFor();
    assert.equal(await ruleLink(member, savedName).count(), 0);
    if (!pinned) {
      const denied = await member.goto(origin + editor(state.primary));
      assert.equal(denied.status(), 403);
    }
    console.log(`${phase} Chromium verified editor prefill, cancellation, save, retained environment and member access.`);
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  process.exitCode = 1;
} finally {
  await browser.close();
}

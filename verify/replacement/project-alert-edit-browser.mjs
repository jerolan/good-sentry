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
    const context = await browser.newContext({ viewport: { width: 1320, height: 880 } });
    const page = await context.newPage();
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

  async function checkSavedWebhook(page) {
    const path = "/api/0/projects/" + state.org.slug + "/" + state.project.slug + "/alerts/";
    const response = await page.request.get(origin + path, { headers: state.reader, maxRedirects: 0 });
    assert.equal(response.status(), 200);
    const stored = (await response.json()).find(rule => rule.id === state.webhook.id);
    assert.deepEqual(stored, state.webhook);
  }

  async function openWebhook(page) {
    if (pinned) {
      await openEditor(page, state.webhook, state.webhook.name);
      await page.getByRole("button", { name: /^Actions for / }).press("Enter");
      await page.getByRole("menuitem", { name: "Edit", exact: true }).press("Enter");
    } else {
      assert.equal(await ruleLink(page, state.webhook.name).getAttribute("href"), alerts + "/" + state.webhook.id + "/webhook");
      const row = page.getByRole("row").filter({ hasText: state.webhook.name });
      await row.getByRole("link", { name: "Edit webhook", exact: true }).press("Enter");
      await page.waitForURL(origin + editor(state.webhook));
    }
    const input = page.getByLabel("Webhook URL", { exact: true });
    assert.equal(await input.inputValue(), state.webhook.alertRecipients[0].url);
    return input;
  }

  async function groupEditor(page) {
    const group = state.group;
    if (pinned) {
      await openEditor(page, group, group.name);
      await page.getByRole("button", {name: /^Actions for /}).last().press("Enter");
      await page.getByRole("menuitem", {name: "Edit", exact: true}).press("Enter");
      return page.getByRole("dialog").getByLabel("Webhook URL", {exact: true});
    }
    const row = page.getByRole("row").filter({hasText: group.name});
    await row.getByRole("link", {name: "Edit recipients", exact: true}).press("Enter");
    await page.waitForURL(origin + editor(group));
    assert.equal(await email(page).isChecked(), true);
    assert.equal(await page.getByLabel("Webhook URL", {exact: true}).inputValue(), group.alertRecipients[0].url);
    return page.getByLabel("Additional webhook URLs", {exact: true});
  }

  step = "open project alerts as owner";
  const owner = await login("owner");
  await owner.goto(origin + alerts);
  if (phase === "return") {
    await owner.getByText("GoodSentry edited rule", { exact: true }).waitFor();
    await owner.getByText("GoodSentry edited availability", { exact: true }).waitFor();
    await owner.getByText(state.reference_hook.name, { exact: true }).waitFor();
    const changed = await groupEditor(owner);
    assert.equal(await changed.inputValue(), state.group.alertRecipients.at(-1).url);
    await owner.goto(origin + alerts);
    await openWebhook(owner);
    console.log("Returning GlitchTip reopened the edited webhook URL and both edited email rules.");
  } else if (phase === "baseline") {
    await owner.getByText(state.webhook.name, { exact: true }).waitFor();
    assert.equal(await owner.getByRole("link", { name: "Edit webhook" }).count(), 0);
    assert.equal((await owner.goto(origin + editor(state.webhook))).status(), 422);
    console.log("The baseline listed the webhook but rejected its editor with 422.");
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
      step = "leave chat recipients intact";
      assert.equal(await ruleLink(owner, state.unsupported.name).count(), 0);
      const blocked = await owner.goto(origin + editor(state.unsupported));
      assert.equal(blocked.status(), 422);
      await owner.goto(origin + alerts);
    }

    step = "change only the second webhook in a mixed rule";
    const groupInput = await groupEditor(owner);
    assert.equal(await groupInput.inputValue(), state.group.alertRecipients.at(-1).url);
    const staleGroup = pinned ? null : await owner.context().newPage();
    if (staleGroup) await staleGroup.goto(origin + editor(state.group));
    await groupInput.fill("https://webhook.invalid/group-" + phase);
    if (pinned) {
      const groupDialog = owner.getByRole("dialog");
      await groupDialog.getByRole("button", {name: /Save Changes/i}).press("Enter");
      await groupDialog.waitFor({state: "hidden"});
    }
    await save(owner).press("Enter");
    await owner.waitForURL(onList);
    if (staleGroup) {
      const response = staleGroup.waitForResponse(r => r.request().method() === "POST" && r.url() === origin + editor(state.group));
      await save(staleGroup).press("Enter");
      assert.equal((await response).status(), 409);
      await staleGroup.close();
      console.log("The obsolete group form did not overwrite the new destination.");
    }

    step = "cancel an edited webhook URL";
    const draft = await openWebhook(owner);
    await draft.fill("https://webhook.invalid/discarded");
    const dialog = owner.getByRole("dialog");
    if (pinned) {
      await dialog.getByRole("button", { name: "Cancel", exact: true }).press("Enter");
      await dialog.waitFor({ state: "hidden" });
    }
    await owner.getByRole(pinned ? "button" : "link", { name: "Cancel", exact: true }).press("Enter");
    await owner.waitForURL(onList);

    await checkSavedWebhook(owner);

    step = "change the stored webhook destination";
    const url = await openWebhook(owner);
    const stale = pinned ? null : await owner.context().newPage();
    if (stale) {
      await stale.goto(origin + editor(state.webhook));
      await stale.getByLabel("Webhook URL", { exact: true }).fill("https://webhook.invalid/stale");
    }
    if (!pinned) {
      assert.equal(await email(owner).count(), 0);
      await owner.getByText(/replaces the recipient and clears its custom tags/).waitFor();
      await url.fill("");
      await save(owner).press("Enter");
      await owner.getByText("Enter a webhook URL for this recipient.", { exact: true }).waitFor();
      await url.fill("ftp://webhook.invalid/invalid");
      await save(owner).press("Enter");
      await owner.getByText(/Enter an HTTP or HTTPS webhook URL/).waitFor();
      await url.fill("http://127.0.0.1/fixture");
      await save(owner).press("Enter");
      await owner.getByText("Enter a public webhook URL.", { exact: true }).waitFor();
      await checkSavedWebhook(owner);
    }
    await url.fill("https://webhook.invalid/" + phase);
    if (pinned) {
      await dialog.getByRole("button", { name: /Save Changes/i }).press("Enter");
      await dialog.waitFor({ state: "hidden" });
    }
    await save(owner).press("Enter");
    await owner.waitForURL(onList);
    await owner.getByText(state.webhook.name, { exact: true }).waitFor();

    if (stale) {
      step = "reject a stale editor after the recipient changed";
      const response = stale.waitForResponse(r => r.request().method() === "POST" && r.url() === origin + editor(state.webhook));
      await save(stale).press("Enter");
      assert.equal((await response).status(), 409);
      await stale.close();
      console.log("A stale editor could not overwrite the newly saved recipient.");
    }

    step = "check project member cannot edit";
    const member = await login("member");
    await member.goto(origin + alerts);
    await member.getByText(savedName, { exact: true }).waitFor();
    assert.equal(await ruleLink(member, savedName).count(), 0);
    if (!pinned) {
      assert.equal(await member.getByRole("link", { name: "Edit webhook" }).count(), 0);
      assert.equal(await member.getByRole("link", { name: "Edit recipients" }).count(), 0);
      assert.equal((await member.goto(origin + editor(state.group))).status(), 403);
      assert.equal((await member.goto(origin + editor(state.webhook))).status(), 403);
      const outsider = await login("outsider");
      assert.equal((await outsider.goto(origin + editor(state.webhook))).status(), 404);
      const denied = await member.goto(origin + editor(state.primary));
      assert.equal(denied.status(), 403);
    }
    console.log(`${phase} Chromium verified editor prefill, cancellation, save, retained environment and member access.`);
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  const location = error.stack?.split("\n").find(line => line.includes("project-alert-edit-browser.mjs:"));
  if (location) console.error(location.trim());
  process.exitCode = 1;
} finally {
  await browser.close();
}

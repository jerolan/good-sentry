import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const [phase, origin, statePath] = process.argv.slice(2);
const state = JSON.parse(await readFile(statePath, "utf8"));
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const pinned = phase === "reference" || phase === "return";
const project = pinned ? `/${state.org.slug}/settings/projects/${state.project.slug}` : `/projects/${state.project.id}`;
const alerts = pinned ? project + "?tab=alerts" : project + "/alerts";
const create = pinned ? alerts + "&alert=new" : alerts + "/new";
const validURL = "https://webhook.invalid/incoming";
assert.equal(new URL(origin).hostname, "127.0.0.1");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--disable-background-networking", "--no-sandbox"],
});
let step = "browser launch";
try {
  async function signIn(role) {
    const page = await browser.newPage();
    page.setDefaultTimeout(10000);
    await page.goto(origin + "/login");
    await page.locator(pinned ? "input[type=email]" : "input[name=identity]").fill(state[role].email);
    await page.locator("input[type=password]").fill(state[role].password);
    await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
    await page.waitForURL(url => url.pathname !== "/login");
    return page;
  }

  async function newRule(owner) {
    await owner.getByRole("link", { name: /New alert/ }).press("Enter");
    await owner.waitForURL(origin + create);
    await owner.getByRole("heading", { name: "New alert", exact: true }).waitFor();
  }

  async function webhookDialog(owner) {
    await owner.getByRole("button", { name: "Add recipient", exact: true }).click();
    const dialog = owner.getByRole("dialog");
    await dialog.getByRole("combobox", { name: "Recipient Type", exact: true }).click();
    await owner.getByRole("option", { name: /General .* Webhook/ }).click();
    return dialog;
  }

  step = "find the retained email rule as owner";
  const owner = await signIn("owner");
  await owner.goto(origin + alerts);
  await owner.getByText(state.email.name, { exact: true }).waitFor();
  if (phase === "return") {
    await owner.getByText(state.reference.name, { exact: true }).waitFor();
    await owner.getByText(state.candidate.name, { exact: true }).waitFor();
    await owner.getByRole("link", { name: state.candidate.name, exact: true }).press("Enter");
    await owner.waitForURL(origin + alerts + "&alert=" + state.candidate.id);
    await owner.getByRole("button", { name: /^Actions for / }).waitFor();
    await owner.goto(origin + alerts);
    const group = state.candidateGroup;
    await owner.getByRole("link", {name: group.name, exact: true}).press("Enter");
    await owner.waitForURL(origin + alerts + "&alert=" + group.id);
    await owner.getByRole("button", {name: /^Actions for /}).nth(1).waitFor();
    console.log("Returning Chromium reopened the rule with email and both webhooks.");
    console.log("Returning Chromium reopened both persisted browser rules and the candidate's saved webhook.");
  } else {
    step = "open the new-alert form";
    await newRule(owner);
    if (phase === "baseline") {
      assert.equal(await owner.getByLabel("Webhook URL", { exact: true }).count(), 0);
      assert.equal(await owner.getByRole("button", { name: "Add recipient", exact: true }).count(), 0);
      console.log("Exact main shows only the email recipient option in the new-alert form.");
    } else {
      step = "cancel a partially configured webhook rule";
      const name = pinned ? owner.locator("[data-cy=alert-name]") : owner.getByLabel("Name", { exact: true });
      await name.fill("Cancelled browser webhook");
      if (pinned) {
        const dialog = await webhookDialog(owner);
        await dialog.getByLabel("Webhook URL", { exact: true }).fill(validURL);
        await dialog.getByRole("button", { name: "Cancel", exact: true }).press("Enter");
        await dialog.waitFor({ state: "hidden" });
      } else {
        await owner.getByLabel("Email project team members", { exact: true }).uncheck();
        await owner.getByLabel("Webhook URL", { exact: true }).fill(validURL);
      }
      await owner.getByRole(pinned ? "button" : "link", { name: "Cancel", exact: true }).press("Enter");
      await owner.waitForURL(origin + alerts);
      assert.equal(await owner.getByText("Cancelled browser webhook", { exact: true }).count(), 0);
      step = "validate and save a single generic webhook";
      await newRule(owner);
      await name.fill(phase + " browser webhook rule");
      await owner.getByLabel("Number of events", { exact: true }).fill("2");
      await owner.getByLabel("Number of minutes", { exact: true }).fill("10");
      if (pinned) {
        await owner.getByRole("button", { name: "Remove", exact: true }).click();
        const dialog = await webhookDialog(owner);
        const webhook = dialog.getByLabel("Webhook URL", { exact: true });
        step = "reference dialog marks a missing scheme invalid";
        await webhook.fill("webhook.invalid/incoming");
        assert.equal(await webhook.evaluate(input => input.validity.typeMismatch), true);
        await dialog.getByRole("button", { name: /Add Recipient/i }).press("Enter");
        assert.equal(await dialog.isVisible(), true);
        step = "reference dialog accepts the saved HTTPS recipient";
        await webhook.fill(validURL);
        await dialog.getByRole("button", { name: /Add Recipient/i }).press("Enter");
        await dialog.waitFor({ state: "hidden" });
      } else {
        await owner.getByLabel("Email project team members", { exact: true }).uncheck();
        const webhook = owner.getByLabel("Webhook URL", { exact: true });
        step = "candidate validates the URL client and server side";
        await webhook.fill("webhook.invalid/incoming");
        assert.equal(await webhook.evaluate(input => input.validity.typeMismatch), true);
        await webhook.fill("ftp://webhook.invalid/incoming");
        await owner.getByRole("button", { name: "Create alert", exact: true }).press("Enter");
        await owner.getByText(/Enter an HTTP or HTTPS webhook URL/).waitFor();
        assert.equal(await webhook.inputValue(), "ftp://webhook.invalid/incoming");
        await webhook.fill(validURL);
      }
      step = "persist the alert and return to the list";
      await owner.getByRole("button", { name: "Create alert", exact: true }).press("Enter");
      await owner.waitForURL(origin + alerts);
      await owner.getByText(phase + " browser webhook rule", { exact: true }).waitFor();
      if (!pinned) {
        step = "open the newly saved webhook from the Alerts list";
        await owner.getByRole("link", { name: phase + " browser webhook rule", exact: true }).press("Enter");
        await owner.waitForURL(url => url.pathname.startsWith(alerts + "/") && url.pathname.endsWith("/webhook"));
        await owner.getByRole("heading", { name: "Test webhook", exact: true }).waitFor();
        await owner.getByRole("button", { name: "Send test", exact: true }).waitFor();
      }

      step = "create a rule with email and two webhooks";
      await owner.goto(origin + alerts);
      await newRule(owner);
      const groupName = phase + " browser group";
      await name.fill(groupName);
      const other = "https://second.invalid/notify";
      if (pinned) {
        for (const url of [validURL, other]) {
          const dialog = await webhookDialog(owner);
          await dialog.getByLabel("Webhook URL", {exact: true}).fill(url);
          await dialog.getByRole("button", {name: /Add Recipient/i}).press("Enter");
          await dialog.waitFor({state: "hidden"});
        }
      } else {
        const email = owner.getByLabel("Email project team members", {exact: true});
        assert.equal(await email.isChecked(), true);
        const primary = owner.getByLabel("Webhook URL", {exact: true});
        await primary.fill(validURL);
        const more = owner.getByLabel("Additional webhook URLs", {exact: true});
        for (const [value, message] of [
          ["ftp://second.invalid/notify", /Enter an HTTP or HTTPS webhook URL/],
          ["https://WEBHOOK.INVALID:443/incoming", /Enter each webhook URL only once/],
          ["http://127.0.0.1/test", /Enter a public webhook URL/],
        ]) {
          await more.fill(value);
          await owner.getByRole("button", {name: "Create alert", exact: true}).press("Enter");
          await owner.getByText(message).waitFor();
          assert.equal(await primary.inputValue(), validURL);
          assert.equal(await more.inputValue(), value);
          assert.equal(await email.isChecked(), true);
        }
        await more.fill(other);
      }
      await owner.getByRole("button", {name: "Create alert", exact: true}).press("Enter");
      await owner.waitForURL(origin + alerts);
      await owner.getByText(groupName, {exact: true}).waitFor();
      console.log(`${phase} Chromium saved email and two webhooks in one rule.`);

      step = "check the member cannot create a rule";
      const member = await signIn("member");
      await member.goto(origin + alerts);
      await member.getByText(phase + " browser webhook rule", { exact: true }).waitFor();
      assert.equal(await member.getByRole("link", { name: /New alert/ }).count(), 0);
      if (!pinned) assert.equal((await member.goto(origin + create)).status(), 403);
      console.log(`${phase} Chromium verified cancellation, URL validation, one saved webhook and owner-only creation.`);
    }
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  const location = error.stack?.split("\n").find(line => line.includes("project-alert-webhook-create-browser.mjs:"));
  if (location) console.error(location.trim());
  process.exitCode = 1;
} finally {
  await browser.close();
}

import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";

const [phase, origin, statePath] = process.argv.slice(2);
const state = JSON.parse(await readFile(statePath, "utf8"));
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const pinned = phase === "reference" || phase === "return";
const name = state.rule.name;
const recipient = state.rule.alertRecipients[0];
const targetProject = pinned ? `/${state.org.slug}/settings/projects/${state.project.slug}` : `/projects/${state.project.id}`;
const alerts = pinned ? targetProject + "?tab=alerts" : targetProject + "/alerts";
const candidateWebhook = `${alerts}/${state.rule.id}/webhook`;
const testPaths = new Set([state.org.id, state.org.slug].map(org =>
  `/api/0/projects/${org}/${state.project.slug}/alerts/${state.rule.id}/test/`));
assert.equal(new URL(origin).hostname, "127.0.0.1");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--disable-background-networking", "--no-sandbox"],
});
let step = "browser startup";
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

  step = "member sees the saved rule without an action";
  const member = await signIn("member");
  await member.goto(origin + alerts);
  await member.getByText(name, { exact: true }).waitFor();
  assert.equal(await member.getByRole("link", { name, exact: true }).count(), 0);
  if (!pinned && phase !== "baseline") {
    assert.equal((await member.goto(origin + candidateWebhook)).status(), 403);
  }
  await member.close();
  if (phase === "candidate") {
    step = "reject a non-member on the original project";
    const outsider = await signIn("outsider");
    assert.equal((await outsider.goto(origin + candidateWebhook)).status(), 404);
    await outsider.close();
  }

  step = "owner opens the saved rule";
  const owner = await signIn("owner");
  const isTest = request => request.method() === "POST" && testPaths.has(new URL(request.url()).pathname);
  let tests = 0;
  owner.on("request", request => { if (isTest(request)) tests++; });
  await owner.goto(origin + alerts);
  await owner.getByText(name, { exact: true }).waitFor();
  await owner.getByText(state.email.name, { exact: true }).waitFor();
  const ruleLink = owner.getByRole("link", { name, exact: true });
  if (phase === "baseline") {
    assert.equal(await ruleLink.count(), 0);
    assert.equal((await owner.goto(`${origin}${alerts}/${state.rule.id}/edit`)).status(), 422);
    assert.equal(tests, 0);
    console.log("Exact main listed the saved webhook and refused its email-only editor; no browser test action exists.");
  } else {
    await ruleLink.press("Enter");
    await owner.waitForURL(origin + (pinned ? `${alerts}&alert=${state.rule.id}` : candidateWebhook));
    const send = pinned ? owner.getByRole("menuitem", { name: "Send test", exact: true }) :
      owner.getByRole("button", { name: "Send test", exact: true });
    if (pinned) {
      const actions = owner.getByRole("button", { name: /^Actions for / });
      await actions.press("Enter");
      await send.waitFor();
      await owner.keyboard.press("Escape");
      await send.waitFor({ state: "hidden" });
      assert.equal(tests, 0);
      if (phase === "return") {
        console.log("Returning reference opened the unchanged saved webhook and still offered Send test.");
      } else {
        await actions.press("Enter");
      }
    }
    if (!pinned) {
      await owner.getByRole("heading", { name: "Test webhook", exact: true }).waitFor();
      const document = await owner.request.get(origin + candidateWebhook);
      const script = await owner.request.get(origin + "/project-alert-webhook.js");
      const digest = "sha256-" + createHash("sha256").update(await script.body()).digest("base64");
      assert.equal(document.status(), 200);
      assert.equal(script.status(), 200);
      assert.equal(await owner.locator('script[src="/project-alert-webhook.js"]').getAttribute("integrity"), digest);
      const policy = document.headers()["content-security-policy"];
      assert.ok(policy.includes("default-src 'none'"));
      assert.ok(policy.includes("script-src '" + digest + "'"));
      assert.ok(policy.includes("connect-src 'self'"));
      await owner.getByRole("link", { name: "Alerts", exact: true }).press("Enter");
      await owner.waitForURL(origin + alerts);
      assert.equal(tests, 0);
      await ruleLink.press("Enter");
      await owner.waitForURL(origin + candidateWebhook);
    }
    if (phase !== "return") {
      step = "send one test to the exact saved recipient";
      const waiting = owner.waitForResponse(response => isTest(response.request()));
      await send.press("Enter");
      const response = await waiting;
      assert.equal(new URL(response.url()).searchParams.get("recipient_id"), String(recipient.id));
      assert.equal(response.status(), 200);
      const result = await response.json();
      assert.equal(result.length, 1);
      assert.equal(result[0].recipientType, "webhook");
      const sent = pinned || phase === "receiver";
      if (pinned) {
        await owner.getByText("Test notification sent successfully", { exact: true }).waitFor();
      } else {
        const expected = sent ? "Test notification sent successfully." : "Test failed.";
        await owner.waitForFunction(text => document.querySelector('[role="status"]').textContent.startsWith(text), expected);
      }
      assert.equal(result[0].status, sent ? "sent" : "error");
      assert.equal(tests, 1);
      console.log(`${phase} Chromium posted one test to the saved webhook recipient and showed its result.`);
    }
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  process.exitCode = 1;
} finally {
  await browser.close();
}

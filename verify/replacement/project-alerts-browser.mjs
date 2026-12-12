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

  const referenceProject = (org, project) => `/${org.slug}/settings/projects/${project.slug}`;
  const candidateProject = project => `/projects/${project.id}`;

  async function openAlerts(page, org, project) {
    const detail = pinned ? referenceProject(org, project) : candidateProject(project);
    await page.goto(origin + detail);
    const alerts = pinned ? page.getByRole("tab", { name: /^Alerts/ }) : page.getByRole("link", { name: "Alerts", exact: true });
    await alerts.press("Enter");
    await page.waitForURL(url => pinned ? url.pathname === detail && url.searchParams.get("tab") === "alerts" :
      url.pathname === detail + "/alerts");
  }

  step = "load member project";
  const member = await login("member");
  if (phase === "baseline") {
    await member.goto(origin + candidateProject(state.project));
    await member.getByRole("heading", { name: state.project.name, exact: true }).waitFor();
    assert.equal(await member.getByRole("link", { name: "Alerts", exact: true }).count(), 0);
    const direct = await member.goto(origin + candidateProject(state.project) + "/alerts");
    assert.equal(direct.status(), 404);
    console.log("Exact baseline has no browser list for project alert rules.");
  } else {
    for (const role of ["member", "owner"]) {
      step = "read project alerts as " + role;
      const page = role === "member" ? member : await login(role);
      await openAlerts(page, state.org, state.project);
      await page.getByText("Release events", { exact: true }).waitFor();
      await page.getByText("Availability watch", { exact: true }).waitFor();
      assert.equal(await page.getByText("Independent alert", { exact: true }).count(), 0);
      if (pinned) {
        await page.getByText(/3 events.*10 minutes.*production/i).waitFor();
        await page.getByText(/an uptime monitor goes down/i).waitFor();
        await page.getByRole("img", { name: /Email the members.*triage/i }).waitFor();
        assert.equal(await page.getByRole("link", { name: /New alert/ }).count(), role === "owner" ? 1 : 0);
      } else {
        await page.getByRole("heading", { name: "Alerts", exact: true }).waitFor();
        const release = page.getByRole("row", { name: /Release events/ });
        const availability = page.getByRole("row", { name: /Availability watch/ });
        assert.match(await release.innerText(), /3 events.*10 minutes/s);
        assert.match(await release.innerText(), /production/);
        assert.match(await release.innerText(), /Email.*triage/);
        assert.match(await availability.innerText(), /uptime monitor/i);
      }
      await page.reload();
      await page.getByText("Release events", { exact: true }).waitFor();
    }

    step = "read empty alert list";
    await openAlerts(member, state.org, state.empty);
    await member.getByText("No alerts", { exact: true }).waitFor();
    assert.equal(await member.getByText("Release events", { exact: true }).count(), 0);
    step = "check first 100 rules by creation order";
    await openAlerts(member, state.org, state.large);
    await member.getByText("Additional rule 201", { exact: true }).waitFor();
    const limited = pinned ? member.locator("gt-alert-list gt-list-row") :
      member.getByRole("row").filter({ hasText: /Additional rule/ });
    const count = await limited.count();
    const labels = await limited.allTextContents();
    console.log(JSON.stringify({ phase, count, first: labels[0]?.match(/Additional rule \d{3}/)?.[0],
      last: labels.at(-1)?.match(/Additional rule \d{3}/)?.[0] }));
    assert.equal(count, 100);
    assert.match(await limited.first().innerText(), /Additional rule 201/);
    assert.match(await limited.last().innerText(), /Additional rule 102/);
    assert.equal(await member.getByText("Additional rule 101", { exact: true }).count(), 0);
    step = "open the same project slug as an outsider";
    const outsider = await login("outsider");
    await openAlerts(outsider, state.other, state.foreign);
    await outsider.getByText("Independent alert", { exact: true }).waitFor();
    assert.equal(await outsider.getByText("Release events", { exact: true }).count(), 0);
    if (!pinned) {
      const denied = await outsider.goto(origin + candidateProject(state.project) + "/alerts");
      assert.equal(denied.status(), 404);
    }
    console.log(`${phase} Chromium opened the Alerts view by keyboard and verified owner and member rules, isolation and an empty project.`);
  }
} catch (error) {
  console.error(step + " failed with " + error.name);
  process.exitCode = 1;
} finally {
  await browser.close();
}

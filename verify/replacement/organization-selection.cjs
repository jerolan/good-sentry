const {chromium} = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
const assert = require('node:assert/strict');
const base = process.env.PUBLIC_URL;
assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(base));
const phase = process.argv[2];
const api = base + '/_allauth/browser/v1/auth/';
const orgs = base + '/api/0/organizations/';


async function post(page, url, data) {
  const csrf = (await page.context().cookies(base)).find(c => c.name === 'csrftoken');
  const headers = {Origin: base, Referer: base + '/login', 'X-CSRFToken': csrf.value};
  const reply = await page.request.post(url, {headers, data, maxRedirects: 0});
  return reply;
}

async function run(browser) {
  const page = await browser.newPage();
  page.setDefaultTimeout(12000);
  await page.request.get(api + 'session');
  const result = await post(page, api + (phase === 'reference' ? 'signup' : 'login'),
    {email: 'owner@example.com', password: process.env.FIXTURE_PASSWORD});
  console.log(phase, 'sign in', result.status());
  assert.equal(result.status(), 200);
  if (phase === 'reference') {
    for (const name of ['North Lab', 'South Lab']) {
      assert.equal((await post(page, orgs, {name})).status(), 201);
      const slug = name === 'North Lab' ? 'north-lab' : 'south-lab';
      assert.equal((await post(page, orgs + slug + '/teams/', {slug: 'web'})).status(), 201);
      const project = await post(page, base + '/api/0/teams/' + slug + '/web/projects/', {
        name: name === 'North Lab' ? 'Polar' : 'Solar', platform: 'go',
      });
      console.log('create', project.status());
      assert.equal(project.status(), 201);
    }
  }
  await page.goto(base + '/');
  await page.waitForLoadState('networkidle');
  await page.goto(base + '/');
  await page.waitForLoadState('networkidle');
  const selector = page.getByRole('combobox', {name: 'Organization', exact: true});
  const logs = slug => page.getByRole("link", {name: /Logs/}).and(page.locator('a[href*="/' + slug + '/logs"]'));
  console.log(phase, 'organization selectors', await selector.count());
  await selector.waitFor();
  async function switchSouth() {
    if (phase === 'candidate') {
      assert.deepEqual(await selector.locator('option').allTextContents(), ['North Lab', 'South Lab']);
      await selector.selectOption({label: 'South Lab'});
    } else {
      await selector.click();
      await page.getByRole('option', {name: 'South Lab', exact: true}).click();
    }
  }
  await logs('north-lab').waitFor();
  await switchSouth();
  await logs('south-lab').waitFor();
  assert.equal(page.url(), base + '/');
  await page.reload();
  await logs('north-lab').waitFor();
  await logs('north-lab').click();
  await page.waitForURL(url => url.pathname === "/north-lab/logs");
  await page.waitForLoadState('networkidle');
  await switchSouth();
  await page.waitForURL(url => url.pathname === "/south-lab/logs");
  await page.reload();
  await selector.waitFor();
  if (phase === 'candidate') {
    assert.equal(await selector.inputValue(), 'south-lab');
    await page.locator('[data-endpoint="/api/0/organizations/south-lab/logs/"]').waitFor();
    await page.goto(base + '/?organization=south-lab');
    await selector.selectOption('north-lab');
    await page.waitForURL(base + '/?organization=north-lab');
    assert.equal((await page.request.get(base + '/outside/logs')).status(), 404);
  } else {
    await selector.filter({hasText: "South Lab"}).waitFor();
    assert.equal((await selector.innerText()).trim(), 'South Lab');
  }
  const sections = [
    ['settings', 'form[action="/south-lab/settings"]'],
    ['settings/teams', 'a[href="/south-lab/settings/teams/new"]'],
    ['settings/members', 'a[href="/south-lab/settings/members/new"]'],
    ['performance/transaction-groups', 'main[data-org="south-lab"] #catalog[href="/south-lab/performance/transaction-groups"]'],
  ];
  for (const [route, target] of sections) {
    await page.goto(base + '/north-lab/' + route);
    await page.waitForLoadState('networkidle');
    console.log(phase, route, 'selectors', await selector.count());
    await switchSouth();
    await page.waitForURL(url => url.pathname === '/south-lab/' + route);
    await page.reload();
    await selector.waitFor();
    if (phase === 'candidate') {
      assert.equal(await selector.inputValue(), 'south-lab');
      await page.locator(target).waitFor();
      assert.equal(await page.locator('form[action^="/north-lab/"]').count(), 0);
    } else {
      await selector.filter({hasText: 'South Lab'}).waitFor();
    }
    console.log(phase, route, 'verified');
  }
  for (const section of ['projects', 'settings/projects']) {
    await page.goto(base + '/');
    await page.waitForLoadState('networkidle');
    const link = page.locator('a[href$="/north-lab/' + section + '"]');
    console.log(phase, section, 'links', await link.count());
    if (phase !== "candidate" && section === "settings/projects" && !await link.first().isVisible()) {
      await page.getByText("Organization", {exact: true}).first().click();
      await page.locator("button:visible").filter({hasText: "Projects"}).click();
    } else {
      await link.first().click();
    }
    await page.waitForURL(url => url.pathname === '/north-lab/' + section);
    await page.getByText('Polar', {exact: true}).first().waitFor();
    assert.equal(await page.getByText('Solar', {exact: true}).count(), 0);
    await switchSouth();
    await page.waitForURL(url => url.pathname === '/south-lab/' + section);
    await page.reload();
    await page.getByText('Solar', {exact: true}).first().waitFor();
    assert.equal(await page.getByText('Polar', {exact: true}).count(), 0);
    const text = await page.locator('body').innerText();
    assert(text.includes('No events yet') && text.includes('Go'));
    if (section === 'settings/projects') assert(text.includes('#web') && text.includes('Created'));
    await page.locator('a[href$="/south-lab/settings/projects/solar"]').first().click();
    await page.waitForURL(url => url.pathname.startsWith('/south-lab/settings/projects/solar'));
    await page.waitForFunction(() => Array.from(document.querySelectorAll('input')).some(input => input.value === 'Solar'));
    console.log(phase, section, 'project scope verified');
  }
  if (phase === 'candidate') {
    for (const path of ['/north-lab/settings/projects/solar', '/outside/projects', '/outside/settings/projects']) {
      assert.equal((await page.request.get(base + path)).status(), 404);
    }
  }
  console.log(phase, 'selection verified');
}
(async () => {
  const browser = await chromium.launch({executablePath: process.env.GOODSENTRY_TEST_CHROMIUM});
  try { await run(browser); } finally { await browser.close(); }
})().catch(error => {
  console.error(error.name, error.stack.split('\n').filter(line => line.includes('selection.cjs')).slice(0,2));
  process.exitCode = 1;
});

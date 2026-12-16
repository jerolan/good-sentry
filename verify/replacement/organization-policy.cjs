const {chromium} = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
const assert = require('node:assert/strict');
const base = process.env.PUBLIC_URL;
assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(base));
const phase = process.argv[2];
const api = base + '/_allauth/browser/v1/auth/';
const enabled = phase === 'open' || phase === 'return';
const orgs = base + '/api/0/organizations/';

async function settings(page, stage) {
  const response = await page.request.get(base + '/api/settings/');
  assert.equal(response.status(), 200);
  const data = await response.json();
  assert.equal(data.enableOrganizationCreation, enabled);
  console.log(phase, stage, 'policy', data.enableOrganizationCreation);
}

async function post(page, url, data) {
  const csrf = (await page.context().cookies(base)).find(c => c.name === 'csrftoken');
  const headers = {Origin: base, Referer: base + '/login', 'X-CSRFToken': csrf.value};
  const reply = await page.request.post(url, {headers, data, maxRedirects: 0});
  return reply;
}

async function run(browser) {
  const page = await browser.newPage();
  page.setDefaultTimeout(12000);
  await settings(page, 'anonymous');
  await page.request.get(api + 'session');
  const result = await post(page, api + (phase === 'reference' ? 'signup' : 'login'),
    {email: 'owner@example.com', password: process.env.FIXTURE_PASSWORD});
  console.log(phase, 'sign in', result.status());
  assert.equal(result.status(), 200);
  await settings(page, 'owner');
  if (phase === 'reference') {
    assert.equal((await post(page, orgs, {name: 'North Lab'})).status(), 201);
    await settings(page, 'after first');
  }
  const names = async () => {
    const response = await page.request.get(orgs);
    assert.equal(response.status(), 200);
    return (await response.json()).map(row => row.name).sort();
  };
  assert.deepEqual(await names(), phase === 'return' ? ['North Lab', 'South Lab'] : ['North Lab']);
  if (phase === 'closed' || phase === 'open') {
    await page.goto(base + '/');
    await page.getByRole('link', {name: 'North Lab', exact: true}).waitFor();
    const link = page.getByRole('link', {name: 'New organization', exact: true});
    assert.equal(await link.count(), enabled ? 1 : 0);
    if (enabled) await link.click();
    else await page.goto(base + '/organizations/new');
  } else {
    await page.goto(base + '/');
    await page.waitForLoadState('networkidle');
    await page.goto(base + '/organizations/new');
    await page.waitForLoadState('networkidle');
  }
  console.log(phase, 'form path', new URL(page.url()).pathname);
  assert.equal(new URL(page.url()).pathname, '/organizations/new');
  const input = page.locator('input[name=name],input[formcontrolname=name]');
  if (!enabled) {
    assert.equal(await input.count(), 0);
    if (phase === 'closed') await page.getByText(/Organization creation is closed/).waitFor();
    assert.equal((await post(page, orgs, {name: 'Denied Lab'})).status(), 403);
    assert.deepEqual(await names(), ['North Lab']);
  } else {
    await input.waitFor();
    if (phase === 'open') {
      await input.fill('South Lab');
      await input.press('Enter');
      await page.getByRole('heading', {name: 'South Lab', exact: true}).waitFor();
      assert.deepEqual(await names(), ['North Lab', 'South Lab']);
    }
    const members = await page.request.get(orgs + 'south-lab/members/');
    assert.equal(members.status(), 200);
    const rows = await members.json();
    assert.equal(rows.length, 1);
    assert.equal(rows[0].email, 'owner@example.com');
    assert.equal(rows[0].role, 'owner');
  }
  console.log(phase, 'policy verified', enabled, (await names()).length);
}
(async () => {
  const browser = await chromium.launch({executablePath: process.env.GOODSENTRY_TEST_CHROMIUM});
  try { await run(browser); } finally { await browser.close(); }
})().catch(error => {
  console.error(error.name, error.stack.split('\n').filter(line => line.includes('organization-policy.cjs')).slice(0,2));
  process.exitCode = 1;
});

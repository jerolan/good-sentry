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

async function projectActivity(page) {
  const {execFileSync} = require('node:child_process');
  const {readFileSync, writeFileSync} = require('node:fs');
  const {createHash} = require('node:crypto');
  const root = base + '/api/0/projects/north-lab/polar/';
  const keys = await page.request.get(root + 'keys/');
  assert.equal(keys.status(), 200);
  const dsn = (await keys.json())[0].dsn.public;
  const digest = createHash('sha256').update(dsn).digest('hex');
  const file = process.env.PROJECT_ACTIVITY;
  const state = phase === 'reference' ? {digest, events: []} : JSON.parse(readFileSync(file));
  assert.equal(digest, state.digest);

  function send(variant) {
    const env = {SENTRY_DSN: dsn, GOODSENTRY_FIXTURE_VERIFY_RECEIPT: '1', GOODSENTRY_FIXTURE_VARIANT: variant};
    const id = execFileSync(process.env.PROJECT_FIXTURE, [], {env}).toString().trim();
    assert.match(id, /^[0-9a-f]{32}$/);
    state.events.push(id);
    writeFileSync(file, JSON.stringify(state));
  }
  async function inspect(id, alternate) {
    for (let retry = 0; retry < 30; retry++) {
      const response = await page.request.get(root + 'events/' + id + '/');
      if (response.status() === 404) {
        await page.waitForTimeout(400);
        continue;
      }
      assert.equal(response.status(), 200);
      const data = await response.json();
      assert.equal(data.eventID, id);
      const message = 'goodsentry reference: ' + (alternate ? 'distinct ' : '') + 'synthetic backend exception';
      assert(JSON.stringify(data).includes(message) && JSON.stringify(data).includes('captureSyntheticException'));
      assert(data.groupID);
      console.log(phase, 'Polar event', id, 'group', data.groupID);
      return String(data.groupID);
    }
    throw new Error('Event not visible in project');
  }
  async function checkCount(count, expectedGroup) {
    await page.goto(base + '/north-lab/projects');
    await page.getByText(count + ' unresolved', {exact: true}).first().waitFor();
    await page.getByText(/last event .*ago/i).first().waitFor();
    if (phase === 'candidate') {
      await page.getByRole('link', {name: count + ' unresolved', exact: true}).click();
      assert.equal(await page.locator('#issue-status-filter').inputValue(), 'unresolved');
      const issues = page.locator('a.table-link[href*="/issues/"]');
      assert.equal(await issues.count(), count);
      if (count) assert((await issues.first().getAttribute('href')).endsWith('/issues/' + expectedGroup));
      else await page.getByText('No issues match these filters', {exact: true}).waitFor();
      console.log(phase, 'filtered catalog', count);
    }
    console.log(phase, 'Polar unresolved', count);
  }
  const platforms = {python:'Python', javascript:'JavaScript', 'javascript-react':'React', node:'Node.js', csharp:'C#', java:'Java'};
  if (phase === 'reference') {
    for (const platform of Object.keys(platforms)) {
      const project = await post(page, base + '/api/0/teams/north-lab/web/projects/', {name:'Test ' + platform, platform});
      assert.equal(project.status(), 201);
    }
    send('');
    send('');
  }
  const group = await inspect(state.events[0], false);
  assert.equal(await inspect(state.events[1], false), group);
  if (phase !== 'return') await checkCount(1, group);
  if (phase === 'candidate') {
    const csrf = (await page.context().cookies(base)).find(c => c.name === 'csrftoken');
    const headers = {Origin: base, Referer: base + '/', 'X-CSRFToken': csrf.value};
    const response = await page.request.put(base + '/api/0/issues/' + group + '/', {headers, data:{status:'resolved'}});
    assert.equal(response.status(), 200);
    await checkCount(0);
    await checkVolume();
    send('alternate');
    const env = {SENTRY_DSN: dsn, GOODSENTRY_FIXTURE_VERIFY_RECEIPT: '1', GOODSENTRY_FIXTURE_VARIANT: 'alternate',
      GOODSENTRY_FIXTURE_EVENT_ID: state.events[2]};
    assert.equal(execFileSync(process.env.PROJECT_FIXTURE, [], {env}).toString().trim(), state.events[2]);
  }
  if (phase !== 'reference') {
    const nextGroup = await inspect(state.events[2], true);
    assert.notEqual(nextGroup, group);
    await checkCount(1, nextGroup);
  }
  for (const section of ['projects', 'settings/projects']) {
    await page.goto(base + '/north-lab/' + section);
    await page.getByText('Polar', {exact:true}).first().waitFor();
    const text = await page.locator('body').innerText();
    for (const label of Object.values(platforms)) assert(text.includes(label));
    assert.equal(text.split('No events yet').length - 1, Object.keys(platforms).length);
    assert(!text.includes('Solar'));
  }
  await page.goto(base + '/south-lab/projects');
  await page.getByText('No events yet', {exact:true}).or(page.getByText(/^No events yet · Go$/)).first().waitFor();
  assert(!(await page.locator('body').innerText()).includes('unresolved'));
  await checkVolume();
  async function checkVolume() {
    const projectID = new URL(dsn).pathname.split('/').pop();
    const end = new Date();
    const start = new Date(end.getTime() - 3 * 3600 * 1000);
    start.setUTCMinutes(0, 0, 0);
    const query = new URLSearchParams({category:'error', interval:'1h', field:'sum(quantity)',
      project:projectID, start:start.toISOString(), end:end.toISOString()});
    const endpoint = orgs + 'north-lab/stats_v2/?';
    const stats = await page.request.get(endpoint + query);
    console.log(phase, 'hourly status', stats.status());
    assert.equal(stats.status(), 200);
    const body = await stats.json();
    const series = body.groups[0].series['sum(quantity)'];
    assert.equal(series.length, body.intervals.length);
    assert.equal(series.length, 5);
    assert.equal(series[0], null);
    assert.equal(series.at(-1), null);
    assert.deepEqual(body.intervals.map(Date.parse), series.map((_, i) => start.getTime() + i * 3600000));
    const total = series.reduce((sum, n) => sum + n, 0);
    console.log(phase, 'hourly events', total, 'expected', state.events.length);
    assert.equal(total, state.events.length);
    const alternate = new URLSearchParams(query);
    alternate.delete('interval');
    alternate.set('field', 'sum(times_seen)');
    const other = await (await page.request.get(endpoint + alternate)).json();
    assert.deepEqual(other.groups[0].series['sum(times_seen)'], series);
    for (const [interval, length] of [['1m', 241], ['1d', 1]]) {
      alternate.set('interval', interval);
      const result = await page.request.get(endpoint + alternate);
      assert.equal(result.status(), 200);
      const doc = await result.json();
      assert.equal(doc.intervals.length, length);
      assert.equal(doc.groups[0].series['sum(times_seen)'].length, length);
    }
    alternate.set('category', 'transaction');
    alternate.set('interval', '1h');
    const transactions = await page.request.get(endpoint + alternate);
    assert.equal(transactions.status(), 200);
    assert.deepEqual((await transactions.json()).groups[0].series['sum(times_seen)'], Array(5).fill(null));
    console.log(phase, 'alternate intervals and empty transaction series verified');
    query.append('project', projectID);
    assert.deepEqual(await (await page.request.get(endpoint + query)).json(), body);
    assert.equal((await page.request.get(orgs + 'south-lab/stats_v2/?' + query)).status(), 404);
    query.set('interval', '10m');
    assert.equal((await page.request.get(endpoint + query)).status(), 422);
    if (phase === 'candidate') {
      await page.goto(base + '/north-lab/projects');
      const chart = page.getByRole('img', {name: 'Daily errors for Polar, last 14 days UTC'});
      await chart.waitFor();
      assert.equal(await chart.locator('rect').count(), 14);
      const heights = await chart.locator('rect').evaluateAll(bars => bars.map(b => Number(b.getAttribute('height'))));
      assert.equal(Math.max(...heights), 34);
      await page.getByText(total + ' errors in 14 days', {exact:true}).click();
      const cells = page.locator('.project-activity table tbody tr td:last-child');
      await cells.first().waitFor();
      assert.equal((await cells.allTextContents()).reduce((sum, n) => sum + Number(n), 0), total);
      console.log(phase, 'hourly chart', total);
    }
  }
  console.log(phase, 'activity verified');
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
  await projectActivity(page);
}
(async () => {
  const browser = await chromium.launch({executablePath: process.env.GOODSENTRY_TEST_CHROMIUM});
  try { await run(browser); } finally { await browser.close(); }
})().catch(error => {
  console.error(error.name, error.stack.split('\n').filter(line => line.includes('selection.cjs')).slice(0,2));
  process.exitCode = 1;
});

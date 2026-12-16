const {chromium} = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
const assert = require('node:assert/strict');
const origin = process.env.PUBLIC_URL;
assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(origin));
const phase = process.argv[2];

async function login(browser, expected) {
  const page = await browser.newPage({viewport: {width: 360, height: 800}});
  page.setDefaultTimeout(12000);
  await page.goto(origin + '/login/pilot-lab');
  await page.waitForLoadState('networkidle');
  const sign = page.getByRole('button', {name: /Zephyr/i});
  console.log(phase, 'provider buttons', await sign.count());
  if (expected === 'cancel') {
    await sign.click();
    await page.getByRole('button', {name: 'Cancel', exact: true}).click();
    await page.waitForURL(origin + '/login');
    assert(!(await page.context().cookies()).some(c => c.name === 'goodsentry_oidc'));
    assert.equal((await page.request.get(origin + '/api/0/users/me/')).status(), 401);
    console.log('candidate cancelled before authorization');
    await page.context().close();
    return;
  }
  const callback = page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/login/callback/'));
  if (['candidate', 'tenant'].includes(phase)) {
    await sign.click();
    await page.getByRole('link', {name: 'Continue to provider'}).click();
  } else {
    // The pinned frontend doesn't show private providers. Submit its public browser API.
    const settings = await (await page.request.get(origin + '/api/settings/pilot-lab/')).json();
    const provider = settings.socialApps[0].provider;
    const csrf = (await page.context().cookies()).find(c => c.name === 'csrftoken');
    assert(csrf);
    await page.evaluate(fields => {
      const form = document.createElement('form');
      form.method = 'post';
      form.action = '/_allauth/browser/v1/auth/provider/redirect';
      for (const [name, value] of Object.entries(fields)) {
        const item = document.createElement('input');
        item.type = 'hidden';
        item.name = name;
        item.value = value;
        form.appendChild(item);
      }
      document.body.appendChild(form);
      form.submit();
    }, {provider, process: 'login', callback_url: '/login/finalize', csrfmiddlewaretoken: csrf.value});
  }
  const status = (await callback).status();
  if (['linked', 'new', 'tenant'].includes(expected)) {
    assert.equal(status, ['candidate', 'tenant'].includes(phase) ? 303 : 302);
    await page.waitForURL(u => u.origin === origin && u.pathname === '/');
    if (['candidate', 'tenant'].includes(phase)) {
      await page.getByRole('heading', {name: 'Pilot Lab', exact: true}).waitFor();
      assert.equal(new URL(page.url()).searchParams.get('organization'), 'pilot-lab');
    }
    const me = await page.request.get(origin + '/api/0/users/me/');
    assert.equal(me.status(), 200);
    const user = await me.json();
    if (expected === 'tenant') {
      assert.equal(user.email, 'tenant@example.com');
    } else if (expected === 'new') {
      assert.equal(user.email, 'member@example.com');
      assert.notEqual(String(user.id), process.env.LINKED_ID);
      if (phase === 'return') assert.equal(String(user.id), process.env.NEW_ID);
    } else {
      assert.equal(user.email, 'linked@example.com');
      assert.equal(String(user.id), process.env.LINKED_ID || String(user.id));
    }
    assert.equal((await page.request.get(origin + '/api/0/organizations/pilot-lab/')).status(), 200);
    console.log(phase, expected + ' account and organization', user.id);
  } else {
    assert.equal(status, 401);
    assert.equal((await page.request.get(origin + '/api/0/users/me/')).status(), 401);
    console.log(phase, 'rejected', expected);
  }
  await page.context().close();
}

(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
    args: ['--disable-background-networking', '--no-proxy-server',
      '--host-resolver-rules=MAP idp.example.test 127.0.0.1',
      '--ignore-certificate-errors-spki-list=' + process.env.PIN],
  });
  try {
    if (phase === 'tenant') return await login(browser, 'tenant');
    if (phase === 'candidate') {
      for (const scenario of ['cancel', 'issuer', 'audience', 'expiry', 'nonce', 'signature', 'unlinked']) {
        await login(browser, scenario);
      }
    }
    if (phase === 'return') await login(browser, 'new');
    await login(browser, 'linked');
    if (['candidate', 'tenant'].includes(phase)) {
      await login(browser, 'new');
      await login(browser, 'new');
    }
  } finally {
    await browser.close();
  }
})().catch(error => {
  console.error(error.name, error.stack.split('\n').filter(line => line.includes('oidc-linked.cjs')).slice(0, 2));
  process.exitCode = 1;
});

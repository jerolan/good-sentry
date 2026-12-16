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
  const callback = page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/login/callback/')).catch(() => null);
  if (['candidate', 'tenant'].includes(phase) && expected !== 'api') {
    await sign.click();
    await page.getByRole('link', {name: 'Continue to provider'}).click();
  } else {
    // Model a separate same-origin frontend. Only its blank document is
    // supplied here. All settings, form, issuer and callback requests are real.
    const client = origin + '/test-client.html';
    await page.route(client, route => route.fulfill({
      contentType: 'text/html', body: '<!doctype html><title>OIDC client</title><body></body>',
    }));
    await page.goto(client);
    const settings = await (await page.request.get(origin + '/api/settings/pilot-lab/')).json();
    const provider = settings.socialApps[0].provider;
    const csrf = (await page.context().cookies()).find(c => c.name === 'csrftoken');
    console.log(phase, 'browser csrf cookie', Boolean(csrf));
    assert(csrf);
    const redirect = page.waitForResponse(r => new URL(r.url()).pathname === '/_allauth/browser/v1/auth/provider/redirect');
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
    const entry = await redirect;
    assert.equal(entry.request().headers().origin, origin);
    console.log(phase, 'provider form', entry.status(), new URL(entry.headers().location, origin).pathname);
    assert.equal(entry.status(), 302);
    assert.equal(new URL(entry.headers().location, origin).pathname, '/authorize');
  }
  const reply = await callback;
  if (!reply) throw new Error('callback missing');
  const status = reply.status();
  if (expected === 'api' || phase === 'reference' || phase === 'return') {
    assert.equal(new URL(reply.headers().location, origin).pathname, '/login/finalize');
    console.log(phase, 'callback', status, new URL(reply.headers().location, origin).pathname);
  }
  if (['linked', 'new', 'tenant', 'api'].includes(expected)) {
    assert.equal(status, ['candidate', 'tenant'].includes(phase) && expected !== 'api' ? 303 : 302);
    await page.waitForURL(u => u.origin === origin && u.pathname === '/');
    if (expected === 'api') {
      await page.getByRole('heading', {name: 'Projects', exact: true}).waitFor();
    } else if (['candidate', 'tenant'].includes(phase)) {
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
      await login(browser, 'api');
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

const assert = require('node:assert/strict');
const fs = require('node:fs');
const {chromium} = require(process.env.PLAYWRIGHT_CORE_PATH || 'playwright-core');
const base = process.env.PUBLIC_URL;
assert(/^http:\/\/localhost:\d+$/.test(base));
const dir = process.argv[2];
const auth = base + '/_allauth/browser/v1/auth';
const catalog = base + '/_allauth/browser/v1/account/authenticators';
const credentials = {email: 'plain@example.com', password: process.env.FIXTURE_PASSWORD};

async function run(browser) {
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  const device = await ctx.newCDPSession(page);
  await device.send('WebAuthn.enable');
  await device.send('WebAuthn.addVirtualAuthenticator', {options: {
    protocol: 'ctap2', transport: 'usb', hasResidentKey: true, hasUserVerification: true,
    isUserVerified: true, automaticPresenceSimulation: true,
  }});
  async function request(url, status, method = 'GET', data) {
    const csrf = (await ctx.cookies(base)).find(c => c.name === 'csrftoken');
    const headers = {Origin: base, Referer: base + '/login'};
    if (csrf) headers['X-CSRFToken'] = csrf.value;
    const reply = await ctx.request.fetch(url, {method, data, headers, maxRedirects: 0});
    console.log(method, new URL(url).pathname, reply.status());
    assert.equal(reply.status(), status);
    return reply.json();
  }
  let owner, key;
  for (const phase of ['reference', 'candidate', 'return']) {
    while (!fs.existsSync(dir + '/phase') || fs.readFileSync(dir + '/phase', 'utf8') !== phase)
      await new Promise(resolve => setTimeout(resolve, 200));
    await ctx.clearCookies();
    await page.goto(base + '/login');
    await request(auth + '/session', 401);
    if (phase === 'reference') {
      owner = (await request(auth + '/login', 200, 'POST', credentials)).data.user.id;
      const opts = (await request(catalog + '/webauthn', 200)).data.creation_options;
      const credential = await page.evaluate(async options => {
        const publicKey = PublicKeyCredential.parseCreationOptionsFromJSON(options.publicKey ?? options);
        return (await navigator.credentials.create({publicKey})).toJSON();
      }, opts);
      await request(catalog + '/webauthn', 200, 'POST', {name: 'Local USB', credential});
      key = (await request(catalog, 200)).data.find(row => row.type === 'webauthn').id;
      await request(auth + '/session', 401, 'DELETE');
      await ctx.clearCookies();
      await request(auth + '/session', 401);
    }
    const pending = await request(auth + '/login', 401, 'POST', credentials);
    assert(pending.data.flows.some(f => f.id === 'mfa_authenticate' && f.is_pending && f.types.includes('webauthn')));
    await request(catalog, 401);
    const url = auth + '/webauthn/authenticate';
    const opts = (await request(url, 200)).data.request_options;
    const credential = await page.evaluate(async options => {
      const publicKey = PublicKeyCredential.parseRequestOptionsFromJSON(options.publicKey ?? options);
      return (await navigator.credentials.get({publicKey})).toJSON();
    }, opts);
    const result = await request(url, 200, 'POST', {credential});
    const current = await request(auth + '/session', 200);
    console.log(phase, 'method counts', result.data.methods.length, current.data.methods.length);
    assert.equal(result.data.user.id, owner);
    assert.deepEqual(result.data.methods.map(m => m.method), ['password', 'mfa']);
    assert.equal(result.data.methods[0].email, credentials.email);
    assert.equal(result.data.methods[1].type, 'webauthn');
    assert.equal(result.data.methods[1].id, key);
    assert.deepEqual(current, result);
    assert((await request(catalog, 200)).data.some(row => row.id === key && row.last_used_at > 0));
    await request(auth + '/session', 401, 'DELETE');
    await request(catalog, 401);
    console.log('WebAuthn session', phase, 'verified');
    fs.writeFileSync(dir + '/done', phase);
  }
}

(async () => {
  const browser = await chromium.launch({executablePath: process.env.GOODSENTRY_TEST_CHROMIUM});
  try { await run(browser); } finally { await browser.close(); }
})().catch(error => {
  console.error(error.name, error.stack.split('\n').filter(line => line.includes('key-session.cjs')).slice(0, 2));
  process.exitCode = 1;
});

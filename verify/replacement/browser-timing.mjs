import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { createHash } from "node:crypto";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
const [origin, path] = process.argv.slice(2);
const dsn = new URL(process.env.SENTRY_DSN);
assert.equal(origin, "http://127.0.0.1:" + dsn.port);
assert.equal(dsn.hostname, "127.0.0.1");
const sdk = await readFile(path);
assert.equal(createHash("sha256").update(sdk).digest("hex"), "e65691cf8c9e119d201ef27998bd15e5b3cb0430df1fab1aeb9d95d232c3be19");
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage();
  await page.route("**/*", route => {
    const url = new URL(route.request().url());
    if (url.origin !== origin) return route.abort();
    if (url.pathname === "/catalog") return route.fulfill({contentType:"text/html", body:"<!doctype html><title>Catalog</title>"});
    if (url.pathname.endsWith("/envelope/")) return route.continue();
    return route.abort();
  });
  await page.goto(origin + "/catalog");
  await page.addScriptTag({content: sdk.toString()});
  const result = await page.evaluate(async dsn => {
    const sent = [];
    Sentry.init({
      integrations: [Sentry.browserTracingIntegration({instrumentPageLoad:false, instrumentNavigation:false})],
      dsn, traceLifecycle: "static", tracesSampleRate: 1, autoSessionTracking: false, sendClientReports: false,
      beforeSendTransaction(event) {
        sent.push([event.event_id, event.contexts.trace.op, event.transaction]);
        return event;
      },
    });
    for (const op of ["pageload", "navigation", "navigation"]) {
      await Sentry.startSpan({name:"/catalog", op, forceTransaction:true}, async () => {
        await new Promise(resolve => setTimeout(resolve, 40));
      });
    }
    await Sentry.flush(5000);
    return sent;
  }, dsn.href);
  assert.deepEqual(result.map(row => row[1]), ["pageload", "navigation", "navigation"]);
  console.log(JSON.stringify(result));
} finally {
  await browser.close();
}

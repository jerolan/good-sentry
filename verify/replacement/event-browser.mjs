import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE_PATH);
export async function withEventPage(phase, origin, run, check, session = "") {
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
  const candidate = phase === "candidate";
  const browser = await chromium.launch({
    executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
    args: ["--no-sandbox", "--disable-background-networking"],
  });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(12000);
    await page.route("**/*", route => new URL(route.request().url()).origin === origin
      ? route.continue() : route.abort());
    if (candidate) {
      await page.goto(origin + "/login");
      await page.locator("input[name=identity]").fill("reference@example.com");
      await page.locator("input[type=password]").fill((await readFile(join(run, "admin-password"), "utf8")).trim());
      await page.getByRole("button", {name: /^(log in|login|sign in)$/i}).click();
      await page.waitForURL(url => url.pathname !== "/login");
    } else {
      if (!session) {
        for await (const chunk of process.stdin) session += chunk;
      }
      assert.ok(session);
      await page.context().addCookies([{name:"sessionid", value:session, url:origin, httpOnly:true}]);
    }
    await check(page, candidate);
  } finally {
    await browser.close();
  }
}

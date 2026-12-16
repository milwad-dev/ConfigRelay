import assert from "node:assert/strict";
import { preview } from "astro";
import { launch } from "./chrome.mjs";

const server = await preview({ server: { host: "127.0.0.1" } });
let browser;
try {
  browser = await launch();
  const errors = [];
  for (const mobile of [false, true]) {
    const page = await browser.newPage({
      viewport: mobile
        ? { width: 390, height: 844 }
        : { width: 1440, height: 1000 },
      userAgent: mobile ? "Mozilla/5.0 (Android)" : "Mozilla/5.0 (Macintosh)",
      colorScheme: "light",
      reducedMotion: "reduce",
    });
    page.setDefaultTimeout(5000);
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("response", (r) => {
      if (r.status() >= 400) errors.push(r.url());
    });
    await page.route("https://api.github.com/**", (r) =>
      mobile
        ? r.abort()
        : r.fulfill({
            json: r.request().url().endsWith("/latest")
              ? { tag_name: "v1.2.3", assets: [] }
              : { stargazers_count: 123 },
          }),
    );
    await page.goto("http://127.0.0.1:" + server.port + "/ConfigRelay/");
    const checkWidth = async () =>
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        page.url(),
      );
    await checkWidth();
    if (!mobile) await page.getByText("v1.2.3", { exact: true }).waitFor();
    assert.equal(
      await page.locator("#release").innerText(),
      mobile ? "Latest release" : "v1.2.3",
    );
    assert.ok(
      (await page.locator("#primary").getAttribute("href")).endsWith(
        mobile ? "#download" : "ConfigRelay-macOS.dmg",
      ),
    );
    await page.screenshot({
      path: "test-results/" + (mobile ? "mobile" : "desktop") + ".png",
    });
    if (mobile) {
      await page.click("#menu");
      await page.waitForSelector("#nav.open");
      await page.keyboard.press("Escape");
    } else {
      for (const input of await page.locator(".feeds input").all())
        await input.evaluate((el) => el.click());
      assert.ok(await page.isDisabled("#simulate"));
      await page
        .locator(".feeds input")
        .first()
        .evaluate((el) => el.click());
    }
    if (!mobile) await page.selectOption("#sort", "uptime");
    await page.click("#simulate");
    await page.waitForSelector("#simulate:not(:disabled)");
    await page.locator("[data-step]").last().click();
    assert.equal(
      await page.locator("[data-shot]:visible").getAttribute("data-shot"),
      await page.locator("[data-step]").last().getAttribute("data-step"),
    );
    await page.click("#theme");
    await page.reload();
    await page.waitForSelector("html[lang=en][data-theme=dark]");
    await checkWidth();
    await page.close();
  }
  assert.deepEqual(errors, []);
  console.log("Desktop and mobile checks passed");
} finally {
  await browser?.close();
  await server.stop();
}

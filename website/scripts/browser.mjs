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
    let offline = false;
    const versions = Array.from({ length: 6 }, (_, i) => ({
      id: i,
      tag_name: i === 0 ? "v2.0.0-beta" : "v1.2." + (4 - i),
      published_at: "2026-01-0" + (6 - i) + "T00:00:00Z",
      prerelease: i === 0,
      assets: [
        {
          name: [
            "ConfigRelay-macOS.dmg",
            "configrelay-darwin-amd64.zip",
            "ConfigRelay-Desktop-windows-arm64.zip",
            "configrelay-linux-amd64.zip",
            "SHA256SUMS",
            "ConfigRelay-macOS.zip",
          ][i],
          download_count: i + 1,
        },
      ],
    }));
    await page.route("https://api.github.com/**", (r) => {
      if (offline) return r.abort();
      const url = new URL(r.request().url());
      if (url.pathname.endsWith("/latest"))
        return r.fulfill({ json: versions[1] });
      if (!url.pathname.endsWith("/releases"))
        return r.fulfill({ json: { stargazers_count: 123 } });
      if (url.searchParams.get("page") === "2")
        return r.fulfill({
          json: [
            versions[4],
            versions[5],
            { ...versions[5], id: 9, draft: true },
          ],
        });
      return r.fulfill({
        headers: {
          link: '<https://api.github.com/releases?page=2>; rel="next"',
          "access-control-expose-headers": "Link",
        },
        json: versions.slice(0, 5),
      });
    });
    await page.goto("http://127.0.0.1:" + server.port + "/ConfigRelay/");
    const checkWidth = async () =>
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        page.url(),
      );
    await checkWidth();
    await page.waitForSelector("#total");
    await page.waitForSelector("#stable");
    await page.waitForSelector("#starCount");
    assert.equal(await page.innerText("#total"), "16");
    assert.equal(await page.innerText("#starCount"), "123");
    assert.equal(await page.innerText("#stars span"), "123");
    assert.equal(await page.innerText("#release"), "v1.2.3");
    assert.equal(await page.innerText("#stable"), "v1.2.3");
    assert.deepEqual(
      await page.locator(".osCount:visible b").allTextContents(),
      ["9", "3", "4"],
    );
    assert.equal(await page.locator("#versions li").count(), 5);
    assert.match(
      await page.innerText("#versions li:first-child"),
      /Pre-release/,
    );
    await checkWidth();
    assert.ok(
      (await page.locator("#primary").getAttribute("href")).endsWith(
        mobile ? "#download" : "ConfigRelay-macOS.dmg",
      ),
    );
    await page.screenshot({
      path: "test-results/" + (mobile ? "mobile" : "desktop") + ".png",
    });
    await page
      .locator("#releases")
      .screenshot({
        path:
          "test-results/history-" + (mobile ? "mobile" : "desktop") + ".png",
      });
    await page.click("#moreReleases");
    assert.equal(await page.locator("#versions li").count(), 6);
    assert.ok(await page.isHidden("#moreReleases"));
    await page.evaluate(() => window.scrollTo(0, 0));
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
    offline = true;
    await page.reload();
    await page.waitForSelector("#unavailable");
    assert.ok(await page.isHidden("#history"));
    assert.equal(await page.innerText("#release"), "Latest release");
    assert.ok(await page.isVisible(".downloadLink"));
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

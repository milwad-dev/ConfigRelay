// Render the checked-out app against local fixtures. Never load a real profile.
import { readFile } from "node:fs/promises";
import { launch } from "./chrome.mjs";
const browser = await launch();
try {
  const page = await browser.newPage({
    viewport: { width: 1120, height: 800 },
    deviceScaleFactor: 1.5,
  });
  const fixtures = {
    "/api/sources": [],
    "/api/version": { Current: "dev" },
    "/api/settings": null,
    "/api/service/status": { Running: false },
    "/api/defaults": [
      "FreakConfig",
      "ZibaNabz",
      "VmessProtocol",
      "v2rayngvpn",
    ].map((title) => ({
      title,
      selected: true,
      address: "https://t.me/" + title,
    })),
  };
  await page.route("**/*", async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname in fixtures)
      return route.fulfill({ json: fixtures[pathname] });
    const type = {
      "/": "text/html",
      "/style.css": "text/css",
      "/app.js": "text/javascript",
    }[pathname];
    if (!type) return route.abort();
    await route.fulfill({
      contentType: type + "; charset=utf-8",
      body: await readFile(
        "../desktop/" + (pathname === "/" ? "index.html" : pathname.slice(1)),
      ),
    });
  });
  await page.goto("http://127.0.0.1/#demo");
  await page.locator("#run:enabled").waitFor();
  const shot = (name) =>
    page.screenshot({ path: "public/" + name + ".jpg", quality: 92 });
  await shot("sources");
  await page.evaluate(() => {
    checkedSources = sources;
    update({ total: 6, unsupported: 1 });
    for (let i = 0; i < 6; i++) update({ passed: i < 5 });
    const rows = ["ams", "fra", "lon", "par", "nyc"].map((city, i) => ({
      Host: city + ".example.org:443",
      Transport: ["tcp", "xhttp", "ws", "tcp", "grpc"][i],
      MS: [38, 52, 71, 86, 109][i],
      Sources: [i % 4],
      Link: "",
    }));
    update({
      rows,
      diagnostics: [{ Status: "Unsupported" }],
      hosts: {},
      batch: "",
    });
  });
  await page
    .locator(".results")
    .evaluate((el) => el.scrollIntoView({ block: "end" }));
  await shot("results");
  await page.evaluate(() => {
    document.querySelector("#mode").value = "background";
    scheduleInfo();
    window.scrollTo(0, 0);
  });
  await shot("schedule");
} finally {
  await browser.close();
}

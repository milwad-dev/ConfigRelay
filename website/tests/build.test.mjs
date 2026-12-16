import test from "node:test";
import assert from "node:assert/strict";
import { readFile, access } from "node:fs/promises";

test("English page uses the Pages project path and published asset names", async () => {
  const html = await readFile("dist/index.html", "utf8");
  assert.ok(html.includes('<html lang="en" dir="ltr"'));
  assert.ok(
    html.includes(
      'rel="canonical" href="https://milwad-dev.github.io/ConfigRelay/"',
    ),
  );
  for (const [, url] of html.matchAll(/(?:src|href)="(\/[^"]+)"/g)) {
    assert.ok(url.startsWith("/ConfigRelay/"), url);
    await access("dist/" + url.slice("/ConfigRelay/".length));
  }
  for (const file of [
    "ConfigRelay-macOS.dmg",
    "ConfigRelay-macOS.zip",
    "SHA256SUMS",
    ...["windows", "linux"].flatMap((os) =>
      ["amd64", "arm64"].map(
        (cpu) => "ConfigRelay-Desktop-" + os + "-" + cpu + ".zip",
      ),
    ),
  ]) {
    assert.ok(
      html.includes(
        "https://github.com/milwad-dev/ConfigRelay/releases/latest/download/" +
          file,
      ),
      file,
    );
  }
});

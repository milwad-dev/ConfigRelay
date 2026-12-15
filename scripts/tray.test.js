// Exercise the desktop bridge without touching a real clipboard or service.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

for (const bridge of ["WebKit", "WebView2"]) {
test(bridge + " tray actions use saved settings and keep secrets out of status", async () => {
  const elements = {};
  const getElementById = id => elements[id] ??= {
    replaceChildren() {}, append() {}, setAttribute() {},
    click() { if (!this.disabled) this.onclick(); },
  };
  const states = [], calls = [], copies = [], files = [];
  const handler = list => ({ postMessage: value => list.push(value) });
  const window = { webkit: { messageHandlers: {
    trayState: handler(states), copyText: handler(copies), saveLinks: handler(files),
  } } };
  if (bridge === "WebView2") {
    const handlers = window.webkit.messageHandlers;
    delete window.webkit;
    window.chrome = { webview: { postMessage(message) {
      const { name, token, body } = JSON.parse(message);
      assert.equal(token, "test-session");
      handlers[name].postMessage(body);
    } } };
  }
  const address = "http://127.0.0.1:17891/fixture";
  const context = vm.createContext({
    window, document: { getElementById, createElement: () => getElementById(Symbol()) },
    location: { hash: "#test-session" }, history: { replaceState() {} },
    sessionStorage: { getItem() {}, setItem() {} }, setTimeout() {}, clearTimeout() {},
    fetch: async path => {
      calls.push(path);
      const data = {
        "/api/sources": ["feed"],
        "/api/version": { Current: "dev" },
        "/api/settings": { Sources: [{ name: "feed", selected: true }] },
        "/api/service/status": { Running: false },
        "/api/service/start": { Running: true, Checking: true, URL: address },
        "/api/service/stop": { Running: false },
      };
      return { ok: true, json: async () => data[path] };
    },
  });
  vm.runInContext(fs.readFileSync("desktop/app.js", "utf8"), context);
  const settle = () => new Promise(resolve => setImmediate(resolve));
  await settle();
  assert.equal(states.at(-1).canToggle, true);
  assert.equal(states.at(-1).canRun, true);
  window.relayTray("subscription");
  assert.equal(copies.length, 0);
  window.relayTray("service");
  await settle();
  assert.equal(calls.at(-1), "/api/service/start");
  assert.equal(states.at(-1).serviceChecking, true);
  window.relayTray("subscription");
  assert.deepEqual(copies, [address]);
  vm.runInContext('rows = [{Link:"fixture-link"}]; sync()', context);
  window.relayTray("copy");
  elements.save.click();
  assert.deepEqual(files, ["fixture-link\n"]);
  assert.equal(copies.at(-1), "fixture-link\n");
  assert.equal(states.at(-1).verified, 1);
  window.relayTray("service");
  await settle();
  assert.equal(calls.at(-1), "/api/service/stop");
  assert.equal(states.at(-1).running, false);
  assert(!JSON.stringify(states).includes("fixture"));
});
}

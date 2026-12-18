// Exercise the desktop bridge without touching a real clipboard or service.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

for (const bridge of ["WebKit", "WebView2"]) {
test(bridge + " tray actions use saved settings and keep secrets out of status", async () => {
  const elements = {};
  const getElementById = id => elements[id] ??= {
    replaceChildren() { this.rows = []; }, append() {}, setAttribute() {}, toggleAttribute() {}, querySelectorAll() { return []; },
    insertRow() {
      const row = { cells: [], insertCell() {
        const cell = { append(value) { this.child = value; } };
        this.cells.push(cell);
        return cell;
      } };
      (this.rows ??= []).push(row);
      return row;
    },
    click() { if (!this.disabled) this.onclick(); },
  };
  const states = [], calls = [], copies = [], files = [], reports = [], downloads = [];
  let daily;
  const released = bridge === "WebView2";
  const handler = list => ({ postMessage: value => list.push(value) });
  const window = { webkit: { messageHandlers: {
    downloadUpdate: handler(downloads), trayState: handler(states), copyText: handler(copies), saveLinks: handler(files), saveReport: handler(reports),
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
    sessionStorage: { getItem() {}, setItem() {} }, setTimeout(fn,ms) {
      if (ms===86400000) daily=fn;
      return fn;
    }, clearTimeout(id) { if (id===daily) daily=undefined; },
    fetch: async path => {
      calls.push(path);
      const data = {
        "/api/sources": ["feed"],
        "/api/defaults": ["FreakConfig", "ZibaNabz", "VmessProtocol", "v2rayngvpn"].map(title =>
          ({ title, address: "https://t.me/" + title, selected: true })),
        "/api/version": { Current: released ? "v1.0.0" : "dev" },
        "/api/update/check": { Current:"v1.0.0", Latest:"v1.1.0", Available:true, DownloadURL:"https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-Desktop-windows-amd64.zip" },
        "/api/settings": { Network: "Home", Smart: true, HistoryDays: 90, TelegramLimit: 50, CacheMinutes: 45, StrictSources: true, Sources: [{ name: "feed", selected: true, minutes: 25 }] },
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
  if (released) {
    assert.equal(elements.updates.textContent, "Update v1.1.0");
    assert.equal(elements.downloadUpdate.hidden, false);
    assert.equal(elements.installUpdate.hidden, true);
    elements.downloadUpdate.onclick({preventDefault() {}});
    assert.deepEqual(downloads, ["open"]);
    await daily();
    assert.equal(calls.filter(path => path === "/api/update/check").length, 2);
    assert.ok(!calls.includes("/api/update/install"));
    vm.runInContext("saved.DisableUpdateChecks=true; scheduleUpdateCheck()", context);
    assert.equal(daily, undefined);
    vm.runInContext('updateInfo({Current:"v1.0.0",Latest:"v1.1.0",Enabled:true,Available:true})', context);
    assert.equal(elements.installUpdate.hidden, false);
  } else {
    assert.ok(!calls.includes("/api/update/check"));
    assert.equal(daily, undefined);
  }
  assert.equal(vm.runInContext("sources.length", context), 1);
  assert.equal(elements.addDefaults.hidden, false);
  assert.equal(vm.runInContext("options().Network", context), "Home");
  assert.equal(vm.runInContext("options().HistoryDays", context), 90);
  assert.equal(vm.runInContext("options().Smart", context), true);
  elements.historyDays.value = "0";
  elements.historyDays.onchange();
  assert.equal(elements.ranking.value, "speed");
  elements.ranking.value = "smart";
  elements.ranking.onchange();
  assert.equal(elements.historyDays.value, "30");
  assert.equal(vm.runInContext("options().TelegramLimit", context), 50);
  assert.equal(vm.runInContext("options().CacheMinutes", context), 45);
  assert.equal(vm.runInContext("options().StrictSources", context), true);
  assert.equal(vm.runInContext("sources[0].minutes", context), 25);
  vm.runInContext(`checkedSources = sources;
    update({health:[{State:"Cached", Links:2, Duplicates:1, Retries:2, Error:"HTTP 503"}]})`, context);
  assert.match(vm.runInContext("sourceSummary(health.get(sources[0]))", context), /Cached.*HTTP 503/);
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
  vm.runInContext('sources.push({address:"https://t.me/s/freakconfig/",selected:false})', context);
  elements.addDefaults.click();
  assert.equal(vm.runInContext("sources.length", context), 5);
  assert.equal(vm.runInContext("sources[1].selected", context), false);
  assert.equal(elements.addDefaults.hidden, true);
  vm.runInContext(`
    update({total:1, unsupported:1});
    update({passed:false});
    update({rows:[], batch:"fixture-batch", error:"No passes",
      hosts: {1:"private.example", 2:"other.example"},
      diagnostics:[
        {ID:1, Status:"Failed", Transport:"tcp", Detail:"DNS lookup failed", Probes:1, Successes:0, Retries:0},
        {ID:2, Status:"Unsupported", Transport:"unknown", Detail:"Unsupported transport"}
      ]});
    sync();
  `, context);
  assert.equal(elements.phase.textContent, "Complete");
  assert.equal(elements.verified.hidden, true);
  assert.equal(elements.issueRows.rows[0].cells[3].textContent, "DNS lookup failed");
  assert.equal(elements.retryAll.disabled, false);
  elements.report.click();
  assert.equal(JSON.parse(reports[0]).length, 2);
  assert(!reports[0].includes("example") && !reports[0].includes("fixture"));
  elements.tabUnsupported.click();
  assert.equal(elements.issueRows.rows[0].cells[3].textContent, "Unsupported transport");
  assert.equal(elements.retryAll.hidden, true);
  elements.tabPassed.click();
  assert.equal(elements.verified.hidden, false);
  assert.equal(elements.issues.hidden, true);
  elements.save.click();
  assert.equal(files.at(-1), "fixture-link\n");

  const previousFetch = context.fetch;
  let profile = null;
  context.fetch = async path => {
    if (path === "/api/sources") return { ok: true, json: async () => [] };
    if (path === "/api/settings") return { ok: true, json: async () => profile };
    return previousFetch(path);
  };
  await vm.runInContext("init()", context);
  assert.equal(vm.runInContext("options().AllowPlaintext", context), true);
  assert.equal(vm.runInContext("sources.length === 4 && sources.every(s => s.selected)", context), true);
  assert.equal(elements.addDefaults.hidden, true);
  profile = { Sources: [], AllowPlaintext: false };
  await vm.runInContext("init()", context);
  assert.equal(vm.runInContext("options().AllowPlaintext", context), false);
  assert.equal(vm.runInContext("sources.length", context), 0);
  assert.equal(elements.addDefaults.hidden, false);
});
}

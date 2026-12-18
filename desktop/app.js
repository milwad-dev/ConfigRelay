const $ = (id) => document.getElementById(id);
const token = location.hash.slice(1) || sessionStorage.getItem("session");
if (token) sessionStorage.setItem("session", token);
history.replaceState(null, "", "/");
const headers = { "X-Session": token };
let canUpdate = false, stableBuild = false, updateTimer, restartRequired = false;
$("updates").onclick = () => $("updateDialog").showModal();
$("closeUpdates").onclick = () => $("updateDialog").close();
$("checkUpdate").onclick = () => checkUpdate(false);
$("installUpdate").onclick = () => checkUpdate(true);
$("checkReleases").onchange = () => {
  if (!$("checkReleases").checked) $("autoUpdate").checked = false;
};
$("autoUpdate").onchange = () => {
  if ($("autoUpdate").checked) $("checkReleases").checked = true;
};
function updateInfo(info) {
  stableBuild = /^v\d+\.\d+\.\d+$/.test(info.Current);
  restartRequired = !!info.Installed;
  $("checkUpdate").disabled = restartRequired;
  canUpdate = info.Enabled && !restartRequired;
  const available = info.Available && !info.Installed;
  $("checkReleasesLabel").hidden = !stableBuild;
  $("autoUpdateLabel").hidden = !canUpdate;
  $("installUpdate").hidden = !(canUpdate && available);
  $("downloadUpdate").hidden = !(available && info.DownloadURL);
  if (info.DownloadURL) $("downloadUpdate").href = info.DownloadURL;
  $("updateHelp").hidden = !available;
  $("updateHelp").textContent = canUpdate
    ? "Stop the background service before installing. Restart the app after installation."
    : info.DownloadURL?.endsWith(".dmg")
      ? "Download the disk image, quit ConfigRelay, then drag the new app into Applications and choose Replace."
      : "Download the ZIP, quit ConfigRelay and replace the old files with the extracted update.";
  $("updates").toggleAttribute("data-available", !!available);
  $("updates").textContent = info.Installed ? "Restart required" : available ? "Update " + info.Latest : "Updates";
  $("updateState").textContent = info.Installed
    ? "Update installed. Restart ConfigRelay."
    : "Current version " + info.Current + (info.Latest ? " · Latest stable " + info.Latest : "") +
      (available ? " · Update available" : info.Latest && stableBuild ? " · Up to date" : "");
  if (info.Installed) clearTimeout(updateTimer);
}
function scheduleUpdateCheck() {
  clearTimeout(updateTimer);
  if (!stableBuild || restartRequired || saved?.DisableUpdateChecks) return;
  updateTimer = setTimeout(async () => {
    await checkUpdate(false, true);
    scheduleUpdateCheck();
  }, 24 * 60 * 60 * 1000);
}
async function checkUpdate(install, automatic = false) {
  if ($("checkUpdate").disabled) return;
  $("checkUpdate").disabled = $("installUpdate").disabled = true;
  $("updateState").textContent = install ? "Checking and verifying release…" : "Checking GitHub…";
  try {
    const info = await api(install ? "update/install" : "update/check", "POST");
    updateInfo(info);
    if (restartRequired && !$("updateDialog").open) $("updateDialog").showModal();
    else if (automatic && info.Available) toast("ConfigRelay " + info.Latest + " is available. Open Updates to review.");
  } catch (err) {
    $("updateState").textContent = err.message;
    if (automatic && install) toast("Automatic update failed. See Updates for details.");
  } finally {
    $("checkUpdate").disabled = $("installUpdate").disabled = restartRequired;
  }
}
const scores = new WeakMap();
const health = new WeakMap();
function sourceSummary(h) {
  const last = h.Last && !h.Last.startsWith("0001") ? " · last success " + new Date(h.Last).toLocaleString() : "";
  return h.State + " · " + h.Links + " links" +
    (h.Duplicates ? " · " + h.Duplicates + " duplicates" : "") +
    (h.Retries ? " · retries " + h.Retries : "") + last + (h.Error ? " · " + h.Error : "");
}
function healthLine(h, prefix = "") {
  const line = document.createElement("small");
  line.className = "health " + h.State;
  line.textContent = prefix + sourceSummary(h);
  return line;
}
function collectionValid() {
  for (const field of document.querySelectorAll("#controls input[type=number]")) {
    if (!field.checkValidity()) {
      $("collection").open = true;
      field.reportValidity();
      return false;
    }
  }
  return true;
}
// WebView2 has a single message channel. WKWebView and WebKitGTK expose
// individual named handlers. Browser sessions keep their normal controls.
const webview = window.chrome?.webview;
const native = webview ? Object.fromEntries(
  ["trayState", "copyText", "saveLinks", "saveReport", "releases", "downloadUpdate"].map(name => [
    name, { postMessage: body => webview.postMessage(JSON.stringify({token, name, body})) },
  ]),
) : window.webkit?.messageHandlers;
if (native?.downloadUpdate) {
  $("downloadUpdate").onclick = event => {
    event.preventDefault();
    native.downloadUpdate.postMessage("open");
  };
}
if (native?.releases) {
  $("releases").onclick = event => {
    event.preventDefault();
    native.releases.postMessage("open");
  };
}
let serviceChecking = false, serviceFailed = false;
function syncTray() {
  native?.trayState?.postMessage({
    checking: !!controller,
    canRun: !$("run").disabled,
    verified: rows.length,
    running, serviceChecking, serviceFailed,
    canToggle: !controller && !pending && (running || !!(saved && !saved.Auto && saved.Sources?.some(s => s.selected))),
  });
}
if (native?.trayState) {
  window.relayTray = (action) => {
    if (action === "service") return void settingsAction(running ? "stop" : "start");
    if (action === "subscription" && !running) return;
    if (["run", "copy", "subscription", "updates"].includes(action)) $(action).click();
  };
}
let editing, checkedSources = [];
let diagnostics = [], issueHosts = {}, batch = "", batchSources = [], activeFilter = "Passed";
let defaultChannels = [];
let sources = [],
  controller,
  rows = [],
  total = 0,
  found = 0,
  passed = 0,
  failed = 0,
  timer;
let saved, running = false, auto = false, pending = false, nextTimer, statusTimer, subscriptionURL;
function scheduleInfo() {
  const mode = $("mode").value;
  $("interval").hidden = mode === "manual";
  $("persist").textContent = mode === "background" ? "Save and start service" : "Save settings";
  $("scheduleInfo").textContent = {
    manual: "Run checks on demand.",
    window: "Run now and on reopening. Repeat after each check while this window is open.",
    background: "Keep a private subscription up to date after this window closes. Runs until stopped or the computer restarts.",
  }[mode];
}
function changed() {
  if (batch) {
    batch = "";
    selectResults(activeFilter);
  }
  if (!auto) return;
  auto = false;
  clearTimeout(nextTimer);
  $("state").textContent = "Paused · save changes";
}
function scheduleNext(immediate = false) {
  clearTimeout(nextTimer);
  if (!auto || controller || running || pending) return;
  const delay = immediate ? 0 : saved.Minutes * 60000;
  $("state").textContent = immediate ? "Starting" : "Next " + new Date(Date.now() + delay).toLocaleTimeString();
  nextTimer = setTimeout(() => {
    if (auto && !controller && !pending && !running) $("run").click();
  }, delay);
}
function options() {
  return {
    TelegramLimit: +$("telegramLimit").value,
    CacheMinutes: +$("cacheMinutes").value,
    StrictSources: $("strictSources").checked,
    Timeout: +$("timeout").value,
    Endpoint: $("endpoint").value,
    Retries: +$("retries").value,
    Transport: $("transport").value,
    AllowPlaintext: $("plaintext").checked,
    Reliability: $("ranking").value === "reliable",
    Smart: $("ranking").value === "smart",
    HistoryDays: +$("historyDays").value,
    Network: $("network").value.trim(),
    Concurrency: +$("workers").value,
  };
}
async function api(path, method = "GET", data) {
  const response = await fetch("/api/" + path, {
    method, headers: { ...headers, "Content-Type": "application/json" },
    body: data ? JSON.stringify(data) : undefined,
  });
  if (!response.ok) throw Error((await response.text()).trim());
  return response.status === 204 ? null : response.json();
}
function backgroundStatus(status) {
  clearTimeout(statusTimer);
  running = status.Running;
  serviceChecking = !!status.Checking;
  serviceFailed = !!status.Failed;
  subscriptionURL = status.URL;
  $("background").hidden = !running;
  $("preferences").hidden = running;
  if (running) {
    auto = false;
    clearTimeout(nextTimer);
    $("state").textContent = status.Checking ? "Refreshing" : "Background";
    const last = status.Passed ? status.Passed + " verified · " + new Date(status.Last).toLocaleString() : "No verified links yet";
    $("serviceInfo").textContent = (status.Failed ? "Refresh failed. " : "") + last +
      (status.Checking ? "" : " · Next " + new Date(status.Next).toLocaleTimeString()) +
      ". The service uses saved settings. Stop it to save changes.";
    const remote = (saved?.Sources || []).filter(s => s.selected && (s.address || s.name));
    $("serviceHealth").replaceChildren(...(status.Health || []).map((h, i) =>
      healthLine(h, (remote[i]?.title || "Source " + (i + 1)) + " · ")));
    statusTimer = setTimeout(pollService, 5000);
  } else if (!auto) $("state").textContent = "Manual";
  syncTray();
}
async function pollService() {
  try {
    const status = await api("service/status", "POST");
    if (!pending) backgroundStatus(status);
  } catch {
    $("state").textContent = "Status unavailable";
    statusTimer = setTimeout(pollService, 5000);
  }
}
async function settingsAction(action) {
  if (controller || pending) return;
  if (action === "save") {
    if (!collectionValid()) return;
    for (const id of ["timeout", "workers", "minutes"])
      if (!$(id).reportValidity()) return;
    if ($("mode").value !== "manual" && !sources.some(s => s.selected))
      return notice("Select a source before scheduling checks.");
  }
  pending = true;
  sync();
  notice("");
  try {
    if (action === "stop" || action === "start") {
      backgroundStatus(await api("service/" + action, "POST"));
      toast(running ? "Background service started." : "Background service stopped.");
    } else if (action === "forget") {
      await api("settings", "DELETE");
      changed();
      saved = null;
      $("autoUpdate").checked = false;
      $("checkReleases").checked = true;
      scheduleUpdateCheck();
      $("mode").value = "manual";
      scheduleInfo();
      $("state").textContent = "Manual";
      toast("Saved settings removed. Current sources stay in this window.");
    } else {
      const state = { ...options(), Sources: sources, Minutes: +$("minutes").value, Auto: $("mode").value === "window", DisableUpdateChecks: !$("checkReleases").checked, AutoUpdate: $("autoUpdate").checked };
      await api("settings", "PUT", state);
      saved = state;
      scheduleUpdateCheck();
      auto = state.Auto;
      $("state").textContent = "Manual";
      if ($("mode").value === "background")
        backgroundStatus(await api("service/start", "POST"));
      toast(running ? "Background service started." : "Sources and settings saved.");
    }
  } catch (err) {
    notice(err.message);
    if (running) statusTimer = setTimeout(pollService, 1000);
  } finally {
    pending = false;
    sync();
    scheduleNext(true);
  }
}
$("mode").onchange = scheduleInfo;
$("preferences").oninput = changed;
$("controls").oninput = changed;
$("persist").onclick = () => settingsAction("save");
$("forget").onclick = () => settingsAction("forget");
$("stopService").onclick = () => settingsAction("stop");
$("subscription").onclick = () => copy(subscriptionURL);
function notice(text) {
  $("notice").hidden = !text;
  $("notice").textContent = text;
}
function toast(text) {
  clearTimeout(timer);
  $("toast").hidden = false;
  $("toast").textContent = text;
  timer = setTimeout(() => ($("toast").hidden = true), 3500);
}
function missingChannels() {
  const present = new Set(sources.map(s =>
    s.address?.match(/^https:\/\/t\.me\/(?:s\/)?([a-z0-9_]+)\/?(?:\?.*)?$/i)?.[1].toLowerCase()
  ));
  return defaultChannels.filter(s => !present.has(s.title.toLowerCase()));
}
$("addDefaults").onclick = () => {
  const missing = missingChannels();
  if (sources.length + missing.length > 64) return notice("Remove a source first. Maximum 64 sources.");
  changed();
  sources.push(...missing.map(s => ({ ...s })));
  render();
  toast("Default channels added. Save settings to keep them.");
};
function sync() {
  const any = sources.some((s) => s.selected);
  $("run").disabled = pending || (!controller && !any);
  $("controls").disabled = $("preferences").disabled = pending || !!controller;
  $("forget").disabled = !saved;
  $("retryAll").disabled = pending || !!controller || !batch;
  for (const button of $("issueRows").querySelectorAll("button"))
    button.disabled = $("retryAll").disabled;
  $("stopService").disabled = pending || !!controller;
  $("addDefaults").hidden = !missingChannels().length;
  $("all").hidden = sources.length < 2;
  $("all").textContent = sources.every((s) => s.selected)
    ? "Clear all"
    : "Select all";
  $("empty").hidden = !!sources.length;
  syncTray();
}
function render() {
  $("sources").replaceChildren();
  $("scoreHelp").hidden = !sources.some(s => scores.has(s));
  for (const s of sources) {
    const item = document.createElement("article");
    const label = document.createElement("label");
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = s.selected;
    box.onchange = () => {
      s.selected = box.checked;
      sync();
    };
    label.append(box, s.title);
    item.append(label);
    if (s.address || s.name) {
      const interval = document.createElement("label");
      interval.className = "sourceInterval";
      const field = document.createElement("input");
      Object.assign(field, {type:"number", min:"0", max:"10080", required:true, value:s.minutes || 0});
      field.setAttribute("aria-label", "Minimum fetch interval in minutes for " + s.title);
      field.oninput = () => { s.minutes = Number(field.value); };
      interval.append("Fetch interval (min)", field);
      item.append(interval);
      if (health.has(s)) item.append(healthLine(health.get(s)));
    }
    const score = scores.get(s);
    if (score) {
      const summary = document.createElement("small");
      const rate = document.createElement("strong");
      rate.textContent = score.Checked ? score.Score + "% passed" : "No links checked";
      summary.append(rate, " · " + score.Passed + "/" + score.Checked + " checked links passed · " + score.Found + " found");
      item.append(summary);
    }
    function action(text, handler) {
      const btn = document.createElement("button");
      btn.className = "link";
      btn.textContent = text;
      btn.setAttribute("aria-label", text + " " + s.title);
      btn.onclick = handler;
      item.append(btn);
    }
    action("Check only", () => runCheck(s));
    if (!s.name) {
      action("Edit", () => editor(s));
      action("Remove", () => {
        changed();
        sources = sources.filter((x) => x !== s);
        render();
      });
    }
    $("sources").append(item);
  }
  sync();
}
$("all").onclick = () => {
  changed();
  const value = !sources.every((s) => s.selected);
  sources.forEach((s) => (s.selected = value));
  render();
};
$("help").onclick = () => $("guide").showModal();
$("close").onclick = () => $("guide").close();
$("add").onclick = () => editor(null);
function editor(src) {
  editing = src;
  $("editorTitle").textContent = src ? "Edit source" : "Add source";
  $("commitSource").textContent = src ? "Apply changes" : "Add source";
  $("nickname").value = src?.title || "";
  $("links").value = src?.links || "";
  $("url").value = src?.address || "";
  $("type").value = src?.links ? "links" : "url";
  $("type").onchange();
  $("problem").textContent = "";
  $("source").showModal();
}
$("source").onclose = () => {
  editing = null;
  $("form").reset();
};
$("cancel").onclick = () => $("source").close();
$("type").onchange = () => {
  $("paste").hidden = $("type").value === "url";
  $("address").hidden = !$("paste").hidden;
  $("url").disabled = $("address").hidden;
};
function putSource(value, original) {
  if (!original && sources.length >= 64) throw Error("Maximum 64 sources.");
  if (sources.some(s => s !== original && (value.address ? s.address === value.address : s.links === value.links)))
    throw Error("This source is already in your list.");
  changed();
  const src = { ...value, minutes: value.address ? original?.minutes || 0 : 0, selected: original?.selected ?? true };
  if (original) sources[sources.indexOf(original)] = src;
  else sources.push(src);
  render();
}
function addLinks(text, title, original) {
  if (!/^\s*vless\\?:\/\//im.test(text))
    throw Error("Include at least one VLESS link.");
  putSource({ title, links: text }, original);
}
$("form").onsubmit = (e) => {
  e.preventDefault();
  try {
    const title = $("nickname").value.trim();
    if ($("type").value === "links") addLinks($("links").value, title || "Pasted links", editing);
    else {
      const address = $("url").value.trim();
      const u = new URL(address);
      if (
        u.protocol !== "https:" ||
        u.username ||
        u.password ||
        u.hash ||
        /\s/.test(address)
      )
        throw Error("Enter a valid HTTPS source URL.");
      putSource({
        title: title || (u.hostname === "t.me" ? u.host + u.pathname : u.host + " · " + (sources.length + 1)),
        address,
      }, editing);
    }
    $("source").close();
    $("form").reset();
    $("type").onchange();
  } catch (err) {
    $("problem").textContent = err instanceof TypeError
      ? "Enter a valid HTTPS source URL."
      : err.message;
  }
};
$("file").onchange = async (e) => {
  const file = e.target.files[0];
  if (!file) return;
  try {
    if (file.size > 4 * 1024 * 1024) throw Error("Choose a file up to 4 MiB.");
    addLinks(await file.text(), file.name);
    notice("");
  } catch (err) {
    notice(err.message);
  }
  e.target.value = "";
};
async function copy(text) {
  if (native?.copyText) {
    native.copyText.postMessage(text);
    toast("Copied to clipboard.");
    return;
  }
  try {
    await navigator.clipboard.writeText(text);
    toast("Copied. Import from clipboard in your client.");
  } catch {
    toast("Clipboard unavailable. Use Save file instead.");
  }
}
function exportText() {
  return rows.map((r) => r.Link).join("\n") + "\n";
}
$("copy").onclick = () => copy(exportText());
function saveText(text, report = false) {
  const handler = report ? native?.saveReport : native?.saveLinks;
  if (handler) {
    handler.postMessage(text);
    return;
  }
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([text], {type: report ? "application/json" : "text/plain"}));
  link.download = report ? "diagnostics.json" : "verified.txt";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 10000);
}
$("save").onclick = () => saveText(exportText());
$("report").onclick = () => saveText(JSON.stringify(diagnostics, null, 2) + "\n", true);
$("retryAll").onclick = () => runCheck(null, -1);
const resultFilters = ["Passed", "Failed", "Unsupported"];
for (const name of resultFilters) $("tab" + name).onclick = () => selectResults(name);
function selectResults(name) {
  activeFilter = name;
  for (const filter of resultFilters)
    $("tab" + filter).setAttribute("aria-pressed", String(name === filter));
  $("verified").hidden = name !== "Passed";
  $("issues").hidden = name === "Passed";
  $("issueRows").replaceChildren();
  if (name === "Passed") return;
  const items = diagnostics.filter(d => d.Status === name);
  $("retryAll").hidden = name !== "Failed" || !batch;
  $("issueHint").textContent = !items.length ? "No " + name.toLowerCase() + " links." :
    name === "Unsupported" ? "Skipped before connecting." :
    batch ? "Retry uses the original settings and sources." : "Run a new check to apply changes.";
  for (const d of items) {
    const tr = $("issueRows").insertRow();
    for (const value of [d.ID, issueHosts[d.ID], d.Transport.toUpperCase(), d.Detail])
      tr.insertCell().textContent = value;
    if (d.Probes) {
      const note = document.createElement("small");
      note.textContent = d.Successes + "/" + d.Probes + " passed · retries " + d.Retries;
      tr.cells[3].append(note);
    }
    const action = tr.insertCell();
    if (name === "Failed" && batch) {
      const btn = document.createElement("button");
      btn.className = "link";
      btn.textContent = "Retry";
      btn.disabled = pending || !!controller;
      btn.onclick = () => runCheck(null, d.ID);
      action.append(btn);
    }
  }
}
const historyBadges = new Map();
function badgeText(h) {
  return (h.Pinned ? "Pinned · " : "") + (h.Favorite ? "★ " : "") +
    h.Score + "/100 · " + h.Checks + (h.Checks === 1 ? " check" : " checks");
}
function showResults(data, reliable, smart, network) {
  historyBadges.clear();
  rows = data;
  $("waiting").hidden = true;
  $("table").hidden = false;
  $("previous").textContent =
    (smart ? "Smart ranking · pinned first" : reliable ? "Success rate, then mean latency" : "Fastest first") +
    " · " +
    new Date().toLocaleTimeString();
  $("copy").disabled = $("save").disabled = false;
  $("rows").replaceChildren();
  rows.forEach((r, i) => {
    const tr = $("rows").insertRow();
    for (const text of [
      i + 1,
      r.Host,
      r.Transport.toUpperCase(),
      reliable ? r.Score + "% (" + r.Successes + "/3)" : "1/1",
      r.MS + " ms",
    ])
      tr.insertCell().textContent = text;
    const origin = document.createElement("small");
    origin.textContent = r.Sources.map(i => checkedSources[i].title).join(", ");
    tr.cells[1].append(origin);
    if (r.History) {
      const h = r.History;
      const details = document.createElement("button");
      details.className = "link historyScore";
      details.textContent = badgeText(h);
      historyBadges.set(h.ID, {network, details});
      details.onclick = () => openHistory(h.ID, network);
      tr.cells[1].append(details);
    }
    const btn = document.createElement("button");
    btn.className = "link";
    btn.textContent = "Copy";
    btn.onclick = () => copy(r.Link);
    tr.insertCell().append(btn);
  });
}
function update(event) {
  if (event.health) {
    event.health.forEach((h, i) => health.set(checkedSources[i], h));
    render();
  }
  if (event.scores) {
    event.scores.forEach((score, i) => scores.set(checkedSources[i], score));
    render();
  }
  if (event.diagnostics) {
    diagnostics = event.diagnostics;
    issueHosts = event.hosts;
    batch = event.batch;
    batchSources = checkedSources;
    $("report").disabled = !diagnostics.length;
    $("failedCount").textContent = failed;
    $("unsupportedCount").textContent = event.diagnostics.filter(d => d.Status === "Unsupported").length;
    $("count").textContent = event.rows.length;
    if (event.rows.length) showResults(event.rows, event.reliable, event.smart, event.network);
    else if (rows.length) $("previous").textContent = "Previous verified links · none passed this check";
    selectResults(event.rows.length ? "Passed" : failed ? "Failed" : "Unsupported");
    if (event.error || event.historyWarning) notice([event.error, event.historyWarning].filter(Boolean).join(" "));
    if (!total) {
      $("progress").value = 1;
      $("percent").textContent = "100%";
    }
    $("phase").textContent = "Complete";
    return;
  }
  if (event.error) throw Error(event.error);
  if (event.source) {
    $("phase").textContent = "Fetching " + checkedSources[event.source - 1].title;
    return;
  }
  if ("total" in event) {
    total = event.total;
    found = total + event.unsupported + (event.filtered || 0);
    $("skipped").textContent = event.unsupported;
    const reasons = Object.entries(event.reasons || {}).map(
      ([reason, count]) => count + " × " + reason,
    );
    if (event.filtered) reasons.push(event.filtered + " filtered out");
    $("reasons").hidden = !reasons.length;
    $("reasons").textContent = reasons.join(" · ");
    $("phase").textContent = "Checking";
  }
  if ("passed" in event) {
    if (event.passed) passed++;
    else failed++;
  }
  const done = passed + failed;
  $("passed").textContent = passed;
  $("failed").textContent = failed;
  $("done").textContent = found + (found === 1 ? " link" : " links") + " found · " + done + " of " + total + " checked";
  $("progress").value = total ? done / total : 0;
  $("percent").textContent = Math.floor($("progress").value * 100) + "%";
}
$("run").onclick = () => runCheck();
async function runCheck(only, retry = 0) {
  if (retry && (!batch || controller || pending)) return;
  if (controller) {
    controller.abort();
    return;
  }
  if (!collectionValid()) return;
  const chosen = only ? [only] : sources.filter((s) => s.selected);
  const named = chosen.filter(s => s.name);
  const remote = chosen.filter(s => s.address);
  const groups = chosen.filter(s => s.links);
  checkedSources = retry ? batchSources : [...named, ...remote, ...groups];
  if (!retry) for (const s of chosen) scores.delete(s);
  const body = JSON.stringify(retry ? {Retry: retry, Batch: batch} : {
    intervals: [...named, ...remote].map(s => s.minutes || 0),
    forceFetch: !!only,
    names: named.map(s => s.name),
    extra: remote.map(s => s.address),
    groups: groups.map(s => s.links),
    ...options(),
  });
  controller = new AbortController();
  clearTimeout(nextTimer);
  if (auto) $("state").textContent = "Refreshing";
  render();
  $("run").textContent = "Stop check";
  $("run").className = "primary stop";
  if (rows.length)
    $("previous").textContent = "Showing the last successful check";
  passed = failed = 0;
  update({ total: 0, unsupported: 0 });
  notice("");
  try {
    const res = await fetch("/api/check", {
      method: "POST",
      headers: { ...headers, "Content-Type": "application/json" },
      body,
      signal: controller.signal,
    });
    if (!res.ok) throw Error(await res.text());
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    let pending = "";
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      const lines = (pending + value).split("\n");
      pending = lines.pop();
      for (const line of lines) update(JSON.parse(line));
    }
    if ($("phase").textContent !== "Complete")
      throw Error("Connection interrupted.");
  } catch (err) {
    $("phase").textContent = controller.signal.aborted
      ? "Stopped"
      : "Incomplete";
    if (!controller.signal.aborted)
      notice(err instanceof SyntaxError ? "Invalid response." : err.message);
  } finally {
    controller = null;
    $("controls").disabled = false;
    $("run").className = "primary";
    $("run").textContent = "Run check";
    sync();
    scheduleNext();
  }
};
async function init() {
  try {
    const [names, channels] = await Promise.all([api("sources"), api("defaults")]);
    defaultChannels = channels;
    updateInfo(await api("version"));
    saved = await api("settings").catch(err => { notice(err.message); return null; });
    $("checkReleases").checked = !saved?.DisableUpdateChecks;
    $("plaintext").checked = saved?.AllowPlaintext ?? true;
    const items = saved?.Sources || [];
    sources = names.map((name) => ({
      title: name,
      name,
      minutes: items.find(s => s.name === name)?.minutes || 0,
      selected: items.find(s => s.name === name)?.selected ?? !saved,
    }));
    sources.push(...items.filter(s => !s.name));
    if (!saved && !names.length) sources = defaultChannels.map(s => ({ ...s }));
    if (saved) {
      $("telegramLimit").value = saved.TelegramLimit || 10;
      $("cacheMinutes").value = saved.CacheMinutes ?? 180;
      $("strictSources").checked = !!saved.StrictSources;
      $("timeout").value = saved.Timeout;
      $("workers").value = saved.Concurrency;
      $("ranking").value = saved.Smart ? "smart" : saved.Reliability ? "reliable" : "speed";
      $("historyDays").value = saved.HistoryDays || (saved.Smart ? 30 : 0);
      $("network").value = saved.Network || "";
      $("transport").value = saved.Transport;
      $("endpoint").value = saved.Endpoint || "";
      $("retries").value = saved.Retries || 0;
      $("autoUpdate").checked = !!saved.AutoUpdate;
      $("minutes").value = saved.Minutes;
      $("mode").value = saved.Auto ? "window" : "manual";
      auto = saved.Auto;
      if (items.some(s => s.name && s.selected && !names.includes(s.name))) {
        auto = false;
        notice("A saved source is missing from the source file. Review your selection before scheduling.");
      }
    }
    scheduleInfo();
    await pollService();
    if (stableBuild && !saved?.DisableUpdateChecks && !restartRequired) {
      scheduleUpdateCheck();
      if (canUpdate && saved?.AutoUpdate && !running) {
        $("state").textContent = "Checking updates";
        await checkUpdate(true, true);
        $("state").textContent = "Manual";
      } else {
        void checkUpdate(false, true);
      }
    }
    render();
    scheduleNext(true);
  } catch {
    notice("Session unavailable. Restart configrelay gui.");
  }
}
$("ranking").onchange = () => {
  if ($("ranking").value === "smart" && !+$("historyDays").value)
    $("historyDays").value = "30";
};
$("historyDays").onchange = () => {
  if (!+$("historyDays").value && $("ranking").value === "smart") $("ranking").value = "speed";
};

let pastChecks = [], historyNetwork = "", historyLimit = 30, historyRequest = 0;
function historyButton(h, field, label) {
  const button = document.createElement("button");
  button.textContent = label;
  button.setAttribute("aria-pressed", String(h[field]));
  button.onclick = () => loadHistory("PATCH", { ID: h.ID, [field]: !h[field] });
  return button;
}
function latencyChart(values) {
  const canvas = document.createElement("canvas");
  canvas.width = 480;
  canvas.height = 78;
  const ctx = canvas.getContext("2d");
  const max = Math.max(1, ...values);
  const samples = [...values].reverse();
  canvas.setAttribute("role", "img");
  canvas.title = samples.map(ms => ms < 0 ? "Failed" : ms + " ms").join(" · ");
  canvas.setAttribute("aria-label", canvas.title);
  samples.forEach((value, i) => {
    const height = value < 0 ? 9 : Math.max(4, value / max * 74);
    ctx.fillStyle = value < 0 ? "#ba4848" : "#128578";
    ctx.fillRect(i * 20, canvas.height - height, 15, height);
  });
  return canvas;
}
function renderHistory() {
  const term = $("historySearch").value.trim().toLowerCase();
  const field = $("historyFilter").value;
  const matches = pastChecks.filter(h => (!field || h[field]) &&
    (h.Host.toLowerCase().includes(term) || h.ID.includes(term)));
  $("historyStatus").textContent = matches.length ? matches.length + (matches.length === 1 ? " matching link" : " matching links") :
    pastChecks.length ? "No matching links." : "No recorded checks for this network.";
  $("moreHistory").hidden = matches.length <= historyLimit;
  $("clearHistory").disabled = !pastChecks.length;
  $("historyList").replaceChildren();
  const rate = value => value < 0 ? "—" : value + "%";
  for (const h of matches.slice(0, historyLimit)) {
    const card = document.createElement("article");
    const title = document.createElement("strong");
    title.textContent = h.Host + " · " + h.Transport.toUpperCase() + " · " + h.ID.slice(0, 8);
    const score = document.createElement("b");
    score.textContent = h.Score + "/100";
    const line = document.createElement("div");
    line.className = "line";
    line.append(title, score);
    const stats = document.createElement("p");
    stats.textContent = "24h " + rate(h.Day) + " · 7d " + rate(h.Week) + " · " +
      h.Passed + "/" + h.Checks + " passed · Streak " + h.Streak;
    const latest = document.createElement("p");
    latest.textContent = "Latest " + (h.Recent[0] < 0 ? "failed" : h.Recent[0] + " ms") +
      " · Average " + (h.Passed ? h.MeanMS + " ms" : "—") +
      " · Last success " + (h.LastSuccess ? new Date(h.LastSuccess).toLocaleString() : "never");
    const controls = document.createElement("div");
    controls.className = "historyTools";
    controls.append(latencyChart(h.Recent), historyButton(h, "Favorite", h.Favorite ? "★ Favorite" : "☆ Favorite"),
      historyButton(h, "Pinned", h.Pinned ? "Unpin" : "Pin"));
    card.append(line, stats, latest, controls);
    $("historyList").append(card);
  }
}
async function loadHistory(method = "GET", data) {
  const request = ++historyRequest;
  $("historyStatus").textContent = "Loading history…";
  $("confirmHistory").hidden = true;
  try {
    const items = await api("history?network=" + encodeURIComponent(historyNetwork), method, data);
    if (request !== historyRequest) return;
    pastChecks = items;
    const updated = new Map(items.map(h => [h.ID, h]));
    for (const [id, badge] of historyBadges) {
      if ((badge.network?.toLowerCase() || "default") !== (historyNetwork.toLowerCase() || "default")) continue;
      const h = updated.get(id);
      badge.details.hidden = !h;
      if (h) badge.details.textContent = badgeText(h);
    }
    renderHistory();
  } catch (err) {
    if (request === historyRequest) $("historyStatus").textContent = err.message;
  }
}
function openHistory(id = "", network = $("network").value.trim()) {
  historyNetwork = network;
  $("historyProfile").textContent = "Network profile · " + (historyNetwork || "Default");
  $("historySearch").value = id;
  $("historyFilter").value = "";
  historyLimit = 30;
  pastChecks = [];
  $("historyList").replaceChildren();
  $("clearHistory").disabled = true;
  $("moreHistory").hidden = true;
  $("historyDialog").showModal();
  loadHistory();
}
$("openHistory").onclick = () => openHistory();
$("closeHistory").onclick = () => $("historyDialog").close();
$("reloadHistory").onclick = () => loadHistory();
$("historyFilter").onchange = $("historySearch").oninput = () => { historyLimit = 30; renderHistory(); };
$("moreHistory").onclick = () => { historyLimit += 30; renderHistory(); };
$("clearHistory").onclick = () => { $("confirmHistory").hidden = false; };
$("keepHistory").onclick = () => { $("confirmHistory").hidden = true; };
$("deleteHistory").onclick = () => loadHistory("DELETE");

init();

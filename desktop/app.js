const $ = (id) => document.getElementById(id);
const token = location.hash.slice(1) || sessionStorage.getItem("session");
if (token) sessionStorage.setItem("session", token);
history.replaceState(null, "", "/");
const headers = { "X-Session": token };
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
    Timeout: +$("timeout").value,
    Transport: $("transport").value,
    AllowPlaintext: $("plaintext").checked,
    Reliability: $("ranking").value === "reliable",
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
    statusTimer = setTimeout(pollService, 5000);
  } else if (!auto) $("state").textContent = "Manual";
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
    for (const id of ["timeout", "workers", "minutes"])
      if (!$(id).reportValidity()) return;
    if ($("mode").value !== "manual" && !sources.some(s => s.selected))
      return notice("Select a source before scheduling checks.");
  }
  pending = true;
  sync();
  notice("");
  try {
    if (action === "stop") {
      backgroundStatus(await api("service/stop", "POST"));
      toast("Background service stopped.");
    } else if (action === "forget") {
      await api("settings", "DELETE");
      changed();
      saved = null;
      $("mode").value = "manual";
      scheduleInfo();
      $("state").textContent = "Manual";
      toast("Saved settings removed. Current sources stay in this window.");
    } else {
      const state = { ...options(), Sources: sources, Minutes: +$("minutes").value, Auto: $("mode").value === "window" };
      await api("settings", "PUT", state);
      saved = state;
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
function sync() {
  const any = sources.some((s) => s.selected);
  $("run").disabled = pending || (!controller && !any);
  $("controls").disabled = $("preferences").disabled = pending || !!controller;
  $("forget").disabled = !saved;
  $("stopService").disabled = pending || !!controller;
  $("all").hidden = sources.length < 2;
  $("all").textContent = sources.every((s) => s.selected)
    ? "Clear all"
    : "Select all";
  $("empty").hidden = !!sources.length;
}
function render() {
  $("sources").replaceChildren();
  for (const s of sources) {
    const label = document.createElement("label");
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = s.selected;
    box.onchange = () => {
      s.selected = box.checked;
      sync();
    };
    label.append(box, s.title);
    if (!s.name) {
      const remove = document.createElement("button");
      remove.className = "link";
      remove.textContent = "×";
      remove.setAttribute("aria-label", "Remove " + s.title);
      remove.onclick = (e) => {
        e.preventDefault();
        changed();
        sources = sources.filter((x) => x !== s);
        render();
      };
      label.append(remove);
    }
    $("sources").append(label);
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
$("add").onclick = () => {
  $("problem").textContent = "";
  $("source").showModal();
};
$("cancel").onclick = () => $("source").close();
$("type").onchange = () => {
  $("paste").hidden = $("type").value === "url";
  $("address").hidden = !$("paste").hidden;
};
function addLinks(text, title) {
  if (!/^\s*vless\\?:\/\//im.test(text))
    throw Error("Include at least one VLESS link.");
  changed();
  sources.push({ title, links: text, selected: true });
  render();
}
$("form").onsubmit = (e) => {
  e.preventDefault();
  try {
    if ($("type").value === "links") addLinks($("links").value, "Pasted links");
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
        throw Error();
      changed();
      sources.push({
        title: u.hostname === "t.me" ? u.host + u.pathname : u.host + " · " + (sources.length + 1),
        address,
        selected: true,
      });
      render();
    }
    $("source").close();
    $("form").reset();
    $("type").onchange();
  } catch (err) {
    $("problem").textContent = $("paste").hidden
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
$("save").onclick = () => {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([exportText()], { type: "text/plain" }),
  );
  link.download = "verified.txt";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 10000);
};
function showResults(data) {
  rows = data;
  const reliable = $("ranking").value === "reliable";
  $("count").textContent = rows.length;
  $("waiting").hidden = true;
  $("table").hidden = false;
  $("previous").textContent =
    (reliable ? "Success rate, then mean latency" : "Fastest first") +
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
      r.Successes + (reliable ? "/3" : "/1"),
      r.MS + " ms",
    ])
      tr.insertCell().textContent = text;
    const btn = document.createElement("button");
    btn.className = "link";
    btn.textContent = "Copy";
    btn.onclick = () => copy(r.Link);
    tr.insertCell().append(btn);
  });
}
function update(event) {
  if (event.error) throw Error(event.error);
  if (event.rows) {
    showResults(event.rows);
    $("phase").textContent = "Complete";
    return;
  }
  if (event.source) {
    $("phase").textContent = "Fetching " + event.source + " of " + event.count;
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
$("run").onclick = async () => {
  if (controller) {
    controller.abort();
    return;
  }
  for (const id of ["workers", "timeout"])
    if (!$(id).reportValidity() || !$(id).value) return;
  const chosen = sources.filter((s) => s.selected);
  const body = JSON.stringify({
    names: chosen.map((s) => s.name).filter(Boolean),
    extra: chosen.map((s) => s.address).filter(Boolean),
    links: chosen
      .map((s) => s.links)
      .filter(Boolean)
      .join("\n"),
    ...options(),
  });
  controller = new AbortController();
  clearTimeout(nextTimer);
  if (auto) $("state").textContent = "Refreshing";
  sync();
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
    const names = await api("sources");
    saved = await api("settings").catch(err => { notice(err.message); return null; });
    const items = saved?.Sources || [];
    sources = names.map((name) => ({
      title: name,
      name,
      selected: items.find(s => s.name === name)?.selected ?? !saved,
    }));
    sources.push(...items.filter(s => !s.name));
    if (saved) {
      $("timeout").value = saved.Timeout;
      $("workers").value = saved.Concurrency;
      $("ranking").value = saved.Reliability ? "reliable" : "speed";
      $("transport").value = saved.Transport;
      $("plaintext").checked = saved.AllowPlaintext;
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
    render();
    scheduleNext(true);
  } catch {
    notice("Session unavailable. Restart configrelay gui.");
  }
}
init();

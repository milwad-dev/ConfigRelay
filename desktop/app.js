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
  $("run").disabled = !controller && !any;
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
    timeout: +$("timeout").value,
    transport: $("transport").value,
    allowPlaintext: $("plaintext").checked,
    reliability: $("ranking").value === "reliable",
    concurrency: +$("workers").value,
  });
  controller = new AbortController();
  $("controls").disabled = true;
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
  }
};
async function init() {
  try {
    const res = await fetch("/api/sources", { headers });
    if (!res.ok) throw Error();
    sources = (await res.json()).map((name) => ({
      title: name,
      name,
      selected: true,
    }));
    $("controls").disabled = false;
    render();
  } catch {
    notice("Session unavailable. Restart configrelay gui.");
  }
}
init();

import { repo } from "./releases";
const menu = document.getElementById("menu")!;
const nav = document.getElementById("nav")!;
function toggleMenu(open: boolean) {
  nav.classList.toggle("open", open);
  menu.setAttribute("aria-expanded", String(open));
}
menu.onclick = () => toggleMenu(!nav.classList.contains("open"));
nav.onclick = () => toggleMenu(false);
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") toggleMenu(false);
});
document.getElementById("theme")!.onclick = () => {
  const mode =
    document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  document.documentElement.dataset.theme = mode;
  try {
    localStorage.setItem("theme", mode);
  } catch {}
};
for (const step of document.querySelectorAll<HTMLButtonElement>(
  "[data-step]",
)) {
  step.onclick = () => {
    document
      .querySelectorAll("[data-step]")
      .forEach((item) =>
        item.setAttribute("aria-pressed", String(item === step)),
      );
    document
      .querySelectorAll<HTMLElement>("[data-shot]")
      .forEach(
        (item) => (item.hidden = item.dataset.shot !== step.dataset.step),
      );
  };
}
const ua = navigator.userAgent;
const platform =
  /Android|iPhone|iPad|iPod/.test(ua) ||
  (navigator.maxTouchPoints > 1 && /Macintosh/.test(ua))
    ? null
    : /Windows/.test(ua)
      ? "Windows"
      : /Macintosh/.test(ua)
        ? "macOS"
        : /Linux/.test(ua)
          ? "Linux"
          : null;
if (platform) {
  const card = document.querySelector<HTMLElement>(
    `[data-platform="${platform}"]`,
  )!;
  card.classList.add("recommended");
  const button = document.querySelector<HTMLAnchorElement>("#primary")!;
  button.querySelector("span")!.textContent = "Download for " + platform;
  // macOS ships a universal binary. Other platforms require a CPU choice.
  if (platform === "macOS") button.href = card.querySelector("a")!.href;
  else if (matchMedia("(max-width:767px)").matches) card.style.order = "-1";
}
type Release = {
  id: number;
  tag_name: string;
  published_at: string;
  prerelease: boolean;
  draft: boolean;
  assets: { name: string; download_count: number }[];
};

async function metadata(path: string) {
  const response = await fetch(
    "https://api.github.com/repos/milwad-dev/ConfigRelay" + path,
    {
      credentials: "omit",
      referrerPolicy: "no-referrer",
      signal: AbortSignal.timeout(12000),
    },
  );
  if (!response.ok) throw Error("GitHub metadata unavailable");
  return response;
}
const el = (id: string) => document.getElementById(id)!;
const format = (n: number) => n.toLocaleString("en-US");
function metric(id: string, value: string) {
  el(id).textContent = value;
  el(id).parentElement!.hidden = false;
}

async function history() {
  const releases = new Map<number, Release>();
  for (let page = 1; ; page++) {
    const response = await metadata("/releases?per_page=100&page=" + page);
    const batch: Release[] = await response.json();
    for (const release of batch) {
      if (!release.draft && release.published_at)
        releases.set(release.id, release);
    }
    if (
      !response.headers.get("link")?.includes('rel="next"') &&
      batch.length < 100
    )
      break;
  }
  const counts = { macOS: 0, Windows: 0, Linux: 0, Other: 0 };
  const versions = [...releases.values()]
    .sort((a, b) => Date.parse(b.published_at) - Date.parse(a.published_at))
    .map((release) => {
      let downloads = 0;
      for (const { name, download_count } of release.assets) {
        if (!/\.(zip|dmg)$/i.test(name)) continue;
        const os = /macos|darwin/i.test(name)
          ? "macOS"
          : /windows/i.test(name)
            ? "Windows"
            : /linux/i.test(name)
              ? "Linux"
              : "Other";
        counts[os] += download_count;
        downloads += download_count;
      }
      return { release, downloads };
    });
  const total = versions.reduce((sum, v) => sum + v.downloads, 0);
  for (const [os, value] of Object.entries(counts)) {
    const row = document.querySelector<HTMLElement>('[data-os="' + os + '"]')!;
    row.hidden = os === "Other" && !value;
    row.querySelector("b")!.textContent = format(value);
    row.querySelector<HTMLElement>(".track div")!.style.width =
      (total ? (100 * value) / total : 0) + "%";
  }
  const more = el("moreReleases");
  let index = 0;
  function showNext() {
    for (const { release, downloads } of versions.slice(index, index + 5)) {
      const item = document.createElement("li");
      const link = document.createElement("a");
      link.href =
        repo + "/releases/tag/" + encodeURIComponent(release.tag_name);
      const label = document.createElement("span");
      const name = document.createElement("b");
      name.textContent =
        release.tag_name + (release.prerelease ? " · Pre-release" : "");
      const date = document.createElement("time");
      date.dateTime = release.published_at;
      date.textContent = new Date(release.published_at).toLocaleDateString(
        "en-US",
        { dateStyle: "medium", timeZone: "UTC" },
      );
      const count = document.createElement("small");
      count.textContent =
        format(downloads) +
        (downloads === 1 ? " download" : " downloads") +
        " ↗";
      label.append(name, date);
      link.append(label, count);
      item.append(link);
      el("versions").append(item);
      index++;
    }
    more.hidden = index >= versions.length;
  }
  more.onclick = showNext;
  showNext();
  metric("total", format(total));
  el("history").hidden = false;
}
history().catch(() => {
  el("unavailable").hidden = false;
});

// GitHub decides which stable release the installer links point to.
metadata("/releases/latest")
  .then((r) => r.json())
  .then((release: Release) => {
    if (release.draft || release.prerelease || !release.tag_name) return;
    el("release").textContent = release.tag_name;
    metric("stable", release.tag_name);
    el("downloadStats").textContent = release.tag_name + " · ";
  })
  .catch(() => {});
metadata("")
  .then((r) => r.json())
  .then((data) => {
    if (!Number.isInteger(data.stargazers_count)) return;
    const count = format(data.stargazers_count);
    metric("starCount", count);
    el("stars").querySelector("span")!.textContent = count;
    el("stars").hidden = false;
  })
  .catch(() => {});

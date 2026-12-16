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
async function metadata(path: string) {
  const response = await fetch(
    "https://api.github.com/repos/milwad-dev/ConfigRelay" + path,
    { credentials: "omit", referrerPolicy: "no-referrer" },
  );
  if (!response.ok) throw Error();
  return response.json();
}
// Optional live metadata. All download links work even when GitHub's API is unavailable.
metadata("/releases/latest")
  .then((data) => {
    if (!/^v\d+\.\d+\.\d+$/.test(data.tag_name)) return;
    document.querySelector("#release")!.textContent = data.tag_name;
    const count = data.assets
      .filter((asset: { name: string }) => /\.(zip|dmg)$/.test(asset.name))
      .reduce(
        (n: number, asset: { download_count: number }) =>
          n + asset.download_count,
        0,
      );
    document.querySelector("#downloadStats")!.textContent =
      data.tag_name +
      " · " +
      count.toLocaleString() +
      " downloads of this release · ";
  })
  .catch(() => {});
metadata("")
  .then((data) => {
    if (!Number.isInteger(data.stargazers_count)) return;
    const stars = document.querySelector<HTMLElement>("#stars")!;
    stars.querySelector("span")!.textContent =
      data.stargazers_count.toLocaleString();
    stars.hidden = false;
  })
  .catch(() => {});

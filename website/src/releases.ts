export const repo = "https://github.com/milwad-dev/ConfigRelay";
export const latest = repo + "/releases/latest";
export const download = (asset: string) => latest + "/download/" + asset;
export const installers = [
  {
    platform: "macOS",
    files: [
      ["Universal DMG", "ConfigRelay-macOS.dmg"],
      ["Universal ZIP", "ConfigRelay-macOS.zip"],
    ],
  },
  ...["Windows", "Linux"].map((platform) => ({
    platform,
    files: ["amd64", "arm64"].map((arch) => [
      arch === "amd64" ? "x64 ZIP" : "ARM64 ZIP",
      `ConfigRelay-Desktop-${platform.toLowerCase()}-${arch}.zip`,
    ]),
  })),
];

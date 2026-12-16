import { defineConfig } from "astro/config";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  site: "https://milwad-dev.github.io",
  base: "/ConfigRelay",
  trailingSlash: "always",
  vite: { plugins: [tailwindcss()] },
});

import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Build for homelab-lite. deploy/lite/build.sh compresses the files afterwards.
export default defineConfig({
  root: fileURLToPath(new URL(".", import.meta.url)),
  plugins: [
    {
      name: "lite-text",
      enforce: "pre",
      resolveId: (id) => (/(^|\/)i18n\/index(\.ts)?$/.test(id) ? fileURLToPath(new URL("./i18n.ts", import.meta.url)) : null),
    },
    react(),
    tailwindcss(),
  ],
  build: { outDir: "../dist-lite", emptyOutDir: true, assetsInlineLimit: 0, modulePreload: { polyfill: false } },
});

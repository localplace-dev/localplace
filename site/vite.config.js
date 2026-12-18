import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { resolve } from "node:path";

// The pages carry a strict Content-Security-Policy (no inline styles, no
// connections). The dev server needs both (injected CSS, live reload), so
// the policy is left out while developing and kept in every build.
const devWithoutCSP = {
  name: "dev-without-csp",
  apply: "serve",
  transformIndexHtml: (html) => html.replace(/<meta http-equiv="Content-Security-Policy"[^>]*>\s*/i, ""),
};

export default defineConfig({
  plugins: [react(), devWithoutCSP],
  build: {
    outDir: "dist",
    assetsInlineLimit: 0, // keep everything as files so the CSP can stay 'self' only
    modulePreload: { polyfill: false },
    rollupOptions: {
      input: {
        main: resolve(import.meta.dirname, "index.html"),
        pro: resolve(import.meta.dirname, "pro/index.html"),
        privvy: resolve(import.meta.dirname, "privvy/index.html"),
        features: resolve(import.meta.dirname, "features/index.html"),
      },
    },
  },
});

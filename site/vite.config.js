import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { resolve } from "node:path";

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "dist",
    assetsInlineLimit: 0, // keep everything as files so the CSP can stay 'self' only
    modulePreload: { polyfill: false },
    rollupOptions: {
      input: {
        main: resolve(import.meta.dirname, "index.html"),
        pro: resolve(import.meta.dirname, "pro/index.html"),
        privvy: resolve(import.meta.dirname, "privvy/index.html"),
      },
    },
  },
});

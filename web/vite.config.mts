import { readFileSync, writeFileSync } from "node:fs";
import { gzipSync, gunzipSync } from "node:zlib";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { resolve } from "path";
import { defineConfig } from "vite";

let devProxyServer = "http://localhost:8081";
if (process.env.DEV_PROXY_SERVER && process.env.DEV_PROXY_SERVER.length > 0) {
  console.log("Use devProxyServer from environment: ", process.env.DEV_PROXY_SERVER);
  devProxyServer = process.env.DEV_PROXY_SERVER;
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: "precompress-static-assets",
      apply: "build",
      // Vite replaces preload markers after generateBundle. Always compress
      // the exact bytes on disk, after all chunk transformations have run.
      writeBundle({ dir }, bundle) {
        if (!dir) return;
        for (const name of Object.keys(bundle)) {
          if (!/\.(js|css)$/.test(name)) continue;
          const destination = resolve(dir, name);
          const source = readFileSync(destination);
          if (source.includes("__VITE_PRELOAD__")) this.error(`Unresolved preload in ${name}`);
          if (source.length < 4096) continue;
          const compressed = gzipSync(source, { level: 9 });
          if (!gunzipSync(compressed).equals(source)) this.error(`Invalid gzip in ${name}`);
          writeFileSync(`${destination}.gz`, compressed);
        }
      },
    },
  ],
  server: {
    host: "0.0.0.0",
    port: 3001,
    proxy: {
      "^/api/v1/sse": {
        target: devProxyServer,
        xfwd: true,
        // SSE requires no response buffering and longer timeout.
        timeout: 0,
      },
      "^/api": {
        target: devProxyServer,
        xfwd: true,
      },
      "^/memos.api.v1": {
        target: devProxyServer,
        xfwd: true,
      },
      "^/file": {
        target: devProxyServer,
        xfwd: true,
      },
    },
  },
  resolve: {
    alias: {
      "@/": `${resolve(__dirname, "src")}/`,
    },
  },
  build: {
    rollupOptions: {
      output: {
        // Leave Leaflet and Mermaid behind their dynamic imports. Grouping
        // them manually also pulls shared dependencies into their chunks.
        manualChunks: {
          "utils-vendor": ["dayjs", "lodash-es"],
        },
      },
    },
  },
});

import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

/**
 * Vite 3's default build target. Vite 8 defaults to Safari 16.4, but the app
 * still runs in older system web views (WKWebView on macOS, WebKitGTK on Linux),
 * so the output keeps the syntax floor the app has always shipped with.
 */
const LEGACY_BUILD_TARGET = ["es2020", "edge88", "firefox78", "chrome87", "safari14"];

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react()],
  build: {
    target: LEGACY_BUILD_TARGET,
  },
  // wails3 dev proxies to 127.0.0.1; "localhost" can resolve to IPv6 only.
  server: {
    host: "127.0.0.1",
  },
});

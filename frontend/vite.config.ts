import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";

// Target macOS 12.4's WKWebView (Safari 15.x). Do not rely on Vite's default
// "baseline-widely-available" target, which is newer than the target machine.
export default defineConfig({
  build: {
    target: "safari15",
    cssTarget: "safari15",
  },
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [vue(), wails("./bindings")],
});

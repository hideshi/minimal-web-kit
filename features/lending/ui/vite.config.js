// 試作 E3: src/main.jsx を、1本のファイル ../static/lending-solid.js に組み立てる（読み込みは defer の通常の script）
import { defineConfig } from "vite";
import solidPlugin from "@solidjs/vite-plugin";

export default defineConfig({
  plugins: [solidPlugin()],
  define: { "process.env.NODE_ENV": JSON.stringify("production") },
  build: {
    outDir: "../static",
    emptyOutDir: false,
    lib: {
      entry: "src/main.jsx",
      formats: ["iife"],
      name: "LendingSolid",
      fileName: () => "lending-solid.js",
    },
    minify: true,
    sourcemap: false,
  },
});

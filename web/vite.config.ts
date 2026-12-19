import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { copyFileSync, mkdirSync, writeFileSync } from "node:fs";

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: "server-assets",
      writeBundle({ dir }) {
        if (!dir?.endsWith("/dist")) return;
        writeFileSync("dist/.keep", "\n");
        // Keep Swagger out of both the application bundle and public R2 assets.
        mkdirSync("dist/docs", { recursive: true });
        copyFileSync("../docs/openapi.yaml", "dist/docs/openapi.yaml");
        for (const name of [
          "swagger-ui-bundle.js",
          "swagger-ui.css",
          "swagger-ui-bundle.js.LICENSE.txt",
          "LICENSE",
          "NOTICE",
        ]) {
          copyFileSync(
            `node_modules/swagger-ui-dist/${name}`,
            `dist/docs/${name}`,
          );
        }
      },
    },
  ],
});

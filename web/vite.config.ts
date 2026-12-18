import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { writeFileSync } from "node:fs";

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: "embed-placeholder",
      writeBundle({ dir }) {
        if (!dir?.endsWith("/dist")) return;
        writeFileSync("dist/.keep", "\n");
      },
    },
  ],
});

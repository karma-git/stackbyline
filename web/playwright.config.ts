import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "e2e",
  use: {
    baseURL: process.env.TEST_ORIGIN || "http://localhost:3000",
    launchOptions: { executablePath: process.env.CHROMIUM },
  },
  workers: 1,
  projects: [
    { name: "desktop", use: { viewport: { width: 1440, height: 960 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 } } },
  ],
});

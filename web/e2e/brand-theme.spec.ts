import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

test.skip(
  process.env.TEST_BRAND_THEME !== "1",
  "Requires the branding fixture",
);

test("local branding survives theme changes without third-party requests", async ({
  page,
  baseURL,
}, testInfo) => {
  const external: string[] = [];
  await page.route("**/*", (route) => {
    const url = new URL(route.request().url());
    if (url.origin === new URL(baseURL!).origin) return route.continue();
    external.push(url.href);
    return route.abort();
  });
  await page.emulateMedia({ colorScheme: "light" });
  const response = await page.goto("/");
  const csp = response!.headers()["content-security-policy"];
  expect(csp).toContain("font-src 'self'");
  expect(csp).not.toContain("://");
  const icon = await page.request.get("/brand/favicon");
  expect(icon.headers()["content-type"]).toBe("image/svg+xml");
  expect(icon.headers()["content-security-policy"]).toContain(
    "default-src 'none'",
  );
  expect(icon.headers()["x-content-type-options"]).toBe("nosniff");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(page.locator("header .brand img")).toHaveJSProperty(
    "complete",
    true,
  );
  expect(
    await page
      .locator("header .brand img")
      .evaluate((img: HTMLImageElement) => img.naturalWidth),
  ).toBeGreaterThan(0);
  await expect(page.locator("body")).toHaveCSS("font-family", /Company Sans/);
  expect(
    await page.evaluate(async () => {
      await document.fonts.ready;
      return [...document.fonts].some(
        (face) =>
          face.family.includes("Company Sans") && face.status === "loaded",
      );
    }),
  ).toBe(true);

  const root = page.locator("html");
  const accent = "rgb(255, 222, 2)";
  const write = page.getByRole("link", { name: "Write" });
  const latest = page.getByRole("link", { name: "Latest", exact: true });
  for (const mode of ["light", "dark"]) {
    if (mode === "dark") {
      await page.getByRole("button", { name: "Theme" }).click();
      await page.getByRole("menuitemradio", { name: "Dark" }).click();
      await page.reload();
    }
    await expect(root).toHaveAttribute("data-theme", mode);
    await expect(root).toHaveCSS(
      "background-color",
      mode === "light" ? "rgb(248, 249, 249)" : "rgb(7, 10, 12)",
    );
    const link = mode === "light" ? "rgb(17, 114, 204)" : accent;
    await expect(latest).toHaveCSS("color", link);
    await expect(page.locator(".feed-card h2 a").first()).toHaveCSS(
      "color",
      link,
    );
    await expect(page.locator(".tags a").first()).toHaveCSS("color", link);
    await expect(write).toHaveCSS("background-color", accent);
    await expect(write).toHaveCSS("color", "rgb(0, 0, 0)");
    expect(
      await root.evaluate((el) => {
        const style = getComputedStyle(el, "::selection");
        return [style.backgroundColor, style.color];
      }),
    ).toEqual([accent, "rgb(0, 0, 0)"]);
    await expect(page.locator(".feed-card").first()).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath(mode + ".png") });
    const result = await new AxeBuilder({ page })
      .withRules(["color-contrast"])
      .analyze();
    expect(
      result.violations.flatMap((v) => v.nodes.map((n) => n.failureSummary)),
    ).toEqual([]);
  }
  await page.goto("/docs");
  await expect(page.locator(".download")).toHaveCSS("color", accent);
  await expect(page.locator(".brand")).toHaveCSS("font-family", /Company Sans/);
  expect(external).toEqual([]);
});

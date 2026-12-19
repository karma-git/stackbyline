import { test, expect } from "@playwright/test";
import { readFileSync } from "node:fs";
import { parse } from "yaml";

test("Swagger UI serves this build's API and only executes GET requests", async ({
  page,
  baseURL,
}) => {
  const spec = parse(readFileSync("../docs/openapi.yaml", "utf8"));
  const operations = Object.values(spec.paths).flatMap((path) =>
    Object.keys(path as object).filter((key) =>
      /^(get|post|delete|put|patch)$/.test(key),
    ),
  );
  const external: string[] = [];
  await page.route("**/*", (route) => {
    const req = route.request();
    if (new URL(req.url()).origin !== new URL(baseURL!).origin) {
      external.push(req.url());
      return route.abort();
    }
    return route.continue();
  });
  await page.goto("/docs?url=https://ignored.invalid/api.yaml");
  await expect(page.locator(".opblock")).toHaveCount(operations.length);
  const get = page.locator(
    '.opblock-get:has(.opblock-summary-path[data-path="/api/me"])',
  );
  await get.locator(".opblock-summary-control").click();
  await get.getByRole("button", { name: "Try it out" }).click();
  await get.getByRole("button", { name: "Execute" }).click();
  await expect(
    get.locator(".live-responses-table .response-col_status").last(),
  ).toHaveText("200");
  const write = page.locator(
    '.opblock-put:has(.opblock-summary-path[data-path="/api/me"])',
  );
  await write.locator(".opblock-summary-control").click();
  await expect(write.locator(".opblock-body")).toBeVisible();
  await expect(write.getByRole("button", { name: "Try it out" })).toHaveCount(
    0,
  );
  expect(external).toEqual([]);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
});

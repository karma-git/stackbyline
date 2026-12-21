import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

test.skip(
  process.env.TEST_MINIMAL !== "1",
  "Requires the minimal demo profile",
);

test("private article and people search work without optional controls or external requests", async ({
  page,
  baseURL,
}, info) => {
  const unexpected: string[] = [];
  page.on("pageerror", (e) => unexpected.push(e.message));
  await page.route("**/*", (route) => {
    const url = new URL(route.request().url());
    if (
      url.origin !== new URL(baseURL!).origin ||
      /^\/api\/(reader|git|follow|endorse|comments|translations|jobs)\b/.test(
        url.pathname,
      ) ||
      /\/(speech|translation|vote|comments)$/.test(url.pathname)
    ) {
      unexpected.push(url.toString());
      return route.abort();
    }
    return route.continue();
  });
  const response = await page.goto("/");
  expect(response?.headers()["content-security-policy"]).not.toContain("://");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(
    page.getByRole("heading", { name: "Articles", exact: true }),
  ).toBeVisible();
  await expect(page.locator(".feed-card").first()).toBeVisible();
  await expect(
    page.locator(
      ".tabs, .reactions a, [title='Helpful'], [title='Appreciations']",
    ),
  ).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Follow/ })).toHaveCount(0);
  await expect(
    page.getByText(/My topics|Explore topics|Public RSS|Translations/),
  ).toHaveCount(0);
  if (process.env.MINIMAL_QA)
    await page.screenshot({
      path: process.env.MINIMAL_QA + "-" + info.project.name + ".png",
    });
  const input = page.getByRole("textbox", { name: /Search articles/ });
  await input.fill("Karpenter");
  await input.press("Enter");
  await page
    .getByRole("link", { name: "Running Karpenter in production" })
    .click();
  await expect(page.locator(".reader h1")).toBeVisible();
  await expect(
    page.locator("#discussion, .reactions a, .reader audio"),
  ).toHaveCount(0);
  await expect(page.getByTitle("Bookmark", { exact: true })).toBeVisible();
  await page.locator(".reader .by a").click();
  await expect(page.getByRole("heading", { name: "Expertise" })).toBeVisible();
  await expect(page.locator(".skill button")).toHaveCount(0);
  await expect(page.getByText(/followers|karma/)).toHaveCount(0);
  await page.getByRole("button", { name: "Change profile picture" }).click();
  await expect(
    page.getByRole("button", { name: "Upload photo" }),
  ).toBeVisible();
  await expect(page.getByLabel("Import from Gravatar")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Git imports" })).toHaveCount(
    0,
  );
  await page.keyboard.press("Escape");
  await page.goto("/people?tag=kubernetes");
  await expect(page.locator(".person-row").first()).toBeVisible();
  await expect(page.locator(".person-row button")).toHaveCount(0);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  expect(
    (await new AxeBuilder({ page }).analyze()).violations.map((v) => v.id),
  ).toEqual([]);
  expect(unexpected).toEqual([]);
});

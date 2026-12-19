import { test, expect } from "@playwright/test";

test("Git originals support export and translation review without a local editor", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(page.locator(".feed-card").first()).toBeVisible();
  const link = page.getByRole("link", {
    name: "Running Karpenter in production",
    exact: true,
  });
  const slug = (await link.getAttribute("href"))!.split("/").at(-1)!;
  // The passwordless demo doesn't accept webhooks. Use its owner and layout
  // with the same response shape as a published Git article.
  await page.route("**/api/articles/" + slug, async (route) => {
    const response = await route.fetch();
    const article = await response.json();
    await route.fulfill({
      response,
      json: { ...article, git: true, body: "" },
    });
  });
  await link.click();
  await expect(page.getByText("Published from Git")).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Edit", exact: true }),
  ).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Markdown" })).toHaveAttribute(
    "href",
    "/api/articles/" + slug + "/export",
  );
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  if (process.env.RELAY_LOCAL_PILOT === "true") {
    await page.route("**/api/articles/" + slug + "/translation", (route) =>
      route.fulfill({
        json: {
          slug,
          version: 1,
          git: true,
          status: "published",
          state: "ready",
          source: { title: "Статья", html: "<p>Текст</p>" },
          english: { title: "Article", html: "<p>Text</p>" },
        },
      }),
    );
    await page.getByRole("link", { name: "Translation", exact: true }).click();
    await expect(
      page.getByRole("link", { name: "View original" }),
    ).toHaveAttribute("href", "/article/" + slug);
    await expect(page.getByRole("link", { name: "Edit original" })).toHaveCount(
      0,
    );
    await expect(
      page.getByRole("button", { name: "Publish English" }),
    ).toBeVisible();
  }
});

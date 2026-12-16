import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

test("publish, discover and discuss a Markdown article", async ({
  page,
}, info) => {
  const errors: string[] = [];
  page.on("pageerror", (err) => errors.push(err.message));
  const title = "Pilot" + Date.now() + info.project.name;
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(
    page.getByRole("heading", { name: "Community feed" }),
  ).toBeVisible();
  await expect(page.locator(".feed-card").first()).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.getByRole("link", { name: "Write" }).click();
  await page
    .locator('input[accept*=".md"]')
    .setInputFiles({
      name: "article.md",
      mimeType: "text/markdown",
      buffer: Buffer.from(
        "---\ntitle: " +
          title +
          "\ntags: [Go, testing]\n---\n## Handoff\n\nThe **first** proof.\n",
      ),
    });
  await expect(page.getByLabel("Title")).toHaveValue(title);
  await page.getByTitle("Preview", { exact: true }).click();
  await expect(page.locator(".preview strong")).toHaveText("first");
  await expect(page.getByText("Saved", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Publish" }).click();
  await expect(page.getByRole("heading", { name: title })).toBeVisible();
  await expect(page.locator(".reader strong")).toHaveText("first");
  const download = page.waitForEvent("download");
  await page.getByRole("link", { name: "Markdown" }).click();
  expect((await download).suggestedFilename()).toMatch(/\.md$/);
  await page.getByRole("button", { name: "Account" }).click();
  await page.getByRole("menuitem", { name: "Sam Taylor" }).click();
  await expect(
    page.getByRole("heading", { name: "Community feed" }),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "Write" })).toHaveCount(0);
  const input = page.getByRole("textbox", { name: /Search articles/ });
  await input.fill(title);
  await input.press("Enter");
  await page.getByRole("link", { name: title }).click();
  await page.getByRole("button", { name: /Mark as helpful/ }).click();
  await expect(
    page.getByRole("button", { name: /Remove appreciation/ }),
  ).toBeVisible();
  await page.getByTitle("Bookmark", { exact: true }).click();
  await expect(page.getByTitle("Remove bookmark")).toBeVisible();
  await page.getByRole("textbox", { name: "Comment" }).fill("Useful detail.");
  await page.getByRole("button", { name: "Comment", exact: true }).click();
  await expect(page.getByText("Useful detail.")).toBeVisible();
  await page.locator(".reader .by a").click();
  const skill = page.locator(".skill").filter({ hasText: "#testing" });
  await expect(skill).toBeVisible();
  const button = skill.getByRole("button");
  const before = await button.getAttribute("aria-pressed");
  await button.click();
  await expect(button).toHaveAttribute(
    "aria-pressed",
    before === "true" ? "false" : "true",
  );
  expect(errors).toEqual([]);
});

import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

test("follow the OS until a reader chooses a theme, including in the editor", async ({
  page,
}) => {
  const root = page.locator("html");
  async function choose(name: string) {
    await page.getByRole("button", { name: "Theme" }).click();
    await page.getByRole("menuitemradio", { name }).click();
    await expect(root).toHaveAttribute("data-mode", name.toLowerCase());
  }
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/");
  await expect(root).toHaveAttribute("data-mode", "system");
  await expect(root).toHaveAttribute("data-theme", "dark");
  await page.emulateMedia({ colorScheme: "light" });
  await expect(root).toHaveAttribute("data-theme", "light");
  await choose("Dark");
  await page.reload();
  await expect(root).toHaveAttribute("data-theme", "dark");
  const brand = await page.locator(".brand").innerText();
  expect(await page.title()).toContain(brand);
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(page.locator("header .brand")).toHaveText(brand);
  await expect(page.locator(".feed-card").first()).toBeVisible();
  await expect(root).toHaveAttribute("data-theme", "dark");
  expect(
    (await new AxeBuilder({ page }).withRules(["color-contrast"]).analyze())
      .violations,
  ).toEqual([]);

  await page
    .getByRole("link", { name: "Running Karpenter in production" })
    .click();
  await expect(page.locator(".reader pre").first()).toBeVisible();
  await page.getByRole("link", { name: "Write" }).click();
  await page.getByTitle("Split", { exact: true }).click();
  const editor = page.locator(".cm-editor");
  await expect(editor).toBeVisible();
  await page.locator(".cm-content").fill("```go\nvar sample = 2\n```");
  await expect(page.locator(".preview pre")).toContainText("var sample");
  const bg = () => editor.evaluate((e) => getComputedStyle(e).backgroundColor);
  const dark = await bg();
  await choose("Light");
  await expect(root).toHaveAttribute("data-theme", "light");
  await expect.poll(bg).not.toBe(dark);
  await expect(page.locator(".cm-content")).toContainText("var sample");
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(root).toHaveAttribute("data-theme", "light");
  await choose("System");
  await expect(root).toHaveAttribute("data-theme", "dark");
  await expect.poll(bg).toBe(dark);
});

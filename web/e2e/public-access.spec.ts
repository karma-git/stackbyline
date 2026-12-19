import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

// Run against a PUBLIC_READ instance with all three social providers enabled.
// No test follows a provider link or needs a real account.
test.skip(process.env.TEST_PUBLIC_ACCESS !== "1", "Requires public sign-in");

test("guest navigation and account choices", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/");
  const nav = page.getByRole("navigation");
  await expect(nav.getByText(/Continue with/)).toHaveCount(0);
  await expect(page.getByRole("contentinfo").getByText("RSS")).toBeVisible();
  const theme = page.getByRole("button", { name: "Theme" });
  await theme.press("Enter");
  await expect(
    page.getByRole("menuitemradio", { name: "System" }),
  ).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await expect(theme).toBeFocused();
  await theme.click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toBeHidden();
  await theme.press("ArrowDown");
  await page.keyboard.press("Tab");
  await expect(page.getByRole("menu")).toBeHidden();
  await expect(nav.getByText("Sign in")).toBeFocused();
  await nav.getByText("Sign in").click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  for (const signup of [false, true]) {
    const title = signup ? "Sign up" : "Sign in";
    await expect(page.getByRole("heading", { name: title })).toBeVisible();
    for (const provider of ["Google", "GitHub", "Telegram"]) {
      await expect(
        page.getByRole("link", { name: "Continue with " + provider }),
      ).toHaveAttribute(
        "href",
        "/auth/" +
          provider.toLowerCase() +
          "/login" +
          (signup ? "?intent=signup" : ""),
      );
    }
    const violations = (await new AxeBuilder({ page }).analyze()).violations;
    expect(violations.map((v) => v.id)).toEqual([]);
    await page
      .getByRole("link", { name: signup ? "Sign in" : "Sign up", exact: true })
      .click();
  }
  await page.goto("/edit/return-test");
  await expect(
    page.getByRole("link", { name: "Continue with GitHub" }),
  ).toHaveAttribute(
    "href",
    "/auth/github/login?return_to=%2Fedit%2Freturn-test",
  );
  await page.setViewportSize({ width: 320, height: 640 });
  for (const path of ["/", "/sign-up", "/sign-in"]) {
    await page.goto(path);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(320);
    await expect(theme).toBeVisible();
  }
});

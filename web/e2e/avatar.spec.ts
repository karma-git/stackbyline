import { test, expect } from "@playwright/test";
import { createHash } from "node:crypto";

test("preview, import, replace and remove your picture without sharing your email", async ({
  page,
}, info) => {
  const { features } = await (await page.request.get("/api/me")).json();
  test.skip(!features.gravatar, "Enable Gravatar to exercise the local mock");
  const email = "DeMo@example.com";
  const hash = createHash("sha256").update(email.toLowerCase()).digest("hex");
  const lookups: string[] = [];
  const writes: string[] = [];
  // Local fixture, including the missing-avatar response. No email hashes leave the test.
  await page.goto("/");
  const png = await page
    .getByRole("button", { name: /Alex Morgan/ })
    .locator("svg")
    .first()
    .screenshot();
  await page.route("https://gravatar.com/**", async (route) => {
    const req = route.request();
    expect(req.headers().referer).toBeUndefined();
    expect(req.headers().cookie).toBeUndefined();
    lookups.push(req.url());
    await route.fulfill({
      status: lookups.length === 1 ? 404 : 200,
      headers: { "access-control-allow-origin": "*" },
      contentType: "image/png",
      body: png,
    });
  });
  page.on("request", (r) => {
    if (r.method() === "PUT")
      writes.push(r.url() + (r.postDataBuffer()?.toString("latin1") || ""));
  });
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await page.getByRole("button", { name: "Account" }).click();
  await page.getByRole("menuitem", { name: "My profile" }).click();
  const edit = page.getByRole("button", { name: "Change profile picture" });
  const find = page.getByRole("button", { name: "Find", exact: true });
  const save = page.getByRole("button", { name: "Save photo" });
  await edit.click();
  const input = page.getByLabel("Import from Gravatar");
  await input.fill(" " + email + " ");
  expect(lookups).toHaveLength(0);
  await find.click();
  await expect(page.getByRole("alert")).toContainText(
    "No public Gravatar found",
  );
  await expect(save).toBeDisabled();
  await find.click();
  await expect(page.getByAltText("New profile picture preview")).toBeVisible();
  expect(lookups).toEqual(
    Array(2).fill("https://gravatar.com/avatar/" + hash + "?s=160&d=404&r=g"),
  );
  expect(writes).toHaveLength(0);
  if (process.env.AVATAR_QA)
    await page.screenshot({
      path: process.env.AVATAR_QA + "-" + info.project.name + ".png",
    });
  await save.click();
  await expect(edit.locator("img")).toBeVisible();
  expect(writes).toHaveLength(1);
  expect(writes[0]).not.toContain(hash);
  expect(writes[0].toLowerCase()).not.toContain(email.toLowerCase());
  const first = await edit.locator("img").getAttribute("src");
  expect(first).toMatch(/^\/api\/avatars\/[a-f0-9]{64}$/);
  await page.reload();
  await expect(page.locator(".account img")).toHaveAttribute("src", first!);
  await expect(page.locator(".by img").first()).toHaveAttribute("src", first!);
  await expect
    .poll(() =>
      edit.locator("img").evaluate((img: HTMLImageElement) => img.naturalWidth),
    )
    .toBe(160);
  await edit.click();
  await page
    .locator('input[type="file"]')
    .setInputFiles({ name: "photo.png", mimeType: "image/png", buffer: png });
  await save.click();
  await expect(edit.locator("img")).not.toHaveAttribute("src", first!);
  await edit.click();
  await page.getByRole("button", { name: "Remove", exact: true }).click();
  await expect(edit.locator("img")).toHaveCount(0);
  await expect(page.locator(".account img")).toHaveCount(0);
  await expect(page.locator(".by img")).toHaveCount(0);
  await expect(edit.locator("svg").first()).toBeVisible();
  expect(lookups).toHaveLength(2);
});

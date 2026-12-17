import { test, expect } from "@playwright/test";

test("change your byline without changing your profile URL", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await page.getByRole("button", { name: "Account" }).click();
  await page.getByRole("menuitem", { name: "My profile" }).click();
  const edit = page.getByRole("button", { name: "Edit profile" });
  await edit.click();
  const before = page.url();
  const name = page.getByLabel("Display name");
  const original = await name.inputValue();
  const save = page.getByRole("button", { name: "Save changes" });
  await name.fill("private@example.org");
  await save.click();
  await expect(name).toBeVisible();
  await name.fill("sAM taylor");
  await save.click();
  await expect(page.getByRole("alert")).toContainText("taken");
  await name.fill("Maya Δ");
  await save.click();
  await expect(page.getByRole("heading", { name: "Maya Δ" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Maya Δ" })).toBeVisible();
  expect(page.url()).toEqual(before);
  await edit.click();
  await name.fill(original);
  await save.click();
  await expect(page.getByRole("heading", { name: original })).toBeVisible();
});

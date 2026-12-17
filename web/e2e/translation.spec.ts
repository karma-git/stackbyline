import { test, expect } from "@playwright/test";
import { execFileSync } from "node:child_process";

test("publish RU with CLI, review English and share a discussion", async ({
  page,
}) => {
  test.skip(
    process.env.RELAY_LOCAL_PILOT !== "true",
    "requires local JetStream and synthetic translation endpoint",
  );
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(
    page.getByRole("heading", { name: "Community feed" }),
  ).toBeVisible();
  const tokenResponse = await page.request.post("/api/tokens", {
    headers: { "X-Community": "1" },
    data: { scope: "publish" },
  });
  const { id, token } = await tokenResponse.json();
  const key = Date.now().toString();
  const title = "Статья TestRU" + key;
  const translated = "TestEnglish" + key;
  try {
    const saved = JSON.parse(
      execFileSync(
        "../bin/community",
        [
          "add",
          "--publish",
          "--title",
          title,
          "--body",
          "Пример с кодом `echo hi`",
        ],
        {
          encoding: "utf8",
          env: {
            ...process.env,
            COMMUNITY_TOKEN: token,
            COMMUNITY_URL: new URL(page.url()).origin,
          },
        },
      ),
    );
    await page.goto(saved.url);
    await expect(page.locator(".reader h1")).toHaveText(title);
    await page.goto(saved.translation_url);
    await expect(page.getByRole("heading", { name: translated })).toBeVisible({
      timeout: 17000,
    });
    expect(
      await (await page.request.get("/api/articles?q=" + translated)).json(),
    ).toEqual([]);
    page.once("dialog", (d) => d.accept());
    await page.getByRole("button", { name: "Publish English" }).click();
    await expect(page.locator(".reader h1")).toHaveText(translated);
    await expect(page.locator(".reader code")).toHaveText("echo hi");
    await page
      .getByRole("textbox", { name: "Comment" })
      .fill("Shared across languages");
    await page.getByRole("button", { name: "Comment", exact: true }).click();
    await expect(page.getByText("Shared across languages")).toBeVisible();
    await page.getByRole("link", { name: "Русский" }).click();
    await expect(page.locator(".reader h1")).toHaveText(title);
    await expect(page.getByText("Shared across languages")).toBeVisible();
    await page.goto("/search?q=" + translated);
    await page.getByRole("link", { name: translated }).click();
    await expect(page.locator(".reader h1")).toHaveText(translated);
  } finally {
    await page.request.delete("/api/tokens/" + id, {
      headers: { "X-Community": "1" },
    });
  }
});

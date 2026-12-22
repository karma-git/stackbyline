import { test, expect } from "@playwright/test";
import { execFileSync } from "node:child_process";

test("publish RU with CLI, review English and share a discussion", async ({
  page,
}) => {
  test.skip(
    process.env.RELAY_LOCAL_PILOT !== "true",
    "requires a job worker and synthetic translation endpoint",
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
    if (process.env.RELAY_SPEECH_PILOT === "true") {
      await page
        .getByRole("button", { name: "Generate Russian audio" })
        .click();
      await expect(
        page.getByRole("button", { name: "Generate English audio" }),
      ).toHaveCount(0);
      await expect(page.locator("audio")).toHaveCount(1, { timeout: 10000 });
    }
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
    if (process.env.RELAY_SPEECH_PILOT === "true") {
      await page
        .getByRole("button", { name: "Generate English audio" })
        .click();
      const menu = page.getByRole("combobox", { name: "Audio language" });
      await expect(menu).toBeVisible({ timeout: 10000 });
      for (const lang of ["en", "ru"]) {
        await menu.selectOption(lang);
        const audio = page.locator("audio");
        await expect(audio).toHaveCount(1);
        await expect(audio).toHaveAttribute(
          "aria-label",
          lang === "ru" ? "Listen in Русский" : "Listen in English",
        );
        await audio.evaluate(async (el) => {
          await el.play();
        });
        await expect
          .poll(() => audio.evaluate((el) => el.currentTime))
          .toBeGreaterThan(0);
      }
    }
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

test("review Russian, replace a draft and follow the language of a search hit", async ({
  page,
}) => {
  const automatic = process.env.RELAY_LOCAL_PILOT === "true";
  test.skip(
    !automatic && process.env.TEST_MANUAL_TRANSLATION !== "1",
    "requires translation support",
  );
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(
    page.getByRole("heading", { name: /^(Community feed|Articles)$/ }),
  ).toBeVisible();
  const key = Date.now().toString();
  const title = "TestEN" + key;
  const translated = "Перевод" + key;
  const replacement = "Замена" + key;
  const headers = { "X-Community": "1" };
  const published = await page.request.post("/api/articles", {
    headers,
    data: {
      title,
      body: "An example with code `echo hi`",
      status: "published",
    },
  });
  expect(published.ok()).toBeTruthy();
  const { slug, translation_url } = await published.json();
  await page.goto("/edit/" + slug);
  const language = page.getByRole("combobox", { name: "Original language" });
  await expect(language).toHaveValue("");
  await language.selectOption("en");
  await page.getByRole("button", { name: "Save revision" }).click();
  await page.getByRole("link", { name: "Translation", exact: true }).click();
  await expect(page.getByText("English original")).toBeVisible();
  await expect(page.getByText("Russian draft")).toBeVisible();
  const file = (name: string, code = "echo hi") => ({
    name: "translation.md",
    mimeType: "text/markdown",
    buffer: Buffer.from(
      "---\ntitle: " +
        name +
        "\nlanguage: ru\n---\nПример с кодом `" +
        code +
        "`",
    ),
  });
  const upload = page.locator('input[type="file"]');
  if (automatic) {
    await page.getByRole("button", { name: "Translate to Russian" }).click();
    await expect(page.getByRole("heading", { name: translated })).toBeVisible({
      timeout: 17000,
    });
  } else {
    await expect(
      page.getByRole("button", { name: /Translate to/ }),
    ).toHaveCount(0);
    await upload.setInputFiles(file(translated, "echo changed"));
    await expect(page.getByRole("alert")).toContainText("Markdown structure");
    await upload.setInputFiles(file(translated));
  }
  page.once("dialog", (d) => d.accept());
  await page.getByRole("button", { name: "Publish both" }).click();
  await expect(page.locator(".reader h1")).toHaveText(translated);
  await expect(page.locator(".reader code")).toHaveText("echo hi");
  await page.getByRole("link", { name: "English", exact: true }).click();
  await expect(page.locator(".reader h1")).toHaveText(title);
  await page.goto(translation_url);
  await upload.setInputFiles(file(replacement));
  await expect(page.getByRole("heading", { name: replacement })).toBeVisible();
  expect(
    await (
      await page.request.get(
        "/api/articles?q=" + encodeURIComponent(replacement),
      )
    ).json(),
  ).toEqual([]);
  const live = await (await page.request.get("/api/articles/" + slug)).json();
  expect(live.translation.title).toBe(translated);
  page.once("dialog", (d) => d.accept());
  await page.getByRole("button", { name: "Publish Russian" }).click();
  await expect(page.locator(".reader h1")).toHaveText(replacement);
  await page.goto("/");
  await page
    .getByRole("combobox", { name: "Preferred article language" })
    .selectOption("ru");
  await expect(page.getByRole("link", { name: replacement })).toHaveAttribute(
    "href",
    "/article/" + slug + "?lang=ru",
  );
  await page.goto("/search?q=" + encodeURIComponent(replacement));
  await page.getByRole("link", { name: replacement }).click();
  await expect(page.locator(".reader h1")).toHaveText(replacement);
  await expect(page.locator(".reader h1")).toHaveAttribute("lang", "ru");
  await expect(
    page.getByRole("link", { name: "Markdown", exact: true }),
  ).toHaveAttribute("href", "/api/articles/" + slug + "/export?lang=ru");
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBeTruthy();
});

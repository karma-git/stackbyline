// Run after "npm --prefix mobile run export". No requests leave Playwright.
// Set STACKBYLINE_PAGES_DIR to test real audio, including playback after reload.
import { chromium } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import assert from "node:assert/strict";

const root = fileURLToPath(new URL("../../mobile/dist/", import.meta.url));
const pages = process.env.STACKBYLINE_PAGES_DIR;
const url = "https://reader.test/";
const post = {
  id: "server-story",
  title: "A published server article",
  author: "Author",
  revision: "5",
  source_language: "en",
  language: "en",
  translation_language: "ru",
  tags: ["golang"],
  minutes: 3,
};
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM });

try {
  for (const [width, locale] of [
    [390, "en-US"],
    [320, "ru-RU"],
  ]) {
    const ru = locale === "ru-RU";
    const page = await browser.newPage({
      viewport: { width, height: 844 },
      locale,
      colorScheme: ru ? "dark" : "light",
    });
    const errors = [];
    const requests = [];
    let online = true;
    const label = (en, rus) => (ru ? rus : en);
    const button = (en, rus) => page.getByRole("button", { name: label(en, rus), exact: true }).first();
    const text = (name) => page.getByText(name, { exact: true }).first();
    const fits = async () =>
      assert.ok(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        "horizontal overflow",
      );
    page.setDefaultTimeout(7500);
    page.on("pageerror", (error) => {
      console.error(error);
      errors.push(error.message);
    });
    page.on("dialog", (dialog) => {
      if (dialog.type() === "confirm") void dialog.accept();
      else {
        console.error(dialog.message());
        errors.push(dialog.message());
        void dialog.dismiss();
      }
    });
    await page.route("**/*", async (route) => {
      const req = route.request();
      const u = new URL(req.url());
      if (req.method() !== "GET" || req.headers().authorization) errors.push(req.url());
      if (u.origin === new URL(url).origin) {
        const path = join(root, /\.[a-z0-9]+$/i.test(u.pathname) ? u.pathname : "index.html");
        if (!path.startsWith(root)) return route.abort();
        return route.fulfill({ path }).catch(() => route.abort());
      }
      requests.push(u.href);
      if (!online) return route.abort();
      const headers = { "Access-Control-Allow-Origin": "*" };
      if (
        pages &&
        u.hostname === "stackbyline.andrewhorbach.com" &&
        /^\/stackbyline-demo\/listen\/mp3\/[\w-]+\.mp3$/.test(u.pathname)
      ) {
        const bytes = await readFile(join(pages, u.pathname));
        const start = Number(req.headers().range?.match(/^bytes=(\d+)-/)?.[1] || 0);
        const partial = !!req.headers().range;
        return route.fulfill({
          body: bytes.subarray(start),
          status: partial ? 206 : 200,
          contentType: "audio/mpeg",
          headers: {
            ...headers,
            "Accept-Ranges": "bytes",
            ...(partial ? { "Content-Range": `bytes ${start}-${bytes.length - 1}/${bytes.length}` } : {}),
          },
        });
      }
      if (u.href === "https://blog.test/feed.json")
        return route.fulfill({
          headers,
          json: {
            version: 1,
            title: "Blog",
            items: [{ ...post, title: "Static text", markdown: "article.md" }],
          },
        });
      if (u.href === "https://blog.test/article.md")
        return route.fulfill({ headers, body: "## Offline Markdown\n\nCode `retry`" });
      const translated = {
        ...post,
        language: "ru",
        title: "Переведённая статья",
        revision: "5-ru-42",
        stale: true,
      };
      if (u.href === "https://server.test/api/reader?lang=ru")
        return route.fulfill({ headers, json: { version: 1, title: "Company", items: [translated] } });
      if (u.href === "https://server.test/api/reader/server-story?lang=ru")
        return route.fulfill({ headers, json: { ...translated, html: "<p>Привет из SQL</p>" } });
      if (u.href === "https://server.test/api/reader")
        return route.fulfill({ headers, json: { version: 1, title: "Company", items: [post] } });
      if (u.href === "https://server.test/api/reader/server-story")
        return route.fulfill({
          headers,
          json: {
            ...post,
            html: "<p>Hello from SQL</p><pre><code>const a = 1</code></pre><script>window.injected = true</script>",
          },
        });
      errors.push(u.href);
      return route.abort();
    });
    try {
      await page.goto(url);
      const title = "Running Karpenter in production";
      await text(title).waitFor();
      await fits();
      assert.equal(requests.length, 0);
      await button("Bookmark", "В закладки").click();
      await button("Saved", "Закладки").click();
      await text(title).click();
      await text("Start with the workload").waitFor();
      await fits();
      assert.match(await page.locator("body").innerText(), /consolidateAfter: 10m/);
      assert.equal(requests.length, 0);
      if (pages) {
        await button("Listen", "Слушать").click();
        await button("Pause", "Пауза").waitFor();
        await button("Forward 15 seconds", "Вперёд на 15 секунд").click();
        await page
          .getByText(/^0:1[5-9]$/)
          .first()
          .waitFor();
        await button("Pause", "Пауза").click();
        await button("Resume", "Продолжить").waitFor();
        await fits();
      }
      if (pages) {
        await button("Download for offline use", "Скачать для офлайн-чтения").click();
        await button("Remove download", "Удалить загрузку").waitFor();
        await button("Back", "Назад").click();
        await page.waitForURL(url);
        await button("Close player", "Закрыть плеер").click();
        online = false;
        const count = requests.length;
        await page.reload();
        await button("Offline", "Загрузки").click();
        const resume = button("Resume", "Продолжить");
        assert.match(await resume.innerText(), /0:1[5-9]/, "the card should show the saved position");
        await text(title).click();
        await text("Start with the workload").waitFor();
        await button("Resume", "Продолжить").click();
        await button("Pause", "Пауза").waitFor();
        await page
          .getByText(/^0:1[5-9]$/)
          .first()
          .waitFor();
        await button("Pause", "Пауза").click();
        assert.equal(requests.length, count, "offline playback contacted the network");
        await button("Remove download", "Удалить загрузку").click();
        await button("Feed", "Лента").click();
        online = true;
      } else {
        await button("Back", "Назад").click();
        await button("Feed", "Лента").click();
      }
      await button("Search", "Поиск").click();
      await page.getByRole("textbox").fill("зачем я делаю");
      await text("Зачем я делаю Stackbyline").click();
      await text("Что я бы спросил у ChatGPT").waitFor();
      await button("Back", "Назад").click();
      await button("Close search", "Закрыть поиск").click();
      await button("Audio only", "Только с озвучкой").click();
      await button("Audio only", "Только с озвучкой").click();
      async function change(mode, address) {
        await button("Choose source", "Выбрать источник").click();
        await button(...mode).click();
        if (address) await page.getByRole("textbox", { name: "URL" }).fill(address);
        await button("Connect", "Подключить").click();
      }
      await change(["Static feed", "Статическая лента"], "https://blog.test/");
      await text("Static text").click();
      await text("Offline Markdown").waitFor();
      await button("Download for offline use", "Скачать для офлайн-чтения").click();
      await button("Remove download", "Удалить загрузку").waitFor();
      await button("Back", "Назад").click();
      await page.waitForURL(url);
      online = false;
      await page.reload();
      await button("Offline", "Загрузки").click();
      const markdownRequests = () => requests.filter((v) => v === "https://blog.test/article.md").length;
      const beforeReading = markdownRequests();
      await text("Static text").click();
      await text("Offline Markdown").waitFor();
      assert.equal(markdownRequests(), beforeReading, "opening a saved copy re-fetched Markdown");
      await button("Back", "Назад").click();
      online = true;
      await change(["Self-hosted", "Свой сервер"], "https://server.test");
      await text(post.title).click();
      await text("Hello from SQL").waitFor();
      assert.ok(await page.evaluate(() => !window.injected));
      await button("Русский", "Русский").click();
      await text("Привет из SQL").waitFor();
      await text(label("Translation of a previous revision", "Перевод предыдущей версии")).waitFor();
      await fits();
      await button("Download for offline use", "Скачать для офлайн-чтения").click();
      await button("Remove download", "Удалить загрузку").waitFor();
      await button("Back", "Назад").click();
      await page.waitForURL(url);
      await button("Русский", "Русский").click();
      await text("Переведённая статья").waitFor();
      await fits();
      await button("Offline", "Загрузки").click();
      const beforeOffline = requests.length;
      await text("Переведённая статья").click();
      await text("Привет из SQL").waitFor();
      assert.equal(requests.length, beforeOffline);
      await button("Back", "Назад").click();
      await change(["Stackbyline demo", "Демо Stackbyline"]);
      await button("Saved", "Закладки").click();
      await text(title).waitFor();
      assert.deepEqual(errors, []);
      console.log("Reader passed", width, locale, pages ? "with offline MP3" : "text only");
    } catch (e) {
      console.error(page.url(), (await page.locator("body").innerText()).slice(0, 560));
      if (process.env.CAPTURE_READER)
        await page.screenshot({ path: join(process.env.CAPTURE_READER, "failed-" + width + ".png") });
      throw e;
    } finally {
      await page.close();
    }
  }
} finally {
  await browser.close();
}

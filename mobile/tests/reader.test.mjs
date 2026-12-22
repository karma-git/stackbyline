import test from "node:test";
import assert from "node:assert/strict";
import { parse } from "yaml";
import { demoFeed } from "../../web/reader.mjs";
import { demo, configure, parseArticle, parsePage, appendPage, sameTrack } from "../src/model.ts";
import { ReaderClient } from "../src/network.ts";
import { Library, restoreSource } from "../src/library.ts";
import { markup, linkURL } from "../src/markup.ts";
import { DomUtils } from "htmlparser2";

const bundled = demoFeed(parse, true);
const first = parsePage(bundled, demo).items[0];
const source = configure("static", "https://blog.example.org/posts/");
const server = configure("server", "https://stack.example.org", "a".repeat(64));
const item = {
  id: "one",
  revision: "1",
  title: "Test",
  author: "Alex",
  markdown: "one.md",
  audio: { url: "one.mp3" },
};
const page = { version: 1, title: "Blog", items: [item] };

test("the built-in feed covers both languages, matches all 8 published narrations and works without MP3s", () => {
  assert.equal(bundled.items.length, 12);
  assert.equal(bundled.items.filter((a) => a.audio).length, 8);
  assert.equal(new Set(bundled.items.map((a) => a.id)).size, 12);
  assert.ok(bundled.items.find((a) => a.id === "about-ru").audio);
  assert.ok(bundled.items.find((a) => a.id === "about").audio);
  assert.ok(bundled.items.find((a) => a.id === "about-usage-ru").body.includes("VS Code"));
  const changed = demoFeed((raw, options) => ({ ...parse(raw, options), title: "Another title" }), true);
  assert.equal(changed.items.filter((a) => a.audio).length, 2);
  assert.equal(demoFeed(parse, false).items.filter((a) => a.audio).length, 0);
  for (const a of bundled.items) assert.ok(markup(a).length > 0);
});
test("source, credentials, IDs and cross-origin resources are validated before use", () => {
  assert.equal(source.url, "https://blog.example.org/posts/feed.json");
  assert.equal(server.url, "https://stack.example.org/api/reader");
  for (const url of [
    "https://user@example.com/",
    "http://example.org",
    "file:///etc/hosts",
    "https://example.com/?token=bad",
    "javascript:alert()",
  ]) {
    assert.throws(() => configure("static", url));
  }
  assert.throws(() => configure("server", "https://site.test/path"));
  assert.throws(() => configure("server", "https://site.test", "secret"));
  assert.throws(() => configure("static", source.url, "a".repeat(64)));
  for (const url of [
    "//evil.test/voice.mp3",
    "https://user@blog.example.org/x",
    "data:text/html,test",
    "file:///tmp/voice.mp3",
  ]) {
    assert.throws(() => parseArticle({ ...item, audio: { url } }, source));
    assert.throws(() => parseArticle({ ...item, markdown: url }, source));
  }
  for (const id of ["..", "", "foo/bar", "x?y", "%2fother"])
    assert.throws(() => parseArticle({ ...item, id }, source));
  assert.throws(() => parsePage({ ...page, items: [item, item] }, source));
  assert.throws(() => parsePage({ ...page, next: 1 }, source));
  assert.throws(() => parsePage({ ...page, version: 2 }, source));
  assert.throws(() => parsePage({ ...page, items: [{ ...item, audio: { url: "/api/tokens" } }] }, server));
  assert.throws(() => new ReaderClient(source, fetch, "a".repeat(64)));
});
test("static feed only fetches the requested sidecars, and rejects broken MP3s", async () => {
  const paths = [];
  const request = async (url, init) => {
    assert.deepEqual(init.headers, {});
    assert.equal(init.credentials, "omit");
    paths.push(url);
    return new Response(
      url.endsWith(".json") ? JSON.stringify(page) : url.endsWith(".md") ? "## Markdown" : "ID3audio",
    );
  };
  const client = new ReaderClient(source, request);
  const a = (await client.page()).items[0];
  assert.deepEqual(paths, [source.url]);
  const detail = await client.article(a);
  assert.equal(detail.body, "## Markdown");
  assert.equal(await client.article(detail), detail);
  assert.equal(paths.length, 2);
  assert.equal((await client.audio(detail)).length, 8);
  assert.deepEqual(paths, [
    source.url,
    "https://blog.example.org/posts/one.md",
    "https://blog.example.org/posts/one.mp3",
  ]);
  await assert.rejects(new ReaderClient(source, async () => new Response("<html/>")).audio(a));
  await assert.rejects(
    new ReaderClient(
      source,
      async () => new Response("ID3", { headers: { "Content-Length": 1 << 27 } }),
    ).audio(a),
  );
  await assert.rejects(new ReaderClient(source, async () => new Response("", { status: 404 })).article(a));
});
test("server requests stay on the selected origin, use Read and reject mismatched responses", async () => {
  const audio = "/audio/" + "b".repeat(64);
  const post = { ...item, markdown: undefined, audio: { url: audio } };
  const calls = [];
  const client = new ReaderClient(
    server,
    async (url, init) => {
      assert.equal(init.redirect, "error");
      assert.equal(init.headers.Authorization, "Bearer " + "a".repeat(64));
      assert.equal(init.method, "GET");
      calls.push(url);
      if (url.endsWith(audio)) return new Response("ID3voice");
      if (url.endsWith("one")) return Response.json({ ...post, html: "<p>Text</p>" });
      if (url.endsWith("?offset=1")) return Response.json({ ...page, items: [post, { ...post, id: "two" }] });
      return Response.json({ ...page, items: [post], next: 1 });
    },
    "a".repeat(64),
  );
  const result = await client.page();
  assert.equal(result.items[0].html, undefined);
  const a = await client.article(result.items[0]);
  assert.equal(a.html, "<p>Text</p>");
  await client.audio(a);
  assert.deepEqual(
    appendPage(result, await client.page(result.next)).items.map((i) => i.id),
    ["one", "two"],
  );
  assert.deepEqual(calls, [
    server.url,
    server.url + "/one",
    "https://stack.example.org" + audio,
    server.url + "?offset=1",
  ]);
  assert.throws(() => parsePage({ ...page, items: [post], next: -1 }, server));
  for (const bad of [
    Response.json({ ...post, id: "other", html: "<p>Another</p>" }),
    new Response("", { status: 403 }),
    new Response("", { status: 302, headers: { location: "https://evil.example.org" } }),
  ]) {
    const restricted = new ReaderClient(server, async () => bad, "a".repeat(64));
    await assert.rejects(restricted.article(result.items[0]));
  }
});
test("a locked keystore keeps the private source separate and allows a later retry", () => {
  assert.deepEqual(
    restoreSource(source, () => assert.fail()),
    { source, token: "" },
  );
  const unavailable = { source: demo, token: "", locked: server };
  assert.deepEqual(
    restoreSource(server, () => ""),
    unavailable,
  );
  assert.deepEqual(
    restoreSource(server, () => {
      throw new Error("locked");
    }),
    unavailable,
  );
  const token = "b".repeat(64);
  assert.deepEqual(
    restoreSource(server, (url) => (url === server.url ? token : "")),
    { source: server, token },
  );
});
test("offline copies and positions survive restart, are private to each source and expire with the recording", () => {
  const values = new Map();
  const db = {
    getItemSync: (key) => values.get(key) ?? null,
    setItemSync: (key, value) => values.set(key, value),
    removeItemSync: (key) => values.delete(key),
  };
  const library = new Library(db, demo);
  library.star(first);
  library.remember(first, 17.5);
  library.save(first, "copy1");
  const restored = new Library(db, demo);
  assert.equal(restored.snapshot().bookmarks[0].title, first.title);
  assert.equal(restored.offline(first.id).body, first.body);
  assert.equal(restored.file(first), "copy1");
  assert.equal(restored.progress(first), 17.5);
  for (const change of [{ revision: "new" }, { audio: { url: "/new.mp3" } }]) {
    const updated = { ...first, ...change };
    assert.equal(sameTrack(updated, first), false);
    assert.equal(restored.progress(updated), 0);
    assert.equal(restored.file(updated), undefined);
  }
  const other = new Library(db, source);
  assert.equal(other.progress(first), 0);
  assert.equal(other.offline(first.id), undefined);
  assert.equal(other.snapshot().bookmarks.length, 0);
  assert.equal(restored.save(first, "copy2").key, "copy1");
  assert.equal(values.has("copy1"), false);
  assert.equal(restored.remove(first.id).key, "copy2");
  assert.equal(restored.offline(first.id), undefined);
  restored.star(first);
  assert.equal(restored.snapshot().bookmarks.length, 0);
  restored.save(first, "copy3");
  restored.clear();
  assert.equal(values.has("copy3"), false);
  assert.equal(new Library(db, demo).progress(first), 0);
});
test("failed replacement leaves the previous download intact", () => {
  const values = new Map();
  let full = false;
  const db = {
    getItemSync: (k) => values.get(k),
    setItemSync: (k, v) => {
      if (full && k.startsWith("[")) throw new Error("storage full");
      values.set(k, v);
    },
    removeItemSync: (k) => values.delete(k),
  };
  const library = new Library(db, demo);
  library.save(first, "old");
  full = true;
  assert.throws(() => library.save({ ...first, revision: "2" }, "new"));
  assert.equal(library.file(first), "old");
  assert.equal(values.has("new"), false);
  assert.equal(new Library(db, demo).offline(first.id).revision, first.revision);
});
test("Markdown tables and code use native elements without active HTML", () => {
  const content = markup(first);
  const html = DomUtils.getOuterHTML(content);
  assert.match(html, /hljs-attr/);
  assert.match(html, /<table>/);
  assert.match(DomUtils.textContent(content), /consolidateAfter: 10m/);
  assert.doesNotMatch(DomUtils.getOuterHTML(markup({ body: "<script>alert(1)</script>" })), /<script>/);
  for (const link of ["javascript:alert()", "file:///a", "data:text/html,test", "https://a@b.test/"])
    assert.equal(linkURL(link, demo.url), undefined);
  assert.equal(linkURL("#/about/ru", first.link), "https://stackbyline.andrewhorbach.com/#/about/ru");
});

test("language preference and switching keep each published version with its own text and audio", async () => {
  const original = {
    ...item,
    source_language: "en",
    language: "en",
    translation_language: "ru",
    audio: { url: "/audio/" + "a".repeat(64), language: "en" },
  };
  const translated = {
    ...original,
    language: "ru",
    revision: "1-ru-15",
    title: "Статья",
    audio: { url: "/audio/" + "b".repeat(64), language: "ru" },
  };
  const calls = [];
  const client = new ReaderClient(
    server,
    async (url) => {
      calls.push(url);
      const data = url.endsWith("lang=ru") ? translated : original;
      return Response.json(
        url.includes("/one?") ? { ...data, html: "<p>" + data.title + "</p>" } : { ...page, items: [data] },
      );
    },
    "a".repeat(64),
  );
  const feed = await client.page(20, "ru");
  const ru = await client.article(feed.items[0]);
  const en = await client.article(ru, "en");
  assert.deepEqual(calls, [
    server.url + "?offset=20&lang=ru",
    server.url + "/one?lang=ru",
    server.url + "/one?lang=en",
  ]);
  assert.equal(ru.html, "<p>Статья</p>");
  assert.equal(ru.link, "https://stack.example.org/article/one?lang=ru");
  assert.equal(en.html, "<p>Test</p>");
  assert.equal(en.link, "https://stack.example.org/article/one");
  assert.equal(sameTrack(ru, en), false);
  assert.equal(ru.audio.language, "ru");
  assert.equal(en.audio.language, "en");
  assert.throws(() => parseArticle({ ...translated, audio: original.audio }, server));
  assert.throws(() => parseArticle({ ...translated, stale: true }, server));
  assert.equal(parseArticle({ ...translated, stale: true, audio: undefined }, server).stale, true);
});

export type Source = {
  kind: "demo" | "static" | "server";
  url: string;
  secured: boolean;
};

export const demo: Source = {
  kind: "demo",
  url: "https://stackbyline.andrewhorbach.com/feed.json",
  secured: false,
};

export type Audio = { url: string; language?: string; duration?: number };
export type Language = "ru" | "en";
export function isLanguage(value: unknown): value is Language {
  return value === "ru" || value === "en";
}
export type Article = {
  sourceLanguage?: Language;
  translationLanguage?: Language;
  stale?: boolean;
  id: string;
  revision: string;
  title: string;
  description: string;
  author: string;
  tags: string[];
  minutes: number;
  link?: string;
  language?: string;
  body?: string;
  markdown?: string;
  html?: string;
  audio?: Audio;
};
export type Feed = { version: 1; title: string; items: Article[]; next?: number };

const ru = Intl.DateTimeFormat().resolvedOptions().locale.startsWith("ru");
export const t = (en: string, russian: string) => (ru ? russian : en);
export const invalid = () =>
  new Error(t("This is not a valid Reader feed.", "Не удалось распознать формат ленты Reader."));

export function configure(kind: Source["kind"], input: string, token = ""): Source {
  if (kind === "demo") return demo;
  let url: URL;
  try {
    url = new URL(input.trim());
  } catch {
    throw new Error(t("Use a full HTTPS URL.", "Укажите полный адрес HTTPS."));
  }
  if (
    url.protocol !== "https:" ||
    !url.host ||
    url.username ||
    url.password ||
    url.search ||
    url.hash ||
    (kind === "server" && url.pathname !== "/")
  ) {
    throw new Error(
      t(
        "Use HTTPS without credentials or query parameters. For a server, enter only the origin.",
        "Нужен HTTPS без логина и параметров. Для сервера укажите только адрес сайта.",
      ),
    );
  }
  if (token && (kind !== "server" || !/^[a-f0-9]{64}$/.test(token))) {
    throw new Error(t("Use a Stackbyline Read token.", "Нужен токен Read из Stackbyline."));
  }
  if (kind === "server") url.pathname = "/api/reader";
  else if (url.pathname.endsWith("/")) url.pathname += "feed.json";
  return { kind, url: url.href, secured: !!token };
}

function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw invalid();
  return value as Record<string, unknown>;
}
function text(value: unknown, max: number, optional = false): string {
  if (optional && value == null) return "";
  if (typeof value !== "string" || value.length > max || (!optional && !value.trim())) throw invalid();
  return value;
}
export function localURL(path: unknown, source: Source): string {
  let url: URL;
  try {
    url = new URL(text(path, 2048), source.url);
  } catch {
    throw invalid();
  }
  if (url.origin !== new URL(source.url).origin || url.username || url.password || url.hash) throw invalid();
  return url.href;
}

export function parseArticle(raw: unknown, source: Source, detail = false): Article {
  const x = record(raw);
  const id = text(x.id, 160);
  if (!/^[\p{Letter}\p{Number}][\p{Letter}\p{Number}._-]*$/u.test(id)) throw invalid();
  const item: Article = {
    id,
    revision: text(x.revision, 160),
    title: text(x.title, 500),
    description: text(x.description, 2000, true),
    author: text(x.author, 180),
    tags: Array.isArray(x.tags) ? x.tags.slice(0, 12).map((v) => text(v, 100)) : [],
    minutes: typeof x.minutes === "number" && x.minutes >= 1 && x.minutes <= 9999 ? Math.round(x.minutes) : 1,
    language: text(x.language, 16, true),
  };
  if (source.kind === "server") {
    item.link = new URL("/article/" + encodeURIComponent(id), source.url).href;
    if (isLanguage(x.source_language)) item.sourceLanguage = x.source_language;
    if (
      isLanguage(x.translation_language) &&
      item.sourceLanguage &&
      x.translation_language !== item.sourceLanguage
    ) {
      item.translationLanguage = x.translation_language;
      if (item.language === item.translationLanguage) {
        item.link += "?lang=" + item.language;
        item.stale = x.stale === true;
      }
    }
    if (detail) item.html = text(x.html, 6 << 20);
  } else {
    if (x.body !== undefined) item.body = text(x.body, 256 << 10);
    else item.markdown = localURL(x.markdown, source);
    if (x.link) {
      const link = new URL(text(x.link, 2048), source.url);
      if (link.origin !== new URL(source.url).origin || link.username || link.password) throw invalid();
      item.link = link.href;
    }
  }
  if (x.audio) {
    const a = record(x.audio);
    const url = localURL(a.url, source);
    if (
      source.kind === "server" &&
      !/^\/audio\/[a-f0-9]{64}$/.test(url.slice(new URL(source.url).origin.length))
    )
      throw invalid();
    const duration =
      typeof a.duration === "number" && a.duration > 0 && a.duration < 86400 ? a.duration : undefined;
    const language = text(a.language, 16, true);
    if (source.kind === "server" && item.sourceLanguage && (item.stale || language !== item.language))
      throw invalid();
    item.audio = { url, language, duration };
  }
  return item;
}

export function parsePage(raw: unknown, source: Source, offset = 0): Feed {
  const x = record(raw);
  if (x.version !== 1 || !Array.isArray(x.items) || x.items.length > 500) throw invalid();
  const items = x.items.map((value) => parseArticle(value, source));
  if (new Set(items.map((item) => item.id)).size !== items.length) throw invalid();
  const feed: Feed = { version: 1, title: text(x.title, 150), items };
  if (x.next !== undefined) {
    if (source.kind !== "server" || !items.length || x.next !== offset + items.length || x.next > 100000)
      throw invalid();
    feed.next = x.next;
  }
  return feed;
}
export function appendPage(first: Feed, more: Feed): Feed {
  const entries = new Map(first.items.map((item) => [item.id, item]));
  for (const item of more.items) entries.set(item.id, item);
  return { ...more, items: Array.from(entries.values()) };
}
export function duration(seconds: number) {
  const total = Math.max(0, Math.floor(seconds || 0));
  return Math.floor(total / 60) + ":" + String(total % 60).padStart(2, "0");
}
export function sameTrack(a: Article, b: Article) {
  return a.id === b.id && a.revision === b.revision && a.audio?.url === b.audio?.url;
}
export function displayError(e: unknown) {
  return e instanceof Error ? e.message : t("Try again.", "Попробуйте ещё раз.");
}

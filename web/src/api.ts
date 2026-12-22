import { createContext, useContext, useEffect, useState } from "react";
export type User = {
  avatar?: string | null;
  id: number;
  name: string;
  bio: string;
  role: "admin" | "member" | "author";
};
export type Session = {
  features: {
    demo: boolean;
    public_read: boolean;
    ranking: boolean;
    translation: boolean;
    translation_generation?: boolean;
    speech: boolean;
    gravatar: boolean;
    social: boolean;
    endorsements: boolean;
    comments: boolean;
    mcp: boolean;
    reader: boolean;
    git: boolean;
    git_mirror?: boolean;
  };
  brand: { name: string; logo?: string };
  user: User;
  logins: { path: string; label: string }[];
  git_imports: boolean;
  privacy: boolean;
};
export type Person = User & {
  articles: number;
  followers?: number;
  karma: number | null;
  following?: boolean;
};
export type Skill = {
  tag: string;
  articles: number;
  endorsements?: number;
  endorsed?: boolean;
};
export type Topic = { tag: string; articles: number; following?: boolean };
export type Language = "ru" | "en";
export const languageName = { ru: "Russian", en: "English" };
export const languageLabel = { ru: "Русский", en: "English" };
export type Doc = {
  language?: Language;
  title: string;
  description: string;
  tags: string[];
  related?: { repository: string; path: string; symbol?: string }[];
  body: string;
};
export function exportMarkdown(doc: Doc | Article) {
  const metadata = [
    "title: " + JSON.stringify(doc.title),
    "description: " + JSON.stringify(doc.description),
    "tags: " + JSON.stringify(doc.tags),
  ];
  if (doc.language && doc.language !== "und")
    metadata.push("language: " + doc.language);
  if (doc.related?.length)
    metadata.push("related: " + JSON.stringify(doc.related));
  return "---\n" + metadata.join("\n") + "\n---\n" + doc.body;
}
export type ArticleText = Pick<Doc, "title" | "description"> & { html: string };
export type Article = Omit<Doc, "language"> & {
  language?: Language | "und";
  source_language?: Language | "und";
  translation?: ArticleText & {
    language: Language;
    version: number;
    stale: boolean;
  };
  stale?: boolean;
  showcasePath?: string;
  git?: boolean;
  english?: ArticleText & { version: number; stale: boolean };
  en_match?: boolean;
  avatar?: string | null;
  id: number;
  slug: string;
  status: "draft" | "published";
  author: string;
  author_id: number;
  bio: string;
  html: string;
  version: number;
  updated_at: string;
  published_at: string;
  minutes: number;
  comments?: number;
  votes?: number;
  voted?: boolean;
  bookmarked: boolean;
  following?: boolean;
  discussion?: {
    avatar?: string | null;
    id: number;
    name: string;
    author_id: number;
    at: string;
    body: string;
  }[];
};

export const Current = createContext<Session>(null!);
export const useSession = () => useContext(Current);
export async function api<T = unknown>(
  path: string,
  method = "GET",
  body?: unknown,
): Promise<T> {
  if (import.meta.env.MODE === "showcase") {
    const { request } = await import("./showcase");
    return (await request(path, method, body)) as T;
  }
  const raw = body instanceof Blob;
  const res = await fetch("/api/" + path, {
    method,
    headers: {
      "X-Community": "1",
      ...(!raw && body ? { "Content-Type": "application/json" } : {}),
    },
    body: raw ? body : JSON.stringify(body),
  });
  if (res.status === 401) location.reload();
  const data = await res.json().catch(() => ({ error: "Unexpected response" }));
  if (!res.ok) throw new Error(data.error || "Something went wrong");
  return data;
}
export function refresh() {
  window.dispatchEvent(new Event("refresh"));
}
export function notify(message: string) {
  window.dispatchEvent(new CustomEvent("toast", { detail: message }));
}
export function handleError(err: unknown) {
  notify(err instanceof Error ? err.message : String(err));
}
export async function mutate(path: string, body?: unknown, method = "PUT") {
  await api(path, method, body);
  refresh();
}
export function useData<T>(path: string, poll?: (value: T) => boolean) {
  const [state, set] = useState<{ path: string; data?: T; error?: string }>({
    path,
  });
  useEffect(() => {
    let request = 0;
    let timer: number | undefined;
    function load() {
      clearTimeout(timer);
      const current = ++request;
      api<T>(path)
        .then((data) => {
          if (request !== current) return;
          set({ path, data });
          if (poll?.(data)) timer = window.setTimeout(load, 3000);
        })
        .catch((e) => {
          if (request === current) set({ path, error: e.message });
        });
    }
    load();
    window.addEventListener("refresh", load);
    return () => {
      request++;
      clearTimeout(timer);
      window.removeEventListener("refresh", load);
    };
  }, [path, poll]);
  return state.path === path
    ? state
    : { path, data: undefined, error: undefined };
}
export const topicPath = (t: string) => "/topic/" + encodeURIComponent(t);
export function time(iso: string) {
  const elapsed = Math.max(0, (Date.now() - Date.parse(iso)) / 60000);
  if (elapsed < 1) return "Just now";
  if (elapsed < 60) return Math.floor(elapsed) + "m ago";
  if (elapsed < 1440) return Math.floor(elapsed / 60) + "h ago";
  if (elapsed < 10080) return Math.floor(elapsed / 1440) + "d ago";
  return new Date(iso).toLocaleDateString("en", {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}

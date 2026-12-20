import { demo, sameTrack, type Article, type Source } from "./model.ts";

export interface KV {
  getItemSync(key: string): string | null;
  setItemSync(key: string, value: string): void;
  removeItemSync(key: string): unknown;
}
export interface Copy {
  summary: Article;
  key: string;
}
type Index = { bookmarks: Article[]; downloads: Copy[] };
type Position = { revision: string; url: string; seconds: number };

export function read<T>(db: KV, key: string, fallback: T): T {
  const value = db.getItemSync(key);
  if (!value) return fallback;
  try {
    return JSON.parse(value);
  } catch {
    return fallback;
  }
}
// A temporarily locked keychain must neither unlock nor delete a private
// library. Keep its saved source intact until the reader switches explicitly.
export function restoreSource(source: Source, getToken: (url: string) => string) {
  if (!source.secured) return { source, token: "" };
  try {
    const token = getToken(source.url);
    if (token) return { source, token };
  } catch {
    // SecureStore may throw before the device has been unlocked.
  }
  return { source: demo, token: "", locked: source };
}
function summary({ html, body, ...article }: Article): Article {
  return article;
}

// Keys never contain a token. The player writes progress independently so a
// time update doesn't serialize the entire offline library or its article bodies.
export class Library {
  private db: KV;
  private namespace: string;
  private index: Index;
  private positions: Map<string, Position>;
  private listeners = new Set<() => void>();
  constructor(db: KV, source: Source) {
    this.db = db;
    this.namespace = JSON.stringify([source.kind, source.url, source.secured]);
    this.index = read(db, this.namespace, { bookmarks: [], downloads: [] });
    this.positions = new Map(read(db, this.namespace + ":time", []));
  }
  snapshot = () => this.index;
  subscribe = (cb: () => void) => {
    this.listeners.add(cb);
    return () => {
      this.listeners.delete(cb);
    };
  };
  private commit(patch: Partial<Index>) {
    const next = { ...this.index, ...patch };
    this.db.setItemSync(this.namespace, JSON.stringify(next));
    this.index = next;
    for (const cb of this.listeners) cb();
  }
  star(item: Article) {
    const filtered = this.index.bookmarks.filter((a) => a.id !== item.id);
    this.commit({
      bookmarks: filtered.length === this.index.bookmarks.length ? [summary(item), ...filtered] : filtered,
    });
  }
  copy(id: string) {
    return this.index.downloads.find((entry) => entry.summary.id === id);
  }
  offline(id: string) {
    const entry = this.copy(id);
    return entry ? read<Article | undefined>(this.db, entry.key, undefined) : undefined;
  }
  file(item: Article) {
    const entry = this.copy(item.id);
    return entry?.summary.audio && sameTrack(entry.summary, item) ? entry.key : undefined;
  }
  // The caller writes the MP3 first. Only a complete copy replaces the old one.
  save(item: Article, key: string) {
    const old = this.copy(item.id);
    this.db.setItemSync(key, JSON.stringify(item));
    try {
      this.commit({
        downloads: [
          { key, summary: summary(item) },
          ...this.index.downloads.filter((d) => d.summary.id !== item.id),
        ],
      });
    } catch (e) {
      this.db.removeItemSync(key);
      throw e;
    }
    if (old) this.db.removeItemSync(old.key);
    return old;
  }
  remove(id: string) {
    const old = this.copy(id);
    if (!old) return;
    this.commit({ downloads: this.index.downloads.filter((d) => d.summary.id !== id) });
    this.db.removeItemSync(old.key);
    return old;
  }
  progress(item: Article) {
    const p = this.positions.get(item.id);
    return p && p.revision === item.revision && p.url === item.audio?.url ? p.seconds : 0;
  }
  remember(item: Article, seconds: number) {
    if (!item.audio || !Number.isFinite(seconds)) return;
    if (seconds <= 0) this.positions.delete(item.id);
    else this.positions.set(item.id, { revision: item.revision, url: item.audio.url, seconds });
    this.db.setItemSync(this.namespace + ":time", JSON.stringify(Array.from(this.positions)));
  }
  clear() {
    const copies = this.index.downloads;
    this.commit({ downloads: [], bookmarks: [] });
    for (const entry of copies) this.db.removeItemSync(entry.key);
    this.db.removeItemSync(this.namespace + ":time");
    this.positions.clear();
    return copies;
  }
}

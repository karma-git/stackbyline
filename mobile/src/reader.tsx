import React, {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { db, deleteAudio, getToken, request, setToken, writeAudio } from "./device";
import { Library, read, restoreSource, type Copy } from "./library";
import {
  appendPage,
  demo,
  displayError,
  parsePage,
  t,
  type Article,
  type Feed,
  type Language,
  type Source,
} from "./model";
import { ReaderClient } from "./network";

const sourceKey = "stackbyline.reader.source";
const builtIn = parsePage(require("../.generated/demo.json"), demo);

function session(source: Source, token: string, initial?: Feed, locked?: Source) {
  return {
    locked,
    client: new ReaderClient(source, request, token),
    library: new Library(db, source),
    initial: source.kind === "demo" ? builtIn : initial,
  };
}
function restore() {
  const { source, token, locked } = restoreSource(read(db, sourceKey, demo), getToken);
  return session(source, token, undefined, locked);
}
async function removeFile(entry?: Copy) {
  if (entry?.summary.audio) await deleteAudio(entry.key);
}
function useReaderState() {
  const [current, update] = useState(restore);
  const { client, library, initial } = current;
  const source = client.source;
  const index = useSyncExternalStore(library.subscribe, library.snapshot, library.snapshot);
  const [feed, setFeed] = useState<Feed | undefined>(initial);
  const [language, setLanguage] = useState<Language | "">("");
  const [loading, setLoading] = useState(false);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState("");
  const generation = useRef(0);
  const changing = useRef(false);
  const saving = useRef(false);

  async function refresh(next = false, preferred = language) {
    if (source.kind === "demo") return;
    const seq = ++generation.current;
    setLoading(true);
    setProblem("");
    try {
      const result = await client.page(next ? feed?.next : 0, preferred);
      if (seq === generation.current) {
        setLanguage(preferred);
        setFeed(next && feed ? appendPage(feed, result) : result);
      }
    } catch (e) {
      if (seq === generation.current) setProblem(displayError(e));
    } finally {
      if (seq === generation.current) setLoading(false);
    }
  }
  useEffect(() => {
    if (!initial) void refresh();
    return () => {
      ++generation.current;
    };
  }, [current]);

  async function connect(target: Source, token: string, stop: () => void) {
    if (saving.current || changing.current)
      throw new Error(t("Wait for the current download.", "Дождитесь загрузки."));
    changing.current = true;
    try {
      const remote = new ReaderClient(target, request, token);
      const page = target.kind === "demo" ? builtIn : await remote.page();
      if (saving.current) throw new Error(t("Wait for the current download.", "Дождитесь загрузки."));
      ++generation.current;
      stop();
      // Never associate a new account's credential with the former library.
      if (source.secured || current.locked) {
        const previous = current.locked ? new Library(db, current.locked) : library;
        await Promise.all(previous.clear().map(removeFile));
      }
      await setToken(target.url, token);
      db.setItemSync(sourceKey, JSON.stringify(target));
      update(session(target, token, page));
      setFeed(page);
      setLanguage("");
      setLoading(false);
      setProblem("");
    } finally {
      changing.current = false;
    }
  }
  async function download(item: Article) {
    if (changing.current || saving.current) return;
    saving.current = true;
    setBusy(item.id);
    const key = "reader-" + Date.now() + "-" + Math.random().toString(36).slice(2);
    try {
      const detail = await client.article(item);
      if (detail.audio) await writeAudio(key, await client.audio(detail));
      let old;
      try {
        old = library.save(detail, key);
      } catch (e) {
        if (detail.audio) await deleteAudio(key);
        throw e;
      }
      await removeFile(old);
    } finally {
      saving.current = false;
      setBusy("");
    }
  }
  async function remove(id: string) {
    await removeFile(library.remove(id));
  }
  return {
    source,
    library,
    index,
    connect,
    client,
    feed,
    loading,
    hasPrivateLibrary: source.secured || !!current.locked,
    problem: current.locked
      ? t(
          "Private library locked. Showing the demo. Unlock your device and restart Reader, or choose a source.",
          "Закрытая библиотека недоступна. Открыто демо. Разблокируйте устройство и перезапустите Reader или выберите источник.",
        )
      : problem,
    refresh,
    language,
    busy,
    download,
    remove,
  };
}

const Context = createContext<ReturnType<typeof useReaderState> | null>(null);
export function ReaderProvider({ children }: { children: ReactNode }) {
  const state = useReaderState();
  return <Context.Provider value={state}>{children}</Context.Provider>;
}
export function useReader() {
  return useContext(Context)!;
}

export function useArticle(id: string, offline: boolean, language?: Language) {
  const { client, library, index, feed, loading } = useReader();
  const copy = useMemo(() => library.offline(id), [id, index.downloads, library]);
  const summary = feed?.items.find((i) => i.id === id) ?? index.bookmarks.find((i) => i.id === id);
  const [result, set] = useState<{ article?: Article; error?: string; cached?: boolean }>({});
  const [retry, invalidate] = useState(0);
  useEffect(() => {
    let live = true;
    if (offline || !summary) {
      set(
        copy
          ? { article: copy, cached: true }
          : loading
            ? {}
            : { error: t("Article unavailable.", "Статья недоступна.") },
      );
    } else if (summary.body) {
      set({ article: summary });
    } else if (!summary.markdown && client.source.kind !== "server") {
      set(
        copy
          ? { article: copy, cached: true }
          : {
              error: t("Refresh the feed to read this article.", "Обновите ленту, чтобы прочитать статью."),
            },
      );
    } else {
      set({});
      client
        .article(summary, language)
        .then((article) => {
          if (live) set({ article });
        })
        .catch((e) => {
          if (live) set(copy ? { article: copy, cached: true } : { error: displayError(e) });
        });
    }
    return () => {
      live = false;
    };
  }, [client, summary, offline, copy, retry, loading, language]);
  return { ...result, retry: () => invalidate((x) => x + 1) };
}

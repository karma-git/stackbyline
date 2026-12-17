import { useState } from "react";
import { Headphones } from "lucide-react";
import { mutate, useData, type Article } from "./api";
import { Button } from "./ui";

type Language = "ru" | "en";
type Track = {
  lang: Language;
  version: number;
  state: "none" | "queued" | "ready" | "failed";
  url?: string;
  error?: string;
};
const labels = { ru: "Русский", en: "English" };

function isPending(tracks: Track[]) {
  return tracks.some((track) => track.state === "queued");
}

function Generate({ path, track }: { path: string; track: Track }) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const language = track.lang === "ru" ? "Russian" : "English";
  const failed = track.state === "failed";

  async function generate() {
    setBusy(true);
    setProblem("");
    try {
      await mutate(path, { lang: track.lang, version: track.version }, "POST");
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  if (busy || track.state === "queued")
    return <small role="status">Preparing {language} audio…</small>;

  return (
    <div>
      {(problem || failed) && (
        <p role="alert" className="text-error mb-2">
          {problem ||
            track.error ||
            "Could not generate " + language + " audio."}
        </p>
      )}
      <Button variant="outline" onClick={generate}>
        {failed ? "Retry" : "Generate"} {language} audio
      </Button>
    </div>
  );
}

export function Speech({
  article,
  author,
  preferred,
}: {
  article: Article;
  author: boolean;
  preferred: Language;
}) {
  const path = "articles/" + article.slug + "/speech";
  const { data, error } = useData<Track[]>(path, isPending);
  const [selected, setSelected] = useState<Language>();
  const tracks = (data ?? []).filter(
    (t) =>
      t.version ===
      (t.lang === "ru" ? article.version : article.english?.version),
  );
  const ready = tracks.filter((t) => t.state === "ready" && t.url);
  const active =
    ready.find((t) => t.lang === (selected ?? preferred)) ?? ready[0];
  const requests = author ? tracks.filter((t) => t.state !== "ready") : [];

  if (author && error)
    return (
      <p className="text-error mt-4" role="alert">
        {error}
      </p>
    );
  if (!active && !requests.length) return null;

  return (
    <section className="speech" aria-label="Article audio">
      <div className="flex items-center justify-between flex-wrap gap-2">
        <b className="flex items-center gap-2">
          <Headphones size={18} aria-hidden="true" />
          {active ? "Listen to this article" : "Article audio"}
        </b>
        {active &&
          (ready.length > 1 ? (
            <select
              aria-label="Audio language"
              value={active.lang}
              onChange={(e) => setSelected(e.target.value as Language)}
            >
              {ready.map((t) => (
                <option key={t.lang} value={t.lang} lang={t.lang}>
                  {labels[t.lang]}
                </option>
              ))}
            </select>
          ) : (
            <small lang={active.lang}>{labels[active.lang]}</small>
          ))}
      </div>
      {active && (
        <audio
          key={active.url}
          aria-label={"Listen in " + labels[active.lang]}
          controls
          preload="none"
          src={active.url}
          onPlay={() => setSelected(active.lang)}
        />
      )}
      {requests.length > 0 && (
        <div className="flex flex-wrap items-center gap-3">
          {requests.map((t) => (
            <Generate key={t.lang + t.version} path={path} track={t} />
          ))}
        </div>
      )}
    </section>
  );
}

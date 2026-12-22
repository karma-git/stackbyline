import { useState, useRef } from "react";
import { Link, useNavigate, useParams } from "react-router";
import {
  ArrowLeft,
  ArrowRight,
  Languages,
  PenLine,
  Upload,
} from "lucide-react";
import {
  api,
  refresh,
  useData,
  useSession,
  languageName,
  type Language,
  type Doc,
  type ArticleText,
} from "./api";
import { Button, Empty, Pending } from "./ui";

const stateLabels = {
  queued: "Translating…",
  ready: "Ready to review",
  failed: "Translation failed",
  none: "No draft yet",
  published: "Translation published",
};

type ReviewItem = {
  language: Language;
  slug: string;
  version: number;
  title: string;
  state: "queued" | "ready" | "failed";
};
type ReviewData = {
  git?: boolean;
  slug: string;
  version: number;
  status: "published" | "draft" | "revision";
  state: keyof typeof stateLabels;
  error?: string;
  source: ArticleText;
  source_language: Language | "und";
  language: Language | "";
  translation?: ArticleText;
  draft_id: number;
  manual: boolean;
};

function isQueued(data: ReviewData | ReviewItem) {
  return data.state === "queued";
}
function hasQueued(items: ReviewItem[]) {
  return items.some(isQueued);
}

export function Translations() {
  const generate = useSession().features.translation_generation;
  const { data, error } = useData<ReviewItem[]>(
    "translations",
    generate ? hasQueued : undefined,
  );
  return (
    <>
      <h1 className="mb-5">Translations to review</h1>
      {!data ? (
        <Pending error={error} />
      ) : !data.length ? (
        <Empty>No translations waiting for review.</Empty>
      ) : (
        data.map((item) => (
          <Link
            key={item.slug}
            className="card flex items-center justify-between gap-4 p-5"
            to={"/translations/" + item.slug}
          >
            <div>
              <h2 lang={item.language === "en" ? "ru" : "en"}>
                {item.title || "Untitled draft"}
              </h2>
              <small>
                Revision {item.version} · {languageName[item.language]} ·{" "}
                {item.state === "queued" && !generate
                  ? "Generation paused"
                  : stateLabels[item.state]}
              </small>
            </div>
            <ArrowRight size={18} />
          </Link>
        ))
      )}
    </>
  );
}

function Preview({
  text,
  lang,
}: {
  text: ArticleText;
  lang: Language | "und";
}) {
  return (
    <article lang={lang}>
      <h2 className="my-4">{text.title}</h2>
      <p className="lead">{text.description}</p>
      <div
        className="prose mt-5"
        dangerouslySetInnerHTML={{ __html: text.html }}
      />
    </article>
  );
}

export function Review() {
  const { slug } = useParams();
  const path = "articles/" + slug + "/translation";
  const generate = useSession().features.translation_generation;
  const { data, error } = useData<ReviewData>(
    path,
    generate ? isQueued : undefined,
  );
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const navigate = useNavigate();
  const file = useRef<HTMLInputElement>(null);
  async function upload(review: ReviewData, selected: File) {
    if (busy || !review.language) return;
    if (
      review.state === "ready" &&
      !confirm(
        "Replace the current draft? Readers will keep seeing the last approved translation.",
      )
    )
      return;
    if (
      review.state === "queued" &&
      !confirm("Use this file and stop the pending translation job?")
    )
      return;
    setProblem("");
    setBusy(true);
    try {
      const doc = await api<Doc>("import", "POST", selected);
      if (doc.language && doc.language !== review.language)
        throw new Error(
          "Set the file language to " + review.language + " or omit it.",
        );
      await api(path, "PUT", {
        version: review.version,
        language: review.language,
        title: doc.title,
        description: doc.description,
        body_md: doc.body,
      });
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      refresh();
      setBusy(false);
    }
  }

  async function submit(review: ReviewData, approve: boolean) {
    if (busy || !review.language) return;
    if (
      approve &&
      !confirm(
        review.status === "published"
          ? "Publish the " +
              languageName[review.language] +
              " translation of revision " +
              review.version +
              "?"
          : "Publish revision " +
              review.version +
              " in both Russian and English?",
      )
    )
      return;
    setProblem("");
    setBusy(true);
    try {
      await api(path + (approve ? "/approve" : ""), "POST", {
        version: review.version,
        ...(approve ? { draft_id: review.draft_id } : {}),
      });
      if (approve) navigate("/article/" + slug + "?lang=" + review.language);
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      // A newer revision may have superseded this preview in another tab.
      refresh();
      setBusy(false);
    }
  }

  if (!data) return <Pending error={error} />;
  const target = data.language ? languageName[data.language] : "";
  return (
    <>
      <div className="article-actions">
        <Link to="/translations">
          <ArrowLeft /> Translations to review
        </Link>
        {data.git ? (
          <Link className="ml-auto" to={"/article/" + slug}>
            View original
          </Link>
        ) : (
          <Link className="ml-auto" to={"/edit/" + slug}>
            <PenLine /> Edit original
          </Link>
        )}
      </div>
      <div className="flex items-center justify-between gap-4 flex-wrap mb-5">
        <div>
          <h1>Review translation</h1>
          <small role="status">
            Revision {data.version} ·{" "}
            {data.state === "queued" && !generate
              ? "Generation paused"
              : stateLabels[data.state]}
            {data.manual && " · Uploaded"}
          </small>
        </div>
        <div className="flex items-center flex-wrap gap-3">
          {target && (
            <>
              <input
                ref={file}
                type="file"
                accept=".md,.markdown,text/markdown"
                hidden
                onChange={(e) => {
                  const selected = e.target.files?.[0];
                  e.target.value = "";
                  if (selected) void upload(data, selected);
                }}
              />
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => file.current?.click()}
              >
                <Upload />
                Upload Markdown
              </Button>
            </>
          )}
          {generate &&
            target &&
            (data.state === "none" || data.state === "failed") && (
              <Button disabled={busy} onClick={() => submit(data, false)}>
                <Languages />
                {data.state === "failed"
                  ? "Retry translation"
                  : "Translate to " + target}
              </Button>
            )}
          {data.state === "ready" && data.translation && (
            <Button disabled={busy} onClick={() => submit(data, true)}>
              {data.status === "published"
                ? "Publish " + target
                : "Publish both"}
            </Button>
          )}
          {data.state === "published" && (
            <Link
              className="btn outline-btn"
              to={"/article/" + slug + "?lang=" + data.language}
            >
              Read in {target} <ArrowRight />
            </Link>
          )}
        </div>
      </div>
      {problem && (
        <p role="alert" className="mb-4 text-error">
          {problem}
        </p>
      )}
      <div className="review-grid">
        <section className="card">
          <b className="accent">
            {data.source_language === "und"
              ? "Original"
              : languageName[data.source_language] + " original"}
          </b>
          <Preview text={data.source} lang={data.source_language} />
        </section>
        <section className="card">
          <b className="accent">
            {!target
              ? "Translation"
              : data.state === "published"
                ? target
                : target + " draft"}
          </b>
          {data.translation && data.language ? (
            <Preview text={data.translation} lang={data.language} />
          ) : data.state === "failed" ? (
            <p className="my-4 text-error" role="alert">
              {data.error || "Could not generate a draft."}
            </p>
          ) : (
            <p className="my-4">
              {!target
                ? "Set the original language to English or Russian in the source first."
                : data.state === "queued" && generate
                  ? "You can leave this page and return from Translations when the draft is ready."
                  : "Upload a " +
                    target +
                    " Markdown file with a title in the YAML frontmatter. Keep the original headings, code and link destinations."}
            </p>
          )}
          {data.status !== "published" && (
            <p className="mt-4">
              To publish only the original, use{" "}
              <Link className="accent" to={"/edit/" + slug}>
                {data.status === "revision" ? "Update" : "Publish"} in the
                editor
              </Link>
              .
            </p>
          )}
        </section>
      </div>
    </>
  );
}

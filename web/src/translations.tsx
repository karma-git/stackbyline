import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { ArrowLeft, ArrowRight, Languages, PenLine } from "lucide-react";
import { api, refresh, useData, type ArticleText } from "./api";
import { Button, Empty, Pending } from "./ui";

const stateLabels = {
  queued: "Translating…",
  ready: "Ready to review",
  failed: "Translation failed",
  none: "No English draft yet",
  published: "English published",
};

type ReviewItem = {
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
  english?: ArticleText;
};

function isQueued(data: ReviewData | ReviewItem) {
  return data.state === "queued";
}
function hasQueued(items: ReviewItem[]) {
  return items.some(isQueued);
}

export function Translations() {
  const { data, error } = useData<ReviewItem[]>("translations", hasQueued);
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
              <h2 lang="ru">{item.title || "Untitled draft"}</h2>
              <small>
                Revision {item.version} · {stateLabels[item.state]}
              </small>
            </div>
            <ArrowRight size={18} />
          </Link>
        ))
      )}
    </>
  );
}

function Preview({ text, lang }: { text: ArticleText; lang: "ru" | "en" }) {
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
  const { data, error } = useData<ReviewData>(path, isQueued);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const navigate = useNavigate();

  async function submit(review: ReviewData, approve: boolean) {
    if (busy) return;
    if (
      approve &&
      !confirm(
        review.status === "published"
          ? "Publish the English translation of revision " +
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
      });
      if (approve) navigate("/article/" + slug + "?lang=en");
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      // A newer revision may have superseded this preview in another tab.
      refresh();
      setBusy(false);
    }
  }

  if (!data) return <Pending error={error} />;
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
            Revision {data.version} · {stateLabels[data.state]}
          </small>
        </div>
        {(data.state === "none" || data.state === "failed") && (
          <Button disabled={busy} onClick={() => submit(data, false)}>
            <Languages />
            {data.state === "failed"
              ? "Retry translation"
              : "Translate to English"}
          </Button>
        )}
        {data.state === "ready" && data.english && (
          <Button disabled={busy} onClick={() => submit(data, true)}>
            {data.status === "published" ? "Publish English" : "Publish both"}
          </Button>
        )}
        {data.state === "published" && (
          <Link
            className="btn outline-btn"
            to={"/article/" + slug + "?lang=en"}
          >
            Read in English <ArrowRight />
          </Link>
        )}
      </div>
      {problem && (
        <p role="alert" className="mb-4 text-error">
          {problem}
        </p>
      )}
      <div className="review-grid">
        <section className="card">
          <b className="accent">Russian original</b>
          <Preview text={data.source} lang="ru" />
        </section>
        <section className="card">
          <b className="accent">
            {data.state === "published" ? "English" : "English draft"}
          </b>
          {data.english ? (
            <Preview text={data.english} lang="en" />
          ) : data.state === "failed" ? (
            <p className="my-4 text-error" role="alert">
              {data.error || "Could not generate an English draft."}
            </p>
          ) : (
            <p className="my-4">
              {data.state === "queued"
                ? "You can leave this page and return from Translations when the draft is ready."
                : "Translate the saved Russian text, then review it here before publishing."}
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

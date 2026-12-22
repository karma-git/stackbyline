import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams, useLocation } from "react-router";
import {
  Archive,
  ArrowLeft,
  Download,
  Languages,
  PenLine,
  Trash2,
  BadgeCheck,
} from "lucide-react";
import {
  languageLabel,
  languageName,
  type Person,
  type Article,
  type Skill,
  exportMarkdown,
  handleError,
  mutate,
  time,
  useData,
  useSession,
  topicPath,
} from "./api";
import { Articles, CodeReferences } from "./ui";
import { Byline, Button, Empty, Follow, Pending, Reactions, Tags } from "./ui";
import { Avatar } from "./art";
import { AvatarEditor } from "./avatar-editor";
import { Speech } from "./speech";

export function Profile() {
  const { id } = useParams();
  const { user, features } = useSession();
  const { data, error } = useData<{ person: Person; skills: Skill[] }>(
    "people/" + id,
  );
  const [edit, setEdit] = useState(false);
  const [saving, setSaving] = useState(false);
  const [profileError, setProfileError] = useState("");
  useEffect(() => setEdit(false), [id]);
  if (!data) return <Pending error={error} />;
  const { person: p, skills } = data,
    own = p.id === user.id;
  return (
    <>
      <section className="card profile">
        <div className="flex items-center gap-4 flex-wrap">
          {own && import.meta.env.MODE !== "showcase" ? (
            <AvatarEditor user={p} />
          ) : (
            <Avatar id={p.id} src={p.avatar} size={66} />
          )}
          <div className="grow min-w-0 wrap-anywhere">
            <h1>{p.name}</h1>
            <p>{p.bio}</p>
          </div>
          {own ? (
            <Button
              variant="outline"
              onClick={() => {
                setProfileError("");
                setEdit(!edit);
              }}
            >
              {edit ? "Cancel" : "Edit profile"}
            </Button>
          ) : (
            <Follow author={p.id} active={p.following} />
          )}
        </div>
        {own && edit && (
          <form
            className="profile-form"
            onSubmit={(e) => {
              e.preventDefault();
              const fields = new FormData(e.currentTarget);
              setSaving(true);
              setProfileError("");
              mutate("me", { name: fields.get("name"), bio: fields.get("bio") })
                .then(() => setEdit(false))
                .catch((e: Error) => setProfileError(e.message))
                .finally(() => setSaving(false));
            }}
          >
            <label htmlFor="display-name">Display name</label>
            <input
              id="display-name"
              className="field"
              aria-describedby="display-hint"
              defaultValue={p.name}
              name="name"
              autoComplete="off"
              required
              maxLength={40}
              pattern="[^@＠]+"
              title="Choose a name without an @ sign."
            />
            <small id="display-hint">
              Choose a unique nickname. Uppercase and lowercase count as the
              same name. Your new name will appear on past articles
              {features.comments && " and comments"} too.
            </small>
            <label htmlFor="profile-bio">Bio</label>
            <input
              id="profile-bio"
              className="field"
              placeholder="What are you working on?"
              defaultValue={p.bio}
              name="bio"
              maxLength={180}
            />
            {profileError && (
              <div role="alert" className="text-sm text-error">
                {profileError}
              </div>
            )}
            <Button disabled={saving}>
              {saving ? "Saving…" : "Save changes"}
            </Button>
          </form>
        )}
        <div className="stats">
          <b>{p.articles}</b> articles
          {features.social && (
            <>
              {" "}
              · <b>{p.followers}</b> followers
            </>
          )}{" "}
          {p.karma != null && (
            <>
              · <b>{p.karma}</b> karma
            </>
          )}
        </div>
        {skills.length > 0 && (
          <>
            <h2>Expertise</h2>
            {skills.map((t) => (
              <div className="skill" key={t.tag}>
                <Link to={topicPath(t.tag)}>#{t.tag}</Link>
                <span>
                  {t.articles} {t.articles === 1 ? "article" : "articles"}
                </span>
                {features.endorsements && (
                  <Button
                    variant={t.endorsed ? "active" : "outline"}
                    disabled={own}
                    aria-pressed={t.endorsed}
                    onClick={() =>
                      mutate("endorse", {
                        author: p.id,
                        tag: t.tag,
                        active: !t.endorsed,
                      }).catch(handleError)
                    }
                  >
                    <BadgeCheck />
                    {own
                      ? "Endorsements"
                      : t.endorsed
                        ? "Endorsed"
                        : "Endorse"}{" "}
                    · {t.endorsements}
                  </Button>
                )}
              </div>
            ))}
          </>
        )}
      </section>
      <h2 className="sub">Articles</h2>
      <Articles query={"author=" + id} />
    </>
  );
}

export function ArticlePage() {
  const { slug } = useParams();
  const { data: a, error } = useData<Article>("articles/" + slug);
  const { user, features } = useSession();
  const { translation, speech } = features;
  const [body, setBody] = useState("");
  const nav = useNavigate();
  const { hash, search } = useLocation();
  const alternative =
    a?.translation ??
    (a?.english ? { ...a.english, language: "en" as const } : undefined);
  const translated =
    !!alternative &&
    new URLSearchParams(search).get("lang") === alternative.language;
  const text = translated ? alternative : a;
  const original = alternative
    ? alternative.language === "en"
      ? "ru"
      : "en"
    : a?.language;
  const lang = translated ? alternative.language : original;
  const article = useRef<HTMLDivElement>(null);
  const [toc, setToc] = useState<{ id: string; title: string }[]>([]);
  useEffect(() => {
    const headings = article.current?.querySelectorAll("h2,h3");
    if (headings)
      setToc(
        Array.from(headings, (h, i) => {
          if (!h.id) h.id = "heading-" + i;
          return { id: h.id, title: h.textContent || "" };
        }),
      );
    if (hash) document.getElementById(hash.slice(1))?.scrollIntoView();
  }, [text, hash]);
  if (!a || !text) return <Pending error={error} />;
  const owner = a.author_id === user.id;
  return (
    <>
      <div className="article-actions">
        <Link to="/">
          <ArrowLeft />
          {features.social ? "Feed" : "Articles"}
        </Link>
        <a
          download={
            import.meta.env.MODE === "showcase" ? a.slug + ".md" : undefined
          }
          href={
            import.meta.env.MODE === "showcase"
              ? "data:text/markdown;charset=utf-8," +
                encodeURIComponent(exportMarkdown(a))
              : "/api/articles/" +
                slug +
                "/export" +
                (translated ? "?lang=" + lang : "")
          }
          className="ml-auto"
        >
          <Download />
          Markdown
        </a>
        {owner && translation && user.role !== "member" && (
          <Link to={"/translations/" + slug}>
            <Languages />
            Translation
          </Link>
        )}
        {a.git && <span>Published from Git</span>}
        {owner && !a.git && (
          <Link to={"/edit/" + slug}>
            <PenLine />
            Edit
          </Link>
        )}
        {user.role === "admin" && (
          <button
            title="Archive article"
            onClick={() => {
              if (
                confirm(
                  "Archive this article and remove it from the community?",
                )
              )
                mutate("articles/" + a.id + "/archive", {}, "POST")
                  .then(() => nav("/"))
                  .catch(handleError);
            }}
          >
            <Archive />
          </button>
        )}
      </div>
      <article className="card reader">
        <div className="flex items-center justify-between flex-wrap gap-3">
          <Byline item={a} />
          <Follow author={a.author_id} active={a.following} />
        </div>
        {alternative && (
          <div className="languages" role="group" aria-label="Article language">
            <Link
              to={"/article/" + a.slug}
              lang={original}
              aria-current={!translated ? "page" : undefined}
            >
              {languageLabel[alternative.language === "en" ? "ru" : "en"]}
            </Link>
            <Link
              to={"?lang=" + alternative.language}
              lang={alternative.language}
              aria-current={translated ? "page" : undefined}
            >
              {languageLabel[alternative.language]}
            </Link>
            {alternative.stale && (
              <small>
                {languageName[alternative.language]} reflects an earlier
                revision of this article.
              </small>
            )}
          </div>
        )}
        <h1 lang={lang}>{text.title}</h1>
        <p lang={lang} className="lead">
          {text.description}
        </p>
        <Tags tags={a.tags} />
        {speech && a.status === "published" && (
          <Speech
            key={a.slug}
            article={a}
            author={owner && user.role !== "member"}
            preferred={lang === "en" ? "en" : "ru"}
          />
        )}
        {toc.length > 1 && (
          <details>
            <summary>On this page</summary>
            {toc.map((t) => (
              <a
                href={
                  (import.meta.env.MODE === "showcase"
                    ? "#/article/" + slug
                    : "") +
                  "#" +
                  t.id
                }
                lang={lang}
                key={t.id}
              >
                {t.title}
              </a>
            ))}
          </details>
        )}
        <div
          className="prose"
          lang={lang}
          ref={article}
          dangerouslySetInnerHTML={{ __html: text.html }}
        />
        <CodeReferences related={a.related} />
        <Reactions
          item={a}
          translated={translated ? alternative.language : undefined}
        />
      </article>
      {features.comments && (
        <section id="discussion" className="card discussion">
          <h2>Discussion ({a.comments})</h2>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              mutate("articles/" + a.id + "/comments", { body }, "POST")
                .then(() => setBody(""))
                .catch(handleError);
            }}
          >
            <textarea
              aria-label="Comment"
              className="field"
              placeholder="Share your experience…"
              maxLength={4000}
              value={body}
              onChange={(e) => setBody(e.target.value)}
            />
            <Button disabled={!body.trim()}>Comment</Button>
          </form>
          {a.discussion?.map((c) => (
            <div key={c.id} className="comment">
              <div className="by">
                <Link to={"/people/" + c.author_id}>
                  <Avatar src={c.avatar} id={c.author_id} size={28} />
                  {c.name}
                </Link>{" "}
                · {time(c.at)}
                {(c.author_id === user.id || user.role === "admin") && (
                  <button
                    title="Remove comment"
                    className="ml-auto"
                    onClick={() => {
                      if (confirm("Remove this comment?"))
                        mutate("comments/" + c.id, undefined, "DELETE").catch(
                          handleError,
                        );
                    }}
                  >
                    <Trash2 size={16} />
                  </button>
                )}
              </div>
              <p>{c.body}</p>
            </div>
          ))}
        </section>
      )}
    </>
  );
}
export function Audit() {
  const { data, error } =
    useData<
      { id: number; name: string; action: string; target: number; at: string }[]
    >("audit");
  return (
    <>
      <h1>Moderation log</h1>
      <div className="card mt-5 p-6">
        {!data ? (
          <Pending error={error} />
        ) : !data.length ? (
          <Empty>No actions yet</Empty>
        ) : (
          data.map((row) => (
            <p key={row.id}>
              {row.name} · {row.action.replace("_", " ")} #{row.target} ·{" "}
              {time(row.at)}
            </p>
          ))
        )}
      </div>
    </>
  );
}

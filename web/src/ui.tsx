import { type ButtonHTMLAttributes } from "react";
import { clsx } from "clsx";
import { twMerge } from "tailwind-merge";
import { cva, type VariantProps } from "class-variance-authority";
import { Link, useSearchParams } from "react-router";
import {
  Plus,
  Check,
  Bookmark,
  MessageSquare,
  Heart,
  FileText,
} from "lucide-react";
import { Avatar, Cover, tagColor } from "./art";
import {
  type Article,
  type Language,
  type Topic,
  type Person,
  useSession,
  useData,
  topicPath,
  time,
  mutate,
  handleError,
} from "./api";

export function CodeReferences({
  related,
  remove,
}: {
  related: Article["related"];
  remove?: (index: number) => void;
}) {
  if (!related?.length) return null;
  return (
    <section className="my-4 text-sm" aria-label="Related code">
      <strong>Related code</strong>
      <ul className="mt-2 grid gap-2">
        {related.map(({ repository, path, symbol }, index) => (
          <li key={index} className="flex items-center justify-between gap-3">
            <code className="wrap-anywhere">
              {repository} / {path}
              {symbol && " · " + symbol}
            </code>
            {remove && (
              <button
                type="button"
                className="underline"
                aria-label={
                  "Remove reference to " + path + (symbol ? " " + symbol : "")
                }
                onClick={() => remove(index)}
              >
                Remove
              </button>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

const button = cva("btn", {
  variants: {
    variant: {
      primary: "primary",
      outline: "outline-btn",
      ghost: "ghost",
      active: "active-btn",
    },
  },
  defaultVariants: { variant: "primary" },
});
export function Button({
  className,
  variant,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & VariantProps<typeof button>) {
  return (
    <button
      className={twMerge(clsx(button({ variant }), className))}
      {...props}
    />
  );
}
export function Pending({ error }: { error?: string }) {
  return (
    <div className="empty" role="status">
      {error || "Loading…"}
    </div>
  );
}
export function Empty({ children }: { children: React.ReactNode }) {
  return (
    <div className="empty">
      <FileText size={30} />
      {children}
    </div>
  );
}
export function Follow({
  author,
  tag,
  active,
  small = false,
}: {
  author?: number;
  tag?: string;
  active?: boolean;
  small?: boolean;
}) {
  const { features, user } = useSession();
  if (!features.social || user.id === author) return null;
  const label = (active ? "Unfollow " : "Follow ") + (tag || "author");
  return (
    <Button
      variant={active ? "active" : "outline"}
      title={label}
      aria-label={label}
      aria-pressed={active}
      className={small ? "small" : ""}
      onClick={() =>
        mutate("follow", { author, tag, active: !active }).catch(handleError)
      }
    >
      {active ? <Check /> : <Plus />}
      {!small && (active ? "Following" : "Follow")}
    </Button>
  );
}
export function TopicRow({ item: t }: { item: Topic }) {
  return (
    <div className="topic-row">
      <Link to={topicPath(t.tag)}>
        <span style={{ color: tagColor(t.tag) }}>#</span>
        {t.tag}
      </Link>
      <Follow tag={t.tag} active={t.following} small />
    </div>
  );
}
export function PersonRow({
  person: p,
  compact = false,
}: {
  person: Person;
  compact?: boolean;
}) {
  const { features } = useSession();
  return (
    <div className="person-row">
      <Link to={"/people/" + p.id}>
        <Avatar src={p.avatar} id={p.id} size={compact ? 36 : 48} />
        <div>
          <b>{p.name}</b>
          <small>{compact ? p.bio || p.articles + " articles" : p.bio}</small>
          {!compact && (
            <small>
              {p.articles} articles
              {features.social && <> · {p.followers} followers</>}{" "}
              {p.karma != null && "· " + p.karma + " karma"}
            </small>
          )}
        </div>
      </Link>
      {!compact ? (
        <Follow author={p.id} active={p.following} />
      ) : (
        <span
          className="metric"
          title={p.karma != null ? "Karma" : "Published articles"}
        >
          {p.karma != null ? "+" + p.karma : p.articles}
        </span>
      )}
    </div>
  );
}
export function Tags({ tags }: { tags: string[] }) {
  return (
    <div className="tags">
      {tags.map((t) => (
        <Link key={t} to={topicPath(t)}>
          {t}
        </Link>
      ))}
    </div>
  );
}
export function Byline({ item: a }: { item: Article }) {
  return (
    <div className="by">
      <Link to={"/people/" + a.author_id}>
        <Avatar src={a.avatar} id={a.author_id} size={28} />
        {a.author}
      </Link>
      <span>·</span>
      <time dateTime={a.published_at || a.updated_at}>
        {time(a.published_at || a.updated_at)}
      </time>
    </div>
  );
}
function matchedLanguage(a: Article) {
  return a.language && a.language !== "und" && a.language !== a.source_language
    ? a.language
    : a.en_match
      ? "en"
      : undefined;
}
function articlePath(slug: string, translated?: Language) {
  return "/article/" + slug + (translated ? "?lang=" + translated : "");
}

export function Reactions({
  item: a,
  translated = matchedLanguage(a),
}: {
  item: Article;
  translated?: Language;
}) {
  const { user, features } = useSession();
  const change = (name: string, active: boolean) =>
    mutate("articles/" + a.id + "/" + name, { active }).catch(handleError);
  return (
    <div className="reactions">
      {features.social && (
        <button
          className={a.voted ? "liked" : ""}
          aria-label={
            (a.voted ? "Remove appreciation" : "Mark as helpful") +
            ", " +
            a.votes
          }
          title={a.author_id === user.id ? "Appreciations" : "Helpful"}
          aria-pressed={a.voted}
          disabled={a.author_id === user.id}
          onClick={() => change("vote", !a.voted)}
        >
          <Heart fill={a.voted ? "currentColor" : "none"} />
          {a.votes}
        </button>
      )}
      {features.comments && (
        <Link
          to={articlePath(a.slug, translated) + "#discussion"}
          aria-label={a.comments + " comments"}
        >
          <MessageSquare />
          {a.comments}
        </Link>
      )}
      <span>{a.minutes} min read</span>
      <button
        className={"ml-auto " + (a.bookmarked ? "liked" : "")}
        title={a.bookmarked ? "Remove bookmark" : "Bookmark"}
        aria-pressed={a.bookmarked}
        onClick={() => change("bookmark", !a.bookmarked)}
      >
        <Bookmark fill={a.bookmarked ? "currentColor" : "none"} />
      </button>
    </div>
  );
}
export function Card({ item: a }: { item: Article }) {
  const draft = a.status === "draft",
    guide = import.meta.env.MODE === "showcase" && a.showcasePath,
    path =
      guide ||
      (draft ? "/edit/" + a.slug : articlePath(a.slug, matchedLanguage(a)));
  return (
    <article className="card feed-card">
      <div className="entry">
        <div className="summary">
          <Byline item={a} />
          <h2>
            <Link to={path} lang={a.language}>
              {a.title || "Untitled draft"}
            </Link>
          </h2>
          {a.description && <p lang={a.language}>{a.description}</p>}
          {a.stale && <small>Translation of a previous revision</small>}
          <Tags tags={a.tags} />
        </div>
        <Link
          to={path}
          tabIndex={-1}
          aria-hidden="true"
          className="illustration"
        >
          <Cover tag={a.tags[0] || "go"} />
        </Link>
      </div>
      {guide ? (
        <Link to={guide} className="accent">
          {guide.endsWith("/ru") ? "Читать статью" : "Read article"} →
        </Link>
      ) : draft ? (
        <Link to={path} className="accent">
          Continue editing →
        </Link>
      ) : (
        <Reactions item={a} />
      )}
    </article>
  );
}

export function Articles({
  query,
  empty = "No articles here yet.",
}: {
  query: string;
  empty?: string;
}) {
  const [params, setParams] = useSearchParams();
  const offset = Math.max(0, Number(params.get("offset")) || 0);
  const { data, error } = useData<Article[]>(
    "articles?" + query + "&offset=" + offset,
  );
  if (!data) return <Pending error={error} />;
  function move(n: number) {
    params.set("offset", String(n));
    setParams(params);
  }
  return (
    <>
      {!data.length && <Empty>{empty}</Empty>}
      {data.map((a) => (
        <Card key={a.id} item={a} />
      ))}
      <div className="flex justify-between">
        {offset > 0 && (
          <Button variant="outline" onClick={() => move(offset - 20)}>
            Previous
          </Button>
        )}
        {data.length === 20 && (
          <Button
            variant="outline"
            className="ml-auto"
            onClick={() => move(offset + 20)}
          >
            Next
          </Button>
        )}
      </div>
    </>
  );
}

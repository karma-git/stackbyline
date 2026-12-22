// The hosted sandbox runs entirely in one tab. Production builds omit this module.
import MarkdownIt from "markdown-it";
import { parse } from "yaml";
import type { Article as ServerArticle, Doc, User } from "./api";
import { story } from "./guides/story";
import avatar from "./guides/andrew-horbach.jpg";

type Article = ServerArticle &
  Required<Pick<ServerArticle, "votes" | "discussion">>;
const samples = import.meta.glob<string>("../../internal/app/examples/*.md", {
  query: "?raw",
  import: "default",
  eager: true,
});
export const md = new MarkdownIt({ html: false }).disable("image");
const key = "stackbyline-demo-v1";
const time = (hours = 0) =>
  new Date(Date.now() - hours * 3600000).toISOString();
function documentFrom(text: string): Doc {
  const match = /^---\r?\n([\s\S]*?)\r?\n---\r?\n/.exec(text);
  const fields = match
    ? parse(match[1], { maxAliasCount: 0, schema: "core", strict: false })
    : {};
  return {
    title: String(fields?.title ?? ""),
    language:
      fields?.language === "ru" || fields?.language === "en"
        ? fields.language
        : undefined,
    description: String(fields?.description ?? ""),
    tags: Array.isArray(fields?.tags) ? fields.tags.map(String) : [],
    related: Array.isArray(fields?.related)
      ? fields.related.slice(0, 8).map((ref: Record<string, unknown>) => ({
          repository: String(ref?.repository ?? ""),
          path: String(ref?.path ?? ""),
          symbol: ref?.symbol ? String(ref.symbol) : undefined,
        }))
      : undefined,
    body: text.slice(match?.[0].length ?? 0),
  };
}
function seed() {
  const people: User[] = [
    { id: 1, name: "Alex Morgan", bio: "Platform engineer", role: "admin" },
    {
      id: 2,
      name: "Maya Chen",
      bio: "Infrastructure engineer",
      role: "author",
    },
    { id: 3, name: "Noah Brooks", bio: "Database engineer", role: "author" },
    { id: 4, name: "Elena Rossi", bio: "Frontend engineer", role: "author" },
    {
      id: 5,
      name: "Lev Kim",
      bio: "Site reliability engineer",
      role: "author",
    },
    { id: 6, name: "Sam Taylor", bio: "Product designer", role: "member" },
  ];
  const comments = [
    "How do you handle the warm-up period for a new node pool?",
    "Checking rows removed by the filter helped us find a similar issue.",
    "Checking the URL on back navigation caught a subtle bug in our filters.",
  ];
  const articles: Article[] = Object.keys(samples)
    .sort()
    .map((file, i) => {
      const doc = documentFrom(samples[file]);
      const author = people[1 + (i % 4)],
        at = time(2 + i * 8);
      return {
        ...doc,
        id: i + 1,
        slug: doc.title
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, "-")
          .replace(/-$/, ""),
        author_id: author.id,
        author: author.name,
        bio: author.bio,
        version: 1,
        published_at: at,
        updated_at: at,
        status: "published",
        minutes: 2,
        html: "",
        bookmarked: false,
        voted: false,
        following: false,
        votes: [8, 12, 5, 7, 3, 1][i],
        comments: i < 3 ? 1 : 0,
        discussion:
          i < 3
            ? [
                {
                  id: i + 1,
                  author_id: 5,
                  name: people[4].name,
                  at,
                  body: comments[i],
                },
              ]
            : [],
      };
    });
  return {
    people,
    articles,
    user: 2,
    flags: ["2:tag:kubernetes", "2:tag:go", "2:tag:postgresql"],
    audit: [] as {
      id: number;
      name: string;
      action: string;
      target: number;
      at: string;
    }[],
  };
}
// Project pages are read-only and ship with the site. Keep them out of the
// tab's editable seed data so returning readers also see updated guides.
export const maintainer: User = {
  id: 7,
  name: "Andrew Horbach",
  bio: "Product Engineer",
  role: "author",
  avatar,
};
const sources = import.meta.glob<string>("./guides/{architecture,usage}.*.md", {
  query: "?raw",
  import: "default",
  eager: true,
});
export const guides = (["en", "ru"] as const).flatMap((lang, i) => {
  const text = story[lang];
  return (["story", "architecture", "usage"] as const).map((page, j) => {
    const doc =
      page === "story"
        ? {
            title: text.title,
            description: text.intro,
            tags: ["stackbyline", "markdown", "ai"],
            body: [
              text.story,
              text.search,
              text.question,
              text.answer,
              text.writing,
              text.markdown,
              text.translation,
              text.choices,
              text.reason,
              text.closing,
            ].join("\n"),
          }
        : documentFrom(sources[`./guides/${page}.${lang}.md`]);
    const at =
      page === "story" ? "2026-12-19T06:07:19Z" : "2026-12-20T01:54:00Z";
    const path = page === "story" ? "/about" : "/about/" + page;
    return {
      ...doc,
      id: -1 - j * 2 - i,
      slug: (page === "story" ? "about" : page) + (i ? "-ru" : ""),
      showcasePath: path + (i ? "/ru" : ""),
      author_id: maintainer.id,
      author: maintainer.name,
      bio: maintainer.bio,
      avatar,
      version: 1,
      published_at: at,
      updated_at: at,
      status: "published",
      minutes: Math.ceil(doc.body.split(/\s+/).length / 200),
      html: "",
      bookmarked: false,
      voted: false,
      following: false,
      votes: 0,
      comments: 0,
      discussion: [],
      page,
      lang,
      path,
    } satisfies Article & {
      page: typeof page;
      lang: typeof lang;
      path: string;
    };
  });
});
const saved = sessionStorage.getItem(key);
const db: ReturnType<typeof seed> = saved ? JSON.parse(saved) : seed();
const directory = [maintainer, ...db.people];
// Tabs opened before code references shipped still have the original sample.
if (saved) {
  const original = db.articles.find((a) => a.id === 1 && a.version === 1);
  if (original && !original.related) {
    const sample = documentFrom(samples["../../internal/app/examples/1.md"]);
    if (original.body === sample.body) original.related = sample.related;
  }
}
type Action = Partial<Doc> & {
  active?: boolean;
  tag?: string;
  author?: number;
  name?: string;
  bio?: string;
  subject?: string;
  status?: "draft" | "published";
};

export async function request(path: string, method: string, body: unknown) {
  const [route, query] = path.split("?");
  const [entity, id, action] = route.split("/");
  const params = new URLSearchParams(query);
  const user = db.people.find((p) => p.id === db.user)!;
  const input = (body || {}) as Action;
  const flag = (k: string) => user.id + ":" + k;
  const has = (k: string) => db.flags.includes(flag(k));
  function save(result: unknown = {}) {
    sessionStorage.setItem(key, JSON.stringify(db));
    return result;
  }
  function toggle(k: string) {
    db.flags = db.flags.filter((f) => f !== flag(k));
    if (input.active) db.flags.push(flag(k));
    return save();
  }
  if (route === "logout") {
    sessionStorage.removeItem(key);
    return {};
  }
  if (route === "demo") {
    db.user = input.subject === "alex" ? 1 : input.subject === "sam" ? 6 : 2;
    return save();
  }
  if (route === "me") {
    if (method === "PUT") {
      if (
        !input.name?.trim() ||
        directory.some(
          (p) =>
            p.id !== user.id &&
            p.name.toLowerCase() === input.name!.trim().toLowerCase(),
        )
      )
        throw Error("Choose a unique display name.");
      user.name = input.name.trim();
      user.bio = input.bio ?? "";
      return save();
    }
    return {
      user,
      brand: { name: "Stackbyline" },
      logins: [],
      features: {
        demo: true,
        ranking: false,
        public_read: false,
        speech: false,
        translation: false,
        social: true,
        comments: true,
        endorsements: true,
        gravatar: false,
        reader: false,
        mcp: false,
        git: false,
      },
      privacy: false,
      git_imports: false,
    };
  }
  if (route === "import" && body instanceof File) {
    if (body.size > 100000)
      throw Error("Try a Markdown file under 100 KB in this demo.");
    return documentFrom(await body.text());
  }
  if (route === "preview") return { html: md.render(input.body || "") };
  if (route === "audit") return db.audit;
  if (route === "follow")
    return toggle(input.author ? "author:" + input.author : "tag:" + input.tag);
  if (route === "endorse")
    return toggle("skill:" + input.author + ":" + input.tag);
  const published = db.articles
    .filter((a) => a.status === "published")
    .concat(guides);
  const tags = [...new Set(published.flatMap((a) => a.tags))];
  const topics = tags
    .map((tag) => ({
      tag,
      articles: published.filter((a) => a.tags.includes(tag)).length,
      following: has("tag:" + tag),
    }))
    .sort((a, b) => b.articles - a.articles);
  if (entity === "topics") return topics;
  const q = (params.get("q") || "").toLowerCase(),
    tag = params.get("tag");
  if (entity === "people") {
    const people = directory.map((p) => ({
      ...p,
      articles: published.filter((a) => a.author_id === p.id).length,
      following: has("author:" + p.id),
      followers: db.flags.filter((f) => f.endsWith(":author:" + p.id)).length,
      karma: null,
    }));
    if (!id)
      return people.filter(
        (p) =>
          (p.name + " " + p.bio).toLowerCase().includes(q) &&
          (!tag ||
            published.some(
              (a) => a.author_id === p.id && a.tags.includes(tag),
            )),
      );
    const person = people.find((p) => p.id === Number(id));
    if (!person) throw Error("Profile not found");
    const skills = tags
      .map((tag) => ({
        tag,
        articles: published.filter(
          (a) => a.author_id === person.id && a.tags.includes(tag),
        ).length,
        endorsed: has("skill:" + id + ":" + tag),
        endorsements: db.flags.filter((f) =>
          f.endsWith(":skill:" + id + ":" + tag),
        ).length,
      }))
      .filter((t) => t.articles);
    return { person, skills };
  }
  if (entity === "comments" && method === "DELETE") {
    for (const a of db.articles)
      a.discussion = a.discussion.filter((c) => c.id !== Number(id));
    return save();
  }
  if (entity !== "articles")
    throw Error("This feature requires a self-hosted instance.");
  function decorate(a: Article) {
    const author = directory.find((p) => p.id === a.author_id)!;
    return {
      ...a,
      author: author.name,
      bio: author.bio,
      comments: a.discussion.length,
      following: has("author:" + a.author_id),
      votes:
        a.votes + db.flags.filter((k) => k.endsWith(":vote:" + a.id)).length,
      voted: has("vote:" + a.id),
      bookmarked: has("bookmark:" + a.id),
    };
  }
  if (!id && method === "GET") {
    const view = params.get("view"),
      author = params.get("author"),
      offset = Number(params.get("offset") || 0);
    const results = (
      view === "drafts"
        ? db.articles.filter(
            (a) => a.author_id === user.id && a.status === "draft",
          )
        : published
    )
      .map(decorate)
      .filter(
        (a) =>
          (!author || a.author_id === Number(author)) &&
          (!tag || a.tags.includes(tag)) &&
          (view !== "saved" || a.bookmarked) &&
          (view !== "following" ||
            a.following ||
            a.tags.some((t) => has("tag:" + t))) &&
          [a.title, a.description, a.author, a.body, ...a.tags]
            .join(" ")
            .toLowerCase()
            .includes(q),
      );
    if (view === "popular") results.sort((a, b) => b.votes - a.votes);
    return results.slice(offset, offset + 20);
  }
  const found = db.articles.find((a) =>
    action ? a.id === Number(id) : a.slug === id,
  );
  if (id && !found) throw Error("Article not found in this tab.");
  if (method === "GET" && found)
    return { ...decorate(found), html: md.render(found.body) };
  if (found && action) {
    if (action === "vote" || action === "bookmark")
      return toggle(action + ":" + id);
    if (action === "comments")
      found.discussion.push({
        id: Date.now(),
        author_id: user.id,
        name: user.name,
        at: time(),
        body: input.body || "",
      });
    if (action === "archive" && user.role === "admin") {
      db.articles = db.articles.filter((a) => a !== found);
      db.audit.unshift({
        id: Date.now(),
        name: user.name,
        action: "archive",
        target: found.id,
        at: time(),
      });
    }
    return save();
  }
  const next = Date.now();
  const article: Article = {
    title: input.title ?? "",
    language: input.language,
    description: input.description ?? "",
    tags: input.tags ?? [],
    related: input.related,
    body: input.body ?? "",
    status: input.status ?? "draft",
    author: user.name,
    author_id: user.id,
    bio: user.bio,
    html: "",
    id: found?.id ?? next,
    slug: found?.slug ?? "post-" + next,
    version: (found?.version ?? 0) + 1,
    published_at: time(),
    updated_at: time(),
    minutes: Math.max(1, Math.ceil((input.body?.length ?? 0) / 1100)),
    bookmarked: false,
    following: false,
    voted: false,
    votes: found?.votes ?? 0,
    comments: 0,
    discussion: found?.discussion ?? [],
  };
  db.articles = [article, ...db.articles.filter((a) => a.id !== article.id)];
  return save(article);
}

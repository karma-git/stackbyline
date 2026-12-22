import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  BrowserRouter,
  HashRouter,
  Link,
  NavLink,
  Route,
  Routes,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router";
import * as Menu from "@radix-ui/react-dropdown-menu";
import * as Dialog from "@radix-ui/react-dialog";
import {
  ArrowRight,
  Bookmark,
  BookOpen,
  Check,
  ChevronDown,
  Clock3,
  Compass,
  FilePenLine,
  GitMerge,
  Hash,
  House,
  LockKeyhole,
  KeyRound,
  Languages,
  LogOut,
  Menu as MenuIcon,
  PenLine,
  Rss,
  Search,
  ShieldCheck,
  TrendingUp,
  UserRound,
  UsersRound,
  X,
} from "lucide-react";
import {
  type Session,
  type Topic,
  type Person,
  Current,
  api,
  handleError,
  topicPath,
  useData,
  useSession,
} from "./api";
import { Mark, Avatar, tagColor } from "./art";
import {
  Button,
  Articles,
  Empty,
  Follow,
  Pending,
  PersonRow,
  TopicRow,
} from "./ui";
import { ArticlePage, Profile, Audit } from "./pages";
import { Tokens } from "./tokens";
import { GitActivity } from "./git-imports";
import { Review, Translations } from "./translations";
import { ThemePicker } from "./theme";
import "./styles.css";
const showcase = import.meta.env.MODE === "showcase";
const Router = showcase ? HashRouter : BrowserRouter;
const About = showcase ? lazy(() => import("./guides/about")) : null;
const Editor = lazy(() => import("./editor"));

function Brand() {
  const { brand } = useSession();
  return (
    <Link to="/" className="brand" title={brand.name}>
      {brand.logo ? (
        <img src={brand.logo} alt="" width="32" height="32" />
      ) : (
        <Mark />
      )}
      <span>{brand.name}</span>
    </Link>
  );
}
const accounts = [
  ["alex", "Alex Morgan", "Admin"],
  ["maya", "Maya Chen", "Author"],
  ["sam", "Sam Taylor", "Member"],
];
async function demo(subject: string, destination = "/") {
  await api("demo", "POST", { subject });
  location.assign(destination);
}
function SignIn({ session }: { session: Session }) {
  const { privacy, features } = session;
  const { demo: isDemo, public_read } = features;
  const disabled = !isDemo && !session.logins.length;
  const destination = /^\/(edit|translations)\/[a-z0-9-]+$/.test(
    location.pathname,
  )
    ? location.pathname
    : "/";
  const publicLogin = public_read && !isDemo && !disabled;
  useEffect(() => {
    if (publicLogin) {
      const query =
        destination === "/"
          ? ""
          : "?return_to=" + encodeURIComponent(destination);
      location.replace("/sign-in" + query);
    }
  }, [publicLogin, destination]);
  if (publicLogin) return null;
  return (
    <main className="signin">
      <div className="card">
        <div className="flex items-center justify-between gap-3">
          <Brand />
          <ThemePicker />
        </div>
        <h1>
          {isDemo
            ? "Explore the demo"
            : disabled
              ? "Sign-in unavailable"
              : "Welcome back"}
        </h1>
        <p>
          {isDemo
            ? "Pick a local account to explore the engineering community."
            : disabled
              ? "No sign-in methods are enabled. Contact the site administrator."
              : "Sign in with your organization to read and publish engineering articles."}
        </p>
        {isDemo ? (
          accounts.map(([sub, name, role], i) => (
            <button
              className="login-row"
              key={sub}
              onClick={() => demo(sub, destination).catch(handleError)}
            >
              <Avatar id={[1, 2, 6][i]} />
              {name}
              <small>{role}</small>
              <ArrowRight />
            </button>
          ))
        ) : (
          <div className="flex flex-col gap-3">
            {session.logins.map(({ path, label }) => (
              <a
                key={path}
                href={
                  destination === "/"
                    ? path
                    : path + "?return_to=" + encodeURIComponent(destination)
                }
                className="btn primary"
              >
                {label} <ArrowRight />
              </a>
            ))}
          </div>
        )}
        {privacy && (
          <p>
            <a href="/privacy" className="underline">
              Privacy policy
            </a>
          </p>
        )}
      </div>
    </main>
  );
}
function Account() {
  const { user, privacy, git_imports, features } = useSession();
  const mirrors = features.git_mirror && user.role !== "member";
  const { demo: isDemo } = features;
  const navigate = useNavigate();
  return (
    <Menu.Root>
      <Menu.Trigger aria-label="Account" className="account">
        <Avatar src={user.avatar} id={user.id} size={36} />
        <ChevronDown size={16} />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content align="end" sideOffset={10} className="popup">
          <Menu.Label>
            {user.name} · {user.role}
          </Menu.Label>
          <Menu.Item onSelect={() => navigate("/people/" + user.id)}>
            <UserRound />
            My profile
          </Menu.Item>
          {((features.git && git_imports) || mirrors) && (
            <Menu.Item onSelect={() => navigate("/git-imports")}>
              <GitMerge />
              {mirrors
                ? git_imports
                  ? "Git activity"
                  : "Git mirrors"
                : "Git imports"}
            </Menu.Item>
          )}
          {!showcase && (
            <Menu.Item onSelect={() => navigate("/tokens")}>
              <KeyRound />
              API tokens
            </Menu.Item>
          )}
          {!showcase && (
            <Menu.Item asChild>
              <a href="/docs">
                <BookOpen />
                API docs
              </a>
            </Menu.Item>
          )}
          {privacy && (
            <Menu.Item asChild>
              <a href="/privacy">Privacy policy</a>
            </Menu.Item>
          )}
          {user.role === "admin" && (
            <Menu.Item onSelect={() => navigate("/audit")}>
              <ShieldCheck />
              Moderation log
            </Menu.Item>
          )}
          {isDemo && (
            <>
              <Menu.Separator />
              <Menu.Label>Switch demo account</Menu.Label>
              {accounts.map(([sub, name]) => (
                <Menu.Item
                  key={sub}
                  onSelect={() => demo(sub).catch(handleError)}
                >
                  {name}
                  {name === user.name && <Check />}
                </Menu.Item>
              ))}
            </>
          )}
          <Menu.Separator />
          <Menu.Item
            onSelect={() =>
              api("logout", "POST")
                .then(() => location.assign("/"))
                .catch(handleError)
            }
          >
            <LogOut />
            {showcase ? "Reset demo" : "Sign out"}
          </Menu.Item>
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}
function Nav({ topics }: { topics: Topic[] }) {
  const { user, features } = useSession();
  const { demo, public_read: visible, translation } = features;
  const lang = new URLSearchParams(useLocation().search).get("lang");
  const nav = [
    ["/", "Home", House],
    ["/topics", "Topics", Hash],
    ["/people", "People", UsersRound],
    ["/saved", "Bookmarks", Bookmark],
    ["/drafts", "Drafts", FilePenLine],
  ] as const;
  const selected = topics.filter((t) => t.following);
  return (
    <nav aria-label="Community">
      {nav.map(([to, label, Icon]) =>
        user.role !== "member" || to != "/drafts" ? (
          <NavLink key={to} to={to} end={to === "/"}>
            <Icon />
            {label}
          </NavLink>
        ) : null,
      )}
      {translation && user.role !== "member" && (
        <NavLink to="/translations">
          <Languages /> Translations
        </NavLink>
      )}
      {features.social && (
        <>
          <hr />
          <h3>My topics</h3>
          {selected.map(({ tag }) => (
            <NavLink key={tag} to={topicPath(tag)}>
              <span style={{ color: tagColor(tag) }}>#</span>
              {tag}
            </NavLink>
          ))}
          <Link className="browse" to="/topics">
            <Compass />
            Explore topics
          </Link>
        </>
      )}
      <div className="private">
        {visible ? <Rss /> : <LockKeyhole />}
        {demo ? (
          showcase ? (
            "Browser demo"
          ) : (
            "Local demo"
          )
        ) : visible ? (
          <a
            href={
              translation && (lang === "ru" || lang === "en")
                ? "/feed.xml?lang=" + lang
                : "/feed.xml"
            }
          >
            Public RSS
          </a>
        ) : (
          "Private community"
        )}
      </div>
    </nav>
  );
}
function Header({ topics }: { topics: Topic[] }) {
  const { user, brand } = useSession();
  const [open, setOpen] = useState(false);
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    setOpen(false);
    if (input.current)
      input.current.value = new URLSearchParams(search).get("q") || "";
    window.scrollTo(0, 0);
  }, [pathname, search]);
  useEffect(() => {
    function focus(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key === "k") {
        e.preventDefault();
        input.current?.focus();
      }
    }
    window.addEventListener("keydown", focus);
    return () => window.removeEventListener("keydown", focus);
  }, []);
  return (
    <header>
      <div className="wrap">
        <div className="logos">
          <Dialog.Root open={open} onOpenChange={setOpen}>
            <Dialog.Trigger aria-label="Open navigation" className="hamburger">
              <MenuIcon />
            </Dialog.Trigger>
            <Dialog.Portal>
              <Dialog.Overlay className="scrim" />
              <Dialog.Content className="drawer" aria-describedby={undefined}>
                <Dialog.Title>{brand.name}</Dialog.Title>
                <Dialog.Close aria-label="Close navigation">
                  <X />
                </Dialog.Close>
                <Nav topics={topics} />
              </Dialog.Content>
            </Dialog.Portal>
          </Dialog.Root>
          <Brand />
        </div>
        <form
          role="search"
          className="search"
          onSubmit={(e) => {
            e.preventDefault();
            const q = input.current?.value.trim();
            const lang = new URLSearchParams(search).get("lang");
            const target = new URLSearchParams();
            if (q) target.set("q", q);
            if (lang === "ru" || lang === "en") target.set("lang", lang);
            navigate({
              pathname: q ? "/search" : "/",
              search: target.toString(),
            });
            input.current?.blur();
          }}
        >
          <Search />
          <input
            ref={input}
            placeholder="Search articles, topics, people…"
            aria-label="Search articles, topics, people"
          />
          <kbd>⌘ K</kbd>
        </form>
        <div className="actions">
          {user.role !== "member" && (
            <Link className="btn primary" to="/write" aria-label="Write">
              <PenLine />
              <span>Write</span>
            </Link>
          )}
          <ThemePicker />
          <Account />
        </div>
      </div>
    </header>
  );
}

function Right({ topics }: { topics: Topic[] }) {
  const { data } = useData<Person[]>("people");
  const { ranking } = useSession().features;
  return (
    <aside aria-label="Discover" className="right">
      <section className="card">
        <h2>
          <TrendingUp />
          Popular topics
        </h2>
        {topics.slice(0, 5).map((t) => (
          <TopicRow key={t.tag} item={t} />
        ))}
        <Link className="all" to="/topics">
          Browse all topics
          <ArrowRight />
        </Link>
      </section>
      <section className="card">
        <h2>
          <UsersRound />
          {ranking ? "Top contributors" : "Contributors"}
        </h2>
        {data
          ?.filter((p) => p.articles > 0)
          .slice(0, 4)
          .map((p) => (
            <PersonRow key={p.id} person={p} compact />
          ))}
        <Link className="all" to="/people">
          Discover people
          <ArrowRight />
        </Link>
      </section>
    </aside>
  );
}

function Feed({ topics }: { topics: Topic[] }) {
  const { pathname } = useLocation();
  const { tag } = useParams();
  const [params, setParams] = useSearchParams();
  const requested = params.get("lang");
  const { features } = useSession();
  const languages = features.translation && pathname !== "/drafts";
  const lang =
    languages && (requested === "ru" || requested === "en") ? requested : "";
  const view = (features.social && params.get("view")) || "latest";
  const q = params.get("q") || "";
  const home = pathname === "/";
  const title = home
    ? features.social
      ? "Community feed"
      : "Articles"
    : tag
      ? "#" + tag
      : pathname === "/drafts"
        ? "Drafts"
        : pathname === "/saved"
          ? "Bookmarks"
          : "Search results";
  const item = topics.find((t) => t.tag === tag);
  const tabs = [
    ["latest", "Latest", Clock3],
    ["popular", "Popular", TrendingUp],
    ["following", "Following", Rss],
  ] as const;
  return (
    <>
      <div className="heading flex-wrap">
        <h1>{title}</h1>
        {languages && (
          <select
            className="language-choice ml-auto text-sm"
            aria-label="Preferred article language"
            value={lang}
            onChange={(e) => {
              const next = new URLSearchParams(params);
              if (e.target.value) next.set("lang", e.target.value);
              else next.delete("lang");
              next.delete("offset");
              setParams(next);
            }}
          >
            <option value="">Originals</option>
            <option value="ru">Русский</option>
            <option value="en">English</option>
          </select>
        )}
        {tag && <Follow tag={tag} active={!!item?.following} />}
      </div>
      {home && features.social && (
        <div className="tabs">
          {tabs.map(([v, name, Icon]) => (
            <Link
              className={view === v ? "selected" : ""}
              key={v}
              to={"/?view=" + v + (lang ? "&lang=" + lang : "")}
            >
              <Icon />
              {name}
            </Link>
          ))}
        </div>
      )}
      {q && (
        <p className="mb-5">
          Articles matching <b>“{q}”</b> ·{" "}
          <Link className="accent" to={"/people?q=" + encodeURIComponent(q)}>
            Find people
          </Link>{" "}
          ·{" "}
          <Link className="accent" to={"/topics?q=" + encodeURIComponent(q)}>
            Topics
          </Link>
        </p>
      )}
      {tag && (
        <Link
          className="all mb-5"
          to={"/people?tag=" + encodeURIComponent(tag)}
        >
          Find experts <ArrowRight />
        </Link>
      )}
      <Articles
        query={new URLSearchParams({
          view: home ? view : pathname.slice(1),
          ...(lang ? { lang } : {}),
          tag: tag || "",
          q,
        }).toString()}
        empty={
          q
            ? "No matching articles. Try another keyword."
            : view === "following"
              ? "Follow a topic or author to see their articles here."
              : pathname === "/drafts"
                ? "Your drafts will appear here as you write."
                : pathname === "/saved"
                  ? "Bookmark articles to read them later."
                  : "No articles yet. Be the first to publish."
        }
      />
    </>
  );
}
function Directory({ topics }: { topics: Topic[] }) {
  const { pathname } = useLocation();
  const people = pathname === "/people";
  const [params, setParams] = useSearchParams();
  const q = params.get("q") || "",
    tag = params.get("tag") || "";
  const { data, error } = useData<Person[]>("people?" + params);
  const matches = topics.filter((t) => t.tag.includes(q.toLowerCase()));
  return (
    <>
      <h1>
        {people ? "People" : "Topics"}
        {tag && " · #" + tag}
      </h1>
      <div className="search directory">
        <Search />
        <input
          aria-label="Filter"
          value={q}
          placeholder={
            people ? "Search by name, bio or expertise" : "Find a topic"
          }
          onChange={(e) => setParams({ q: e.target.value }, { replace: true })}
        />
        {(tag || q) && (
          <button aria-label="Clear" onClick={() => setParams({})}>
            <X />
          </button>
        )}
      </div>
      <div className="card directory-list">
        {people ? (
          !data ? (
            <Pending error={error} />
          ) : data.length ? (
            data.map((p) => <PersonRow key={p.id} person={p} />)
          ) : (
            <Empty>No people found</Empty>
          )
        ) : matches.length ? (
          matches.map((t) => <TopicRow key={t.tag} item={t} />)
        ) : (
          <Empty>No topics found</Empty>
        )}
      </div>
    </>
  );
}
function Workspace() {
  const { data: topics = [], error } = useData<Topic[]>("topics");
  const { pathname } = useLocation();
  const { user, git_imports, features } = useSession();
  const canTranslate = features.translation && user.role !== "member";
  const wide =
    pathname === "/write" ||
    pathname.startsWith("/edit/") ||
    (canTranslate && /^\/translations\/[^/]+\/?$/.test(pathname));
  return (
    <>
      {showcase && (
        <div className="demo-strip">
          <div className="wrap">
            <span>
              <b>Interactive demo</b> <span>Changes stay in this tab.</span>
            </span>
            <div className="demo-links">
              <Link to="/about">About Stackbyline</Link>
              <a
                href="https://github.com/karma-git/stackbyline"
                target="_blank"
                rel="noopener noreferrer"
              >
                GitHub ↗
              </a>
            </div>
          </div>
        </div>
      )}
      <Header topics={topics} />
      {wide ? (
        <main className="editor-wrap">
          <Suspense fallback={<Pending />}>
            <Routes>
              <Route path="/write" element={<Editor key={pathname} />} />
              <Route path="/edit/:slug" element={<Editor key={pathname} />} />
              {canTranslate && (
                <Route
                  path="/translations/:slug"
                  element={<Review key={pathname} />}
                />
              )}
            </Routes>
          </Suspense>
        </main>
      ) : (
        <div className="wrap layout">
          <aside aria-label="Workspace" className="left">
            <Nav topics={topics} />
          </aside>
          <main>
            {error && <p role="alert">{error}</p>}
            <Routes>
              {["/", "/drafts", "/saved", "/topic/:tag", "/search"].map(
                (path) => (
                  <Route
                    key={path}
                    path={path}
                    element={<Feed topics={topics} />}
                  />
                ),
              )}
              <Route path="/topics" element={<Directory topics={topics} />} />
              <Route path="/people" element={<Directory topics={topics} />} />
              <Route path="/people/:id" element={<Profile />} />
              <Route path="/article/:slug" element={<ArticlePage />} />
              {canTranslate && (
                <Route path="/translations" element={<Translations />} />
              )}
              <Route path="/tokens" element={<Tokens />} />
              {((features.git && git_imports) ||
                (features.git_mirror && user.role !== "member")) && (
                <Route path="/git-imports" element={<GitActivity />} />
              )}
              <Route path="/audit" element={<Audit />} />
              <Route
                path="*"
                element={
                  <Empty>
                    Page not found. <Link to="/">Go home</Link>
                  </Empty>
                }
              />
            </Routes>
          </main>
          <Right topics={topics} />
        </div>
      )}
    </>
  );
}
function App() {
  const { data, error } = useData<Session>("me");
  const [message, setMessage] = useState("");
  useEffect(() => {
    let timer: number;
    function toast(e: Event) {
      setMessage((e as CustomEvent).detail);
      clearTimeout(timer);
      timer = window.setTimeout(() => setMessage(""), 5000);
    }
    window.addEventListener("toast", toast);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("toast", toast);
    };
  }, []);
  return (
    <>
      {message && (
        <div className="toast" role="alert">
          {message}
        </div>
      )}
      {!data ? (
        <Pending error={error} />
      ) : (
        <Current.Provider value={data}>
          {data.user.id ? <Workspace /> : <SignIn session={data} />}
        </Current.Provider>
      )}
    </>
  );
}
createRoot(document.getElementById("root")!).render(
  <Router>
    {About ? (
      <Suspense fallback={<Pending />}>
        <Routes>
          <Route path="/about/*" element={<About />} />
          <Route path="*" element={<App />} />
        </Routes>
      </Suspense>
    ) : (
      <App />
    )}
  </Router>,
);

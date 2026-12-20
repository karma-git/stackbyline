import { useEffect, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  CirclePause,
  Download,
} from "lucide-react";
import { Link, Navigate, useLocation } from "react-router";
import { Mark } from "../art";
import { ThemePicker } from "../theme";
import { guides, maintainer, md } from "../showcase";
import { story } from "./story";
import sampleEn from "./note.en.md?raw";
import sampleRu from "./note.ru.md?raw";
import "./about.css";

type Guide = (typeof guides)[number];

function GitExample({ ru }: { ru: boolean }) {
  const [offline, setOffline] = useState(false);
  const rows = [
    [ru ? "Чтение и поиск" : "Read and search", "PostgreSQL → Go"],
    [ru ? "Скачать Markdown" : "Download Markdown", "Git @ SHA → Go"],
    [ru ? "Обновление из Git" : "Publish a merge", "Git → Go → PostgreSQL"],
  ];
  return (
    <figure className="story-example">
      <figcaption className="example-head">
        {ru ? "Публикация из Git" : "Git publishing model"}
        <label>
          <input
            type="checkbox"
            checked={offline}
            onChange={(e) => setOffline(e.target.checked)}
          />
          {ru ? "Имитировать сбой" : "Simulate Git outage"}
        </label>
      </figcaption>
      <dl aria-live="polite" aria-atomic="true">
        {rows.map(([label, path], i) => {
          const unavailable = offline && i > 0;
          return (
            <div key={label}>
              <dt>
                {label}
                <small>{path}</small>
              </dt>
              <dd>
                {unavailable ? (
                  <CirclePause size={17} />
                ) : (
                  <CheckCircle2 size={17} />
                )}
                {unavailable
                  ? ru
                    ? "Недоступно"
                    : "Unavailable"
                  : ru
                    ? "Доступно"
                    : "Available"}
              </dd>
            </div>
          );
        })}
      </dl>
    </figure>
  );
}

function Sample({ ru }: { ru: boolean }) {
  return (
    <div className="story-example sample">
      <a
        className="btn primary"
        download={ru ? "karpenter-ru.md" : "karpenter-en.md"}
        href={
          "data:text/markdown;charset=utf-8," +
          encodeURIComponent(ru ? sampleRu : sampleEn)
        }
      >
        <Download size={17} />
        {ru ? "Скачать пример .md" : "Download sample .md"}
      </a>
      <Link to="/write">
        {ru ? "Открыть редактор" : "Open editor"} <ArrowRight size={17} />
      </Link>
    </div>
  );
}

function Page({ guide }: { guide: Guide }) {
  const { page, lang, path, title, description, body } = guide;
  const ru = lang === "ru";
  const text = story[lang];
  const labels = ru
    ? {
        story: "История",
        architecture: "Архитектура",
        usage: "Как пользоваться",
      }
    : { story: "Story", architecture: "Architecture", usage: "How to use" };
  useEffect(() => {
    const previous = document.title,
      language = document.documentElement.lang;
    document.documentElement.lang = lang;
    document.title = title + " · " + maintainer.name;
    window.scrollTo(0, 0);
    return () => {
      document.title = previous;
      document.documentElement.lang = language;
    };
  }, [lang, title]);
  return (
    <div className="story-page" lang={lang}>
      <header className="story-head">
        <Link to="/" className="brand">
          <Mark />
          Stackbyline
        </Link>
        <div
          className="languages"
          role="group"
          aria-label={ru ? "Выбор языка" : "Language"}
        >
          <Link to={path} lang="en" aria-current={ru ? undefined : "page"}>
            English
          </Link>
          <Link
            to={path + "/ru"}
            lang="ru"
            aria-current={ru ? "page" : undefined}
          >
            Русский
          </Link>
        </div>
        <ThemePicker />
      </header>
      <main className="story">
        <nav
          className="story-nav"
          aria-label={ru ? "О проекте" : "About Stackbyline"}
        >
          {guides
            .filter((g) => g.lang === lang)
            .map((g) => (
              <Link
                key={g.page}
                to={g.showcasePath}
                aria-current={g.page === page ? "page" : undefined}
              >
                {labels[g.page]}
              </Link>
            ))}
        </nav>
        <h1>{title}</h1>
        <Link className="story-author" to={"/people/" + maintainer.id}>
          <img src={maintainer.avatar!} alt="" width={44} height={44} />
          <div>
            <strong>{maintainer.name}</strong>
            <small>{maintainer.bio}</small>
          </div>
        </Link>
        <p className="story-intro">{description}</p>
        {page === "story" ? (
          <>
            <p>{text.story}</p>
            <h2>{text.search}</h2>
            <blockquote>{text.question}</blockquote>
            <p>{text.answer}</p>
            <h2>{text.writing}</h2>
            <p>{text.markdown}</p>
            <p>{text.translation}</p>
            <h2>{text.choices}</h2>
            <p>{text.reason}</p>
            <p>{text.closing}</p>
            <aside className="story-next">
              <Link to={ru ? "/about/architecture/ru" : "/about/architecture"}>
                {ru
                  ? "Как читать статьи во время сбоя GitHub"
                  : "How articles stay online during a GitHub outage"}{" "}
                <ArrowRight size={17} />
              </Link>
              <Link to={ru ? "/about/usage/ru" : "/about/usage"}>
                {ru
                  ? "Как найти статью из VS Code или Zed"
                  : "Find an article from VS Code or Zed"}{" "}
                <ArrowRight size={17} />
              </Link>
            </aside>
          </>
        ) : (
          <>
            {page === "architecture" ? (
              <GitExample ru={ru} />
            ) : (
              <Sample ru={ru} />
            )}
            <div
              className="prose"
              dangerouslySetInnerHTML={{ __html: md.render(body) }}
            />
          </>
        )}
        <div className="story-links">
          <Link to="/">
            <ArrowLeft size={16} />
            {text.back}
          </Link>
          <Link
            to="/article/running-karpenter-in-production"
            className="btn primary"
          >
            {text.try}
            <ArrowRight size={16} />
          </Link>
        </div>
      </main>
    </div>
  );
}

export default function About() {
  const path = useLocation().pathname.replace(/\/$/, "");
  const guide = guides.find((g) => g.showcasePath === path);
  return guide ? (
    <Page key={path} guide={guide} />
  ) : (
    <Navigate replace to="/about" />
  );
}

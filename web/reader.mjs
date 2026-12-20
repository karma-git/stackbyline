// Build the static feed from the exact texts used by the browser demo.
// The caller supplies its own YAML parser so mobile and web install independently.
import { createHash } from "node:crypto";
import { readFileSync, readdirSync } from "node:fs";
import { story } from "./src/guides/story.ts";
import recordings from "./recordings.json" with { type: "json" };

const digest = (value) => createHash("sha256").update(value).digest("hex");
export function demoFeed(parse, withAudio) {
  function markdown(path) {
    const source = readFileSync(new URL(path, import.meta.url), "utf8");
    const [, header, body] = /^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/.exec(source);
    const { title, description, tags } = parse(header, { maxAliasCount: 0 });
    return { title, description, tags, body };
  }
  const items = [];
  function add(doc, author, path, language, spoken = doc.body) {
    const recording = recordings[path];
    const revision = digest(doc.title + "\n" + doc.body);
    const item = {
      id: path.replace(/^\/(article\/)?/, "").replaceAll("/", "-"),
      revision,
      ...doc,
      author,
      language,
      minutes: Math.max(1, Math.ceil(doc.body.trim().split(/\s+/).length / 200)),
      link: "/#" + path,
    };
    if (withAudio && recording && recording.revision === digest(doc.title + "\n" + spoken)) {
      item.audio = {
        url: "/stackbyline-demo/listen/mp3/" + recording.file,
        duration: recording.duration,
        language,
      };
    }
    items.push(item);
  }
  const dir = "../internal/app/examples/";
  const authors = ["Maya Chen", "Noah Brooks", "Elena Rossi", "Lev Kim"];
  readdirSync(new URL(dir, import.meta.url))
    .filter((file) => file.endsWith(".md"))
    .sort()
    .forEach((file, i) => {
      const doc = markdown(dir + file);
      const slug = doc.title
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/-$/, "");
      add(doc, authors[i % authors.length], "/article/" + slug, "en");
    });
  for (const language of ["ru", "en"]) {
    const s = story[language];
    const suffix = language === "ru" ? "/ru" : "";
    const paragraphs = [
      s.story,
      s.search,
      s.question,
      s.answer,
      s.writing,
      s.markdown,
      s.translation,
      s.choices,
      s.reason,
      s.closing,
    ];
    const body = [
      s.story,
      "## " + s.search,
      "> " + s.question,
      s.answer,
      "## " + s.writing,
      s.markdown,
      s.translation,
      "## " + s.choices,
      s.reason,
      s.closing,
    ].join("\n\n");
    add(
      { title: s.title, description: s.intro, tags: ["stackbyline", "markdown", "ai"], body },
      "Andrew Horbach",
      "/about" + suffix,
      language,
      [s.intro, ...paragraphs].join("\n"),
    );
    for (const page of ["architecture", "usage"]) {
      add(
        markdown(`./src/guides/${page}.${language}.md`),
        "Andrew Horbach",
        "/about/" + page + suffix,
        language,
      );
    }
  }
  return { version: 1, title: "Stackbyline", items };
}

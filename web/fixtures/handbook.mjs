// Offline checks and Wiki navigation. Run from the repository root.
import {
  globSync,
  mkdirSync,
  readFileSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { dirname, join } from "node:path";
import MarkdownIt from "markdown-it";
import assert from "node:assert/strict";

const md = new MarkdownIt();
const files = globSync(["*.md", "docs/**/*.md", ".github/*.md"]);
const handbook = "docs/README.md";
const headings = new Map();
const links = [];
for (const file of files) {
  const tokens = md.parse(readFileSync(file, "utf8"), {});
  const anchors = new Set();
  headings.set(file, anchors);
  for (const [i, token] of tokens.entries()) {
    if (token.type === "heading_open") {
      const slug = tokens[i + 1].content
        .toLowerCase()
        .replace(/[^\p{L}\p{N}_ -]/gu, "")
        .replaceAll(" ", "-");
      anchors.add(slug);
    }
    for (const part of token.children || []) {
      const href = part.attrGet("href") || part.attrGet("src");
      if (href && !/^[a-z]+:|^\/\//i.test(href)) links.push({ file, href });
    }
  }
}

function target(file, href) {
  const [path, anchor] = decodeURIComponent(href).split("#");
  const dest = path ? join(dirname(file), path) : file;
  const message = file + " → " + href;
  assert(
    !dest.startsWith("../") && statSync(dest, { throwIfNoEntry: false }),
    message,
  );
  if (anchor && dest.endsWith(".md"))
    assert(headings.get(dest)?.has(anchor), message);
  return dest + (anchor ? "#" + anchor : "");
}

for (const { file, href } of links) target(file, href);
console.log(
  "Checked",
  links.length,
  "local links and images in",
  files.length,
  "Markdown files",
);

// Wiki pages live in a separate repository. Only the handbook owns the list.
const start = readFileSync(handbook, "utf8")
  .split("## Start here\n")[1]
  .split("\n## ")[0];
const base = "https://github.com/karma-git/stackbyline/blob/main/";
const nav =
  start
    .trim()
    .split("\n")
    .map((line) => {
      const [, label, href] = line.match(/^- \[([^\]]+)\]\(([^)]+)\)$/);
      return "- [" + label + "](" + base + target(handbook, href) + ")";
    })
    .join("\n") + "\n";
mkdirSync("bin/wiki", { recursive: true });
for (const [page, title] of [
  ["Home", "# Stackbyline handbook"],
  ["_Sidebar", "**Stackbyline**"],
]) {
  const content = title + "\n\n" + nav;
  assert(md.render(content).includes('<a href="' + base));
  writeFileSync("bin/wiki/" + page + ".md", content);
}
console.log("Prepared bin/wiki/Home.md and bin/wiki/_Sidebar.md locally");

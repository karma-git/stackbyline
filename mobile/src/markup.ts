import MarkdownIt from "markdown-it";
import { parseDocument } from "htmlparser2";
import hljs from "highlight.js/lib/core";
import bash from "highlight.js/lib/languages/bash";
import go from "highlight.js/lib/languages/go";
import javascript from "highlight.js/lib/languages/javascript";
import typescript from "highlight.js/lib/languages/typescript";
import python from "highlight.js/lib/languages/python";
import sql from "highlight.js/lib/languages/sql";
import yaml from "highlight.js/lib/languages/yaml";
import json from "highlight.js/lib/languages/json";

for (const [name, grammar] of Object.entries({
  bash,
  go,
  javascript,
  typescript,
  python,
  sql,
  yaml,
  json,
})) {
  hljs.registerLanguage(name, grammar);
}
const md = new MarkdownIt({
  html: false,
  highlight(code, language) {
    if (code.length > 12000 || !hljs.getLanguage(language)) return "";
    return hljs.highlight(code, { language, ignoreIllegals: true }).value;
  },
});

export function markup(article: { body?: string; html?: string }) {
  return parseDocument(article.html ?? md.render(article.body ?? "")).children;
}
export type Node = ReturnType<typeof markup>[number];

export function linkURL(href: string, base: string) {
  try {
    const url = new URL(href, base);
    if (url.protocol === "https:" && !url.username && !url.password) return url.href;
  } catch {}
  return undefined;
}

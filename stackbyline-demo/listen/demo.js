// The demo is a hash-routed static build. Mount audio only when its reader is
// present, and leave the browser-only Markdown editor and article data alone.
const navLabel =
  '<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 16v-4a9 9 0 0 1 18 0v4M3 13h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Zm18 0h-3a2 2 0 0 0-2 2v3a2 2 0 0 0 2 2h1a2 2 0 0 0 2-2Z"/></svg>Listen';
let active,
  revision = 0;
function refresh() {
  for (const nav of document.querySelectorAll('nav[aria-label="Community"]')) {
    if (nav.querySelector('a[href="/stackbyline-demo/listen/"]')) continue;
    const link = document.createElement("a");
    link.href = "/stackbyline-demo/listen/";
    link.innerHTML = navLabel;
    nav.querySelector("a")?.after(link);
  }
  const reader = document.querySelector("article.reader, main.story");
  const route = location.hash.slice(1).split(/[?#]/)[0].replace(/\/$/, "");
  const title = reader?.querySelector("h1")?.textContent;
  const markdown = document
    .querySelector(".article-actions a[download]")
    ?.getAttribute("href");
  if (
    active &&
    active.reader === reader &&
    active.route === route &&
    active.title === title &&
    active.markdown === markdown
  )
    return;
  const version = ++revision;
  active?.dispose?.();
  active = null;
  if (!reader || !title) return;
  active = { reader, route, title, markdown };
  if (!document.querySelector('link[href="/stackbyline-demo/listen/controls.css"]')) {
    const css = document.createElement("link");
    css.rel = "stylesheet";
    css.href = "/stackbyline-demo/listen/controls.css";
    document.head.append(css);
  }
  import("./inline.js")
    .then(async ({ attach }) => {
      if (version !== revision) return;
      const dispose = await attach(
        reader,
        route,
        title,
        markdown,
        () => version === revision && reader.isConnected,
      );
      if (version === revision) active.dispose = dispose;
      else dispose?.();
    })
    .catch(() => {
      /* The article stays readable if the optional player is unavailable. */
    });
}
const observer = new MutationObserver((changes) => {
  for (const change of changes) {
    const node = change.target.nodeType === 1 ? change.target : change.target.parentElement;
    if (node?.closest(".voice-inline")) continue;
    if (change.type === "characterData" && !node?.closest("h1")) continue;
    if (
      change.type === "attributes" &&
      !node?.matches(".article-actions a[download],.story-page")
    )
      continue;
    refresh();
    break;
  }
});
observer.observe(document.body, {
  subtree: true,
  childList: true,
  characterData: true,
  attributeFilter: ["href", "lang"],
});
window.addEventListener("hashchange", refresh);
refresh();

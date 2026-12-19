import { tracks } from "./tracks.js";
import { player, icon } from "./player.js";

// Match the original title and Markdown body, or the two story translations.
// A reader can edit any example inside the tab without updating its slug.
async function matches(reader, title, markdown, track) {
  let body;
  if (reader.matches(".story")) {
    body = Array.from(
      reader.querySelectorAll(":scope>p,:scope>h2,:scope>blockquote"),
      (n) => n.textContent,
    ).join("\n");
  } else {
    if (!markdown?.startsWith("data:text/markdown")) return false;
    const source = decodeURIComponent(markdown.slice(markdown.indexOf(",") + 1));
    body = source.replace(/^---\n[\s\S]*?\n---\n/, "");
  }
  const bytes = new TextEncoder().encode(title + "\n" + body);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return (
    Array.from(new Uint8Array(digest), (n) => n.toString(16).padStart(2, "0")).join("") ===
    track.revision
  );
}
export async function attach(reader, route, title, markdown, current) {
  const item = tracks.find((t) => t.path === route && t.title === title);
  const insert = reader.querySelector(":scope>.story-intro,:scope>details,:scope>.prose");
  if (!item || !insert || !(await matches(reader, title, markdown, item)) || !current())
    return;
  const ru = item.lang === "ru";
  const section = document.createElement("section");
  section.className = "voice-inline";
  section.lang = item.lang;
  section.setAttribute("aria-label", ru ? "Озвучка статьи" : "Article audio");
  section.innerHTML =
    '<div class="voice-heading"><strong>' +
    (ru ? "Слушать статью" : "Listen to this article") +
    "</strong>" +
    '<a href="/stackbyline-demo/listen/' +
    (ru ? "?lang=ru" : "") +
    "#" +
    item.short +
    '">' +
    (ru ? "Все записи" : "All audio") +
    icon("arrow", 15) +
    "</a></div>" +
    '<div class="voice-line"><button class="voice-play" type="button"></button>' +
    '<div class="voice-progress"><div class="voice-bars" aria-hidden="true"></div>' +
    '<input class="voice-seek" type="range" min="0" step="0.05" value="0"></div>' +
    '<div class="voice-time"><span class="voice-current"></span> / <span class="voice-total"></span></div></div>' +
    '<div class="voice-foot"><span>' +
    (ru ? "ИИ-голос " : "AI voice ") +
    item.voice +
    " · ElevenLabs</span>" +
    '<select class="voice-rate"></select><a class="voice-file"></a></div>' +
    '<div role="alert" class="voice-error" hidden></div><audio preload="none"></audio>';
  const instance = player(section, ru);
  instance.load(item);
  insert.before(section);
  return () => {
    instance.destroy();
    section.remove();
  };
}

import { tracks } from "./tracks.js";
import { articles } from "./articles.js";
import { player, clock, icon, label, read } from "./player.js";

const $ = (selector) => document.querySelector(selector);
const offline = location.protocol === "file:";
const explicit = new URLSearchParams(location.search).get("lang");
const ru = explicit ? explicit === "ru" : offline || navigator.language.startsWith("ru");
const say = (en, russian) => (ru ? russian : en);
const element = (tag, cls, text) => {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text !== undefined) el.textContent = text;
  return el;
};
const pad = (n) => String(n).padStart(2, "0");
const linkToDemo = offline ? "https://stackbyline.andrewhorbach.com/" : "/";
const langName = (t) =>
  t.lang === "ru" ? say("Russian", "Русский") : say("English", "Английский");
const panel = $(".voice-panel"),
  board = $("#queue"),
  story = $("#body"),
  chapters = $("#chapters");
const listTab = $("#list"),
  textTab = $("#article");
const currentLanguage = say("en", "ru");
document.documentElement.lang = currentLanguage;
$(".brand").href = linkToDemo;
$(".library-name").textContent = say("Audio library", "Аудиотека");
$(".languages").setAttribute("aria-label", say("Interface language", "Язык интерфейса"));
$("#" + currentLanguage).setAttribute("aria-current", "page");
$(".tabs").setAttribute("aria-label", say("Library view", "Разделы аудиотеки"));
listTab.innerHTML = icon("list", 19) + say("All tracks", "Все записи");
textTab.innerHTML = icon("book", 19) + say("Article", "Текст статьи");
$(".length").textContent =
  tracks.length + " · " + clock(Math.round(tracks.reduce((acc, t) => acc + t.duration, 0)));
$(".markers summary").textContent = say("Chapters", "Главы");
if (matchMedia("(max-width:860px)").matches) $(".markers").open = false;
$("#credit").textContent = say("AI narration by ElevenLabs", "Озвучено с помощью ElevenLabs");
$(".original").innerHTML =
  say("Read on Stackbyline", "Читать на Stackbyline") + icon("link", 16);
function view(text) {
  listTab.setAttribute("aria-pressed", String(!text));
  textTab.setAttribute("aria-pressed", String(text));
  board.hidden = text;
  story.hidden = !text;
}
listTab.onclick = () => view(false);
textTab.onclick = () => view(true);
view(false);
function chooseFromHash() {
  return tracks.findIndex((t) => t.short === location.hash.substring(1));
}
function control(id, en, rus, action, size) {
  const button = $("#" + id);
  button.innerHTML = icon(id, size);
  label(button, say(en, rus));
  button.onclick = action;
}
let chosen = -1,
  lastChapter = -1,
  lastPlaying = false,
  lastRow = -1;
const rows = tracks.map((t, i) => {
  const row = element("button", "row");
  const index = element("span", "index", pad(i + 1));
  index.setAttribute("aria-hidden", "true");
  const entry = element("span", "entry");
  const title = element("strong", "", t.title);
  title.lang = t.lang;
  entry.append(title, element("small", "", t.author + " · " + t.lang.toUpperCase()));
  row.append(index, entry, element("time", "", clock(Math.round(t.duration))));
  row.onclick = () => {
    if (i === chosen) transport.toggle();
    else select(i, true);
  };
  board.append(row);
  return row;
});
function showPosition(track, position, playing) {
  if (lastRow !== chosen || playing !== lastPlaying) {
    if (lastRow !== chosen && lastRow >= 0) {
      rows[lastRow].removeAttribute("aria-current");
      rows[lastRow].firstChild.textContent = pad(lastRow + 1);
    }
    const row = rows[chosen];
    row.setAttribute("aria-current", "true");
    row.firstChild.innerHTML = icon(playing ? "pause" : "play", 16);
    lastRow = chosen;
    lastPlaying = playing;
  }
  const chapter = track.chapters.filter((t) => position >= t).length;
  if (lastChapter !== chapter) {
    for (const [i, button] of Array.from(chapters.children).entries()) {
      if (i === chapter) button.setAttribute("aria-current", "true");
      else button.removeAttribute("aria-current");
    }
    lastChapter = chapter;
  }
}
const transport = player(panel, ru, showPosition, () => {
  if (chosen + 1 < tracks.length) select(chosen + 1, true, true);
});
control("previous", "Previous track", "Предыдущая запись", () => select(chosen - 1, true), 21);
control("next", "Next track", "Следующая запись", () => select(chosen + 1, true), 21);
control("back", "Back 10 seconds", "Назад на 10 секунд", () => transport.skip(-10), 26);
control("forward", "Forward 10 seconds", "Вперёд на 10 секунд", () => transport.skip(10), 26);
function playSection(at) {
  transport.go(at);
  transport.start();
}
function renderArticle(t) {
  story.replaceChildren();
  story.lang = t.lang;
  chapters.replaceChildren();
  lastChapter = -1;
  function marker(title, at) {
    const button = element("button", "chapter");
    const text = element("span", "", title);
    if (at !== 0) text.lang = t.lang;
    button.append(element("time", "", clock(at)), text);
    button.onclick = () => playSection(at);
    chapters.append(button);
  }
  marker(say("Introduction", "Вступление"), 0);
  let chapter = 0;
  for (const [type, content] of articles[t.short]) {
    if (type === "h") {
      const at = t.chapters[chapter++];
      marker(content, at);
      const heading = element("h2");
      const jump = element("button", "jump", clock(at));
      label(jump, say("Play from ", "Слушать с ") + clock(at));
      jump.onclick = () => playSection(at);
      heading.append(jump, content);
      story.append(heading);
    } else if (type === "table") {
      const wrap = element("div", "table-box");
      const table = element("table");
      content.split("\n").forEach((line, i) => {
        if (i === 1) return;
        const row = table.insertRow();
        for (const cell of line.split("|").slice(1, -1))
          row.append(element(i === 0 ? "th" : "td", "", cell.trim()));
      });
      wrap.append(table);
      story.append(wrap);
    } else if (type === "code") {
      const pre = element("pre");
      pre.append(element("code", "", content));
      story.append(pre);
    } else story.append(element(type === "quote" ? "blockquote" : "p", "", content));
  }
}
function select(index, autoplay = false, fromEnd = false) {
  if (index < 0 || index >= tracks.length) return;
  chosen = index;
  const t = tracks[index];
  document.title = t.title + " · Stackbyline";
  $("#title").textContent = t.title;
  $("#title").lang = t.lang;
  $(".author").textContent = t.author;
  $(".number").innerHTML = icon("sound", 21) + pad(index + 1) + " / " + pad(tracks.length);
  $(".language").textContent = langName(t);
  $(".voice-label").textContent = say("AI voice · ", "ИИ-голос · ") + t.voice;
  $(".original").href = linkToDemo + "#" + t.path;
  $("#previous").disabled = index === 0;
  $("#next").disabled = index === tracks.length - 1;
  const fragment = "#" + t.short;
  if (location.hash !== fragment) {
    try {
      history.replaceState(null, "", fragment);
    } catch {
      location.hash = fragment;
    }
  }
  for (const language of ["ru", "en"]) $("#" + language).href = "?lang=" + language + fragment;
  renderArticle(t);
  transport.load(t, autoplay);
  if (
    autoplay &&
    !fromEnd &&
    matchMedia("(max-width:860px)").matches &&
    panel.getBoundingClientRect().bottom < 0
  ) {
    panel.scrollIntoView({
      block: "start",
      behavior: matchMedia("(prefers-reduced-motion:reduce)").matches ? "auto" : "smooth",
    });
  }
}
const hashChoice = chooseFromHash(),
  previousChoice = tracks.findIndex((t) => t.short === read("last"));
select(
  hashChoice >= 0
    ? hashChoice
    : previousChoice >= 0
      ? previousChoice
      : tracks.findIndex((t) => t.lang === currentLanguage),
);
window.addEventListener("hashchange", () => {
  const selected = chooseFromHash();
  if (selected !== chosen && selected >= 0) select(selected);
});
window.addEventListener("keydown", (e) => {
  if (
    e.ctrlKey ||
    e.altKey ||
    e.metaKey ||
    e.shiftKey ||
    e.target.closest("button,a,input,select,textarea,summary,[contenteditable]")
  )
    return;
  if (e.code === "Space") {
    e.preventDefault();
    transport.toggle();
  } else if (["ArrowLeft", "ArrowRight"].includes(e.key)) {
    e.preventDefault();
    transport.skip(e.key === "ArrowLeft" ? -10 : 10);
  }
});

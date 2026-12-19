// The demo and the standalone library share playback and per-article positions.
// Never attach a media URL until the listener explicitly requests playback.
const key = "stackbyline.listen.v1.";
export const read = (field) => {
  try {
    return localStorage.getItem(key + field);
  } catch {
    return null;
  }
};
export const save = (field, value) => {
  try {
    localStorage.setItem(key + field, String(value));
  } catch {}
};
export const clock = (seconds) => {
  const value = Math.max(0, Math.floor(seconds || 0));
  return Math.floor(value / 60) + ":" + String(value % 60).padStart(2, "0");
};
const shapes = {
  play: '<path fill="currentColor" stroke="none" d="M5.5 4.1a1.65 1.65 0 0 1 2.5-1.42l13 7.9a1.65 1.65 0 0 1 0 2.84l-13 7.9A1.65 1.65 0 0 1 5.5 19.9Z"/>',
  pause: '<path stroke-width="4.25" d="M8 5v14m8-14v14"/>',
  previous: '<path d="M5 5v14"/><path fill="currentColor" d="M19 5 8.5 12 19 19Z"/>',
  next: '<path d="M19 5v14"/><path fill="currentColor" d="M5 5 15.5 12 5 19Z"/>',
  back: '<path d="M4.6 8a9 9 0 1 1-1 7M4.6 3.5V8H9"/><text x="12.4" y="16" stroke="none" fill="currentColor" font-size="9" font-weight="700" text-anchor="middle">10</text>',
  forward:
    '<path d="M19.4 8a9 9 0 1 0 1 7m-1-11.5V8H15"/><text x="11.6" y="16" stroke="none" fill="currentColor" font-size="9" font-weight="700" text-anchor="middle">10</text>',
  download: '<path d="M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4"/>',
  arrow: '<path d="M5 12h14m-6-6 6 6-6 6"/>',
  link: '<path d="M7 17 18 6M6 6h12v12"/>',
  sound: '<path d="M3 10v4m4-8v12m5-15v18m5-14v10m4-7v4"/>',
  list: '<path d="M9 6h12M9 12h12M9 18h12M3 6h1m-1 6h1m-1 6h1"/>',
  book: '<path d="M12 6C9 4 5 4 2 5v14c3-1 7-1 10 1 3-2 7-2 10-1V5c-3-1-7-1-10 1v14"/>',
};
export function icon(name, size = 20) {
  return (
    '<svg aria-hidden="true" width="' +
    size +
    '" height="' +
    size +
    '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">' +
    shapes[name] +
    "</svg>"
  );
}
export function label(node, text) {
  node.title = text;
  node.setAttribute("aria-label", text);
}
export function player(root, ru, update = () => {}, ended = () => {}) {
  const find = (cls) => root.querySelector("." + cls);
  const play = find("voice-play"),
    progress = find("voice-progress"),
    seek = find("voice-seek");
  const current = find("voice-current"),
    total = find("voice-total"),
    speed = find("voice-rate");
  const file = find("voice-file"),
    issue = find("voice-error");
  const audio = root.querySelector("audio");
  const rates = [0.75, 1, 1.15, 1.25, 1.5, 1.75, 2];
  let filled = 0;
  let track,
    position = 0,
    pending = null,
    isPlaying = false,
    lastSave = -1;
  let rate = Number(read("speed"));
  if (!rates.includes(rate)) rate = 1;
  label(speed, ru ? "Скорость воспроизведения" : "Playback speed");
  for (const n of rates)
    speed.add(new Option(String(n).replace(".", ru ? "," : ".") + "×", n));
  speed.value = String(rate);
  speed.onchange = () => {
    rate = Number(speed.value);
    audio.playbackRate = rate;
    save("speed", rate);
  };
  label(seek, ru ? "Позиция в записи" : "Playback position");
  label(file, ru ? "Скачать MP3" : "Download MP3");
  file.innerHTML = icon("download", 18) + "<span>MP3</span>";
  function persist(force = false) {
    if (!track) return;
    if (!force && lastSave === Math.floor(position)) return;
    lastSave = Math.floor(position);
    save(track.short, position >= track.duration - 0.25 ? 0 : position);
  }
  function display() {
    if (!track) return;
    const value = position >= track.duration ? total.textContent : clock(position);
    if (current.textContent !== value) current.textContent = value;
    seek.value = String(position);
    seek.setAttribute("aria-valuetext", value + (ru ? " из " : " of ") + total.textContent);
    progress.style.setProperty("--played", (100 * position) / track.duration + "%");
    const bars = find("voice-bars").children;
    const count = Math.floor((bars.length * position) / track.duration);
    while (filled < count) bars[filled++].classList.add("heard");
    while (filled > count) bars[--filled].classList.remove("heard");
    const playing = !audio.paused && !audio.ended;
    if (playing !== isPlaying || !play.firstChild) {
      isPlaying = playing;
      play.innerHTML = icon(
        playing ? "pause" : "play",
        root.classList.contains("voice-inline") ? 21 : 28,
      );
      label(play, playing ? (ru ? "Пауза" : "Pause") : ru ? "Слушать" : "Play");
    }
    update(track, position, playing);
  }
  function go(seconds) {
    position = Math.max(0, Math.min(seconds, track.duration));
    if (audio.readyState >= 1) {
      pending = null;
      audio.currentTime = position;
    } else pending = position;
    display();
    persist(true);
  }
  function error() {
    if (!track || !audio.hasAttribute("src")) return;
    issue.hidden = false;
    issue.textContent = ru
      ? "Не удалось включить запись. Повтори попытку или скачай MP3."
      : "Couldn’t play this recording. Try again or download the MP3.";
    display();
  }
  async function start() {
    const requested = track;
    issue.hidden = true;
    if (position >= track.duration - 0.1 || audio.ended) go(0);
    if (!audio.hasAttribute("src") || audio.error) {
      pending = position;
      audio.src = file.href;
    }
    audio.playbackRate = rate;
    save("last", track.short);
    try {
      await audio.play();
    } catch (e) {
      if (e.name !== "AbortError" && requested === track) error();
    }
  }
  const toggle = () => (audio.paused ? start() : audio.pause());
  play.onclick = toggle;
  seek.oninput = () => go(seek.valueAsNumber);
  audio.onloadedmetadata = () => {
    if (!track || !audio.hasAttribute("src")) return;
    if (pending !== null) {
      if (pending > 0) audio.currentTime = pending;
      pending = null;
    }
    audio.playbackRate = rate;
  };
  audio.ontimeupdate = () => {
    if (pending !== null || !track || !audio.hasAttribute("src")) return;
    position = Math.min(track.duration, audio.currentTime);
    display();
    persist();
  };
  audio.onplay = display;
  audio.onpause = () => {
    if (track) {
      display();
      persist(true);
    }
  };
  audio.onended = () => {
    if (!track || !audio.ended) return;
    position = track.duration;
    display();
    persist(true);
    ended();
  };
  audio.onerror = error;
  const leave = () => persist(true);
  window.addEventListener("pagehide", leave);
  function close() {
    if (!track) return;
    persist(true);
    audio.pause();
    audio.removeAttribute("src");
    audio.load();
    track = null;
  }
  function load(item, autoplay = false) {
    close();
    track = item;
    position = Math.max(0, Number(read(item.short)) || 0);
    if (position >= item.duration - 0.25) position = 0;
    pending = position;
    lastSave = -1;
    issue.hidden = true;
    file.download = item.file;
    file.href = item.src || "/stackbyline-demo/listen/mp3/" + item.file;
    total.textContent = clock(Math.round(item.duration));
    seek.max = String(item.duration);
    const bars = document.createDocumentFragment();
    for (const peak of item.wave) {
      const bar = document.createElement("i");
      bar.style.height = Math.max(8, Math.round(100 * (peak / 100) ** 2)) + "%";
      bars.append(bar);
    }
    find("voice-bars").replaceChildren(bars);
    filled = 0;
    display();
    if (autoplay) start();
  }
  return {
    load,
    toggle,
    go,
    start,
    skip: (delta) => go(position + delta),
    destroy() {
      window.removeEventListener("pagehide", leave);
      close();
    },
  };
}

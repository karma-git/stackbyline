(() => {
  const root = document.documentElement;
  const dark = matchMedia("(prefers-color-scheme: dark)");
  const key = "relay-theme";
  let mode;
  function apply(value) {
    mode = ["light", "dark"].includes(value) ? value : "system";
    root.dataset.mode = mode;
    root.dataset.theme =
      mode === "system" ? (dark.matches ? "dark" : "light") : mode;
    window.dispatchEvent(new Event("relay-theme"));
  }
  window.setStackbylineTheme = (value) => {
    apply(value);
    try {
      localStorage.setItem(key, mode);
    } catch {}
  };
  try {
    apply(localStorage.getItem(key));
  } catch {
    apply("system");
  }
  dark.addEventListener("change", () => apply(mode));
  window.addEventListener("storage", (e) => {
    if (e.key === key || e.key === null) apply(e.newValue);
  });
  document.addEventListener("DOMContentLoaded", () => {
    const language = document.getElementById("track-language");
    const audio = document.getElementById("narration");
    if (language && audio) {
      language.onchange = () => {
        audio.pause();
        audio.src = language.value;
      };
    }
    const picker = document.querySelector("#public-theme");
    if (!picker) return;
    picker.value = mode;
    picker.onchange = () => window.setStackbylineTheme(picker.value);
    window.addEventListener("relay-theme", () => {
      picker.value = mode;
    });
  });
})();

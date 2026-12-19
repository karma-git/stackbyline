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
    const toggle = picker.querySelector(".toggle");
    const menu = picker.querySelector('[role="menu"]');
    const items = [...menu.querySelectorAll("button")];
    function refresh() {
      for (const item of items) {
        item.setAttribute("aria-checked", String(item.value === mode));
        if (item.value === mode) {
          toggle.replaceChildren(item.querySelector("svg").cloneNode(true));
          toggle.title = "Theme: " + item.textContent;
        }
      }
    }
    function open(item) {
      menu.hidden = false;
      toggle.setAttribute("aria-expanded", "true");
      item.focus();
    }
    function close() {
      menu.hidden = true;
      toggle.setAttribute("aria-expanded", "false");
    }
    toggle.onclick = () =>
      menu.hidden ? open(items.find((item) => item.value === mode)) : close();
    toggle.onkeydown = (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        open(e.key === "ArrowDown" ? items[0] : items.at(-1));
      }
    };
    for (const item of items) {
      item.onclick = () => {
        window.setStackbylineTheme(item.value);
        close();
        toggle.focus();
      };
    }
    menu.onkeydown = (e) => {
      const index = items.indexOf(e.target);
      const next = {
        ArrowDown: (index + 1) % items.length,
        ArrowUp: (index + items.length - 1) % items.length,
        Home: 0,
        End: items.length - 1,
      }[e.key];
      if (next !== undefined) {
        e.preventDefault();
        items[next].focus();
      } else if (e.key === "Escape" || e.key === "Tab") {
        close();
        toggle.focus();
      }
    };
    document.addEventListener("pointerdown", (e) => {
      if (!picker.contains(e.target)) close();
    });
    document.addEventListener("focusin", (e) => {
      if (!menu.hidden && !menu.contains(e.target) && e.target !== toggle)
        close();
    });
    window.addEventListener("relay-theme", refresh);
    refresh();
    picker.hidden = false;
  });
})();

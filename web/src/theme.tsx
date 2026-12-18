import { useSyncExternalStore } from "react";
import * as Menu from "@radix-ui/react-dropdown-menu";
import { Check, ChevronDown, Monitor, Moon, Sun } from "lucide-react";

const modes = {
  system: { name: "System", icon: Monitor },
  light: { name: "Light", icon: Sun },
  dark: { name: "Dark", icon: Moon },
};
type Mode = keyof typeof modes;
declare global {
  interface Window {
    setStackbylineTheme: (mode: Mode) => void;
  }
}

// The script in the page head applies the theme before React loads.
function listen(change: () => void) {
  window.addEventListener("relay-theme", change);
  return () => window.removeEventListener("relay-theme", change);
}
export function useTheme() {
  return useSyncExternalStore(listen, () =>
    document.documentElement.dataset.theme === "dark" ? "dark" : "light",
  );
}

export function ThemePicker() {
  const mode = useSyncExternalStore(
    listen,
    () => (document.documentElement.dataset.mode || "system") as Mode,
  );
  const { name, icon: Icon } = modes[mode];
  return (
    <Menu.Root>
      <Menu.Trigger
        aria-label="Theme"
        title={`Theme: ${name}`}
        className="theme-picker"
      >
        <Icon size={18} />
        <span>{name}</span>
        <ChevronDown size={14} />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content align="end" sideOffset={8} className="popup theme-menu">
          <Menu.Label>Theme</Menu.Label>
          <Menu.RadioGroup
            value={mode}
            onValueChange={(v) => window.setStackbylineTheme(v as Mode)}
          >
            {Object.entries(modes).map(([key, { name, icon: ItemIcon }]) => (
              <Menu.RadioItem key={key} value={key}>
                <ItemIcon /> {name}
                <Menu.ItemIndicator className="ml-auto">
                  <Check />
                </Menu.ItemIndicator>
              </Menu.RadioItem>
            ))}
          </Menu.RadioGroup>
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}

import type { ReactNode } from "react";
import {
  Platform,
  Pressable,
  StyleSheet,
  Text,
  View,
  useColorScheme,
  type StyleProp,
  type ViewStyle,
} from "react-native";
import Svg, { Path } from "react-native-svg";
import { t, type Language } from "./model";

const light = {
  paper: "#fafaf9",
  surface: "#ffffff",
  ink: "#172332",
  muted: "#556577",
  border: "#e1e5e9",
  brand: "#bb4023",
  wash: "#ffebe2",
  chip: "#ecf0f3",
  subtle: "#f0f3f5",
  danger: "#a42527",
  status: "dark" as const,
};
const dark = {
  paper: "#101721",
  surface: "#192330",
  ink: "#f3f6fa",
  muted: "#afbdcb",
  border: "#2c3949",
  brand: "#ff9977",
  wash: "#492d28",
  chip: "#222f40",
  subtle: "#202c3b",
  danger: "#ffaca8",
  status: "light" as const,
};
export const coral = "#ff926c";
export const navy = "#192b3e";
export const mono = Platform.select({ ios: "Menlo", android: "monospace", default: "monospace" });
export function useColors() {
  return useColorScheme() === "dark" ? dark : light;
}
export const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 10 },
  spread: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: 8 },
  content: { width: "100%", maxWidth: 720, alignSelf: "center" },
  title: { fontSize: 24, lineHeight: 30, fontWeight: "800", letterSpacing: -0.8 },
  small: { fontSize: 13, lineHeight: 18, fontWeight: "500" },
  label: { fontSize: 15, lineHeight: 20, fontWeight: "600" },
  body: { fontSize: 16, lineHeight: 24 },
  action: { alignItems: "center", justifyContent: "center", minWidth: 44, minHeight: 44, borderRadius: 22 },
  pill: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 7,
    paddingHorizontal: 16,
    minHeight: 44,
    borderRadius: 22,
  },
});

export function Action({
  children,
  label,
  onPress,
  style,
  disabled,
  selected,
}: {
  children: ReactNode;
  label: string;
  onPress: () => void;
  style?: StyleProp<ViewStyle>;
  disabled?: boolean;
  selected?: boolean;
}) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled, selected }}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [styles.action, style, { opacity: disabled ? 0.48 : pressed ? 0.62 : 1 }]}
    >
      {children}
    </Pressable>
  );
}
export function LanguagePicker({
  value,
  choose,
  disabled = false,
  source,
}: {
  value: string;
  choose: (lang: Language | "") => void;
  disabled?: boolean;
  source?: Language;
}) {
  const c = useColors();
  const options: (Language | "")[] = source ? [source, source === "en" ? "ru" : "en"] : ["", "en", "ru"];
  return (
    <View style={[styles.row, { gap: 6, flexWrap: "wrap" }]}>
      {options.map((lang) => {
        const label = lang === "en" ? "English" : lang === "ru" ? "Русский" : t("Originals", "Оригиналы");
        const selected = value === lang;
        return (
          <Action
            key={lang}
            label={label}
            selected={selected}
            disabled={disabled}
            onPress={() => choose(lang)}
            style={{ backgroundColor: selected ? c.wash : c.chip, paddingHorizontal: 13 }}
          >
            <Text style={[styles.label, { color: selected ? c.brand : c.ink }]}>{label}</Text>
          </Action>
        );
      })}
    </View>
  );
}
export function Logo() {
  const c = useColors();
  return (
    <View style={[styles.row, { gap: 7 }]}>
      <Svg width={29} height={29} viewBox="0 0 32 32">
        <Path
          fill={c.status === "light" ? coral : "#f35b32"}
          d="M1 12 13 2h10L11 12zM1 24 24 5h7v5L8 29H1zM15 29l16-13v8l-6 5z"
        />
      </Svg>
      <Text style={{ color: c.ink, fontSize: 24, fontWeight: "800", letterSpacing: -1.1 }}>Stackbyline</Text>
    </View>
  );
}
export function Byline({ name, inverse = false }: { name: string; inverse?: boolean }) {
  const c = useColors();
  const colors = ["#9fd8cb", "#f9c79d", "#ccd6fc", "#f5bcc8", "#f4db94"];
  const initials = name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((p) => Array.from(p)[0])
    .join("")
    .toUpperCase();
  return (
    <View style={[styles.row, { gap: 8, flexShrink: 1 }]}>
      <View
        style={{
          width: 28,
          height: 28,
          borderRadius: 14,
          alignItems: "center",
          justifyContent: "center",
          backgroundColor: colors[name.charCodeAt(0) % colors.length],
        }}
      >
        <Text style={{ color: navy, fontSize: 11, fontWeight: "800" }}>{initials}</Text>
      </View>
      <Text
        numberOfLines={1}
        style={{ color: inverse ? "white" : c.ink, flexShrink: 1, fontSize: 14, fontWeight: "600" }}
      >
        {name}
      </Text>
    </View>
  );
}
export function Notice({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const c = useColors();
  return (
    <View
      style={[
        styles.spread,
        { backgroundColor: c.wash, borderRadius: 12, paddingHorizontal: 14, paddingVertical: 9 },
      ]}
    >
      <Text accessibilityRole="alert" style={[styles.label, { color: c.ink, flex: 1 }]}>
        {message}
      </Text>
      {onRetry && (
        <Action label={t("Retry", "Повторить")} onPress={onRetry}>
          <Text style={[styles.label, { color: c.brand }]}>{t("Retry", "Повторить")}</Text>
        </Action>
      )}
    </View>
  );
}
export function Illustration() {
  return (
    <Svg
      width={124}
      height={108}
      viewBox="0 0 124 108"
      style={{ position: "absolute", right: 0, top: 32 }}
      pointerEvents="none"
    >
      <Path
        d="m-2 64 135-76M7 80 133 9M24 91 135 29M44 102 139 49M0 29l134 74M17 18l123 68M35 8l102 57M53-3l81 45"
        stroke="#43586b"
        strokeWidth={0.75}
        opacity={0.65}
      />
      <Path
        d="m13 78 35-20 27 15 31-18m-55 27 26 15 23-13"
        stroke="#f59e7c"
        strokeDasharray="3 4"
        fill="none"
      />
      {[
        [64, 48],
        [86, 27],
        [42, 26],
      ].map(([x, y], i) => (
        <Path
          key={i}
          transform={`translate(${x} ${y})`}
          fill={i === 2 ? "#ff926c" : "#2d4b61"}
          stroke={i === 2 ? "#ffc4a5" : "#a8c8d6"}
          strokeWidth={1.2}
          strokeLinejoin="round"
          d="M0 0 17 9.5V29L0 39l-17-10V9.5Zm-17 9.5L0 19l17-9.5M0 19v20"
        />
      ))}
    </Svg>
  );
}

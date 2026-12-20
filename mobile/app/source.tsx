import { useState } from "react";
import {
  ActivityIndicator,
  KeyboardAvoidingView,
  Platform,
  ScrollView,
  Text,
  TextInput,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { router } from "expo-router";
import CheckCircle2 from "lucide-react-native/icons/check-circle-2";
import Circle from "lucide-react-native/icons/circle";
import FileJson from "lucide-react-native/icons/file-json";
import Globe from "lucide-react-native/icons/globe";
import Server from "lucide-react-native/icons/server";
import X from "lucide-react-native/icons/x";
import { configure, displayError, t, type Source } from "../src/model";
import { supportsPrivate } from "../src/device";
import { useReader } from "../src/reader";
import { usePlayback } from "../src/playback";
import { Action, Notice, coral, navy, styles, useColors } from "../src/ui";

const options = [
  {
    kind: "demo",
    icon: Globe,
    title: t("Stackbyline demo", "Демо Stackbyline"),
    text: t("Sample articles and recordings", "Примеры статей и записей"),
  },
  {
    kind: "static",
    icon: FileJson,
    title: t("Static feed", "Статическая лента"),
    text: t("A website with a feed.json file", "Сайт с файлом feed.json"),
  },
  {
    kind: "server",
    icon: Server,
    title: t("Self-hosted", "Свой сервер"),
    text: t("A Stackbyline instance", "Экземпляр Stackbyline"),
  },
] as const;
export default function ChooseSource() {
  const { source, connect, hasPrivateLibrary } = useReader();
  const { stop } = usePlayback();
  const c = useColors();
  const [kind, pick] = useState<Source["kind"]>(source.kind);
  const [input, edit] = useState(
    source.kind === "demo" ? "" : source.kind === "server" ? new URL(source.url).origin : source.url,
  );
  const [token, secret] = useState("");
  const [busy, wait] = useState(false);
  const [error, warn] = useState("");
  const close = () => (router.canGoBack() ? router.back() : router.replace("/"));
  async function submit() {
    wait(true);
    warn("");
    try {
      await connect(configure(kind, input, token.trim()), token.trim(), stop);
      secret("");
      close();
    } catch (e) {
      warn(displayError(e));
    } finally {
      wait(false);
    }
  }
  const field = {
    borderWidth: 1,
    borderColor: c.border,
    color: c.ink,
    fontSize: 16,
    borderRadius: 12,
    padding: 14,
    backgroundColor: c.surface,
  };
  return (
    <SafeAreaView style={{ flex: 1, backgroundColor: c.paper }}>
      <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === "ios" ? "padding" : undefined}>
        <ScrollView
          keyboardShouldPersistTaps="handled"
          style={[styles.content, { flex: 1 }]}
          contentContainerStyle={{ gap: 13, padding: 20 }}
        >
          <View style={styles.spread}>
            <Text accessibilityRole="header" style={[styles.title, { color: c.ink }]}>
              {t("Reading source", "Источник статей")}
            </Text>
            <Action label={t("Close", "Закрыть")} disabled={busy} onPress={close}>
              <X size={23} color={c.ink} />
            </Action>
          </View>
          {options.map(({ kind: value, title, text, icon: Icon }) => {
            const selected = kind === value;
            return (
              <Action
                key={value}
                disabled={busy}
                label={title}
                selected={selected}
                onPress={() => {
                  if (!selected) {
                    pick(value);
                    edit("");
                    secret("");
                    warn("");
                  }
                }}
                style={[
                  styles.row,
                  {
                    padding: 16,
                    borderRadius: 15,
                    gap: 14,
                    borderWidth: 1,
                    borderColor: selected ? c.brand : c.border,
                    backgroundColor: selected ? c.wash : c.surface,
                  },
                ]}
              >
                <Icon color={selected ? c.brand : c.ink} size={23} />
                <View style={{ flex: 1, gap: 3 }}>
                  <Text style={[styles.label, { color: c.ink }]}>{title}</Text>
                  <Text style={[styles.small, { color: c.muted }]}>{text}</Text>
                </View>
                {selected ? (
                  <CheckCircle2 color={c.brand} size={21} />
                ) : (
                  <Circle color={c.muted} size={21} />
                )}
              </Action>
            );
          })}
          {kind !== "demo" && (
            <>
              <Text style={[styles.label, { color: c.ink }]}>
                {kind === "server" ? t("Server URL", "Адрес сервера") : t("Feed URL", "Адрес ленты")}
              </Text>
              <TextInput
                value={input}
                onChangeText={(v) => {
                  edit(v);
                  secret("");
                }}
                autoCapitalize="none"
                autoCorrect={false}
                keyboardType="url"
                inputMode="url"
                editable={!busy}
                placeholder={
                  kind === "server" ? "https://blog.example.org" : "https://example.org/feed.json"
                }
                placeholderTextColor={c.muted}
                style={field}
                accessibilityLabel="URL"
              />
            </>
          )}
          {kind === "server" &&
            (supportsPrivate ? (
              <>
                <Text style={[styles.label, { color: c.ink }]}>
                  {t("Read token for private servers", "Токен Read для закрытого сервера")}
                </Text>
                <TextInput
                  accessibilityLabel="Read token"
                  placeholderTextColor={c.muted}
                  style={field}
                  secureTextEntry
                  autoCapitalize="none"
                  autoCorrect={false}
                  value={token}
                  onChangeText={secret}
                  editable={!busy}
                  placeholder={t("Optional", "Необязательно")}
                />
              </>
            ) : (
              <Text style={[styles.small, { color: c.muted }]}>
                {t(
                  "Use the native app for private servers. The browser preview needs CORS.",
                  "Для закрытого сервера нужно мобильное приложение. В браузере требуется CORS.",
                )}
              </Text>
            ))}
          {!!error && <Notice message={error} />}
          <Text style={[styles.small, { color: c.muted }]}>
            {hasPrivateLibrary
              ? t(
                  "Connecting will clear the current private library and its downloads on this device.",
                  "При подключении текущая закрытая библиотека и её загрузки на устройстве удалятся.",
                )
              : t(
                  "Each site has its own bookmarks and downloads on this device.",
                  "Закладки и загрузки хранятся на устройстве отдельно для каждого сайта.",
                )}
          </Text>
          <Action
            disabled={busy}
            label={t("Connect", "Подключить")}
            style={[styles.pill, { backgroundColor: coral, minHeight: 50 }]}
            onPress={() => void submit()}
          >
            {busy ? (
              <ActivityIndicator color={navy} />
            ) : (
              <Text style={[styles.label, { color: navy }]}>{t("Connect", "Подключить")}</Text>
            )}
          </Action>
        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}

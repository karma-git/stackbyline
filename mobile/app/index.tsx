import { useEffect, useRef, useState } from "react";
import { ActivityIndicator, FlatList, Pressable, Text, TextInput, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { router } from "expo-router";
import Bookmark from "lucide-react-native/icons/bookmark";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import Download from "lucide-react-native/icons/download";
import Headphones from "lucide-react-native/icons/headphones";
import Newspaper from "lucide-react-native/icons/newspaper";
import RefreshCw from "lucide-react-native/icons/refresh-cw";
import Search from "lucide-react-native/icons/search";
import X from "lucide-react-native/icons/x";
import { t, type Article } from "../src/model";
import { useReader } from "../src/reader";
import { usePlayback } from "../src/playback";
import { BookmarkButton, DownloadButton, MiniPlayer, openArticle, PlayButton } from "../src/controls";
import {
  Action,
  Byline,
  Illustration,
  LanguagePicker,
  Logo,
  navy,
  Notice,
  styles,
  useColors,
} from "../src/ui";

const tabs = [
  { id: "feed", name: t("Feed", "Лента"), icon: Newspaper },
  { id: "saved", name: t("Saved", "Закладки"), icon: Bookmark },
  { id: "offline", name: t("Offline", "Загрузки"), icon: Download },
] as const;
type Tab = (typeof tabs)[number]["id"];

function Entry({ item, hero, offline }: { item: Article; hero: boolean; offline: boolean }) {
  const c = useColors();
  const color = hero ? "#ffffff" : c.ink;
  const muted = hero ? "#c5d4e4" : c.muted;
  return (
    <View
      style={
        hero
          ? {
              backgroundColor: navy,
              borderRadius: 22,
              paddingHorizontal: 19,
              paddingVertical: 13,
              marginBottom: 4,
              overflow: "hidden",
            }
          : { paddingVertical: 12, borderBottomWidth: 1, borderColor: c.border }
      }
    >
      {hero && <Illustration />}
      <View style={styles.spread}>
        <Byline name={item.author} inverse={hero} />
        <View style={[styles.row, { gap: 0, marginRight: -8 }]}>
          {!hero && offline && <DownloadButton item={item} />}
          <BookmarkButton item={item} inverse={hero} />
        </View>
      </View>
      <Pressable
        accessibilityRole="link"
        accessibilityLabel={item.title}
        onPress={() => openArticle(item, offline)}
        style={({ pressed }) => ({ gap: 7, paddingTop: 5, paddingBottom: 8, opacity: pressed ? 0.65 : 1 })}
      >
        <Text
          style={{
            color,
            fontSize: hero ? 26 : 21,
            lineHeight: hero ? 31 : 27,
            fontWeight: "800",
            letterSpacing: -0.6,
            marginRight: hero ? 81 : 0,
          }}
        >
          {item.title}
        </Text>
        {item.stale && (
          <Text style={[styles.small, { color: muted }]}>
            {t("Translation of a previous revision", "Перевод предыдущей версии")}
          </Text>
        )}
        {!!item.description && (
          <Text
            numberOfLines={hero ? 3 : 2}
            style={{ color: muted, fontSize: 15, lineHeight: 22, marginTop: hero ? 5 : 0 }}
          >
            {item.description}
          </Text>
        )}
      </Pressable>
      <View style={[styles.spread, { marginTop: hero ? 7 : 0, flexWrap: "wrap" }]}>
        {!!item.audio && <PlayButton item={item} hero={hero} />}
        <View style={[styles.row, { gap: 7, flexShrink: 1, minHeight: 32 }]}>
          {!!item.tags[0] && (
            <Text numberOfLines={1} style={[styles.small, { color: muted, flexShrink: 1 }]}>
              #{item.tags[0]}
            </Text>
          )}
          {!!item.tags[0] && <Text style={{ color: muted }}>·</Text>}
          <Text style={[styles.small, { color: muted }]}>
            {item.minutes} {t("min", "мин")}
          </Text>
        </View>
      </View>
    </View>
  );
}

export default function Home() {
  const c = useColors();
  const { source, index, feed, loading, problem, refresh, language } = useReader();
  const player = usePlayback();
  const [tab, setTab] = useState<Tab>("feed");
  const [audioOnly, audio] = useState(false);
  const [search, showSearch] = useState(false);
  const [q, setQ] = useState("");
  const list = useRef<FlatList<Article>>(null);
  const saved = index.bookmarks.map((old) => feed?.items.find((i) => i.id === old.id) ?? old);
  const items =
    tab === "feed" ? (feed?.items ?? []) : tab === "saved" ? saved : index.downloads.map((d) => d.summary);
  const filtered = items.filter(
    (a) =>
      (!audioOnly || a.audio) &&
      (!q.trim() ||
        [a.title, a.author, a.description, ...a.tags]
          .join(" ")
          .toLowerCase()
          .includes(q.trim().toLowerCase())),
  );
  const sourceName = source.kind === "demo" ? t("Demo", "Демо") : feed?.title || new URL(source.url).hostname;
  const reset = () => list.current?.scrollToOffset({ offset: 0, animated: false });
  const clear = () => {
    audio(false);
    setQ("");
    showSearch(false);
    reset();
  };
  useEffect(() => {
    setTab("feed");
    clear();
  }, [source]);
  const empty =
    q || audioOnly
      ? t("No articles match these filters.", "По этим условиям ничего нет.")
      : tab === "offline"
        ? t(
            "Open an article and tap the download icon to keep its text and audio here.",
            "Откройте статью и нажмите на значок загрузки, чтобы сохранить текст и озвучку.",
          )
        : tab === "saved"
          ? t(
              "Tap the bookmark on an article to find it here later.",
              "Нажмите на закладку в статье, чтобы вернуться к ней позже.",
            )
          : t("No published articles yet.", "Опубликованных статей пока нет.");
  return (
    <SafeAreaView style={{ flex: 1, backgroundColor: c.paper }}>
      <View
        style={[styles.content, styles.spread, { paddingHorizontal: 19, paddingTop: 9, paddingBottom: 7 }]}
      >
        <Logo />
        <Action
          onPress={() => router.push("/source")}
          label={t("Choose source", "Выбрать источник")}
          style={[
            styles.row,
            { paddingHorizontal: 11, gap: 5, backgroundColor: c.chip, maxWidth: "40%", minHeight: 39 },
          ]}
        >
          <Text numberOfLines={1} style={[styles.label, { color: c.ink, flexShrink: 1 }]}>
            {sourceName}
          </Text>
          <ChevronDown color={c.muted} size={16} />
        </Action>
      </View>
      <View style={[styles.content, styles.spread, { paddingHorizontal: 19, paddingBottom: 8 }]}>
        {search ? (
          <TextInput
            accessibilityLabel={t("Search", "Поиск")}
            autoFocus
            value={q}
            onChangeText={(value) => {
              setQ(value);
              reset();
            }}
            placeholder={t("Search articles, topics, authors", "Статья, тема, автор")}
            placeholderTextColor={c.muted}
            style={{
              backgroundColor: c.chip,
              color: c.ink,
              borderRadius: 13,
              minHeight: 44,
              flex: 1,
              paddingHorizontal: 13,
              fontSize: 16,
            }}
          />
        ) : (
          <Text accessibilityRole="header" style={[styles.title, { color: c.ink, flexShrink: 1 }]}>
            {tab === "feed" ? t("Latest", "Свежее") : tabs.find((i) => i.id === tab)?.name}
          </Text>
        )}
        <View style={[styles.row, { gap: 0, marginRight: -7 }]}>
          {tab === "feed" && source.kind !== "demo" && !search && (
            <Action label={t("Refresh", "Обновить")} disabled={loading} onPress={() => void refresh()}>
              <RefreshCw color={c.muted} size={19} />
            </Action>
          )}
          {!search && (
            <Action
              selected={audioOnly}
              label={t("Audio only", "Только с озвучкой")}
              style={[
                styles.row,
                {
                  paddingHorizontal: 12,
                  gap: 6,
                  backgroundColor: audioOnly ? c.wash : c.chip,
                  minHeight: 36,
                },
              ]}
              onPress={() => {
                audio(!audioOnly);
                reset();
              }}
            >
              <Headphones size={17} color={audioOnly ? c.brand : c.ink} />
              <Text style={[styles.small, { color: audioOnly ? c.brand : c.ink, fontWeight: "600" }]}>
                {t("Audio", "Аудио")}
              </Text>
            </Action>
          )}
          <Action
            label={search ? t("Close search", "Закрыть поиск") : t("Search", "Поиск")}
            onPress={() => {
              showSearch(!search);
              setQ("");
              reset();
            }}
          >
            {search ? <X size={21} color={c.ink} /> : <Search size={21} color={c.ink} />}
          </Action>
        </View>
      </View>
      <FlatList
        ref={list}
        data={filtered}
        keyExtractor={(item) => item.id}
        style={[styles.content, { flex: 1 }]}
        contentContainerStyle={{ paddingHorizontal: 19, paddingBottom: 22 }}
        keyboardShouldPersistTaps="handled"
        refreshing={loading}
        onRefresh={tab === "feed" && source.kind !== "demo" ? () => void refresh() : undefined}
        ListHeaderComponent={
          <View style={{ gap: 8 }}>
            {tab === "feed" &&
              source.kind === "server" &&
              (!!language || feed?.items.some((a) => a.translationLanguage)) && (
                <LanguagePicker
                  value={language}
                  disabled={loading}
                  choose={(lang) => {
                    reset();
                    void refresh(false, lang);
                  }}
                />
              )}
            {tab === "feed" && !!problem && (
              <Notice message={problem} onRetry={source.kind === "demo" ? undefined : () => void refresh()} />
            )}
            {!!player.error && <Notice message={player.error} onRetry={player.retry} />}
          </View>
        }
        renderItem={({ item, index: i }) => (
          <Entry item={item} hero={i === 0 && tab === "feed" && !q.trim()} offline={tab === "offline"} />
        )}
        ListEmptyComponent={
          loading ? (
            <ActivityIndicator color={c.brand} style={{ margin: 30 }} />
          ) : (
            <View style={{ padding: 30, gap: 14, alignItems: "center", marginTop: 35 }}>
              <Text style={[styles.body, { textAlign: "center", color: c.muted }]}>
                {problem && tab === "feed"
                  ? t("Downloaded articles are in Offline.", "Скачанные статьи остаются в загрузках.")
                  : empty}
              </Text>
              {(!!q || audioOnly) && (
                <Action onPress={clear} label={t("Clear filters", "Сбросить фильтры")}>
                  <Text style={[styles.label, { color: c.brand }]}>
                    {t("Clear filters", "Сбросить фильтры")}
                  </Text>
                </Action>
              )}
            </View>
          )
        }
        ListFooterComponent={
          tab === "feed" && feed?.next ? (
            <Action
              disabled={loading}
              onPress={() => void refresh(true)}
              label={t("Load more", "Загрузить ещё")}
              style={{ marginTop: 10 }}
            >
              <Text style={[styles.label, { color: c.brand }]}>{t("Load more", "Загрузить ещё")}</Text>
            </Action>
          ) : undefined
        }
      />
      <MiniPlayer />
      <View style={{ borderTopWidth: 1, borderColor: c.border, backgroundColor: c.surface }}>
        <View style={[styles.content, styles.spread, { paddingVertical: 6 }]}>
          {tabs.map(({ id, name, icon: Icon }) => {
            const color = id === tab ? c.brand : c.muted;
            return (
              <Action
                key={id}
                label={name}
                selected={id === tab}
                onPress={() => {
                  setTab(id);
                  clear();
                }}
                style={{ flex: 1, gap: 4, paddingVertical: 3 }}
              >
                <Icon size={22} strokeWidth={id === tab ? 2.3 : 1.9} color={color} />
                <Text style={{ fontWeight: "600", fontSize: 12, color }}>{name}</Text>
              </Action>
            );
          })}
        </View>
      </View>
    </SafeAreaView>
  );
}

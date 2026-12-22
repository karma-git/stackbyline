import { useState } from "react";
import { ActivityIndicator, ScrollView, Text, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { router, useLocalSearchParams } from "expo-router";
import ArrowLeft from "lucide-react-native/icons/arrow-left";
import { useArticle } from "../src/reader";
import { usePlayback } from "../src/playback";
import { t, type Language } from "../src/model";
import { Prose } from "../src/prose";
import { Action, Byline, LanguagePicker, Notice, styles, useColors } from "../src/ui";
import { BookmarkButton, DownloadButton, InlinePlayer, MiniPlayer } from "../src/controls";

export default function Detail() {
  const c = useColors();
  const { id, offline } = useLocalSearchParams<{ id: string; offline?: string }>();
  const [language, choose] = useState<Language>();
  const { article: item, error, retry, cached } = useArticle(id, offline === "1", language);
  const player = usePlayback();
  const back = () => (router.canGoBack() ? router.back() : router.replace("/"));
  return (
    <SafeAreaView style={{ flex: 1, backgroundColor: c.paper }}>
      <View
        style={[
          styles.content,
          styles.spread,
          { paddingHorizontal: 11, paddingVertical: 5, borderBottomWidth: 1, borderColor: c.border },
        ]}
      >
        <Action label={t("Back", "Назад")} onPress={back}>
          <ArrowLeft size={23} color={c.ink} />
        </Action>
        {!!item && (
          <View style={[styles.row, { gap: 0 }]}>
            {cached && (
              <Text style={[styles.small, { color: c.muted }]}>{t("Offline copy", "Офлайн-копия")}</Text>
            )}
            <DownloadButton item={item} afterRemove={cached ? back : undefined} />
            <BookmarkButton item={item} />
          </View>
        )}
      </View>
      <ScrollView
        style={[styles.content, { flex: 1 }]}
        contentContainerStyle={{ padding: 21, gap: 17, paddingBottom: 60 }}
      >
        {error ? (
          <Notice message={error} onRetry={retry} />
        ) : !item ? (
          <ActivityIndicator color={c.brand} />
        ) : (
          <>
            <View style={styles.spread}>
              <Byline name={item.author} />
              <Text style={[styles.small, { color: c.muted }]}>
                {item.minutes} {t("min read", "мин чтения")}
              </Text>
            </View>
            {!cached && item.sourceLanguage && item.translationLanguage && (
              <LanguagePicker
                value={item.language || item.sourceLanguage}
                source={item.sourceLanguage}
                choose={(lang) => {
                  if (!lang || lang === item.language) return;
                  if (player.now?.article.id === id) player.stop();
                  choose(lang);
                }}
              />
            )}
            {item.stale && (
              <Text style={[styles.small, { color: c.muted }]}>
                {t("Translation of a previous revision", "Перевод предыдущей версии")}
              </Text>
            )}
            <Text
              selectable
              accessibilityRole="header"
              style={{ color: c.ink, fontSize: 32, lineHeight: 38, fontWeight: "800", letterSpacing: -1 }}
            >
              {item.title}
            </Text>
            {!!item.description && (
              <Text selectable style={{ fontSize: 18, lineHeight: 27, color: c.muted }}>
                {item.description}
              </Text>
            )}
            {!!item.tags.length && (
              <View style={[styles.row, { flexWrap: "wrap", gap: 7 }]}>
                {item.tags.map((tag, i) => (
                  <Text
                    key={i}
                    style={[
                      styles.small,
                      {
                        color: c.muted,
                        backgroundColor: c.chip,
                        paddingVertical: 4,
                        paddingHorizontal: 9,
                        borderRadius: 6,
                      },
                    ]}
                  >
                    {tag}
                  </Text>
                ))}
              </View>
            )}
            {!!item.audio && <InlinePlayer item={item} />}
            {!!player.error && <Notice message={player.error} onRetry={player.retry} />}
            <Prose item={item} />
          </>
        )}
      </ScrollView>
      <MiniPlayer except={item} />
    </SafeAreaView>
  );
}

import { useState } from "react";
import { ActivityIndicator, Alert, Platform, Text, View, useWindowDimensions } from "react-native";
import { router } from "expo-router";
import Slider from "@react-native-community/slider";
import Bookmark from "lucide-react-native/icons/bookmark";
import Check from "lucide-react-native/icons/check";
import Download from "lucide-react-native/icons/download";
import Pause from "lucide-react-native/icons/pause";
import Play from "lucide-react-native/icons/play";
import RotateCcw from "lucide-react-native/icons/rotate-ccw";
import RotateCw from "lucide-react-native/icons/rotate-cw";
import X from "lucide-react-native/icons/x";
import { displayError, duration, sameTrack, t, type Article } from "./model";
import { useReader } from "./reader";
import { usePlayback } from "./playback";
import { Action, coral, navy, styles, useColors } from "./ui";

export function openArticle(article: Article, offline = false) {
  router.push({ pathname: "/article", params: { id: article.id, ...(offline ? { offline: "1" } : {}) } });
}
export function BookmarkButton({ item, inverse = false }: { item: Article; inverse?: boolean }) {
  const { index, library } = useReader();
  const c = useColors();
  const on = index.bookmarks.some((a) => a.id === item.id);
  const color = on ? (inverse ? coral : c.brand) : inverse ? "#ffffff" : c.muted;
  return (
    <Action
      label={on ? t("Remove bookmark", "Убрать закладку") : t("Bookmark", "В закладки")}
      selected={on}
      onPress={() => library.star(item)}
    >
      <Bookmark size={21} color={color} fill={on ? color : "none"} strokeWidth={1.9} />
    </Action>
  );
}
export function DownloadButton({ item, afterRemove }: { item: Article; afterRemove?: () => void }) {
  const { library, download, busy, remove } = useReader();
  const { now, stop } = usePlayback();
  const c = useColors();
  const existing = library.copy(item.id);
  const saved = existing && sameTrack(existing.summary, item);
  const label = saved
    ? t("Remove download", "Удалить загрузку")
    : existing
      ? t("Update download", "Обновить загрузку")
      : t("Download for offline use", "Скачать для офлайн-чтения");
  function handleError(e: unknown) {
    const message = displayError(e);
    if (Platform.OS === "web") window.alert(message);
    else Alert.alert(t("Download failed", "Ошибка загрузки"), message);
  }
  function press() {
    if (!saved) {
      void download(item).catch(handleError);
      return;
    }
    const erase = () => {
      if (now?.article.id === item.id) stop();
      void remove(item.id).then(afterRemove).catch(handleError);
    };
    if (Platform.OS === "web") {
      if (window.confirm(label + "?")) erase();
    } else
      Alert.alert(label + "?", item.title, [
        { text: t("Cancel", "Отмена"), style: "cancel" },
        { text: t("Remove", "Удалить"), style: "destructive", onPress: erase },
      ]);
  }
  return (
    <Action label={label} selected={!!saved} onPress={press} disabled={!!busy}>
      {busy === item.id ? (
        <ActivityIndicator color={c.brand} />
      ) : saved ? (
        <Check size={23} color={c.brand} />
      ) : (
        <Download size={21} color={c.muted} />
      )}
    </Action>
  );
}
export function PlayButton({
  item,
  hero = false,
  compact = false,
  inline = false,
}: {
  item: Article;
  hero?: boolean;
  compact?: boolean;
  inline?: boolean;
}) {
  const c = useColors();
  const { now, toggle } = usePlayback();
  const { library } = useReader();
  const active = now && sameTrack(now.article, item) ? now : undefined;
  const playing = active?.playing;
  const position = active?.seconds ?? library.progress(item);
  const time = position || item.audio?.duration;
  const label = playing
    ? t("Pause", "Пауза")
    : active?.busy
      ? t("Cancel", "Отмена")
      : position > 0
        ? t("Resume", "Продолжить")
        : t("Listen", "Слушать");
  const color = hero ? navy : c.brand;
  const Icon = playing ? Pause : Play;
  return (
    <Action
      label={label}
      onPress={() => void toggle(item)}
      style={[
        styles.pill,
        {
          backgroundColor: hero ? coral : "transparent",
          paddingHorizontal: hero ? 16 : 0,
          alignSelf: "flex-start",
          justifyContent: compact ? "center" : "flex-start",
        },
      ]}
    >
      {active?.busy ? (
        <ActivityIndicator color={color} />
      ) : (
        <Icon size={compact ? 20 : 16} color={color} fill={color} />
      )}
      {!compact && (
        <Text style={[styles.label, { color }]}>
          {label}
          {!inline && !!time && "  " + duration(time)}
        </Text>
      )}
    </Action>
  );
}
export function InlinePlayer({ item }: { item: Article }) {
  const c = useColors();
  const { now, seek, speed } = usePlayback();
  const { library } = useReader();
  const active = now && sameTrack(item, now.article) ? now : undefined;
  const { width, fontScale } = useWindowDimensions();
  const [scrub, setScrub] = useState<number>();
  const total = active?.duration || item.audio?.duration || 0;
  const seconds = scrub ?? active?.seconds ?? library.progress(item);
  const timeStyle = { ...styles.small, color: c.muted, fontVariant: ["tabular-nums" as const] };
  return (
    <View style={{ backgroundColor: c.subtle, borderRadius: 18, padding: 14, gap: 6 }}>
      <View style={styles.spread}>
        <PlayButton item={item} hero inline compact={width / fontScale < 370} />
        <View style={[styles.row, { gap: 0 }]}>
          <Action
            disabled={!active || active.busy}
            label={t("Back 15 seconds", "Назад на 15 секунд")}
            onPress={() => seek(seconds - 15)}
          >
            <RotateCcw color={c.ink} size={23} />
            <Text style={{ position: "absolute", fontSize: 9, color: c.ink, fontWeight: "700" }}>15</Text>
          </Action>
          <Action
            disabled={!active || active.busy}
            label={t("Forward 15 seconds", "Вперёд на 15 секунд")}
            onPress={() => seek(seconds + 15)}
          >
            <RotateCw color={c.ink} size={23} />
            <Text style={{ position: "absolute", fontSize: 9, color: c.ink, fontWeight: "700" }}>15</Text>
          </Action>
          <Action disabled={!active} label={t("Playback speed", "Скорость")} onPress={speed}>
            <Text style={[styles.label, { color: c.ink }]}>{active?.rate || 1}×</Text>
          </Action>
        </View>
      </View>
      <View style={[styles.row, { gap: 6 }]}>
        <Text style={timeStyle}>{duration(seconds)}</Text>
        <Slider
          accessibilityLabel={t("Playback position", "Позиция воспроизведения")}
          style={{ flex: 1, height: 36 }}
          value={seconds}
          maximumValue={total || 1}
          step={0.25}
          thumbTintColor={c.brand}
          minimumTrackTintColor={c.brand}
          maximumTrackTintColor={c.border}
          disabled={!active || !total}
          onValueChange={setScrub}
          onSlidingComplete={(v) => {
            seek(v);
            setScrub(undefined);
          }}
        />
        <Text style={timeStyle}>{total ? duration(total) : "–:–"}</Text>
      </View>
    </View>
  );
}
export function MiniPlayer({ except }: { except?: Article }) {
  const { now, stop } = usePlayback();
  const { library } = useReader();
  if (!now || (except && sameTrack(except, now.article))) return null;
  const { article, seconds, duration: total } = now;
  return (
    <View style={{ backgroundColor: navy }}>
      <View
        style={{
          height: 3,
          backgroundColor: coral,
          width: `${Math.min(100, total ? (seconds / total) * 100 : 0)}%`,
        }}
      />
      <View style={[styles.content, styles.row, { paddingHorizontal: 15, paddingVertical: 7, gap: 6 }]}>
        <PlayButton item={article} hero compact />
        <Action
          style={{ flex: 1, borderRadius: 0, alignItems: "flex-start", paddingLeft: 6 }}
          label={article.title}
          onPress={() => openArticle(article, !!library.file(article))}
        >
          <Text numberOfLines={1} style={[styles.label, { color: "white" }]}>
            {article.title}
          </Text>
          <Text style={[styles.small, { color: "#b9c9d8" }]}>
            {duration(seconds)} / {duration(total)}
          </Text>
        </Action>
        <Action label={t("Close player", "Закрыть плеер")} onPress={stop}>
          <X size={21} color="#f4f6fb" />
        </Action>
      </View>
    </View>
  );
}

import { createAudioPlayer, setAudioModeAsync, type AudioPlayer, type AudioStatus } from "expo-audio";
import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { AppState } from "react-native";
import { audioURI, deleteAudio, releaseURI, writeAudio } from "./device";
import { sameTrack, t, type Article } from "./model";
import { useReader } from "./reader";

type Active = {
  article: Article;
  audio: AudioPlayer;
  uri: string;
  temp?: string;
  detach: () => void;
  position: number;
  finished: boolean;
};
type Now = {
  article: Article;
  seconds: number;
  duration: number;
  playing: boolean;
  busy: boolean;
  rate: number;
};
const rates = [1, 1.25, 1.5, 2];
const problem = () =>
  t(
    "Could not play the recording. Try again or download it.",
    "Не удалось воспроизвести запись. Повторите попытку или скачайте её.",
  );

function usePlaybackState() {
  const { client, library } = useReader();
  const current = useRef<Active | null>(null);
  const seq = useRef(0);
  const [now, setNow] = useState<Now>();
  const [error, setError] = useState("");
  const failed = useRef<Article | undefined>(undefined);

  function remember(active: Active) {
    try {
      library.remember(active.article, active.finished ? 0 : active.position);
    } catch {
      setError(t("Could not save your position.", "Не удалось сохранить позицию."));
    }
  }
  function stop() {
    ++seq.current;
    const active = current.current;
    current.current = null;
    if (active) {
      active.detach();
      remember(active);
      active.audio.pause();
      active.audio.clearLockScreenControls();
      active.audio.remove();
      releaseURI(active.uri);
      if (active.temp) void deleteAudio(active.temp, true).catch(() => {});
    }
    failed.current = undefined;
    setNow(undefined);
    setError("");
  }
  useEffect(() => {
    const subscription = AppState.addEventListener("change", () => {
      if (current.current) remember(current.current);
    });
    return () => {
      subscription.remove();
      stop();
    };
  }, [library]);

  async function toggle(article: Article) {
    if (!article.audio) return;
    if (now && sameTrack(article, now.article) && now.busy && !now.playing) {
      stop();
      return;
    }
    const previous = current.current;
    if (previous && sameTrack(article, previous.article)) {
      if (previous.audio.playing) {
        previous.audio.pause();
        remember(previous);
      } else {
        if (previous.finished) {
          previous.finished = false;
          await previous.audio.seekTo(0);
        }
        if (current.current === previous) previous.audio.play();
      }
      return;
    }
    stop();
    function fail() {
      stop();
      failed.current = article;
      setError(problem());
    }
    const version = seq.current;
    const resume = library.progress(article);
    setNow({
      article,
      seconds: resume,
      duration: article.audio.duration ?? 0,
      busy: true,
      playing: false,
      rate: 1,
    });
    let temp: string | undefined;
    let uri = "";
    try {
      const file = library.file(article);
      if (file) uri = await audioURI(file);
      else if (client.source.secured) {
        // Never put a bearer token in a media URL, metadata, or a redirectable
        // native media request. Play protected files from the app cache.
        const data = await client.audio(article);
        if (version !== seq.current) return;
        temp = "preview-" + Date.now();
        await writeAudio(temp, data, true);
        uri = await audioURI(temp, true);
      } else uri = article.audio.url;
      await setAudioModeAsync({
        playsInSilentMode: true,
        shouldPlayInBackground: true,
        interruptionMode: "doNotMix",
      });
      if (version !== seq.current) return;
      const audio = createAudioPlayer({ uri }, { updateInterval: 500 });
      const active: Active = {
        article,
        audio,
        uri,
        temp,
        position: resume,
        detach: () => {},
        finished: false,
      };
      current.current = active;
      let start = resume;
      let lastWrite = resume;
      const timeout = setTimeout(() => {
        if (current.current === active && !audio.isLoaded) {
          fail();
        }
      }, 25000);
      function update(status: AudioStatus) {
        if (current.current !== active) return;
        if (status.error) {
          fail();
          return;
        }
        // The web implementation emits "play" before metadata is available.
        // Consume a saved position only when the recording can be sought.
        if (!status.didJustFinish && (!status.isLoaded || !audio.isLoaded || !(status.duration > 0)))
          return;
        clearTimeout(timeout);
        if (start > 0) {
          const seek = start;
          start = 0;
          if (seek < status.duration - 1) {
            void audio.seekTo(seek).catch(() => {});
            return;
          }
        }
        if (status.playing) active.finished = false;
        if (status.didJustFinish) active.finished = true;
        const seconds = active.finished ? 0 : status.currentTime;
        active.position = seconds;
        if (!status.playing || Math.abs(seconds - lastWrite) >= 5 || active.finished) {
          remember(active);
          lastWrite = seconds;
        }
        setNow({
          article,
          seconds,
          duration: status.duration,
          playing: status.playing && !active.finished,
          busy: status.isBuffering,
          rate: status.playbackRate || 1,
        });
      }
      const sub = audio.addListener("playbackStatusUpdate", update);
      active.detach = () => {
        clearTimeout(timeout);
        sub.remove();
      };
      audio.setActiveForLockScreen(
        true,
        { title: article.title, artist: article.author, albumTitle: "Stackbyline Reader" },
        {
          showSeekForward: true,
          showSeekBackward: true,
          seekForwardIntervalSeconds: 15,
          seekBackwardIntervalSeconds: 15,
        },
      );
      audio.play();
    } catch {
      if (version === seq.current) {
        fail();
      }
    } finally {
      if (version !== seq.current && uri) releaseURI(uri);
      if (version !== seq.current && temp) await deleteAudio(temp, true).catch(() => {});
    }
  }
  function seek(to: number) {
    const active = current.current;
    if (!active?.audio.isLoaded) return;
    active.finished = false;
    const seconds = Math.max(0, Math.min(to, active.audio.duration));
    void active.audio
      .seekTo(seconds)
      .then(() => {
        if (current.current !== active) return;
        active.position = seconds;
        remember(active);
      })
      .catch(() => setError(problem()));
  }
  function speed() {
    const player = current.current?.audio;
    if (!player) return;
    player.setPlaybackRate(rates[(rates.indexOf(player.playbackRate) + 1) % rates.length]);
  }
  function retry() {
    if (failed.current) void toggle(failed.current);
    else stop();
  }
  return { now, error, toggle, stop, seek, speed, retry };
}
const Context = createContext<ReturnType<typeof usePlaybackState> | null>(null);
export function PlaybackProvider({ children }: { children: ReactNode }) {
  const value = usePlaybackState();
  return <Context.Provider value={value}>{children}</Context.Provider>;
}
export function usePlayback() {
  return useContext(Context)!;
}

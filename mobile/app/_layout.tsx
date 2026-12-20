import { Stack } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { ReaderProvider } from "../src/reader";
import { PlaybackProvider } from "../src/playback";
import { useColors } from "../src/ui";

export default function Layout() {
  const c = useColors();
  return (
    <ReaderProvider>
      <PlaybackProvider>
        <StatusBar style={c.status} />
        <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: c.paper } }}>
          <Stack.Screen name="index" />
          <Stack.Screen name="article" />
          <Stack.Screen name="source" options={{ presentation: "modal" }} />
        </Stack>
      </PlaybackProvider>
    </ReaderProvider>
  );
}

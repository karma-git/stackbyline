import Storage from "expo-sqlite/kv-store";
import * as SecureStore from "expo-secure-store";
import { Directory, File, Paths } from "expo-file-system";
import { fetch } from "expo/fetch";
import { t } from "./model";
import type { Request } from "./network";
import type { KV } from "./library";

export const db: KV = Storage;
export const request: Request = (url, options) => fetch(url, options);
export const supportsPrivate = true;
const secretKey = "stackbyline.reader.read";
export function getToken(url: string): string {
  const raw = SecureStore.getItem(secretKey);
  const saved = raw && JSON.parse(raw);
  return saved && saved.url === url && typeof saved.token === "string" ? saved.token : "";
}
export async function setToken(url: string, token: string) {
  if (token)
    await SecureStore.setItemAsync(secretKey, JSON.stringify({ url, token }), {
      keychainAccessible: SecureStore.WHEN_UNLOCKED_THIS_DEVICE_ONLY,
    });
  else await SecureStore.deleteItemAsync(secretKey);
}

// A force-quit skips the player's cleanup. Only the private playback cache
// is disposable. Explicit offline downloads live in Paths.document.
const previews = new Directory(Paths.cache, "stackbyline-reader-previews");
try {
  if (previews.exists) previews.delete();
} catch {
  // The OS may have evicted the cache between the two calls.
}
function file(key: string, temporary = false) {
  return new File(temporary ? previews : Paths.document, key + ".mp3");
}
export async function writeAudio(key: string, data: Uint8Array, temporary = false) {
  const target = file(key, temporary);
  try {
    target.create({ overwrite: true, intermediates: true });
    await target.write(data);
    if (target.size !== data.length) throw new Error(t("Incomplete download.", "Загрузка не завершена."));
  } catch (e) {
    if (target.exists) target.delete();
    throw e;
  }
}
export async function deleteAudio(key: string, temporary = false) {
  const target = file(key, temporary);
  if (target.exists) target.delete();
}
export async function audioURI(key: string, temporary = false) {
  const target = file(key, temporary);
  if (!target.exists) throw new Error(t("Download the audio again.", "Скачайте запись заново."));
  return target.uri;
}
export function releaseURI(_url: string) {}

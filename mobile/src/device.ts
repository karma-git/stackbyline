// Browser preview for testing the same screens without a phone.
// Private tokens are supported only by the native secure store.
import { t } from "./model";
import type { KV } from "./library";
import type { Request } from "./network";

export const db: KV = {
  getItemSync: (key) => localStorage.getItem(key),
  setItemSync: (key, value) => localStorage.setItem(key, value),
  removeItemSync: (key) => localStorage.removeItem(key),
};
export const request: Request = (url, options) => fetch(url, options);
export const supportsPrivate = false;
export function getToken(_url: string): string {
  return "";
}
export async function setToken(_url: string, token: string) {
  if (token)
    throw new Error(
      t("Private servers require the native app.", "Для закрытого сервера нужно мобильное приложение."),
    );
}
const audioCache = () => caches.open("stackbyline-reader-1");
export async function writeAudio(key: string, data: Uint8Array, _temporary = false) {
  await (
    await audioCache()
  ).put("/" + key, new Response(new Uint8Array(data), { headers: { "Content-Type": "audio/mpeg" } }));
}
export async function deleteAudio(key: string, _temporary = false) {
  await (await audioCache()).delete("/" + key);
}
export async function audioURI(key: string, _temporary = false) {
  const response = await (await audioCache()).match("/" + key);
  if (!response) throw new Error(t("Download the audio again.", "Скачайте запись заново."));
  return URL.createObjectURL(await response.blob());
}
export function releaseURI(url: string) {
  if (url.startsWith("blob:")) URL.revokeObjectURL(url);
}

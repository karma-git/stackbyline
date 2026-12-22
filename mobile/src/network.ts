import {
  isLanguage,
  type Language,
  invalid,
  localURL,
  parseArticle,
  parsePage,
  t,
  type Article,
  type Source,
} from "./model.ts";

export type Request = (url: string, options: RequestInit) => Promise<Response>;
export class ReaderClient {
  readonly source: Source;
  private readonly request: Request;
  private readonly token: string;
  constructor(source: Source, request: Request, token = "") {
    if (source.secured !== !!token || (token && source.kind !== "server")) throw invalid();
    this.source = source;
    this.token = token;
    this.request = request;
  }
  private async get(path: string, kind: "audio" | "text" | "json") {
    const url = localURL(path, this.source);
    if (this.token) {
      const endpoint = new URL(url);
      if (
        endpoint.protocol !== "https:" ||
        !/^\/(api\/reader(?:\/[^/]+)?|audio\/[0-9a-f]{64})$/.test(endpoint.pathname)
      )
        throw invalid();
    }
    const controller = new AbortController();
    let timeout = false;
    const timer = setTimeout(
      () => {
        timeout = true;
        controller.abort();
      },
      kind === "audio" ? 90000 : 20000,
    );
    try {
      const response = await this.request(url, {
        method: "GET",
        credentials: "omit",
        redirect: "error",
        signal: controller.signal,
        headers: this.token ? { Authorization: "Bearer " + this.token } : {},
      });
      if (response.status === 401 || response.status === 403)
        throw new Error(t("Check the Read token and server URL.", "Проверьте токен Read и адрес сервера."));
      if (!response.ok || response.redirected || (response.url && response.url !== url))
        throw new Error(
          t("Could not load this resource. Check the URL.", "Не удалось загрузить данные. Проверьте адрес."),
        );
      const max = kind === "audio" ? 32 << 20 : kind === "text" ? 1 << 20 : 8 << 20;
      const tooLarge = () => new Error(t("The file is too large.", "Файл слишком большой."));
      if (Number(response.headers.get("content-length")) > max) throw tooLarge();
      const reader = response.body?.getReader();
      if (!reader) throw invalid();
      const chunks: Uint8Array[] = [];
      let length = 0;
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        length += value.byteLength;
        if (length > max) {
          controller.abort();
          throw tooLarge();
        }
        chunks.push(value);
      }
      const bytes = new Uint8Array(length);
      let offset = 0;
      for (const chunk of chunks) {
        bytes.set(chunk, offset);
        offset += chunk.length;
      }
      return bytes;
    } catch (e) {
      controller.abort();
      if (e instanceof TypeError || timeout) {
        throw new Error(
          t(
            "Connection failed. Check your network and try again.",
            "Нет связи с сайтом. Проверьте сеть и повторите попытку.",
          ),
        );
      }
      throw e;
    } finally {
      clearTimeout(timer);
    }
  }
  private async json(url: string) {
    const bytes = await this.get(url, "json");
    try {
      return JSON.parse(new TextDecoder().decode(bytes));
    } catch {
      throw invalid();
    }
  }
  async page(offset = 0, preferred?: Language | "") {
    const path = new URL(this.source.url);
    if (offset) path.searchParams.set("offset", String(offset));
    if (this.source.kind === "server" && isLanguage(preferred)) path.searchParams.set("lang", preferred);
    return parsePage(await this.json(path.href), this.source, offset);
  }
  async article(item: Article, preferred?: Language) {
    if (item.body || (item.html && (!preferred || preferred === item.language))) return item;
    if (this.source.kind === "server") {
      const lang =
        preferred ?? (item.translationLanguage === item.language ? item.translationLanguage : undefined);
      const path =
        this.source.url + "/" + encodeURIComponent(item.id) + (isLanguage(lang) ? "?lang=" + lang : "");
      const detail = parseArticle(await this.json(path), this.source, true);
      if (detail.id !== item.id) throw invalid();
      return detail;
    }
    const body = new TextDecoder().decode(await this.get(item.markdown!, "text"));
    if (!body.trim() || body.length > 256 << 10) throw invalid();
    return { ...item, body };
  }
  async audio(item: Article) {
    if (!item.audio) throw invalid();
    const bytes = await this.get(item.audio.url, "audio");
    const id3 = bytes[0] === 73 && bytes[1] === 68 && bytes[2] === 51;
    const frame = bytes[0] === 0xff && (bytes[1] & 0xe0) === 0xe0;
    if (bytes.length < 4 || !(id3 || frame))
      throw new Error(t("Invalid MP3 file.", "Некорректный файл MP3."));
    return bytes;
  }
}

import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import CodeMirror from "@uiw/react-codemirror";
import { markdown } from "@codemirror/lang-markdown";
import { EditorView } from "@codemirror/view";
import {
  Upload,
  Download,
  Paperclip,
  Languages,
  Columns2,
  Eye,
  Code2,
  Check,
  ArrowUpRight,
} from "lucide-react";
import {
  type Doc,
  type Article,
  exportMarkdown,
  api,
  useData,
  useSession,
  handleError,
  notify,
  refresh,
} from "./api";
import { Button, CodeReferences, Pending } from "./ui";
import { useTheme } from "./theme";
const extensions = [
  markdown(),
  EditorView.lineWrapping,
  EditorView.contentAttributes.of({ "aria-label": "Markdown body" }),
];
type Snapshot = { id: number; version: number; slug: string };
function Existing({ slug }: { slug: string }) {
  const { data, error } = useData<Article>("articles/" + slug + "?edit=1");
  const { user } = useSession();
  if (!data) return <Pending error={error} />;
  return data.author_id === user.id ? (
    <Form initial={data} />
  ) : (
    <Pending error="Only the author can edit this article." />
  );
}
export default function Editor() {
  const { slug } = useParams();
  if (useSession().user.role === "member")
    return <Pending error="An author account is required to publish." />;
  return slug ? <Existing slug={slug} /> : <Form />;
}
function Form({ initial }: { initial?: Article }) {
  const theme = useTheme();
  const { translation } = useSession().features;
  const [doc, setDoc] = useState<Doc>({
    title: initial?.title || "",
    language: initial?.language === "und" ? undefined : initial?.language,
    description: initial?.description || "",
    tags: initial?.tags || [],
    related: initial?.related,
    body: initial?.body || "",
  });
  const [tags, setTags] = useState(doc.tags.join(", "));
  const [mode, setMode] = useState(innerWidth < 800 ? "write" : "split");
  const [html, setHtml] = useState("");
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [snapshot, setSnapshot] = useState<Snapshot | undefined>(initial);
  const [published, setPublished] = useState(initial?.status === "published");
  const nav = useNavigate();
  const view = useRef<EditorView | null>(null);
  const change = useRef(0);
  const file = useRef<HTMLInputElement>(null);
  const image = useRef<HTMLInputElement>(null);
  const saving = useRef(false);
  function patch(update: Partial<Doc>) {
    change.current++;
    if (error && !error.includes("version has changed")) setError("");
    setDirty(true);
    setDoc((prev) => ({ ...prev, ...update }));
  }
  async function save(
    status: "draft" | "published" | "revision",
    leave = false,
  ) {
    if (saving.current) return;
    saving.current = true;
    setBusy(true);
    const sequence = change.current;
    try {
      const next = await api<Snapshot>(
        snapshot ? "articles/" + snapshot.slug : "articles",
        snapshot ? "PUT" : "POST",
        {
          ...doc,
          version: snapshot?.version || 0,
          status,
          require_draft: status === "draft" && !published,
        },
      );
      setSnapshot(next);
      setPublished(status !== "draft");
      setError("");
      if (sequence === change.current) {
        setDirty(false);
        if (leave) {
          refresh();
          notify(
            status === "published" ? "Article published" : "Saved to drafts",
          );
          nav(status === "published" ? "/article/" + next.slug : "/drafts");
        }
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      saving.current = false;
      setBusy(false);
    }
  }
  useEffect(() => {
    if (!dirty || busy || published || error) return;
    const t = setTimeout(() => save("draft"), 1100);
    return () => clearTimeout(t);
  }, [doc, dirty, busy, error]);
  useEffect(() => {
    if (!dirty) return;
    function guard(e: BeforeUnloadEvent) {
      e.preventDefault();
    }
    function links(e: MouseEvent) {
      if (
        (e.target as Element)?.closest("a") &&
        !confirm("Leave with unsaved edits?")
      ) {
        e.preventDefault();
        e.stopPropagation();
      }
    }
    window.addEventListener("beforeunload", guard);
    document.addEventListener("click", links, true);
    return () => {
      window.removeEventListener("beforeunload", guard);
      document.removeEventListener("click", links, true);
    };
  }, [dirty]);
  useEffect(() => {
    let stopped = false;
    const t = setTimeout(
      () =>
        api<{ html: string }>("preview", "POST", { body: doc.body })
          .then((res) => {
            if (!stopped) setHtml(res.html);
          })
          .catch(handleError),
      300,
    );
    return () => {
      stopped = true;
      clearTimeout(t);
    };
  }, [doc.body]);
  async function load(f: File) {
    if (
      (doc.body || doc.title || doc.description || tags) &&
      !confirm("Replace the editor contents with this file?")
    )
      return;
    const imported = await api<Doc>("import", "POST", f);
    patch({
      ...imported,
      related: imported.related,
      language: imported.language,
    });
    setTags(imported.tags.join(", "));
  }
  async function upload(f: File) {
    const res = await api<{ url: string; mime: string }>("media", "POST", f);
    const value =
      (res.mime === "application/pdf" ? "[Download PDF](" : "![Image](") +
      res.url +
      ")";
    const editor = view.current;
    if (editor) editor.dispatch(editor.state.replaceSelection(value));
    else patch({ body: doc.body + "\n" + value });
  }
  function download() {
    const raw = exportMarkdown(doc);
    const url = URL.createObjectURL(new Blob([raw], { type: "text/markdown" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = (snapshot?.slug || "article") + ".md";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 2000);
  }
  return (
    <div className="editor card">
      <div className="editing-bar">
        <h1 className="text-base">{published ? "Edit article" : "Draft"}</h1>
        <small aria-live="polite">
          {busy ? (
            "Saving…"
          ) : dirty ? (
            "Unsaved changes"
          ) : snapshot ? (
            <>
              <Check size={15} />
              Saved
            </>
          ) : (
            ""
          )}
        </small>
        <div className="flex-1" />
        {translation && snapshot && !busy && !dirty && (
          <Link
            className="btn outline-btn"
            to={"/translations/" + snapshot.slug}
          >
            <Languages /> Translation
          </Link>
        )}
        {translation && published && (
          <Button
            disabled={busy || !dirty}
            variant="outline"
            title="Save privately without changing the published article"
            onClick={() => save("revision")}
          >
            Save revision
          </Button>
        )}
        <Button
          disabled={busy}
          variant="outline"
          onClick={() => {
            if (
              !published ||
              confirm(
                "Remove this article from the feed and return it to drafts?",
              )
            )
              save("draft", true);
          }}
        >
          {published ? "Unpublish" : "Save draft"}
        </Button>
        <Button
          disabled={busy || !doc.title.trim() || !doc.body.trim()}
          title={translation ? "Publish the original only" : undefined}
          onClick={() => save("published", true)}
        >
          {published ? "Update" : "Publish"}
          <ArrowUpRight />
        </Button>
      </div>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <div className="metadata">
        <input
          aria-label="Title"
          className="title"
          placeholder="Article title"
          maxLength={180}
          value={doc.title}
          onChange={(e) => patch({ title: e.target.value })}
        />
        <input
          aria-label="Description"
          placeholder="Add a short description"
          maxLength={400}
          value={doc.description}
          onChange={(e) => patch({ description: e.target.value })}
        />
        <input
          aria-label="Tags"
          placeholder="Tags, separated by commas"
          value={tags}
          onChange={(e) => {
            setTags(e.target.value);
            patch({
              tags: e.target.value
                .split(",")
                .map((t) => t.trim())
                .filter(Boolean),
            });
          }}
        />
        <label className="mt-2 flex flex-wrap items-center gap-3 text-sm">
          Original language
          <select
            className="language-choice"
            value={doc.language || ""}
            onChange={(e) =>
              patch({
                language: (e.target.value || undefined) as Doc["language"],
              })
            }
          >
            <option value="">Detect automatically</option>
            <option value="en">English</option>
            <option value="ru">Русский</option>
          </select>
        </label>
        <CodeReferences
          related={doc.related}
          remove={(i) =>
            patch({ related: doc.related?.filter((_, j) => i !== j) })
          }
        />
      </div>
      <div className="tools">
        {(
          [
            ["write", "Markdown", Code2],
            ["split", "Split", Columns2],
            ["preview", "Preview", Eye],
          ] as const
        ).map(([v, label, Icon]) => (
          <button
            key={v}
            title={label}
            aria-pressed={mode === v}
            onClick={() => setMode(v)}
          >
            <Icon />
            <span>{label}</span>
          </button>
        ))}
        <div className="flex-1" />
        <input
          ref={file}
          type="file"
          accept=".md,.markdown,text/markdown"
          hidden
          onChange={(e) => {
            if (e.target.files?.[0]) load(e.target.files[0]).catch(handleError);
            e.target.value = "";
          }}
        />
        <input
          ref={image}
          type="file"
          accept="image/png,image/jpeg,image/gif,image/webp,image/avif,application/pdf"
          hidden
          onChange={(e) => {
            if (e.target.files?.[0])
              upload(e.target.files[0]).catch(handleError);
            e.target.value = "";
          }}
        />
        {import.meta.env.MODE !== "showcase" && (
          <button
            title="Attach an image (10 MiB), GIF (20 MiB) or PDF (25 MiB)"
            onClick={() => image.current?.click()}
          >
            <Paperclip />
            <span>Attach</span>
          </button>
        )}
        <button title="Import Markdown" onClick={() => file.current?.click()}>
          <Upload />
          <span>Import</span>
        </button>
        <button title="Export Markdown" onClick={download}>
          <Download />
          <span>Export</span>
        </button>
      </div>
      <div className={"panes " + mode}>
        <div className="source" hidden={mode === "preview"}>
          <CodeMirror
            theme={theme}
            value={doc.body}
            placeholder="Write in Markdown…"
            onCreateEditor={(ed) => (view.current = ed)}
            extensions={extensions}
            basicSetup={{
              lineNumbers: false,
              foldGutter: false,
              highlightActiveLine: false,
            }}
            onChange={(body) => {
              if (doc.body !== body) patch({ body });
            }}
            minHeight="420px"
          />
        </div>
        {mode !== "write" && (
          <div
            className="preview prose"
            dangerouslySetInnerHTML={{ __html: html }}
          />
        )}
      </div>
    </div>
  );
}

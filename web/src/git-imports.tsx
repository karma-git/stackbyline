import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import {
  CircleCheck,
  CircleAlert,
  GitMerge,
  RefreshCw,
  RotateCcw,
} from "lucide-react";
import { api, refresh, time, useData, useSession } from "./api";
import { Button, Empty, Pending } from "./ui";
import { GitMirrors } from "./git-mirrors";

type FileResult = {
  connection: string;
  provider: "github" | "gitlab";
  request_number: number;
  sha: string;
  path: string;
  status: string;
  slug?: string;
  version?: number;
  updated_at?: string;
  hint?: string;
  code?: string;
  line?: number;
  column?: number;
  retryable?: boolean;
};

function ImportFile({ file }: { file: FileResult }) {
  const success = file.slug && file.version;
  return (
    <li className="flex items-start gap-3 border-t border-[var(--line)] p-4 sm:px-5">
      {success ? (
        <CircleCheck
          size={18}
          className="mt-0.5 text-emerald-700 dark:text-emerald-400"
          aria-label="Imported"
        />
      ) : (
        <CircleAlert
          size={18}
          className="mt-0.5 accent"
          aria-label="Not imported"
        />
      )}
      <div className="min-w-0 grow wrap-anywhere">
        <div className="flex flex-wrap items-baseline justify-between gap-x-4">
          <code className="text-sm font-semibold">
            {file.path}
            {file.line && " · " + file.line + ":" + file.column}
          </code>
          {file.updated_at && (
            <small>
              <time
                dateTime={file.updated_at}
                title={new Date(file.updated_at).toLocaleString()}
              >
                {time(file.updated_at)}
              </time>
            </small>
          )}
        </div>
        {success ? (
          <div className="mt-1 flex flex-wrap items-baseline gap-x-3 text-sm">
            <span>
              {file.status === "unchanged" ? "Unchanged" : "Published"} ·
              Version {file.version}
            </span>
            <Link
              className="accent underline underline-offset-2"
              to={"/article/" + file.slug}
            >
              /article/{file.slug}
            </Link>
          </div>
        ) : (
          <>
            <p className="mt-1 text-sm">
              {file.status[0].toUpperCase() + file.status.slice(1)}
              {file.code && (
                <small className="ml-2 font-mono">{file.code}</small>
              )}
            </p>
            {file.hint && (
              <p className="mt-1 text-sm text-[var(--muted)]">{file.hint}</p>
            )}
          </>
        )}
      </div>
    </li>
  );
}

function Merge({ files }: { files: FileResult[] }) {
  const { user } = useSession();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const first = files[0];
  const request =
    (first.provider === "github" ? "PR #" : "MR !") + first.request_number;
  const title = first.connection + " · " + request;
  async function retry() {
    if (
      !confirm(
        "Retry " +
          title +
          "? This checks every file in the merge and publishes eligible changes.",
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      await api(
        "admin/git/" +
          encodeURIComponent(first.connection) +
          "/retry/" +
          first.request_number,
        "POST",
      );
    } catch {
      setError(
        "The retry could not finish. Check the latest file results and repository access.",
      );
    } finally {
      refresh();
      setBusy(false);
    }
  }
  return (
    <section className="card" aria-label={title + " · " + first.sha}>
      <div className="flex flex-wrap items-center justify-between gap-3 bg-[var(--pale)] px-4 py-3 sm:px-5">
        <div className="flex min-w-0 items-center gap-3">
          <GitMerge size={20} className="accent" />
          <div className="min-w-0">
            <h2 className="text-lg">{title}</h2>
            <small>
              {first.provider === "github" ? "GitHub" : "GitLab"} ·{" "}
              <code title={first.sha}>{first.sha.slice(0, 12)}</code>
            </small>
          </div>
        </div>
        {user.role === "admin" && files.some((f) => f.retryable) && (
          <Button variant="outline" disabled={busy} onClick={retry}>
            <RotateCcw />
            {busy ? "Retrying…" : "Retry merge"}
          </Button>
        )}
      </div>
      {error && (
        <p className="p-4 text-sm" role="alert">
          {error}
        </p>
      )}
      <ul>
        {files.map((file) => (
          <ImportFile key={file.path} file={file} />
        ))}
      </ul>
    </section>
  );
}

export function GitActivity() {
  const { features, git_imports } = useSession();
  const [params, setParams] = useSearchParams();
  const mirrors =
    features.git_mirror && (!git_imports || params.get("view") === "mirrors");
  return (
    <>
      {features.git_mirror && git_imports && (
        <nav className="mb-5 flex gap-2" aria-label="Git activity">
          <Button
            variant={mirrors ? "ghost" : "active"}
            aria-pressed={!mirrors}
            onClick={() => setParams({})}
          >
            Imports
          </Button>
          <Button
            variant={mirrors ? "active" : "ghost"}
            aria-pressed={!!mirrors}
            onClick={() => setParams({ view: "mirrors" })}
          >
            Mirrors
          </Button>
        </nav>
      )}
      {mirrors ? <GitMirrors /> : <GitImports />}
    </>
  );
}

function GitImports() {
  const [params, setParams] = useSearchParams();
  const before = params.get("before");
  const { data, error } = useData<{ items: FileResult[]; before: number }>(
    "git/imports" + (before ? "?before=" + encodeURIComponent(before) : ""),
  );
  const groups = new Map<string, FileResult[]>();
  for (const item of data?.items || []) {
    const key = [item.connection, item.request_number, item.sha].join("/");
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key)!.push(item);
  }
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1>Git imports</h1>
        <Button variant="outline" onClick={refresh}>
          <RefreshCw />
          Refresh
        </Button>
      </div>
      <p className="mb-5 mt-2 text-sm text-[var(--muted)]">
        Each file is imported separately. A failed update keeps the previous
        version online.
      </p>
      {!data ? (
        <Pending error={error} />
      ) : !groups.size ? (
        <Empty>
          No imports on this page. Results appear after a pull request or merge
          request is merged.
        </Empty>
      ) : (
        Array.from(groups, ([key, files]) => <Merge key={key} files={files} />)
      )}
      <div className="flex justify-between gap-3">
        {before && (
          <Button variant="outline" onClick={() => setParams({})}>
            Latest imports
          </Button>
        )}
        {!!data?.before && (
          <Button
            className="ml-auto"
            variant="outline"
            onClick={() => setParams({ before: String(data.before) })}
          >
            Older files
          </Button>
        )}
      </div>
    </>
  );
}

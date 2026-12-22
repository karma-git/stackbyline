import { useState } from "react";
import { useSearchParams } from "react-router";
import {
  CircleAlert,
  CircleCheck,
  Clock,
  GitBranch,
  RefreshCw,
  RotateCcw,
} from "lucide-react";
import {
  api,
  handleError,
  notify,
  refresh,
  time,
  useData,
  useSession,
} from "./api";
import { Button, Empty, Pending } from "./ui";

type Profile = {
  issuer: string;
  connect: string;
  login: string;
  preferred_login: string;
  verified_emails: string[];
  email: string;
};

function ProfileForm({ profile }: { profile: Profile }) {
  const { user } = useSession();
  const [login, setLogin] = useState(profile.login || profile.preferred_login);
  const [email, setEmail] = useState(profile.email);
  const [busy, setBusy] = useState(false);
  async function save(address: string) {
    setBusy(true);
    try {
      await api("git/profiles", "PUT", {
        issuer: profile.issuer,
        login,
        email: address,
      });
      notify(
        address
          ? "Git profile saved. Waiting publications can now sync."
          : "New Git publications paused.",
      );
      refresh();
    } catch (e) {
      handleError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="border-t border-[var(--line)] p-4 text-sm sm:p-5">
      <strong className="wrap-anywhere">{profile.issuer}</strong>
      <p className="mt-1 mb-3">
        Git history will include your display name ({user.name}) and the address
        you choose. This applies to waiting and future publications. Removing a
        file keeps its history.
      </p>
      {profile.verified_emails.length ? (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void save(email);
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="min-w-0">
              Git login
              <input
                className="field mt-1"
                required
                maxLength={64}
                value={login}
                onChange={(e) => setLogin(e.target.value)}
              />
            </label>
            <label className="min-w-0">
              Verified commit email
              <select
                className="field mt-1"
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              >
                <option value="">Choose an address</option>
                {profile.verified_emails.map((item) => (
                  <option key={item}>{item}</option>
                ))}
              </select>
            </label>
          </div>
          <p className="my-2 text-[var(--muted)]">
            Changing your login leaves existing files in place.
          </p>
          <div className="mb-3 flex flex-wrap gap-2">
            <Button disabled={busy || !email || !login}>
              Use for Git commits
            </Button>
            {profile.email && (
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => save("")}
              >
                Stop using this email
              </Button>
            )}
          </div>
        </form>
      ) : (
        <p className="mb-3">
          Sign in again to check for a verified email. If none appears, check
          your identity provider’s email visibility and permissions.
        </p>
      )}
      {profile.connect && (
        <a
          className="accent underline underline-offset-2"
          href={profile.connect}
        >
          Verify with SSO
        </a>
      )}
    </section>
  );
}

function Profiles() {
  const { data, error } = useData<Profile[]>("git/profiles");
  if (!data) return <Pending error={error} />;
  if (!data.length)
    return (
      <p className="p-4 text-sm">
        Your account has no identity linked to a mirror. Ask an administrator to
        check the configured sign-in provider.
      </p>
    );
  return data.map((profile) => (
    <ProfileForm
      key={profile.issuer + profile.login + profile.email}
      profile={profile}
    />
  ));
}

type Preview = {
  preview: string;
  after: number;
  items: {
    id: number;
    slug: string;
    version: number;
    operation: string;
    path: string;
  }[];
};

function Reconcile({ connection }: { connection: string }) {
  const [page, setPage] = useState<Preview>();
  const [after, setAfter] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const path = "admin/mirrors/" + encodeURIComponent(connection) + "/reconcile";
  async function review(cursor: number) {
    setBusy(true);
    setError("");
    setPage(undefined);
    try {
      setPage(await api<Preview>(path + (cursor ? "?after=" + cursor : "")));
      setAfter(cursor);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function apply(preview: Preview) {
    setBusy(true);
    setError("");
    try {
      await api(path + (after ? "?after=" + after : ""), "POST", {
        preview: preview.preview,
      });
      notify("Queued " + preview.items.length + " mirror jobs.");
      setPage(undefined);
      refresh();
      if (preview.after) await review(preview.after);
    } catch (e) {
      setPage(undefined);
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="border-t border-[var(--line)] p-4 text-sm sm:p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <strong className="wrap-anywhere">{connection}</strong>
        <Button variant="outline" disabled={busy} onClick={() => review(0)}>
          Preview sync
        </Button>
      </div>
      {error && (
        <p className="mt-3" role="alert">
          {error}
        </p>
      )}
      {page &&
        (page.items.length ? (
          <>
            <p className="my-3">
              Review this batch before queueing. The worker compares each file
              with GitLab, replaces direct edits to managed files and leaves
              unknown files alone.
            </p>
            <ul
              className="max-h-64 overflow-auto rounded-lg bg-[var(--pale)] p-3"
              tabIndex={0}
              aria-label="Files to sync"
            >
              {page.items.map((item) => (
                <li className="py-1 wrap-anywhere" key={item.id}>
                  <b>{item.operation}</b> · v{item.version} ·{" "}
                  <code>
                    {item.path || item.slug + " (waiting for Git profile)"}
                  </code>
                </li>
              ))}
            </ul>
            <div className="mt-4 flex flex-wrap gap-2">
              <Button disabled={busy} onClick={() => apply(page)}>
                Queue {page.items.length}{" "}
                {page.items.length === 1 ? "job" : "jobs"}
              </Button>
              {!!page.after && (
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => review(page.after)}
                >
                  Next batch
                </Button>
              )}
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() => setPage(undefined)}
              >
                Cancel
              </Button>
            </div>
          </>
        ) : (
          <p className="mt-2">
            No eligible publications or removals in this batch.
          </p>
        ))}
    </div>
  );
}

const labels = {
  ready: "Synced",
  running: "Sending",
  failed: "Failed",
  cancelled: "Cancelled",
  queued: "Queued",
  waiting: "Waiting for an earlier change",
  needs_identity: "Git profile required",
};
type Event = {
  id: number;
  slug: string;
  connection: string;
  path: string | null;
  version: number;
  operation: string;
  state: keyof typeof labels;
  attempts: number;
  next_attempt_at: string | null;
  sha: string | null;
  error: string;
  queued_at: string;
};
type History = { items: Event[]; before: number; connections: string[] };

function MirrorEvent({ item }: { item: Event }) {
  const { user } = useSession();
  const [busy, setBusy] = useState(false);
  const failed = item.state === "failed";
  const ready = item.state === "ready";
  const Icon = ready
    ? CircleCheck
    : failed || item.state === "needs_identity"
      ? CircleAlert
      : Clock;
  async function retry() {
    setBusy(true);
    try {
      await api("admin/mirrors/" + item.id + "/retry", "POST");
      notify("Mirror retry queued.");
    } catch (e) {
      handleError(e);
    } finally {
      setBusy(false);
      refresh();
    }
  }
  return (
    <li className="flex gap-3 border-t border-[var(--line)] p-4 first:border-t-0 sm:p-5">
      <Icon
        size={18}
        aria-hidden="true"
        className={
          "mt-1 shrink-0 " +
          (ready ? "text-emerald-700 dark:text-emerald-400" : "accent")
        }
      />
      <div className="min-w-0 grow wrap-anywhere text-sm">
        <div className="flex flex-wrap items-baseline justify-between gap-x-3">
          <strong>
            {item.operation} · {item.connection} · v{item.version}
          </strong>
          <small>
            <time
              dateTime={item.queued_at}
              title={new Date(item.queued_at).toLocaleString()}
            >
              {time(item.queued_at)}
            </time>
          </small>
        </div>
        <code className="my-1 block">{item.path || item.slug}</code>
        <div className="flex flex-wrap gap-x-2">
          <span>{labels[item.state]}</span>
          <span>
            · {item.attempts} {item.attempts === 1 ? "attempt" : "attempts"}
          </span>
          {item.sha && <code title={item.sha}>· {item.sha.slice(0, 12)}</code>}
        </div>
        {item.error && <p className="mt-2">{item.error}</p>}
        {item.next_attempt_at && (
          <p>
            Next attempt{" "}
            <time dateTime={item.next_attempt_at}>
              {new Date(item.next_attempt_at).toLocaleString()}
            </time>
          </p>
        )}
        {failed && user.role === "admin" && (
          <Button
            className="mt-3"
            variant="outline"
            disabled={busy}
            onClick={retry}
          >
            <RotateCcw />
            Retry mirror
          </Button>
        )}
      </div>
    </li>
  );
}

function active(history: History) {
  return history.items.some(
    (item) => item.state === "running" || item.state === "queued",
  );
}

export function GitMirrors() {
  const { user } = useSession();
  const [params, setParams] = useSearchParams();
  const before = params.get("before");
  const [showProfile, setShowProfile] = useState(false);
  const { data, error } = useData<History>(
    "git/mirrors" + (before ? "?before=" + encodeURIComponent(before) : ""),
    active,
  );
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1>Git mirrors</h1>
        <Button variant="outline" onClick={refresh}>
          <RefreshCw />
          Refresh
        </Button>
      </div>
      <p className="mt-2 mb-5 text-sm text-[var(--muted)]">
        Local publications sync to GitLab in the background. Publishing again
        replaces direct edits to mirrored files.
      </p>
      <details
        className="card"
        onToggle={(e) => setShowProfile(e.currentTarget.open)}
      >
        <summary className="cursor-pointer p-4 font-semibold sm:px-5">
          Your Git profile
        </summary>
        {showProfile && <Profiles />}
      </details>
      {user.role === "admin" && data && (
        <details className="card">
          <summary className="cursor-pointer p-4 font-semibold sm:px-5">
            Sync existing articles
          </summary>
          {data.connections.map((connection) => (
            <Reconcile key={connection} connection={connection} />
          ))}
        </details>
      )}
      {!data ? (
        <Pending error={error} />
      ) : !data.items.length ? (
        <Empty>No mirror activity on this page.</Empty>
      ) : (
        <section className="card" aria-label="Mirror history">
          <h2 className="flex items-center gap-2 bg-[var(--pale)] px-4 py-3 text-lg sm:px-5">
            <GitBranch size={19} aria-hidden="true" />
            Publication history
          </h2>
          <ul>
            {data.items.map((item) => (
              <MirrorEvent key={item.id} item={item} />
            ))}
          </ul>
        </section>
      )}
      <div className="flex justify-between gap-3">
        {before && (
          <Button
            variant="outline"
            onClick={() => setParams({ view: "mirrors" })}
          >
            Latest activity
          </Button>
        )}
        {!!data?.before && (
          <Button
            className="ml-auto"
            variant="outline"
            onClick={() =>
              setParams({ view: "mirrors", before: String(data.before) })
            }
          >
            Older activity
          </Button>
        )}
      </div>
    </>
  );
}

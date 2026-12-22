import { useState } from "react";
import { api, handleError, mutate, refresh, useData, useSession } from "./api";
import { Button, Pending } from "./ui";
export function Tokens() {
  const { user, features } = useSession();
  const { data, error } =
    useData<{ id: number; scope: string; expires_at: string }[]>("tokens");
  const [value, setValue] = useState("");
  const [scope, setScope] = useState("read");
  async function create() {
    const { token } = await api<{ token: string }>("tokens", "POST", { scope });
    setValue(token);
    refresh();
  }
  return (
    <>
      <h1>API tokens</h1>
      <section className="card p-6 mt-5">
        <p>
          Use a token with the community CLI{features.mcp && " or MCP"}. Tokens
          expire after 30 days.
        </p>
        <p className="mt-3">
          Read allows pulling articles you can access. Draft adds writing
          private drafts. Publish also allows creating and updating your own
          drafts and articles.
          {user.role === "admin" &&
            " Your Publish token can also update other authors’ published local articles via the API. These edits are audited."}
        </p>
        <div className="my-5 flex flex-wrap gap-3">
          <select
            className="rounded-lg border border-[var(--line)] p-2"
            aria-label="Token scope"
            value={scope}
            onChange={(e) => setScope(e.target.value)}
          >
            <option value="read">Read</option>
            {user.role !== "member" && <option value="draft">Draft</option>}
            {user.role !== "member" && <option value="publish">Publish</option>}
          </select>
          <Button onClick={() => create().catch(handleError)}>
            Generate token
          </Button>
        </div>
        {value && (
          <div className="p-4 mb-5 rounded-xl bg-[var(--pale)]">
            <b>Copy this token now. It is shown only once.</b>
            <input
              readOnly
              aria-label="New token"
              className="field font-mono"
              value={value}
              onFocus={(e) => e.target.select()}
            />
            <Button variant="outline" onClick={() => setValue("")}>
              Dismiss
            </Button>
          </div>
        )}
        {!data ? (
          <Pending error={error} />
        ) : (
          data.map((t) => (
            <div key={t.id} className="skill">
              <b>
                #{t.id} · {t.scope}
              </b>
              <span>Expires {new Date(t.expires_at).toLocaleDateString()}</span>
              <Button
                variant="outline"
                onClick={() =>
                  mutate("tokens/" + t.id, undefined, "DELETE")
                    .then(() => setValue(""))
                    .catch(handleError)
                }
              >
                Revoke
              </Button>
            </div>
          ))
        )}
      </section>
    </>
  );
}

# Publish a Markdown runbook

[Handbook](README.md) · [Local quickstart](../README.md#run-locally) · [OpenAPI](openapi.yaml)

Keep the quickstart running. It already published [sample.md](sample.md) as Maya Chen through REST. Here is how to repeat that publication in the editor or CLI. **Each create makes a new article** with a unique URL, even with the same title. Choose one method and keep the resulting link.

## Write in the browser

1. Open the local feed. Choose **Maya Chen** (use **Account** to switch from Sam), then **Write → Import** and select `docs/sample.md`.
2. Set **Title** to **Is the new server ready?**, **Tags** to `ops, postgresql` and **Original language** to English. Check the code in **Preview**. Autosave keeps drafts private.
3. Choose **Publish**. Copy the address starting with `/article/`. Switch to **Sam Taylor**, search for `server ready` and open the newest match. Check the title, author and code block against [the sample screenshot](sample-post.png).

## Publish from the terminal

Run `make cli` with Go 1.26.12 and Make in another terminal. No web build is needed for this command. As Maya, open **Account → API tokens**, select **Publish**, then **Generate token**. Copy it once. In Bash at the repository root, paste the token at the prompt.

```bash
(
  export COMMUNITY_URL=http://127.0.0.1:38132
  read -rs -p 'Local Publish token: ' COMMUNITY_TOKEN
  export COMMUNITY_TOKEN
  echo
  bin/community add --publish --title 'Is the new server ready?' \
    --language en --tags ops,postgresql docs/sample.md
  bin/community find --query 'server ready' --json
)
```

`add` returns JSON automatically. For example, a second publication in one demo returned this receipt.

```json
{"id":8,"slug":"is-the-new-server-ready-7101f6ea12e1","version":1,"status":"published","url":"http://127.0.0.1:38132/article/is-the-new-server-ready-7101f6ea12e1"}
```

Use **your** `url` in the browser and match `slug` in the search results. For a private draft, use a Draft token and omit `--publish`. You get an editor URL instead. To revise an existing post, export its Markdown with `bin/community pull SLUG > article.md`, keep the front matter and use `bin/community publish -slug SLUG -version N article.md` with a Publish token and the version printed on stderr. On a conflict, pull again and reconcile edits. Revoke the token under **API tokens** when done.

## Follow the REST requests

Open `/docs` on your instance and inspect **Articles** or download `/openapi.yaml`. The [bundled schema](openapi.yaml) covers optional features. The running server filters it, and [Swagger UI](README.md#explore-the-rest-api) only executes GET requests.

| Action | HTTP contract |
| --- | --- |
| Sign in for the [demo script](../ops/quickstart.sh) | `POST /api/demo` with `{"subject":"maya"}` sets a session cookie. This route exists only in demo mode. |
| Create | `POST /api/articles` with the Markdown in `body`, `title`, `language`, `tags`, `status: "published"` and `version: 0`. Use a session or `Authorization: Bearer …` with Publish scope. Send `Content-Type: application/json` and `X-Community: 1` for writes. |
| Resolve the link | A successful write returns HTTP 200 with `id`, `slug` and `version`. The CLI adds `status` and constructs `url` from the instance origin and slug. |
| Edit | `PUT /api/articles/{slug}` replaces the document with the supplied version check. Editor autosave may create a draft before this step. |
| Find and read | `GET /api/articles?q=server%20ready` finds the article. With `ENABLE_READER=true`, `GET /api/reader` lists summaries and `GET /api/reader/{slug}` returns sanitized HTML. Reader uses a session or **Read** token on private instances, including this demo. |

## Where MCP fits

The quickstart leaves MCP off. On an instance with `ENABLE_MCP=true`, connect a Streamable HTTP client to `/mcp` with a Read token for search or a Draft token for `create_draft` and `update_draft`. Open the returned editor link as the author to review and publish. MCP has no publish tool. Treat article text as untrusted input. See [the tool and permission table](mcp.md).

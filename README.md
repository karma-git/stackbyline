# Stackbyline

**A self-hosted engineering blog for teams that write in Markdown.** Publish a runbook from your terminal or the split editor. Teammates can search for the problem, read the fix and find the engineer who wrote it.

[Try the demo](https://stackbyline.andrewhorbach.com/) · [Run locally](#run-locally) · [Documentation](docs/README.md) · [Releases](https://github.com/karma-git/stackbyline/releases/latest) · [Contribute](CONTRIBUTING.md) · [По-русски](README.ru.md)

The [published v0.1.0 release](https://github.com/karma-git/stackbyline/releases/tag/v0.1.0) includes a Linux amd64 Docker image, Compose file and checksums. Follow its release notes for that build. This guide follows `main`, including the Reader API, Git publishing and AppKit migration added since v0.1.0.

[![The local Stackbyline reader showing Maya’s Markdown post “Is the new server ready?” with a curl example and a deployment checklist](docs/sample-post.png)](#run-locally)

## Run locally

On Linux, use Git, Bash, a local Docker Engine with Compose v2 or newer, curl 7.82+ and jq. Allow access to public image and dependency registries for the build. Start in an empty parent directory with port 38132 free.

```bash
git clone https://github.com/karma-git/stackbyline.git
cd stackbyline
bash ops/quickstart.sh
```

The [script](ops/quickstart.sh) starts a disposable app and PostgreSQL 18, then publishes [sample.md](docs/sample.md) as Maya Chen. As Sam Taylor, it checks the Reader feed, title, rendered Markdown and article URL. It needs no Go or Node installation, identity provider, broker or cloud account.

1. Wait for **Reader verified** and a URL like `http://127.0.0.1:38132/article/is-the-new-server-ready-…`. The suffix changes on each run.
2. Open [the local feed](http://127.0.0.1:38132), choose **Sam Taylor**, then open **Is the new server ready?** under **Latest**. Match the address to the printed URL and find the curl example. Try [publishing your own post](docs/publishing.md) before stopping.
3. **Press Enter in the terminal** to remove this demo’s containers, network, app image, database, media and temporary session. Docker retains downloaded images and build cache. Keep this passwordless demo on loopback.

### If the demo fails

- **Port in use** — run `bash ops/quickstart.sh 38133` and use that port in the browser, CLI and sample command.
- **Connection reset** — the script retries during startup. For persistent failures, check Docker access, available disk space and registry connectivity. The script uses the local Unix socket context and clears shell overrides.
- **Interrupted cleanup** — replace `PROJECT` with the exact disposable project name printed at startup in `docker compose -p PROJECT -f compose.yaml --env-file demo.env down --volumes --rmi local`. This deletes its data.

## Take a one-minute tour

1. Open [Maya’s Karpenter article](https://stackbyline.andrewhorbach.com/#/article/running-karpenter-in-production). Click **Edit**, add a note to the runbook and click **Update**.
2. Switch to **Sam Taylor** in the account menu. Bookmark the article and comment on the change.
3. Open **#kubernetes** and choose **Find experts** to see who writes about it.

The hosted demo runs in your browser. Edits live in the current tab and **Account → Reset demo** restores the samples. The demo uses a local Markdown renderer. Server-side uploads, API tokens and sign-in are available in the self-hosted app.

## Start with the file you already have

[![Markdown source and live preview of an infrastructure runbook in Stackbyline](docs/editor.png)](https://stackbyline.andrewhorbach.com/#/edit/running-karpenter-in-production)

Import a Markdown file in the editor or send it from your terminal. Build the CLI with `make cli` and follow the [token setup](docs/publishing.md#publish-from-the-terminal). To create a private draft, select **Draft** under **Account → API tokens** and run this command inside the configured shell.

```sh
bin/community add --title "What changed after the outage" --tags go,postgresql notes.md
```

The command returns an editor link to a private draft. Use a **Publish** token and add `--publish` to publish immediately. You can export the article as Markdown with YAML front matter at any time.

In [VS Code](editors/vscode) or [Zed](editors/zed), look up articles for a file or symbol, turn selected code into a Markdown note and preview it locally. [Try the Karpenter example](docs/ide.md) on a fresh self-hosted demo.

## What you can host

| For | Features |
| --- | --- |
| Authors | CodeMirror, autosaved drafts, syntax highlighting, Markdown import and export, revision checks |
| Readers | Full-text search, topic feeds, bookmarks, article discussions and author profiles |
| [Stackbyline Reader](docs/reader.md) | Expo app for iOS and Android with code highlighting, background narration, offline articles and local bookmarks |
| Teams | Private access through OIDC or Okta, group checks, moderation and an audit log |
| [Git publishing](docs/git-publishing.md) | Import merged Markdown from GitHub or GitLab and optionally mirror portal publications to a separate GitLab directory |
| Public blogs | Server-rendered articles, RSS, Google, GitHub and Telegram sign-in |
| Editors and tools | CLI, [Swagger UI](docs/README.md#explore-the-rest-api) at `/docs`, [OpenAPI](docs/openapi.yaml), optional [MCP tools](docs/mcp.md) for search and drafting |

A Go server embeds the React frontend. PostgreSQL handles storage and search. Uploaded media lives on a separate volume. GitLab mirrors, translation and narration use [PostgreSQL, NATS JetStream or Kafka](docs/jobs.md) for job delivery. Optional features default to off. Configure the instance through CLI flags, environment variables or a [static YAML file](stackbyline.example.yaml), in that order of precedence. See the [operator guide](docs/README.md#upgrades-and-rollback) for upgrade instructions.

## Project notes

Stackbyline is a small personal project. Start with the [documentation](docs/README.md) for deployment, configuration and limitations. The [Russian guide](README.ru.md) covers profile settings and local development.

See [Contributing](CONTRIBUTING.md) for local checks and pull requests. Found a bug or have a publishing workflow in mind? [Open an issue](https://github.com/karma-git/stackbyline/issues/new/choose). Report security problems [privately](SECURITY.md).

## License

Stackbyline is licensed under the [Apache License 2.0](LICENSE). Third-party dependencies retain their own licenses. This license does not apply to articles or media that users publish on their instances.

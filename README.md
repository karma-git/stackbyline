# Stackbyline

**A self-hosted engineering blog for teams that write in Markdown.** Publish a runbook from your terminal, review it in a split editor, and find the engineer who wrote it by searching for a topic.

[Try the live demo](https://stackbyline.andrewhorbach.com/) · [Open the editor](https://stackbyline.andrewhorbach.com/#/edit/running-karpenter-in-production) · [Self-hosting guide](docs/README.md) · [По-русски](README.ru.md)

[![Stackbyline feed with articles about Karpenter and PostgreSQL, topic filters and contributors](docs/feed.png)](https://stackbyline.andrewhorbach.com/)

## Take a one-minute tour

1. Open [Maya’s Karpenter article](https://stackbyline.andrewhorbach.com/#/article/running-karpenter-in-production). Click **Edit**, add a note to the runbook and click **Update**.
2. Switch to **Sam Taylor** in the account menu. Bookmark the article and comment on the change.
3. Open **#kubernetes** and choose **Find experts** to see who writes about it.

The hosted demo runs in your browser. Edits live in the current tab and **Account → Reset demo** restores the samples. The demo uses a local Markdown renderer. Server-side uploads, API tokens and sign-in are available in the self-hosted app.

## Run locally

**Linux amd64** · [Download the Docker image and Compose file](https://github.com/karma-git/stackbyline/releases/latest) to try the full app without compiling it.

**From source** · With Docker and Compose v2 installed, run

```sh
git clone https://github.com/karma-git/stackbyline.git
cd stackbyline
docker compose --env-file demo.env up --build -d
```

Open [localhost:3000](http://localhost:3000) and choose an account. The demo includes six sample articles, an author, a reader and an administrator. Keep the passwordless demo on localhost. Stop it with `docker compose --env-file demo.env down`.

## Start with the file you already have

[![Markdown source and live preview of an infrastructure runbook in Stackbyline](docs/editor.png)](https://stackbyline.andrewhorbach.com/#/edit/running-karpenter-in-production)

Import a Markdown file in the editor or send it from your terminal. Build the CLI with `make cli`, create a **Draft** token under **Account → API tokens**, and [configure the CLI](docs/README.md#publish-from-the-terminal).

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

A Go server embeds the React frontend. PostgreSQL handles storage and search. Uploaded media lives on a separate volume. GitLab mirrors, translation and narration use [PostgreSQL, NATS JetStream or Kafka](docs/jobs.md) for job delivery. Optional features default to off. Configure the instance through CLI flags, environment variables or a [static YAML file](stackbyline.example.yaml), in that order of precedence. See the [operator guide](docs/README.md#configure-an-instance) for upgrade instructions.

## Project notes

Stackbyline is a small personal project. Start with the [documentation](docs/README.md) for deployment, configuration and limitations. The [Russian guide](README.ru.md) covers profile settings and local development.

Found a bug or have a publishing workflow in mind? [Open an issue](https://github.com/karma-git/stackbyline/issues/new/choose). Report security problems [privately](SECURITY.md).

## License

Stackbyline is licensed under the [Apache License 2.0](LICENSE). Third-party dependencies retain their own licenses. This license does not apply to articles or media that users publish on their instances.

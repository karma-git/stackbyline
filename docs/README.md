# Stackbyline handbook

[Try the demo](https://stackbyline.andrewhorbach.com/) · [Project home](../README.md) · [Русская версия](../README.ru.md)

## Start here

- [Run locally and publish your first post](../README.md#run-locally)
- [Write in the browser, CLI or REST API](publishing.md)
- [Self-host with Compose](README.md#self-host-with-compose)
- [Configure an instance](README.md#configure-an-instance)
- [Choose web and worker modes](README.md#web-and-worker-modes)
- [Plan upgrades and rollback](README.md#upgrades-and-rollback)
- [Connect GitHub or GitLab](README.md#publish-from-github-or-gitlab)
- [Browse integrations and reference guides](README.md#reference)
- [Contribute and run tests](../CONTRIBUTING.md)
- [Check CI coverage and prepare a local release](maintenance.md)
- [Report a vulnerability privately](../SECURITY.md)

## Choose a deployment

| Goal | Configuration |
| --- | --- |
| Explore the interface | [Browser demo](https://stackbyline.andrewhorbach.com/). Changes stay in your tab. |
| Try real drafts, uploads and tokens | [Local Compose demo](../README.md#run-locally). No external services needed. |
| Start a team blog | Set `DEMO=false` and `PUBLIC_READ=false`. Enable your organization's OIDC provider or Okta. |
| Publish articles for guests | Use a separate database with `PUBLIC_READ=true`. Set `DEFAULT_ROLE=member` if new users should need approval to publish. |

## Self-host with Compose

1. Clone the repository. Copy `.env.example` to `.env` and restrict file access with `chmod 600 .env`. Set `BASE_URL` to your HTTPS origin with no path. Set a random URL-safe `POSTGRES_PASSWORD`, for example with `openssl rand -hex 32`.
2. Configure a sign-in provider. For a private installation, restrict access to your organization at the identity provider. A public instance with no enabled providers can serve existing articles but cannot accept new sign-ins.
3. Run `docker compose up --build -d`. Check `docker compose ps` and `curl -fsS http://127.0.0.1:3000/readyz`. The app migrates the database at startup.
4. Terminate HTTPS at your reverse proxy. Forward the original origin to the app on loopback. Keep callback query parameters, cookies and authorization headers out of logs. Test allowed and denied sign-ins before inviting people.
5. Back up PostgreSQL and the media volume together. Rehearse restoring into a separate project. The database remembers the audience and configured issuers. Start a new instance when changing audiences.

### Configure an instance

The server reads each setting at startup. Explicit CLI flags override environment variables, which override the selected static YAML file. Unset keys fall back to application defaults. An explicitly empty environment value still overrides YAML and may fail validation. Remove unused keys from the environment, including Compose’s `.env`, to let the file supply them. For example, `--enable-comments=false` overrides `ENABLE_COMMENTS=true` or `enable_comments: true`. Select a file with `--config PATH` or `STACKBYLINE_CONFIG`. Run `bin/server --help` for the full list and `bin/server --config stackbyline.yaml --check-config` to validate settings without connecting.

The server loads no YAML implicitly. `--config` overrides `STACKBYLINE_CONFIG`. Use a single mapping with lowercase keys and literal `true` or `false`. Unknown and duplicate keys fail even when overridden. Keep secrets out of flags. In Compose, mount the file read-only and use its container path.

Start with the [private OIDC and MCP example](../stackbyline.example.yaml). Supply `DATABASE_URL` and `OIDC_CLIENT_SECRET` separately. This profile needs no NATS or external browser assets. The [operator guide](operations.md#конфигурация-инстанса) lists outgoing requests, Compose and Helm settings.

Set `ENABLE_MANUAL_TRANSLATION=true` for [reviewed Russian and English translations](authoring.md#загрузка-перевода) without a model. `ENABLE_TRANSLATION=true` includes manual uploads and starts generation for **both** Russian and English originals. Before migration 018, stop old servers and workers, back up PostgreSQL and review the [provider and upgrade instructions](jobs.md#смена-драйвера-и-мониторинг).

### Web and worker modes

The same binary runs in three modes, selected with `RELAY_PROCESS` or `--relay-process`. The default `all` serves HTTP and runs enabled jobs together. Use `web` to serve requests and enqueue work, paired with `worker` to process it without an HTTP listener. Match the version, database, media, feature flags, queue and provider settings across processes. A dedicated worker requires at least one mirror, automatic translation or speech provider. Without these features the web app needs no broker.

GitLab mirrors, automatic translation and narration share one [job queue](jobs.md). Set `QUEUE_DRIVER=postgres` to use the application database directly, `nats` for JetStream or `kafka` for a dedicated Kafka topic and consumer group over TLS. Without an explicit driver, a configured `NATS_URL` keeps JetStream enabled for jobs. Compose supplies this URL even without the `jobs` profile.

### Storage and branding

Keep media on the local volume by default. Private Cloudflare R2 storage is optional and requires the four `R2_*` settings listed in [Compose](../compose.yaml). Back up the bucket separately. Review [attachment access and CDN settings](operations.md#вложения-и-cdn) before enabling an external asset origin.

To customize both light and dark modes, copy [theme.example.yaml](../theme.example.yaml) and point `--brand-theme`, `BRAND_THEME` or `brand_theme` at the file. The server checks the text, link and button contrast pairs at startup and with `--check-config`. The [branding guide](operations.md#оформление-инстанса) covers local WOFF2 fonts, SVG logos and favicons, and Helm's `themeConfigMap`.

### Upgrades and rollback

1. Record the running commit or image digest, settings, secrets and enabled integrations. Rehearse on an isolated copy. Block new writes and pause job processing. While the app is running, run [`ops/backup.sh backups/pre-upgrade`](../ops/backup.sh) once for the current Compose project. Verify `(cd backups/pre-upgrade && sha256sum -c SHA256SUMS)`. This saves PostgreSQL and local media. Preserve any external objects separately.
2. Stop all old web and worker processes before migrating. Start one updated web process first. Startup applies migrations, including language detection in 018. Wait for `/readyz` (HTTP 200), check sign-in, read an article and its media, then start matching workers and reopen traffic. Review [Git backfill](git-publishing.md#обновление-ранней-версии-пилота) for early installations.
3. To roll back, stop writes and workers again. Preserve the failed deployment for diagnosis. Restore the **previous version and matching snapshot** into an unused Compose project on another port. Later writes will need reconciliation. From the previous checkout with its original configuration, set `COMPOSE_PROJECT_NAME` and `PORT`, run `docker compose build app`, then [`ops/restore.sh /absolute/path/to/backup`](../ops/restore.sh). Isolate queues and disable outbound jobs during rehearsal. Restore clears sessions and tokens. Verify articles, media and permissions before switching the proxy. See the [recovery procedure](operations.md#восстановление-в-новый-проект).

Explicitly enable the features you use before restarting the server and workers. Social filters and voting (`ENABLE_SOCIAL`), discussions (`ENABLE_COMMENTS`), endorsements (`ENABLE_ENDORSEMENTS`), Gravatar (`ENABLE_GRAVATAR`), mobile access (`ENABLE_READER`) and Git publishing (`ENABLE_GIT`) now default to off. Switching them off preserves stored data.

### Sign-in settings

Public sites with `DEFAULT_ROLE=member` use `/sign-in` for existing accounts and `/sign-up` for registration. Unknown accounts must confirm registration by choosing a provider again on the sign-up page. Returning users keep their profile and role on either path. Choose **Account → Sign out** to end the current session.

Use a full redirect URL consisting of your `BASE_URL` and the callback path. Each flag defaults to `false`. Store the secrets on the server.

| Flag | Client settings | Callback |
| --- | --- | --- |
| `ENABLE_OIDC` | `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | `/auth/callback` |
| `ENABLE_OKTA` | `OKTA_ISSUER`, `OKTA_CLIENT_ID`, `OKTA_CLIENT_SECRET` | `/auth/okta/callback` |
| `ENABLE_GOOGLE` | `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | `/auth/google/callback` |
| `ENABLE_GITHUB` | `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | `/auth/github/callback` |
| `ENABLE_TELEGRAM` | `TELEGRAM_CLIENT_ID`, `TELEGRAM_CLIENT_SECRET` | `/auth/telegram/callback` |

Google, GitHub and Telegram direct login require public mode without group restrictions. Use `OIDC_GROUP` or `OKTA_GROUP` to check the groups claim in the corresponding ID token. Provision the first administrator through the exact `ADMIN_SUBJECT` or `OKTA_ADMIN_SUBJECT` where applicable. Disabling a provider does not revoke existing sessions or tokens.

**Upgrading from Relay** — Set the flags before restarting. Keep `ENABLE_OIDC=true` to retain a broker. Read the [Dex migration instructions](operations.md#переход-с-dex) before switching to direct sign-in.

## Publish from GitHub or GitLab

Set `ENABLE_GIT=true` and [connect a repository](git-publishing.md) to publish Markdown after a PR or MR merges. Existing editor and CLI articles stay in SQL. Git originals are pinned to a commit. Stackbyline saves the sanitized HTML in PostgreSQL at publication, so reading an article works even when the provider is offline.

For [self-managed GitLab](git-publishing.md#gitlab-self-managed), set the connection's HTTPS `base_url`. A shared repository can use `"author": "merge_request"` with an explicit `identity_issuer` when the sign-in provider's subject matches the GitLab user ID. Numeric author assignments continue to work.

Run `community check --git articles/` from the root of your content repository. The command checks article URLs, links and the sanitized preview offline. After merging, open **Account → Git imports** for each file's outcome. See [opt-in v1 validation and CI](git-publishing.md#строгая-проверка-v1).

For [GitLab mirrors](git-publishing.md#зеркало-в-gitlab), add a separate `mode: mirror` connection with a dedicated directory and a project token with `read_api` and `write_repository`. Authors select a verified commit address under **Your Git profile** on `/git-imports?view=mirrors`. Publishing local Markdown queues a direct push. Publishing again replaces edits to managed files. Archiving or unpublishing removes the current file while preserving Git history. Administrators can preview a batch before syncing older articles.

## Explore the REST API

Open **API docs** in the footer or account menu, or go to `/docs`. Download the specification at `/openapi.yaml`. The app serves Swagger UI locally. Public sites and the local demo allow anonymous access to the reference. Private installations require a session.

Use **Try it out** on `GET /api/me` to check your session. Only GET operations can run in the browser. The API still checks permissions on every request. Use a scoped bearer token for supported article operations or sign in normally for cookie authentication. The `features` object lists instance capabilities. Swagger and `/openapi.yaml` only show enabled routes.

## Publish from the terminal

Follow [the publishing walkthrough](publishing.md#publish-from-the-terminal) for a scoped token, JSON receipt, reader verification and versioned updates.

## Development

[Contributing](../CONTRIBUTING.md) covers the repository layout, dependencies, fast checks and the full local integration suite. See [maintainer notes](maintenance.md) for Test restrictions, Wiki preparation and local release verification.

### AppKit and application adapters

AppKit Go v0.1.0 manages the HTTP listener, timeouts and shutdown in [cmd/server](../cmd/server/main.go). Its configuration layers resolve explicit flags and environment keys over file values in [settings.go](../internal/app/settings.go). Stackbyline still validates the selected YAML file and applies its own defaults. It keeps its R2 adapter because AppKit's S3 constructor loads the host AWS configuration even with explicit R2 credentials. For example, `AWS_MAX_ATTEMPTS=1` changes the retry policy and an invalid value prevents client construction during `--check-config`. Existing R2 installations depend only on the Stackbyline settings.

Run `go test -race -run TestR2 ./internal/app` to compare both clients against a loopback S3 fixture. The tests cover private, signed requests, optional checksum headers, redirects, timeouts, bounded reads and local byte ranges. They require no Cloudflare credentials. They do not verify live R2 signatures, permissions or service behavior.

[MCP](../internal/app/mcp.go) uses the Go SDK with Stackbyline’s per-user tools, scoped tokens and draft-only writes. [Queue adapters](../internal/delivery) preserve the existing JetStream and Kafka wire formats and acknowledgements. PostgreSQL owns job state, leases, retries and the transactional outbox across drivers. See [ADR-0009](adr/0009-job-queues.md) for delivery guarantees.

## Reference

The detailed operator notes are in Russian.

- [Server configuration, access, backup and Helm](operations.md)
- [Article format and CLI commands](authoring.md)
- [VS Code and Zed setup and code search](ide.md)
- [Stackbyline Reader for iOS and Android, static feeds and offline audio](reader.md)
- [OpenAPI](openapi.yaml) and [MCP permissions](mcp.md)
- [Translation, narration and background jobs](jobs.md)
- [Testing and limitations](verification.md)

## Architecture decisions

### Platform and accounts

- [0001 — Engineering Community Platform](adr/0001-engineering-community-platform.md)
- [0002 — Short notes without a separate social feed](adr/0002-short-notes-and-social-feed.md)
- [0003 — Passwordless sign-in and account security (proposed)](adr/0003-passwordless-sign-in.md)

[HTML](email/sign-in.html) and [plain text](email/sign-in.txt) previews for ADR-0003 use a fictional sign-in code. They are design samples only. Email delivery is not enabled.

### Publishing and editor integrations

- [0005 — GitHub and GitLab publishing after merge (proposed)](adr/0005-git-publishing.md)
- [0006 — Code-aware article search and notes in VS Code and Zed (proposed)](adr/0006-ide-integrations.md)
- [0007 — Validating Git articles in editors, the CLI, CI and Stackbyline (opt-in v1)](adr/0007-git-article-validation.md)
- [0008 — Mirroring Stackbyline publications to GitLab (opt-in pilot)](adr/0008-git-mirroring.md)
- [0010 — Bidirectional article translations and manual drafts (pilot)](adr/0010-article-translations.md)

### Background jobs

- [0009 — Delivering background jobs through PostgreSQL, NATS JetStream or Kafka](adr/0009-job-queues.md)

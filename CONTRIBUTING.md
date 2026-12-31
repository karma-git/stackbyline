# Contributing to Stackbyline

Try the [browser demo](https://stackbyline.andrewhorbach.com/) or [publish a sample locally](README.md#run-locally). For a first change, pick one confusing instruction, missing test case or small UI fix. Check [open issues](https://github.com/karma-git/stackbyline/issues) and [pull requests](https://github.com/karma-git/stackbyline/pulls) for overlap. Discuss larger behavior changes before implementing them.

**Report vulnerabilities [privately](SECURITY.md).** For a public bug, include the commit or image, OS, browser or CLI version, deployment mode and relevant feature flags. Give a minimal synthetic Markdown file, steps from a clean instance, expected and actual output, and how often it happens. Remove tokens, cookies, user data and internal URLs.

## Set up

Work from a fork and a new branch off current `main`. Run commands at the repository root. Use Linux, Bash, Git with `git http-backend`, Make, a C compiler for Go’s race detector and the [pinned tools](.tool-versions). The web and mobile lockfiles pin JS dependencies including Playwright. Use Node 24.18.0 and npm 11.16.0. The hook setup below uses pipx. Use a clean shell without deployment settings, service credentials or test URLs.

```bash
go install github.com/go-task/task/v3/cmd/task@v3.54.0
export PATH="$(go env GOPATH)/bin:$PATH"
pipx install pre-commit==4.7.0
task --list
task lint
task test
task build
pre-commit run --all-files
```

With Go 1.26.12, Node and the tools already installed, start at `task --list`. To enable the two local hooks in a personal clone, run `pre-commit install`. The hooks are local to this checkout and versioned with the source. They run `task lint` and `task test:fast` using system tools. No database or browser runs at commit time. A cold Go cache needs network access.

## Select checks

| Change | Run | What it covers |
| --- | --- | --- |
| Any | `task lint` and `task test:fast` | gofmt, go vet, shell syntax, Markdown, article validation and CLI unit tests |
| Docs | `npm --prefix web ci` then `task docs` | Local links, images, section targets and [Wiki navigation](docs/maintenance.md#wiki-preview) |
| Go, web or editor | `task test` | Clean web install, TypeScript, Vite, embedded OpenAPI, then `make test` with Go race tests, article diagnostics, vet and VS Code tests |
| Binaries | `task build` or `make build` | Web build first, then both Go commands in `bin/`. Use `make cli` alone for the standalone CLI. |
| Mobile | `task reader` | Locked install, type checks, Node tests and Expo web export |
| Deployment | `make check` | Build and test plus Compose validation and Helm lint. Use Helm 4.3.2 and Docker Compose. |
| Server, storage, jobs or browser flows | `task integration` | Full [Test workflow coverage](docs/maintenance.md#test-coverage) with local services and two browser sizes |

`task test` skips service tests when test URLs are absent. It honors exported `TEST_DATABASE_URL`, `TEST_NATS_URL` and Kafka settings. Use **disposable instances only**. Build web assets before running focused Go tests that use the server. For example, after `task build`, run `go test -race -count=1 -run TestStartup ./internal/app` for configuration changes.

For the full suite, install Docker Engine with a local Unix socket context, curl, OpenSSL, and Chromium’s Linux dependencies. On supported Linux distributions you can install the latter once with `npm --prefix web ci` and `(cd web && npx --no-install playwright install-deps chromium)` (requires system package privileges). Leave loopback ports 4188, 35490 and 35493–35497 free. Run `task integration` without other copies in parallel. The task installs Chromium, creates disposable containers, uses synthetic credentials and fixtures, and removes its services on exit. Docker caches images and Playwright caches the browser. No private runner, hosted database or maintainer token is required.

## Where to work

- `cmd/server` and `cmd/community` are Go entry points. `internal/app` owns HTTP routes and application rules. See [AppKit and adapters](docs/README.md#appkit-and-application-adapters) before changing startup, MCP, object storage or delivery.
- `internal/store` owns SQL and migrations. Use a new migration for schema changes. Keep generated queries in sync with [sqlc.yaml](sqlc.yaml).
- `web/src` holds the React UI, `web/e2e` the Playwright specs and `web/fixtures` the browser fixtures. Edit [OpenAPI](docs/openapi.yaml) at its source. Vite copies it with Swagger assets and notices into the embedded bundle. Keep generated bundles out of commits.
- `mobile` contains the separate Expo Reader. Editor integrations live under `editors`. Keep localized product copy and examples intact. Write developer guidance in English.

## Submit a pull request

Use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) for commits and the PR title, for example `fix(reader): preserve the selected language on reload` or `docs: explain local publishing`. Explain the problem, link the issue, show the smallest reproduction and list exact checks with results and skips. Use sample-only screenshots. Call out migrations, compatibility and rollback needs. Wait for independent review. The restricted Test workflow does not start on pull requests. Report missing CI separately from local results.

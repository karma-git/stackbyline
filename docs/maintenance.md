# Maintainer checks

[Handbook](README.md) · [Contributor setup](../CONTRIBUTING.md) · [Security](../SECURITY.md)

## Test coverage

[**Test**](../.github/workflows/ci.yml) is a manual GitHub-hosted job with read-only contents and checkout credentials disabled. It checks the canonical repository and ID, owner actor and triggering actor. Both the job condition and the exact-ref step restrict runs to `main` and the temporary `feat/appkit-go-30` exception. No ordinary PR gets a run. A skipped job or success on a different commit provides no CI evidence for a PR head.

| Existing job steps | Local equivalent |
| --- | --- |
| Build CLI, check Markdown with JSON, VS Code Node tests | `make cli`, then `make test` through `task test` or `task integration` |
| Install web dependencies, type-check, build, embed and compile | `task build` |
| Build static showcase, install Chromium, verify demo flows at 1440 and 390 px | `task integration` |
| Expo check, unit tests, web export and offline Reader fixture | `task reader`, then `node web/fixtures/reader.mjs` inside integration |
| Vet and Go race tests with PostgreSQL 18, NATS JetStream and Kafka TLS/SCRAM | `task lint` and [local fixtures](../ops/test-integration.sh) wrapping `make test` with [test-kafka.sh](../ops/test-kafka.sh), including `go test -race -p=1 ./...` |
| Desktop and mobile Playwright | Integration runs the full demo with synthetic translation and MCP, then manual translation, minimal docs/MCP and local branding profiles. Profile-specific skips are expected. |

Run `task integration` from a clean checkout after [setup](../CONTRIBUTING.md#select-checks). Local fixtures bind to loopback and use dynamic PostgreSQL and NATS ports. The public sign-in and optional speech pilot require separate setups and are outside the current Test job. See [additional scenarios](verification.md).

### Reuse assessment

At [Quiet Llama b3fa9b925b7199426fbc7e2bbd34f831c22892f9](https://github.com/karma-git/quiet-llama/tree/b3fa9b925b7199426fbc7e2bbd34f831c22892f9/.github/workflows), a read-only YAML check of all 11 workflow files found zero `workflow_call` triggers. The Helm jobs target that repository’s charts and tests. The Wiki job invokes its Python and shell scripts and has a separate write-enabled publish job. Neither accepts this project’s paths or Task commands. No remote workflow was executed. Re-evaluate a pinned revision when a read-only reusable job supports the service containers, Kafka fixture, Go race detector, Node/Expo and browser profiles.

### Decisions requiring separate approval

The repository audit for [#32](https://github.com/karma-git/stackbyline/issues/32) found the following settings. Recheck before acting.

- Main reported unprotected with no repository rulesets. Merge commits, rebases and squash were enabled, and automatic branch deletion was off. Decide on protected main, required independent review and required checks, squash-only merges and automatic branch deletion. Require checks only after they can run on PR heads.
- Preserve approval for **all outside contributors**, read-only default tokens and disabled Actions PR approvals. Keep fork code on disposable GitHub-hosted runners with no secrets, privileged triggers, private runners or publication rights.
- Approve a reviewed workflow change to remove the migration exception from both ref checks and run the [pinned](../.tool-versions) Task commands on the exact candidate SHA. Keep actor and ref controls on trusted dispatches, pin actions by SHA, and separate any write-enabled release jobs. Until then, local Task commands mirror Test steps and CI still uses its existing commands.
- Decide separately on Wiki enablement, site updates, release automation, signing, permissions and publication destinations. The Wiki was disabled. The existing [demo](https://stackbyline.andrewhorbach.com/) is served from `gh-pages`, separate from these Markdown files. No publication is part of local verification.

## Wiki preview

Edit the [handbook’s Start here list](README.md#start-here) and its linked sources. Run `npm --prefix web ci` then `task docs` from the repository root. The [offline check](../web/fixtures/handbook.mjs) resolves relative Markdown links, fragments and images, and renders navigation into `bin/wiki/Home.md` and `bin/wiki/_Sidebar.md`. Open both in a Markdown preview. They link back to canonical files on `main` so topics have one editable copy. Preview new links against the checkout until the sources merge.

Only after approval and merge, verify the published Home and sidebar as a signed-out visitor. Follow the first-run link, check images and anchors, and open the demo feed, article and editor on desktop and mobile. Record the URLs, revision and any redirects. Local rendering cannot establish that the public Wiki or updated site works.

## Rehearse a release locally

Use a clean checkout on Linux amd64 with the [contributor tools](../CONTRIBUTING.md), local Docker, jq, gzip and sha256sum. Run `task integration` first. The [published release](https://github.com/karma-git/stackbyline/releases/latest) has its own versioned instructions. This exercise builds a local candidate with a disposable tag. Do not tag Git, upload files or push an image.

```bash
(
  set -euo pipefail
  out=$(mktemp -d)
  image="stackbyline:local-$(git rev-parse --short HEAD)-$$"
  echo "Local files in $out"
  docker build --platform linux/amd64 -t "$image" .
  docker save "$image" | gzip > "$out/stackbyline-linux-amd64.tar.gz"
  env -i HOME="$HOME" PATH="$PATH" docker compose -f compose.yaml --env-file demo.env \
    config --no-normalize --no-path-resolution --format json |
    jq --arg image "$image" 'del(.name, .services.app.build) |
      .services.app.image=$image | .services.app.environment |= with_entries(select(.value != null))' \
    > "$out/compose.demo.yaml"
  cd "$out"
  sha256sum compose.demo.yaml stackbyline-linux-amd64.tar.gz > SHA256SUMS
  sha256sum -c SHA256SUMS
  docker compose -p local-check -f compose.demo.yaml config -q
  docker load -i stackbyline-linux-amd64.tar.gz
  docker run --rm --network none "$image" --demo --base-url=http://localhost:3000 --check-config
  docker image rm "$image"
)
```

Expect two `OK` lines and `configuration valid`. Inspect the Compose file for loopback binding, demo-only settings, no build context or host paths, and no credentials beyond the bundled dummy password. Keep the Apache license and embedded dependency notices. Delete the temporary directory after inspection. Checksums check file integrity, and the isolated startup check validates configuration without connecting to a database.

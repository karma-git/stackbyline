# Articles for the public Stackbyline demo

The showcase has three paired routes.

| Topic | English | Русский | Source |
| --- | --- | --- | --- |
| Project story | [Story](https://stackbyline.andrewhorbach.com/#/about) | [История](https://stackbyline.andrewhorbach.com/#/about/ru) | `story.ts` |
| Architecture | [Architecture](https://stackbyline.andrewhorbach.com/#/about/architecture) | [Архитектура](https://stackbyline.andrewhorbach.com/#/about/architecture/ru) | `architecture.*.md` |
| Walkthrough | [How to use](https://stackbyline.andrewhorbach.com/#/about/usage) | [Как пользоваться](https://stackbyline.andrewhorbach.com/#/about/usage/ru) | `usage.*.md` and downloadable `note.*.md` |

The read-only pages appear in the feed, search and maintainer profile. They ship with the showcase bundle. The six editable samples still come from `internal/app/examples`. No records are added to a self-hosted database.

The same build produces `feed.json` for [Stackbyline Reader](../../../docs/reader.md). The feed includes Markdown for all twelve articles. When the Pages checkout is available, a recording appears only if its revision matches the current text. Keep `web/recordings.json` in sync with the MP3 paths, durations and revisions in the Pages playlist.

## Build and test

For the public site, use a separate checkout of the current `gh-pages` branch. Its `stackbyline-demo/listen` directory contains the existing player and recordings. From the repository root with Node.js 24 and Playwright Chromium installed, run the following.

```sh
npm --prefix web ci
STACKBYLINE_PAGES_DIR=/absolute/path/to/gh-pages npm --prefix web run showcase
(cd web && node fixtures/showcase.mjs)
```

Omit `STACKBYLINE_PAGES_DIR` for an offline preview without recordings. The player matches recordings to each original title and body, so edits to a narrated article can hide its audio until a matching recording is available.

Copy the contents of `web/showcase-dist/` over the Pages checkout. Retain the previous hashed assets for cached sessions. Check the diff for unexpected changes to `CNAME` or `stackbyline-demo/listen/` before publishing. Open the two guides in each language, try the sample import and play both the Karpenter article and the original story.

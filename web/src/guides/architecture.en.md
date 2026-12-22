---
title: "How Stackbyline serves articles during a GitHub outage"
description: "You published a post from Git. During a GitHub outage you can still find it and read it. Why does the Markdown download fail?"
tags: [stackbyline, architecture, git, postgresql]
---
## One article, two addresses

[Running Karpenter in production](#/article/running-karpenter-in-production) includes the setting `consolidateAfter: 10m`. Suppose your team keeps the explanation in `articles/karpenter.md` and reviews changes in pull requests. A reader opens `/article/karpenter`. An author needs the repository, the path and the exact revision of the file that produced that page.

## Service architecture

A Go server serves the embedded React interface and handles API requests. PostgreSQL stores the articles and runs full-text searches. Uploaded attachments live in separate storage.

Write an article in the web editor or submit it through the API and the database holds the Markdown. Publish from Git and the repository keeps the original and its history. Here’s how the server connects the two addresses.

## What happens at merge time

1. **Review.** An author changes a file in a configured directory. When a GitHub pull request or GitLab merge request lands, the provider sends a webhook. A direct push doesn’t trigger publication.
2. **Verification.** The server authenticates the event, confirms the merge through the provider API and reads the Markdown at the full commit SHA. If the branch has moved on, the article still gets the revision that passed review.
3. **Publication.** The server parses the YAML, renders Markdown, sanitizes the HTML and writes it to `articles.body_html` in the same PostgreSQL transaction as the metadata, commit reference and search data. If an update fails, readers keep the previous published version.

The next change at the same path keeps the article URL, comments and reactions. Edits to a Git original go through another pull or merge request so the web editor can’t overwrite a reviewed change.

## How many Git requests does a page view trigger?

**Zero.** The article page, feed, search and RSS read published data from PostgreSQL. Even if a thousand readers open the article just after a server restart, those reads add zero requests to GitHub or GitLab. Response time still depends on the database, application and network.

Downloading Markdown requires access to the file at the saved SHA. The MCP tool `get_article`, translation and narration of the original also need that source. This matters when you plan backups. Keep the repository alongside your database and attachments.

## Where translation and audio fit

You can [enable each feature independently](https://github.com/karma-git/stackbyline/blob/main/docs/jobs.md). PostgreSQL stores job state. Workers can read pending jobs directly or receive their IDs through NATS JetStream or Kafka. Authors can upload a Russian or English translation without a model, or request generation in either direction. They review the translation before publishing and can request narration for each language. When a reader presses play, the audio file is already there. A failed generation job leaves the original article available.

## How an editor finds the article

The article and the configuration file live at different paths. The author connects them in the Markdown front matter.

```yaml
related:
  - repository: company/infrastructure
    path: kubernetes/karpenter/nodepool.yaml
    symbol: consolidateAfter
```

Select `consolidateAfter` in VS Code or Zed. The lookup command uses the CLI to send a repository name, relative path and selected identifier to the server. File contents stay in the editor. PostgreSQL matches all three fields in a single `related` entry. A file lookup needs just the first two fields. PostgreSQL stores references in JSONB and has a GIN index for these lookups.

That’s how an engineer can find the post even if its title never mentions `consolidateAfter`. If a file moves, update the path in the article. Authors maintain the links, so the server can do the lookup without scanning a codebase.

[Try the example in the demo and your IDE](#/about/usage) · [Git publishing decision](https://github.com/karma-git/stackbyline/blob/main/docs/adr/0005-git-publishing.md) · [IDE integration decision](https://github.com/karma-git/stackbyline/blob/main/docs/adr/0006-ide-integrations.md)

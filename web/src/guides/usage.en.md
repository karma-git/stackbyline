---
title: "How to use Stackbyline in the browser, VS Code and Zed"
description: "Why keep an empty node around for ten minutes? Start with one line of Karpenter configuration, publish a note and look up an article from your editor by selecting the key."
tags: [stackbyline, markdown, vscode, zed]
---
## Publish a note in the demo

Open [Running Karpenter in production](#/article/running-karpenter-in-production). Under the article, **Related code** connects the post to the `consolidateAfter` key in `nodepool.yaml`. Choose **Markdown** to see how the author recorded that link at the top of the file. The player below the tags lets you listen to the original.

1. Download the short example above. If you’re signed in as a reader, switch to **Account → Maya Chen**.
2. Open the [editor](#/write), choose **Import** and select the downloaded file. Check the title, tags and **Related code**. Add a sentence explaining how you would spot a node that was removed too soon.
3. Choose **Publish**. Search the feed for your title. Switch to **Sam Taylor** under **Account**, open the post and ask a question in **Discussion**.

Changes here stay in this tab. Save a copy with **Markdown** before using **Account → Reset demo**. Resetting clears your edits and comments.

## Turn a line of code into a note

Start with the [Stackbyline source](https://github.com/karma-git/stackbyline), Go 1.26.12 or later and Make. Run the following in Bash or Zsh at the repository root. Choose unused filenames for the note and preview.

```sh
make cli
export PATH="$PWD/bin:$PATH"
export COMMUNITY_REPOSITORY=company/infrastructure
printf '%s\n' 'consolidateAfter: 10m' |
  community note --language yaml \
    --path kubernetes/karpenter/nodepool.yaml > note.md
community check note.md
community preview note.md > preview.html
```

Open `preview.html` in a browser. Your `note.md` already includes the YAML snippet and a code reference. Replace the template questions with your observations and check for secrets. These commands run locally without a token.

## Find the article on your own server

This public demo has no API. For IDE search, run `make demo` with Docker Compose, open `http://localhost:3000` and sign in as Maya Chen. A fresh database includes the Karpenter article with its code reference. Under **Account → API tokens**, create a **Read** token for search or a **Draft** token if you also want to create drafts.

Enter the token at the prompt in the same terminal. Keep it out of project files.

```sh
export COMMUNITY_URL=http://localhost:3000
printf 'Stackbyline token '
read -rs COMMUNITY_TOKEN
printf '\n'
export COMMUNITY_TOKEN
community find --path kubernetes/karpenter/nodepool.yaml \
  --symbol consolidateAfter
```

You should see **Running Karpenter in production**. If the list is empty, try again without `--symbol` and compare the repository name and path with the `related` entry. On an existing database, you can import and publish the [original example](https://github.com/karma-git/stackbyline/blob/main/internal/app/examples/1.md).

## Repeat the lookup in your IDE

Open `editors/example` as the project root. Make sure the editor can see `community` on `PATH` and `COMMUNITY_REPOSITORY=company/infrastructure`. In `kubernetes/karpenter/nodepool.yaml`, select just `consolidateAfter`.

- **VS Code.** With Node.js 24, run `make vsix` at the Stackbyline repository root. Install `bin/stackbyline.vsix` using **Extensions: Install from VSIX…**. Save the address and token with **Stackbyline: Set Server and Token…**. Right-click the selection and choose **Stackbyline → Find Articles for Selected Symbol**.
- **Zed.** Use **zed: install dev extension** and select `editors/zed` for the `sb-note` and `sb-related` snippets. For commands, open **zed: open tasks** and append the seven entries from [tasks.json](https://github.com/karma-git/stackbyline/blob/main/editors/zed/tasks.json) to your global tasks. Launch Zed with the terminal environment above. Put `zed` on `PATH` to open local notes. In **task: spawn**, choose **Stackbyline: Find Articles for Selected Symbol**.

Select the whole line and run **Create Local Note from Selection** to start a post. With a Draft token, **Create Private Draft…** creates a new private draft each time you confirm. For Git review, save the Markdown in a connected directory and open a pull or merge request.

When you finish, revoke the token under **Account → API tokens**. Run `unset COMMUNITY_TOKEN` and stop the local demo with `docker compose --env-file demo.env down`.

[IDE setup](https://github.com/karma-git/stackbyline/blob/main/docs/ide.md) · [Connect a Git repository](https://github.com/karma-git/stackbyline/blob/main/docs/git-publishing.md) · [How publishing works](#/about/architecture)

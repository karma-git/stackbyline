# Stackbyline for Zed

This directory contains a Markdown snippet extension and seven companion tasks. You can use either independently.

1. In Zed, run **zed: install dev extension** and pick the directory containing `extension.toml`. In Markdown type `sb-note` to start a decision record, or `sb-related` inside the frontmatter to link code. Use the completion menu and Tab to fill the fields.
2. Run **zed: open tasks** and merge the entries from `tasks.json` into the existing user-level array. Use global tasks so Zed can access notes outside your worktree. Installing the snippet extension alone does not register tasks.
3. Put `community` and `zed` on the task shell’s `PATH`. Build the first with `make cli` in the Stackbyline repository. Set `COMMUNITY_REPOSITORY` in the environment to the agreed name, e.g. `company/infrastructure`. Open the repository root as the worktree.
4. For remote actions, start Zed with `COMMUNITY_URL` and `COMMUNITY_TOKEN` from a trusted environment. Use a personal Read token for search or Draft for both search and drafts. These credentials may be available to other child processes. Never put a token in committed tasks or settings. The public static demo has no API.

Run **task: spawn**, then search for **Stackbyline**. Start tasks from the active editor.

- **Find Articles for This File** sends the repository and relative path, **Find Articles for Selected Symbol** adds a single exact identifier. **Search Articles by Text** prompts for the query. Open one of the returned article links from the terminal.
- **Create Local Note from Selection** creates a private temporary Markdown file and asks the Zed CLI to open it. If the CLI is unavailable, open the printed path. Use Save As to keep the note.
- **Check Markdown**, **Preview Markdown Locally** and **Create Private Draft…** save the current Markdown buffer first. Preview prints a local HTML link. Delete temporary files after use.
- Set `COMMUNITY_GIT_DIRECTORY=articles` in the task environment to use strict v1 validation for `.md` files under that worktree directory. **Check Markdown** prints the path, line, column and diagnostic code. Other notes keep the original check. Run `community check --git articles/` from the repository root to verify the whole catalog.
- **Create Private Draft…** prints the filename and target origin. Only typing `draft` sends the whole saved file. Review code and references for secrets first. Each confirmation creates a new draft. Publication remains an explicit action in Stackbyline or your Git review workflow.

[Zed tasks](https://zed.dev/docs/tasks) · [Snippet extensions](https://zed.dev/docs/extensions/snippets) · [Stackbyline setup](https://github.com/karma-git/stackbyline/blob/main/docs/ide.md)

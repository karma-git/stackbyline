# Stackbyline for VS Code

Look up the decision behind a line of code. Select a symbol such as `consolidateAfter`, right-click and choose **Stackbyline → Find Articles for Selected Symbol**. Select a result to open the article in your browser.

## Install

1. Use desktop VS Code 1.85+ in a trusted workspace. From the Stackbyline source root, run `make cli vsix` with Go 1.26.12+ and Node.js 24. Install `bin/stackbyline.vsix` using **Extensions: Install from VSIX…**.
2. Put `bin/community` on the extension host's `PATH` or set the absolute executable path in **Stackbyline: Cli Path** in user settings.
3. Open the repository root. Set `stackbyline.repository` in folder settings to the name used by article authors, e.g. `company/infrastructure`. It defaults to `COMMUNITY_REPOSITORY`.
4. For network commands run **Stackbyline: Set Server and Token…**. Enter the server origin (HTTPS, or HTTP on localhost) and a personal **Read** or **Draft** token from **Account → API tokens**. This saves one connection in VS Code SecretStorage. **Forget Stored Connection** restores the `COMMUNITY_URL` and `COMMUNITY_TOKEN` environment fallback. Keep credentials out of workspace files.

## Commands

Use the Stackbyline submenu or the Command Palette.

- **Find Articles for This File** sends the repository name and relative path. **Find Articles for Selected Symbol** also sends one exact identifier. **Search Articles by Text** sends the query you enter. Results contain up to 20 published articles.
- **Create Local Note from Selection** puts the code in an untitled Markdown document. With a configured root the YAML includes a code reference. Check the detected symbol or add one yourself.
- **Check Markdown** and **Preview Markdown Locally** use the current buffer, including unsaved edits. Run preview again to refresh. The preview has no scripts or network resources.
- **Create Private Draft…** asks before sending the whole document. Each confirmation creates a new private Stackbyline draft. Remove secrets and confidential code first. Use a pull request or merge request for edits to a Git original.

Local commands work offline. No command runs on save or publishes an article. The static public demo has no API. Use a self-hosted server built from the same revision as the CLI.

[Setup and sample project](https://github.com/karma-git/stackbyline/blob/main/docs/ide.md) · [Apache 2.0](https://github.com/karma-git/stackbyline/blob/main/LICENSE)

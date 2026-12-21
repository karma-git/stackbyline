"use strict";

const vscode = require("vscode");
const path = require("node:path");
const { runCLI, serverOrigin, articleURL } = require("./client");
const { articlePath, registerValidation } = require("./validation");
const { window, workspace } = vscode;
const secret = "stackbyline.connection";

function editor(markdown = false) {
  const active = window.activeTextEditor;
  if (!active || (markdown && active.document.languageId !== "markdown")) {
    throw new Error(
      markdown ? "Open a Markdown document first." : "Open a file first.",
    );
  }
  return active;
}

function selection(active) {
  const text = active.document.getText(active.selection);
  if (!text.trim()) throw new Error("Select text in the editor first.");
  return text;
}

function reference(document, optional = false) {
  const repo =
    workspace.getConfiguration("stackbyline", document.uri).get("repository") ||
    process.env.COMMUNITY_REPOSITORY;
  const root = workspace.getWorkspaceFolder(document.uri);
  if (optional && (!repo || !root)) return [];
  if (!repo)
    throw new Error(
      "Set stackbyline.repository to a name such as team/project.",
    );
  if (!root) throw new Error("Open this file inside a workspace folder.");
  const relative = path
    .relative(root.uri.fsPath, document.uri.fsPath)
    .split(path.sep)
    .join("/");
  if (!relative || relative.startsWith("../") || path.isAbsolute(relative)) {
    throw new Error("Open a file inside the repository root.");
  }
  return ["--repository=" + repo, "--path=" + relative];
}

function run(args, input, connection) {
  const binary = workspace.getConfiguration("stackbyline").get("cliPath");
  return runCLI(binary, args, input, connection);
}

async function connect(secrets) {
  const value = await window.showInputBox({
    title: "Stackbyline server",
    placeHolder: "https://engineering.example.com",
    validateInput(input) {
      try {
        serverOrigin(input);
      } catch (error) {
        return error.message;
      }
    },
  });
  if (!value) return;
  const server = serverOrigin(value);
  const token = await window.showInputBox({
    title: "API token for " + server,
    password: true,
    ignoreFocusOut: true,
    prompt: "Use Read for search, or Draft for search and private drafts.",
  });
  if (!token?.trim()) return;
  await secrets.store(secret, JSON.stringify({ server, token: token.trim() }));
  window.showInformationMessage(
    "Saved Stackbyline connection for " + server + ".",
  );
}

async function connection(secrets) {
  const saved = await secrets.get(secret);
  const { server, token } = saved
    ? JSON.parse(saved)
    : { server: process.env.COMMUNITY_URL, token: process.env.COMMUNITY_TOKEN };
  if (!server || !token)
    throw new Error(
      "Run Stackbyline: Set Server and Token… or set COMMUNITY_URL and COMMUNITY_TOKEN.",
    );
  return { server: serverOrigin(server), token };
}

async function find(secrets, kind) {
  let args;
  if (kind === "text") {
    const query = await window.showInputBox({
      title: "Search Stackbyline articles",
      prompt: "Words or a phrase",
    });
    if (!query?.trim()) return;
    args = ["--query=" + query.trim()];
  } else {
    const active = editor();
    args = reference(active.document);
    if (kind === "symbol") {
      const symbol = selection(active).trim();
      // Avoid putting a block of source code on the command line.
      if (
        Buffer.byteLength(symbol) > 128 ||
        !/^[\p{L}\p{N}_$][\p{L}\p{N}_$.:-]*$/u.test(symbol)
      ) {
        throw new Error(
          "Select one identifier or use Find Articles for This File.",
        );
      }
      args.push("--symbol=" + symbol);
    }
  }
  const auth = await connection(secrets);
  const results = JSON.parse(await run(["find", "--json", ...args], "", auth));
  if (!results.length) {
    const fallback = kind === "symbol" ? "Search File" : "Search by Text";
    const action = await window.showInformationMessage(
      "No matching Stackbyline articles.",
      fallback,
    );
    if (action) return find(secrets, kind === "symbol" ? "file" : "text");
    return;
  }
  const picked = await window.showQuickPick(
    results.map((item) => ({
      label: item.title,
      detail: item.description,
      item,
    })),
    {
      title: "Stackbyline · " + auth.server,
      placeHolder: "Open an article in your browser",
      matchOnDetail: true,
    },
  );
  if (picked)
    return vscode.env.openExternal(
      vscode.Uri.parse(articleURL(auth.server, picked.item)),
    );
}

async function note() {
  const active = editor();
  const args = [
    "note",
    "--language=" + active.document.languageId,
    ...reference(active.document, true),
  ];
  const content = await run(args, selection(active));
  const doc = await workspace.openTextDocument({
    content,
    language: "markdown",
  });
  return window.showTextDocument(doc, { preview: false });
}

async function draft(secrets) {
  const { document } = editor(true);
  const version = document.version;
  const auth = await connection(secrets);
  const confirm = "Create Private Draft";
  const answer = await window.showWarningMessage(
    "Send " + path.basename(document.fileName) + " to " + auth.server + "?",
    {
      modal: true,
      detail:
        "The entire Markdown buffer, including unsaved edits and code, will be sent as a new private draft. Review it for secrets first.",
    },
    confirm,
  );
  if (answer !== confirm) return;
  if (document.isClosed || document.version !== version)
    throw new Error("Document changed. Review it and try again.");
  const item = JSON.parse(await run(["add", "-"], document.getText(), auth));
  const url = articleURL(auth.server, item, true);
  if (
    await window.showInformationMessage("Private draft created.", "Open Draft")
  ) {
    return vscode.env.openExternal(vscode.Uri.parse(url));
  }
}

function activate(context) {
  const { subscriptions, secrets } = context;
  const checkGit = registerValidation(vscode, subscriptions);
  let panel;
  const actions = {
    connect: () => connect(secrets),
    async disconnect() {
      await secrets.delete(secret);
      window.showInformationMessage(
        "Cleared the stored Stackbyline connection. Environment variables still apply.",
      );
    },
    findFile: () => find(secrets, "file"),
    findSymbol: () => find(secrets, "symbol"),
    search: () => find(secrets, "text"),
    note,
    async check() {
      const { document } = editor(true);
      if (articlePath(workspace, document)) return checkGit(document);
      const result = await run(["check", "-"], document.getText());
      window.showInformationMessage(result.trim());
    },
    async preview() {
      const html = await run(["preview", "-"], editor(true).document.getText());
      if (!panel) {
        panel = window.createWebviewPanel(
          "stackbyline.preview",
          "Stackbyline Preview",
          { viewColumn: vscode.ViewColumn.Beside, preserveFocus: true },
          {
            enableScripts: false,
            enableCommandUris: false,
            localResourceRoots: [],
          },
        );
        panel.onDidDispose(() => {
          panel = undefined;
        });
      } else {
        panel.reveal(vscode.ViewColumn.Beside, true);
      }
      panel.webview.html = html;
    },
    draft: () => draft(secrets),
  };
  subscriptions.push({ dispose: () => panel?.dispose() });
  for (const [name, action] of Object.entries(actions)) {
    subscriptions.push(
      vscode.commands.registerCommand("stackbyline." + name, async () => {
        try {
          if (!workspace.isTrusted)
            throw new Error("Stackbyline requires a trusted workspace.");
          await action();
        } catch (error) {
          window.showErrorMessage("Stackbyline: " + error.message);
        }
      }),
    );
  }
}

module.exports = { activate };

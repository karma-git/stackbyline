"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { checkArticle } = require("./client");

// make vsix copies the same schema the Go validator embeds. During local
// extension development, read the source directly.
const file = "article-frontmatter.v1.schema.json";
const packaged = path.join(__dirname, file);
const schema = require(
  fs.existsSync(packaged)
    ? packaged
    : path.join(__dirname, "../../internal/articlecheck", file),
);

function articlePath(workspace, doc) {
  if (
    !workspace.isTrusted ||
    doc.languageId !== "markdown" ||
    doc.uri.scheme !== "file" ||
    !doc.uri.fsPath.endsWith(".md")
  )
    return;
  const root = workspace.getWorkspaceFolder(doc.uri);
  const dir = workspace
    .getConfiguration("stackbyline", doc.uri)
    .get("articlesDirectory", "")
    .replace(/\/$/, "");
  if (
    !root ||
    dir
      .split("/")
      .some((part) => ["", ".", ".."].includes(part) || part.includes("\\"))
  )
    return;
  const name = path
    .relative(root.uri.fsPath, doc.uri.fsPath)
    .split(path.sep)
    .join("/");
  if (name.startsWith(dir + "/") && !name.includes("\\")) return name;
}

// Completions only suggest field names. The CLI parses and validates YAML.
function fields(doc, pos) {
  if (pos.line === 0 || !/^\uFEFF?---$/.test(doc.lineAt(0).text)) return [];
  const lines = [];
  let size = 0;
  for (let i = 1; i < doc.lineCount; i++) {
    const line = doc.lineAt(i).text;
    if (line === "---") break;
    size += line.length + 1;
    if (size > 16384 || i === doc.lineCount - 1) return [];
    lines.push(line);
  }
  if (pos.line > lines.length) return [];
  const index = pos.line - 1;
  const prefix = lines[index].slice(0, pos.character);
  if (
    !/^ *(?:- +)?[a-zA-Z]*$/.test(prefix) ||
    lines[index].slice(pos.character).trim()
  )
    return [];

  let object = schema;
  let start = 0,
    end = lines.length;
  if (/^[ -]/.test(prefix)) {
    const section = lines
      .slice(0, index)
      .reverse()
      .find((line) => /^[^\s#-]/.test(line));
    if (!/^related:\s*(#.*)?$/.test(section || "")) return [];
    object = schema.$defs.codeRef;
    start = index;
    while (start && !/^ *-/.test(lines[start]) && /^\s/.test(lines[start - 1]))
      start--;
    end = index + 1;
    while (
      end < lines.length &&
      /^\s/.test(lines[end]) &&
      !/^ *-/.test(lines[end])
    )
      end++;
  }
  const keys = new Set();
  for (let i = start; i < end; i++) {
    if (i === index) continue;
    const match = (object === schema ? /^(\w+):/ : /^ *(?:- +)?(\w+):/).exec(
      lines[i],
    );
    if (match) keys.add(match[1]);
  }
  return Object.entries(object.properties)
    .filter(([key]) => !keys.has(key))
    .map(([key, spec]) => ({
      key,
      description: spec.description,
      required: object.required.includes(key),
    }));
}

// The CLI counts Unicode code points. VS Code indexes UTF-16 code units.
function position(doc, [row, column] = [1, 1]) {
  const line = Math.max(0, Math.min(doc.lineCount - 1, row - 1));
  const text = doc.lineAt(line).text;
  let offset = 0;
  for (const char of text) {
    if (--column <= 0) break;
    offset += char.length;
  }
  return [line, offset];
}

function registerValidation(vscode, subscriptions, check = checkArticle) {
  const { workspace, languages } = vscode;
  const collection = languages.createDiagnosticCollection("stackbyline");
  const pending = new Map();

  function clear(doc) {
    const job = pending.get(doc);
    if (job) {
      pending.delete(doc);
      clearTimeout(job.timer);
      job.controller.abort();
    }
    collection.delete(doc.uri);
  }

  function schedule(doc, manual = false) {
    clear(doc);
    const file = articlePath(workspace, doc);
    if (!file || doc.isClosed) return;
    const job = { version: doc.version, controller: new AbortController() };
    pending.set(doc, job);
    const current = () =>
      pending.get(doc) === job && !doc.isClosed && doc.version === job.version;
    async function validate() {
      if (!current()) return;
      const binary = workspace.getConfiguration("stackbyline").get("cliPath");
      let diagnostics;
      try {
        const results = await check(
          binary,
          file,
          doc.getText(),
          job.controller.signal,
        );
        if (!current()) return;
        diagnostics = results.map((item) => {
          const range = new vscode.Range(
            ...position(doc, item.start),
            ...position(doc, item.end),
          );
          const d = new vscode.Diagnostic(
            range,
            item.message,
            item.severity === "error"
              ? vscode.DiagnosticSeverity.Error
              : vscode.DiagnosticSeverity.Warning,
          );
          d.source = "Stackbyline";
          d.code = item.code;
          return d;
        });
      } catch (error) {
        if (!current()) return;
        const d = new vscode.Diagnostic(
          new vscode.Range(0, 0, 0, 0),
          error.message,
          vscode.DiagnosticSeverity.Error,
        );
        d.source = "Stackbyline";
        d.code = "cli.failed";
        diagnostics = [d];
      }
      pending.delete(doc);
      collection.set(doc.uri, diagnostics);
      if (manual) {
        if (diagnostics.length)
          vscode.window.showWarningMessage(
            "Stackbyline: " + diagnostics[0].message,
          );
        else
          vscode.window.showInformationMessage(
            "Git article check passed (v1).",
          );
      }
    }
    if (manual) return validate();
    job.timer = setTimeout(validate, 400);
  }

  function refresh() {
    for (const doc of workspace.textDocuments) schedule(doc);
  }

  subscriptions.push(
    {
      dispose() {
        for (const doc of pending.keys()) clear(doc);
        collection.dispose();
      },
    },
    workspace.onDidOpenTextDocument((doc) => schedule(doc)),
    workspace.onDidChangeTextDocument((event) => {
      if (event.contentChanges.length) schedule(event.document);
    }),
    workspace.onDidCloseTextDocument(clear),
    workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration("stackbyline")) refresh();
    }),
    workspace.onDidChangeWorkspaceFolders(refresh),
    workspace.onDidGrantWorkspaceTrust(refresh),
    languages.registerCompletionItemProvider(
      { language: "markdown", scheme: "file" },
      {
        provideCompletionItems(doc, pos) {
          if (!articlePath(workspace, doc)) return [];
          return fields(doc, pos).map(({ key, description, required }) => {
            const item = new vscode.CompletionItem(
              key,
              vscode.CompletionItemKind.Property,
            );
            item.detail = "Stackbyline v1" + (required ? " · required" : "");
            item.documentation = description;
            item.insertText = key + ": ";
            return item;
          });
        },
      },
    ),
  );
  refresh();
  return (doc) => schedule(doc, true);
}

module.exports = { articlePath, registerValidation, fields, position };

"use strict";

// Run inside a VS Code extension development host with editors/example open.
const assert = require("node:assert/strict");
const vscode = require("vscode");

exports.run = async function () {
  const extension = vscode.extensions.getExtension("karma-git.stackbyline");
  assert.ok(extension);
  await extension.activate();
  const commands = await vscode.commands.getCommands(true);
  for (const { command } of extension.packageJSON.contributes.commands) {
    assert.ok(commands.includes(command), command);
  }
  const root = vscode.workspace.workspaceFolders[0].uri;
  const file = vscode.Uri.joinPath(
    root,
    "kubernetes",
    "karpenter",
    "nodepool.yaml",
  );
  const source = await vscode.workspace.openTextDocument(file);
  const active = await vscode.window.showTextDocument(source);
  const snippet = "consolidateAfter: 10m";
  const start = source.getText().indexOf(snippet);
  assert.ok(start >= 0);
  active.selection = new vscode.Selection(
    source.positionAt(start),
    source.positionAt(start + snippet.length),
  );
  await vscode.commands.executeCommand("stackbyline.note");
  const result = vscode.window.activeTextEditor.document;
  assert.ok(result.isUntitled);
  assert.equal(result.languageId, "markdown");
  assert.match(result.getText(), /consolidateAfter: 10m/);
  assert.match(result.getText(), /repository: company\/infrastructure/);
  assert.match(result.getText(), /path: kubernetes\/karpenter\/nodepool.yaml/);
  assert.match(result.getText(), /symbol: consolidateAfter/);
  assert.ok(!result.getText().includes(root.fsPath));
  await vscode.commands.executeCommand("stackbyline.check");
  await vscode.commands.executeCommand("stackbyline.preview");
  const hasPreview = () =>
    vscode.window.tabGroups.all
      .flatMap((group) => group.tabs)
      .some((tab) => tab.label === "Stackbyline Preview");
  // The workbench updates tab groups asynchronously after opening a webview.
  for (let i = 0; i < 50 && !hasPreview(); i++) {
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  assert.ok(hasPreview());
  console.log(
    "Stackbyline host passed: commands, selection, local note, check, preview",
  );
  if (
    vscode.workspace
      .getConfiguration("stackbyline", root)
      .get("articlesDirectory") === "articles"
  ) {
    await checkArticle(root);
  }
};

async function checkArticle(root) {
  const uri = vscode.Uri.joinPath(root, "articles", "karpenter.md");
  const doc = await vscode.workspace.openTextDocument(uri);
  const editor = await vscode.window.showTextDocument(doc);
  const diagnostics = () =>
    vscode.languages
      .getDiagnostics(uri)
      .filter((d) => d.source === "Stackbyline");
  async function change(text) {
    const entire = new vscode.Range(
      new vscode.Position(0, 0),
      doc.positionAt(doc.getText().length),
    );
    assert.ok(await editor.edit((edit) => edit.replace(entire, text)));
  }
  async function expectCode(code) {
    for (let i = 0; i < 80; i++) {
      const [issue] = diagnostics();
      if (issue?.code === code) return issue;
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    assert.fail("Expected " + code + " in " + JSON.stringify(diagnostics()));
  }
  await editor.edit((edit) => edit.setEndOfLine(vscode.EndOfLine.CRLF));
  await change("---\r\ntitle: 42\r\n\r\n---\r\nBody");
  const type = await expectCode("metadata.type");
  assert.equal(doc.getText(type.range), "42");
  assert.ok(doc.isDirty);
  const fields = await vscode.commands.executeCommand(
    "vscode.executeCompletionItemProvider",
    uri,
    new vscode.Position(2, 0),
  );
  assert.ok(
    fields.items.some(
      (item) =>
        item.label === "related" && item.detail.startsWith("Stackbyline"),
    ),
  );
  await change("---\r\ntitle: Тест\r\n---\r\nЯ 🦊 [Go](#oops)");
  const link = await expectCode("link.anchor");
  assert.equal(link.range.start.character, 5);
  assert.equal(doc.getText(link.range), "[");
  await change("---\r\ntitle: Тест\r\n---\r\n## Go\r\n[Go](#go)");
  await vscode.commands.executeCommand("stackbyline.check");
  assert.deepEqual(diagnostics(), []);
  console.log(
    "Stackbyline host passed: schema fields, unsaved diagnostics, CRLF and UTF-16 ranges, corrected buffer",
  );
}

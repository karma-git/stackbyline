"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");
const {
  articlePath,
  fields,
  position,
  registerValidation,
} = require("../validation");
const { checkArticle } = require("../client");

const root = path.resolve("workspace");
function document(source) {
  const lines = source.split(/\r?\n/);
  return {
    uri: { scheme: "file", fsPath: path.join(root, "articles", "pools.md") },
    version: 1,
    languageId: "markdown",
    getText: () => source,
    lineCount: lines.length,
    lineAt: (i) => ({ text: lines[i] }),
  };
}
function project() {
  return {
    isTrusted: true,
    getWorkspaceFolder: () => ({ uri: { fsPath: root } }),
    getConfiguration: () => ({
      get: (key) => (key === "articlesDirectory" ? "articles/" : ""),
    }),
  };
}

test("only checks trusted Markdown files in the configured directory", () => {
  const doc = document("");
  const workspace = project();
  assert.equal(articlePath(workspace, doc), "articles/pools.md");
  assert.equal(articlePath({ ...workspace, isTrusted: false }, doc), undefined);
  assert.equal(
    articlePath(
      { ...workspace, getConfiguration: () => ({ get: () => "" }) },
      doc,
    ),
    undefined,
  );
  assert.equal(
    articlePath(workspace, { ...doc, languageId: "yaml" }),
    undefined,
  );
  for (const name of [
    "article/pools.md",
    "articles-old/pools.md",
    "articles/pools.txt",
    "../articles/pools.md",
  ]) {
    doc.uri.fsPath = path.join(root, name);
    assert.equal(articlePath(workspace, doc), undefined);
  }
});

test("suggests schema fields only inside initial frontmatter and scopes related keys per item", () => {
  const doc = document(
    "\ufeff---\r\ntitle: T\r\nta\r\nrelated:\r\n  - repository: org/app\r\n    path: a\r\n  - repository: org/app\r\n    \r\n---\r\nbody\r\n---\r\n\r\n---",
  );
  const keys = (line, character) =>
    fields(doc, { line, character }).map((x) => x.key);
  assert.deepEqual(keys(2, 2), ["description", "language", "tags"]);
  assert.deepEqual(keys(7, 4), ["path", "symbol"]);
  assert.deepEqual(keys(1, 8), []);
  assert.deepEqual(keys(11, 0), []);
  assert.deepEqual(
    fields(document("body\n---\n\n---"), { line: 2, character: 0 }),
    [],
  );
  assert.deepEqual(
    fields(document("---\ntags:\n  - \n---"), { line: 2, character: 4 }),
    [],
  );
});

test("Unicode code-point ranges become zero-based UTF-16 offsets", () => {
  const doc = document("---\r\ntitle: 42\r\n---\r\nЯ 🦊 [link]");
  assert.deepEqual(position(doc, [2, 8]), [1, 7]);
  assert.deepEqual(position(doc, [2, 10]), [1, 9]);
  assert.deepEqual(position(doc, [4, 5]), [3, 5]);
  assert.deepEqual(position(doc, [4, 6]), [3, 6]);
  assert.deepEqual(position(doc), [0, 0]);
});

test("late replies cannot overwrite newer diagnostics or reopen a closed document", async (t) => {
  const doc = document("---\ntitle: 42\n---\nText");
  const events = {},
    shown = new Map(),
    jobs = [],
    subscriptions = [];
  const workspace = { ...project(), textDocuments: [] };
  for (const name of [
    "OpenTextDocument",
    "CloseTextDocument",
    "ChangeTextDocument",
    "ChangeConfiguration",
    "ChangeWorkspaceFolders",
    "GrantWorkspaceTrust",
  ]) {
    workspace["onDid" + name] = (cb) => {
      events[name] = cb;
      return { dispose() {} };
    };
  }
  const check = registerValidation(
    {
      workspace,
      languages: {
        createDiagnosticCollection: () => shown,
        registerCompletionItemProvider: () => ({ dispose() {} }),
      },
      DiagnosticSeverity: { Error: 0, Warning: 1 },
      Range: class {
        constructor(...p) {
          this.p = p;
        }
      },
      Diagnostic: class {
        constructor(range, message) {
          this.range = range;
          this.message = message;
        }
      },
      window: { showWarningMessage() {}, showInformationMessage() {} },
    },
    subscriptions,
    (_exe, file, source, signal) =>
      new Promise((resolve) => jobs.push({ file, source, signal, resolve })),
  );
  shown.dispose = () => shown.clear();
  t.after(() => subscriptions.forEach((d) => d.dispose()));
  const first = check(doc);
  doc.version++;
  const second = check(doc);
  assert.equal(jobs[0].signal.aborted, true);
  assert.equal(jobs[1].source, doc.getText());
  jobs[1].resolve([
    {
      start: [2, 8],
      end: [2, 10],
      code: "metadata.type",
      severity: "error",
      message: "Quote this title",
    },
  ]);
  await second;
  jobs[0].resolve([]);
  await first;
  assert.equal(shown.get(doc.uri)[0].code, "metadata.type");
  assert.deepEqual(shown.get(doc.uri)[0].range.p, [1, 7, 1, 9]);
  const third = check(doc);
  events.CloseTextDocument(doc);
  jobs[2].resolve([]);
  await third;
  assert.equal(shown.has(doc.uri), false);
  events.OpenTextDocument(doc);
  events.ChangeTextDocument({ document: doc, contentChanges: [{}] });
  await new Promise((resolve) => setTimeout(resolve, 480));
  assert.equal(jobs.length, 4);
  jobs[3].resolve([]);
});

test(
  "Git diagnostics survive CLI exit 1 and accept an unchanged path with spaces",
  {
    skip: !process.env.STACKBYLINE_TEST_CLI,
  },
  async () => {
    const check = (source) =>
      checkArticle(
        process.env.STACKBYLINE_TEST_CLI,
        "articles/go pools.md",
        source,
      );
    const items = await check("---\ntitle: 42\n---\nText");
    assert.equal(items[0].code, "metadata.type");
    assert.deepEqual(items[0].start, [2, 8]);
    assert.deepEqual(items[0].end, [2, 10]);
    assert.deepEqual(await check('---\ntitle: "42"\n---\nText'), []);
  },
);

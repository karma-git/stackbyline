"use strict";

const assert = require("node:assert/strict");
const test = require("node:test");
const { runCLI, serverOrigin, articleURL } = require("../client");

test("only accepts Stackbyline origins and builds links from slugs", () => {
  const base = "https://engineering.example.com";
  assert.equal(serverOrigin(base + "/"), base);
  assert.equal(serverOrigin("http://127.0.0.1:3000"), "http://127.0.0.1:3000");
  for (const unsafe of [
    "http://team.example",
    "https://user@example.com",
    base + "/api",
    base + "?token",
    base + "#x",
    "file:///tmp/test",
    "",
  ]) {
    assert.throws(() => serverOrigin(unsafe));
  }
  const item = {
    slug: "pool-42",
    url: "https://another.invalid",
    en_match: true,
  };
  assert.equal(articleURL(base, item), base + "/article/pool-42?lang=en");
  assert.equal(articleURL(base, item, true), base + "/edit/pool-42");
  const russian = { slug: item.slug, language: "ru", source_language: "en" };
  assert.equal(articleURL(base, russian), base + "/article/pool-42?lang=ru");
  assert.equal(
    articleURL(base, { ...russian, source_language: "ru" }),
    base + "/article/pool-42",
  );
  assert.equal(
    articleURL(base, { ...russian, language: "ru&other=x" }),
    base + "/article/pool-42",
  );
  for (const slug of ["", "../token", "//remote.invalid", "a?b", "a%2fb"]) {
    assert.throws(() => articleURL(base, { slug }));
  }
});

test("code travels on stdin, arguments are literal and local operations have no connection", async (t) => {
  const payload = "```\n$(echo hello) '\" ; echo $HOME\n```";
  const old = process.env.COMMUNITY_TOKEN;
  process.env.COMMUNITY_TOKEN = "test-token";
  t.after(() => {
    if (old === undefined) delete process.env.COMMUNITY_TOKEN;
    else process.env.COMMUNITY_TOKEN = old;
  });
  const result = await runCLI(
    process.execPath,
    [
      "-e",
      `
    const input = require("node:fs").readFileSync(0, "utf8");
    console.log(JSON.stringify([input,process.argv[1],process.env.COMMUNITY_TOKEN,process.env.COMMUNITY_URL]));
  `,
      "src/a & $(echo file).yaml",
    ],
    payload,
  );
  assert.deepEqual(JSON.parse(result), [
    payload,
    "src/a & $(echo file).yaml",
    null,
    null,
  ]);
});

test("CLI failures do not expose credentials", async () => {
  const auth = { server: "https://example.com", token: "test-token" };
  await assert.rejects(
    runCLI(
      process.execPath,
      [
        "-e",
        "console.error(process.env.COMMUNITY_TOKEN); process.exitCode = 1",
      ],
      "",
      auth,
    ),
    /^\w+: \[redacted\]$/,
  );
  await assert.rejects(
    runCLI(process.execPath + ".absent", ["check", "-"], "input"),
    /Install the community CLI/,
  );
  assert.throws(() => runCLI("./community", []), /absolute path/);
});

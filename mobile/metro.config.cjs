const { getDefaultConfig } = require("expo/metro-config");
const { mkdirSync, writeFileSync } = require("node:fs");
const { demoFeed } = require("../web/reader.mjs");
const { parse } = require("yaml");

// Keep the demo usable on first launch without shipping MP3s or two copies
// of the Markdown sources in Git.
mkdirSync(__dirname + "/.generated", { recursive: true });
writeFileSync(__dirname + "/.generated/demo.json", JSON.stringify(demoFeed(parse, true)));
module.exports = getDefaultConfig(__dirname);

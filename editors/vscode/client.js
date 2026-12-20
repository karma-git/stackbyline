"use strict";

const { execFile } = require("node:child_process");
const path = require("node:path");

function serverOrigin(value) {
  try {
    const url = new URL(value);
    const local = ["localhost", "127.0.0.1"].includes(url.hostname);
    if (
      (url.protocol === "https:" || (local && url.protocol === "http:")) &&
      !url.username &&
      !url.password &&
      url.pathname === "/" &&
      !/[?#\\\s]/.test(value)
    ) {
      return url.origin;
    }
  } catch {
    // All invalid forms share the same guidance. Avoid echoing input or tokens.
  }
  throw new Error(
    "Use an HTTPS server origin without a path. HTTP works on localhost.",
  );
}

function articleURL(server, item, draft = false) {
  if (
    !item ||
    typeof item.slug !== "string" ||
    !/^[a-zA-Z0-9_-]+$/.test(item.slug)
  ) {
    throw new Error("Invalid article address from the CLI.");
  }
  return (
    serverOrigin(server) +
    (draft ? "/edit/" : "/article/") +
    item.slug +
    (!draft && item.en_match ? "?lang=en" : "")
  );
}

function runCLI(executable, args, input = "", connection) {
  if (executable && !path.isAbsolute(executable)) {
    throw new Error(
      "Set stackbyline.cliPath to the absolute path of community.",
    );
  }
  const env = { ...process.env };
  delete env.COMMUNITY_TOKEN;
  delete env.COMMUNITY_URL;
  if (connection) {
    env.COMMUNITY_URL = serverOrigin(connection.server);
    env.COMMUNITY_TOKEN = connection.token;
  }
  return new Promise((resolve, reject) => {
    const child = execFile(
      executable || "community",
      args,
      {
        env,
        shell: false,
        windowsHide: true,
        timeout: 35000,
        maxBuffer: 8 << 20,
      },
      (error, stdout, stderr) => {
        if (!error) return resolve(stdout);
        if (error.code === "ENOENT") {
          return reject(
            new Error("Install the community CLI or set stackbyline.cliPath."),
          );
        }
        const message =
          stderr.trim() ||
          (error.killed
            ? "CLI timed out."
            : "Unable to run the community CLI.");
        reject(
          new Error(
            connection
              ? message.replaceAll(connection.token, "[redacted]")
              : message,
          ),
        );
      },
    );
    // The CLI can exit before reading stdin, e.g. if a flag is invalid.
    child.stdin.on("error", (err) => {
      if (err.code !== "EPIPE") reject(err);
    });
    child.stdin.end(input);
  });
}

module.exports = { runCLI, serverOrigin, articleURL };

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
  const translated =
    (item.language === "ru" || item.language === "en") &&
    item.language !== item.source_language;
  const lang = translated ? item.language : item.en_match ? "en" : "";
  return (
    serverOrigin(server) +
    (draft ? "/edit/" : "/article/") +
    item.slug +
    (!draft && lang ? "?lang=" + lang : "")
  );
}

function runCLI(
  executable,
  args,
  input = "",
  connection,
  { signal, report } = {},
) {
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
        signal,
      },
      (error, stdout, stderr) => {
        if (report && (!error || (error.code === 1 && !stderr && stdout))) {
          try {
            return resolve(report(JSON.parse(stdout), !!error));
          } catch {
            return reject(
              new Error("Invalid v1 check response. Update the community CLI."),
            );
          }
        }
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

function checkArticle(executable, file, input, signal) {
  const args = ["check", "--git", "--json", "--path", file, "-"];
  return runCLI(executable, args, input, undefined, {
    signal,
    report(data, failed) {
      const { version, scope, diagnostics } = data;
      if (
        version !== "v1" ||
        scope !== "file" ||
        !Array.isArray(diagnostics) ||
        diagnostics.some(
          (d) =>
            d.path !== file ||
            typeof d.code !== "string" ||
            typeof d.message !== "string" ||
            !["error", "warning"].includes(d.severity),
        ) ||
        diagnostics.some((d) => d.severity === "error") !== failed
      ) {
        throw new Error("Invalid check report.");
      }
      return diagnostics;
    },
  });
}

module.exports = { runCLI, serverOrigin, articleURL, checkArticle };

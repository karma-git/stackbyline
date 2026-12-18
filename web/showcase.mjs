import { copyFile, readFile, writeFile } from "node:fs/promises";

const dir = "showcase-dist";
const origin = "stackbyline.andrewhorbach.com";
const head = `<meta name="description" content="Try Stackbyline, a self-hosted engineering blog. Write Markdown, publish an article, and switch readers in a private browser demo.">
<meta http-equiv="Content-Security-Policy" content="default-src 'self'; connect-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'none'">
<link rel="icon" href="/stackbyline-demo/icon.svg">
<script src="/stackbyline-demo/theme.js"></script>
<link rel="stylesheet" href="/stackbyline-demo/theme.css">`;
for (const name of ["theme.js", "theme.css"]) {
  await copyFile("../internal/app/" + name, dir + "/stackbyline-demo/" + name);
}
const html = await readFile(dir + "/index.html", "utf8");
await writeFile(
  dir + "/index.html",
  html.replace("<title>", head + "\n<title>"),
);
await writeFile(dir + "/.nojekyll", "");
await writeFile(dir + "/CNAME", origin + "\n");
await writeFile(
  dir + "/stackbyline-demo/icon.svg",
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><path fill="#f45226" d="M1 12 13 2h10L11 12zM1 24 24 5h7v5L8 29H1zM15 29l16-13v8l-6 5z"/></svg>',
);

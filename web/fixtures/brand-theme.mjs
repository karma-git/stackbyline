import { copyFile, mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { parse, stringify } from "yaml";

const dir = process.argv[2];
await mkdir(dir, { recursive: true });
const theme = parse(
  await readFile(new URL("../../theme.example.yaml", import.meta.url), "utf8"),
);
theme.font = {
  family: "Company Sans, system-ui, sans-serif",
  files: ["company.woff2"],
};
await copyFile(
  new URL(
    "../node_modules/@fontsource-variable/inter/files/inter-latin-wght-normal.woff2",
    import.meta.url,
  ),
  join(dir, "company.woff2"),
);
await writeFile(join(dir, "theme.yaml"), stringify(theme));
await writeFile(
  join(dir, "logo.svg"),
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">
    <rect width="32" height="32" rx="8" fill="#ffde02"/>
    <path d="M5 22 11 10h4L9 22Zm7 0 6-12h4l-6 12Zm7 0 6-12h3l-6 12Z" fill="#141d22"/>
  </svg>`,
);

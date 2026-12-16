// Keep the binary self-contained. Copy the ESM distribution verbatim except
// for the optional map trailer and whitespace before a coverage comment.
// Keep the full license in place.
// npm run update-yaml updates the embedded copy. CI checks against npm ci.
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
const pkg = join(import.meta.dirname, "node_modules/js-yaml");
const dest = join(import.meta.dirname, "../../internal/studio/web/js-yaml.js");
const source = await readFile(
  join(pkg, "dist/browser/js-yaml.esm.min.mjs"),
  "utf8",
);
const license = await readFile(join(pkg, "LICENSE"), "utf8");
const embedded =
  "/*\n" +
  license.trimEnd() +
  "\n*/\n" +
  source
    .replace(/&&[ \t]+\n(?=[ \t]*\/\* c8 ignore next \*\/)/g, "&&\n")
    .replace(/\s*\/\/# sourceMappingURL=js-yaml\.esm\.min\.mjs\.map\s*$/, "") +
  "\n";
if (process.argv[2] === "--write") await writeFile(dest, embedded);
else if ((await readFile(dest, "utf8")) !== embedded)
  throw Error("Run npm run update-yaml to sync the Studio parser.");

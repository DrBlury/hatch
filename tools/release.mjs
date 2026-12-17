// Prepare the offline page and the native archives' guides. Keep local links
// to the included examples and media. Unbundled implementation references
// should open the exact sources that were used to build the binary.
import { execFileSync } from "node:child_process";
import { statSync } from "node:fs";
import { mkdir, readFile, readdir, writeFile } from "node:fs/promises";
import { posix } from "node:path";
import { buildStarter, collectNotices } from "../tests/browser/build-starter.js";

const commit = process.argv[2];
if (!/^[0-9a-f]{40}$/.test(commit)) throw Error("Expected a full Git commit");

const guides = ["README.md", "CONTRIBUTING.md", "ROADMAP.md"];
for (const name of await readdir("docs")) {
  if (name.endsWith(".md")) guides.push("docs/" + name);
}

function archiveGuide(file, markdown) {
  // Repository guides use inline Markdown links. Leave URLs, anchors and
  // snippets unchanged. A missing relative target should fail the build.
  return markdown.replace(/\]\(([^()\s]+)\)/g, (link, url) => {
    if (/^(?:[a-z]+:|#|\/)/i.test(url)) return link;
    const [path] = url.split(/[?#]/);
    const target = posix.join(posix.dirname(file), decodeURIComponent(path));
    if (target.startsWith("../")) throw Error("Link escapes repository in " + file);
    const kind = statSync(target).isDirectory() ? "tree" : "blob";
    if (
      guides.includes(target) ||
      target === "LICENSE" ||
      /^(assets|docs)(\/|$)/.test(target) ||
      /^examples\/(returns|settlement|testdata)(\/|$)/.test(target) ||
      /^(examples|tests\/browser\/testdata)\/[^/]+\.yaml$/.test(target)
    ) return link;
    const ref = [kind, commit, ...target.split("/").map(encodeURIComponent)].join("/");
    return "](https://github.com/DrBlury/hatch/" + ref + url.slice(path.length) + ")";
  });
}

await mkdir("dist/guides/docs", { recursive: true });
for (const file of guides) {
  const page = archiveGuide(file, await readFile(file, "utf8"));
  await writeFile("dist/guides/" + file, page, { flag: "wx" });
}
// Use the union of native dependencies so that all archives carry the
// same notices, including dependencies used only by the Windows terminal.
const modules = [];
for (const GOOS of ["darwin", "linux", "windows"]) {
  for (const GOARCH of ["amd64", "arm64"]) {
    modules.push(execFileSync("go", [
      "list", "-mod=readonly", "-deps", "-f",
      "{{with .Module}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}",
      "./cmd/hatch",
    ], {
      env: { ...process.env, GOOS, GOARCH, GOWORK: "off", CGO_ENABLED: "0" },
      encoding: "utf8",
    }));
  }
}
const goroot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
const notices = await collectNotices(goroot, modules.join("\n"));
await writeFile("dist/NOTICES.txt", notices, { flag: "wx" });
await buildStarter("dist/hatch-start.html");

// Build an offline, single-file app. Keep the Go toolchain's runtime and
// WebAssembly together, include notices, and allow only the pinned JS/CSS.
import { build } from "esbuild";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { gzipSync } from "node:zlib";

// A copied command must keep reading this page's recipes even when a proxy
// has cached an earlier main, or a team reopens the HTML months later.
// Keep this release pin in sync with the install guides. The release workflow
// checks it against the tag before packaging this page.
export const starterModule =
  "github.com/drblury/hatch/cmd/hatch@v1.0.0";

const root = resolve(import.meta.dirname, "../..");
const app = join(root, "tools/starter");
const web = join(root, "internal/studio/web");
const read = (dir, file) =>
  readFile(join(dir, file), "utf8").then((s) => s.replaceAll("\r\n", "\n"));
const run = (...args) =>
  execFileSync("go", args, {
    cwd: root,
    encoding: "utf8",
    env: {
      ...process.env,
      GOOS: "js",
      GOARCH: "wasm",
      CGO_ENABLED: "0",
      GOWORK: "off",
    },
  }).trim();
const hash = (s) =>
  "'sha256-" + createHash("sha256").update(s).digest("base64") + "'";
async function notices(goroot) {
  const modules = run(
    "list",
    "-buildvcs=false",
    "-mod=readonly",
    "-deps",
    "-f",
    "{{with .Module}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}",
    "./tools/starter",
  );
  return (await collectNotices(goroot, modules))
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
}

// Share the source notices between the standalone page and native archives.
export async function collectNotices(goroot, modules) {
  const blocks = [];
  const list = [
    ["Go " + run("env", "GOVERSION"), goroot],
    ["js-yaml", join(import.meta.dirname, "node_modules/js-yaml")],
  ];
  for (const line of [
    ...new Set(modules.split(/\r?\n/).filter(Boolean)),
  ].sort()) {
    const [name, dir] = line.split("\t");
    list.push([name.trim(), dir]);
  }
  for (const [name, dir] of list) {
    // This version records its license and author in the README only.
    if (name === "github.com/mattn/go-localereader v0.0.1") {
      const readme = await read(dir, "README.md");
      const notice = readme.match(/## License\n+MIT\n+## Author\n+.+/);
      if (!notice) throw Error("Missing README notice for " + name);
      blocks.push(name, notice[0]);
      continue;
    }
    const files = (await readdir(dir))
      .filter((n) =>
        /^(?:licen[cs]e|notice|copyright|patents)(?:\.(?:txt|md))?$/i.test(n),
      )
      .sort();
    if (!files.some((n) => /^licen/i.test(n)))
      throw Error("No license for " + name);
    blocks.push(name, ...(await Promise.all(files.map((n) => read(dir, n)))));
  }
  return blocks.join("\n\n");
}

export async function buildStarter(destination) {
  const temp = await mkdtemp(join(tmpdir(), "hatch-page-"));
  try {
    const path = join(temp, "hatch.wasm");
    const goroot = run("env", "GOROOT");
    run(
      "build",
      "-mod=readonly",
      "-trimpath",
      "-buildvcs=false",
      "-ldflags",
      "-s -w -buildid=",
      "-o",
      path,
      "./tools/starter",
    );
    const packed = gzipSync(await readFile(path), { level: 9 });
    // Resolve only the fixed browser profiles at build time. Keep a custom
    // service name or module path out of all network operations.
    const modules = execFileSync(
      "go",
      ["run", "-buildvcs=false", "-mod=readonly", "./tools/starter"],
      {
        cwd: root,
        encoding: "utf8",
        env: { ...process.env, GOWORK: "off" },
      },
    ).trim();
    const worker =
      (await read(goroot, "lib/wasm/wasm_exec.js")) +
      "\n" +
      "const lockedModules=" +
      JSON.stringify(modules) +
      ";\n" +
      (await read(app, "worker.js"));
    const result = await build({
      entryPoints: [join(app, "starter.js")],
      bundle: true,
      format: "iife",
      write: false,
      define: {
        STARTER_WORKER: JSON.stringify(worker),
        STARTER_MODULE: JSON.stringify(starterModule),
        RESERVED_MODULES: JSON.stringify(
          (await read(root, "internal/scaffold/reserved-modules.txt"))
            .trim()
            .split(/\s+/),
        ),
      },
      target: "es2022",
      charset: "utf8",
      minify: true,
    });
    const js = result.outputFiles[0].text;
    const css = [
      await read(web, "studio.css"),
      await read(web, "onboarding.css"),
      await read(app, "starter.css"),
    ].join("\n");
    if (/<\/(?:script|style)/i.test(js + css))
      throw Error("Invalid inline content");
    const values = {
      APP: js,
      CLI: starterModule,
      CSS: css,
      WASM: packed.toString("base64"),
      NOTICES: await notices(goroot),
      ICON:
        "data:image/svg+xml;base64," +
        Buffer.from(await read(web, "hatch.svg")).toString("base64"),
      CSP: `default-src 'none'; script-src ${hash(js)} 'wasm-unsafe-eval'; worker-src data:; style-src ${hash(css)}; img-src data:; connect-src 'none'; form-action 'none'; base-uri 'none'`,
    };
    const page = (await read(app, "index.html")).replace(
      /%%([A-Z]+)%%/g,
      (_, name) => {
        if (!values[name]) throw Error("Unknown placeholder " + name);
        return values[name];
      },
    );
    await writeFile(destination, page, { flag: "wx" });
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
}

if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(process.argv[1]).href
) {
  const out = process.argv[2] || "hatch-start.html";
  if (!out.endsWith(".html")) throw Error("Choose a new .html file.");
  await buildStarter(out);
  console.log("Created " + resolve(out));
}

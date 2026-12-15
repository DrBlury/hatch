// Run npm ci in tests/browser and install its Chromium. From the Hatch root:
//   node tools/banner/export.mjs /tmp/hatch.glb
// Supply an unused filename and optionally the path to another checkout.
import { execFileSync } from "node:child_process";
import { writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { resolve } from "node:path";
import { makeGLB } from "./glb.mjs";

const output = process.argv[2];
if (!output?.endsWith(".glb")) throw Error("Supply a new .glb output path");
const root = resolve(process.argv[3] ?? ".");
const { chromium } = createRequire(resolve(root, "tests/browser/package.json"))("playwright");
const art = JSON.parse(
  execFileSync("go", ["run", "-mod=readonly", "./tools/banner", "1"], { cwd: root }),
);
const tau = Math.PI * 2;
const duration = 5,
  fps = 24;
const times = Array.from({ length: duration * fps + 1 }, (_, i) => i / fps);
// Match the banner's terminal aspect ratio and scale to two units across.
const radius = 15.3,
  height = 8.05;
const aspect = (9.95 * 48) / 36 / ((5.9 * 108) / 42);
const model = makeGLB("Hatch", [1 / radius, aspect / radius, 1 / radius], times);

// Bake the banner's palette and glyphs into unlit portions of the materials.
function textures({ frame, ink, radius, height }) {
  const canvas = document.createElement("canvas");
  const g = canvas.getContext("2d", { alpha: false });
  function surface(w, h, background) {
    canvas.width = w;
    canvas.height = h;
    g.fillStyle = background;
    g.fillRect(0, 0, w, h);
    g.font = "bold 11.2px Menlo, monospace";
  }
  function glyph(c, x, y, shade) {
    g.shadowColor = shade >= 11 ? "#ff9b35" : "#f94f05";
    g.shadowBlur = shade >= 11 ? 32 : shade >= 8 ? 15 : 0;
    g.fillStyle = ink[shade];
    g.fillText(c, x, y);
  }
  // Lay glyphs along parallels to avoid a texture seam or pinched lettering
  // at the poles. Use the same copper band, analytic normal and key light as
  // brand.Frame.dome, continuing the surface around the far side.
  function enamel() {
    surface(2048, 2048, "#151116");
    const rows = 17;
    for (let i = 0; i < rows; i++) {
      const t = (i + 0.5) / rows;
      const h = Math.sin((t * Math.PI) / 2),
        r = Math.cos((t * Math.PI) / 2);
      const size = 1024 * (1 - t),
        count = Math.round(244 * r);
      for (let j = 0; j < count; j++) {
        const a = (Math.PI * 2 * j) / count;
        const x = Math.sin(a) * r,
          z = Math.cos(a) * r;
        const ny = (h * radius) / height;
        const light = (-0.68 * x + 0.4 * ny + 0.55 * Math.abs(z)) / Math.hypot(x, ny, z);
        const k = Math.max(
          0,
          Math.min(6, Math.floor(7 * (0.26 + 0.52 * light + 0.09 * Math.cos(9 * a)))),
        );
        const copper = Math.abs(x - 0.44 + 0.2 * h * h) < 0.086;
        g.save();
        g.translate(1024 + Math.sin(a) * size, 1024 + Math.cos(a) * size);
        g.rotate(-a);
        g.scale((2 * Math.PI * size) / count / 5.9, 1024 / rows / 9.95);
        glyph(
          copper ? "/" : ".:+x#%@"[k],
          -3,
          3.8,
          copper ? Math.round(9 + 2 * h) : Math.max(1, k),
        );
        g.restore();
      }
    }
    return canvas.toDataURL("image/jpeg", 0.9);
  }
  // Read the radial sequence of glyphs along the lid's equator in Go.
  // Resample the profile on a denser grid so it holds up from above too.
  function inlay() {
    // Match the projected aspect of the tilted disk to keep its mipmaps
    // sharp in a front view, even without anisotropic filtering.
    surface(2048, 512, "#151116");
    const [chars, shades] = frame[Math.floor((8.1 * frame.length) / 36)];
    const cols = 79,
      rows = 13;
    g.scale(1, 0.25);
    const glow = g.createRadialGradient(1024, 1024, 0, 1024, 1024, 945);
    glow.addColorStop(0, "#a13e0c");
    glow.addColorStop(0.4, "#491f11");
    glow.addColorStop(1, "#151116");
    g.fillStyle = glow;
    g.fillRect(0, 0, 2048, 2048);
    g.scale(2048 / (cols * 5.9), 2048 / (rows * 9.95));
    for (let j = 0; j < rows; j++)
      for (let i = 0; i < cols; i++) {
        const x = ((i + 0.5) * 2) / cols - 1,
          z = ((j + 0.5) * 2) / rows - 1;
        const r = Math.hypot(x, z);
        if (r >= 1) continue;
        const column = Math.floor(chars.length * (0.5 + ((x < 0 ? -1 : 1) * r * radius) / 42));
        glyph(chars[column], i * 5.9, j * 9.95 + 8.8, parseInt(shades[column], 16));
      }
    return canvas.toDataURL("image/jpeg", 0.94);
  }
  function panel(cap) {
    surface(512, cap ? 256 : 512, "#4d190a");
    g.scale(canvas.width / (21 * 5.9), canvas.height / (11 * 9.95));
    const glow = g.createRadialGradient(62, 55, 0, 62, 55, 76);
    glow.addColorStop(0, cap ? "#b84d0e" : "#882e08");
    glow.addColorStop(1, "#4d190a");
    g.fillStyle = glow;
    g.fillRect(0, 0, 124, 110);
    for (let row = 0; row < 11; row++)
      for (let col = 0; col < 21; col++) {
        const x = ((col + 0.5) * 2) / 21 - 1,
          y = ((row + 0.5) * 2) / 11 - 1;
        let c = ":",
          shade = 9;
        if (Math.abs(x) > 0.87 || Math.abs(y) > 0.86) {
          c = "#";
          shade = cap ? 12 : Math.round(11 - y);
        } else if (cap) {
          c = "%";
          shade = 11;
        } else if (Math.abs(y) < 0.46 && Math.abs(x + 0.8 * Math.abs(y) + 0.2) < 0.13) {
          c = "@";
          shade = 13;
        } else if (y > 0.25 && y < 0.48 && x > 0.04 && x < 0.65) {
          c = "_";
          shade = 13;
        }
        glyph(c, col * 5.9, row * 9.95 + 8.8, shade);
      }
    return canvas.toDataURL("image/jpeg", 0.945);
  }
  return [enamel(), inlay(), panel(false), panel(true)];
}

const browser = await chromium.launch();
let maps;
try {
  const page = await browser.newPage();
  maps = await page.evaluate(textures, { frame: art.Frames[0], ink: art.Palette, radius, height });
} finally {
  await browser.close();
}
const shell = model.material("Copper inlay", maps[0]);
const rim = model.material("Amber lens", maps[1]);
const prompt = model.material("Command prompt", maps[2]);
const cap = model.material("Amber lattice", maps[3]);

function unit(p) {
  const length = Math.hypot(...p);
  return p.map((n) => n / length);
}
function mesh(material) {
  const positions = [],
    normals = [],
    uvs = [],
    indices = [];
  function vertex(pos, n, uv) {
    positions.push(...pos);
    normals.push(...unit(n));
    uvs.push(...uv);
    return positions.length / 3 - 1;
  }
  return { positions, normals, uvs, indices, material, vertex };
}

// Two solid half ellipsoids. In glTF, +Y points up, +Z faces the viewer.
// Each cut disk has its own material, normals and planar projection.
function dome(sign) {
  const piece = mesh(shell),
    disk = mesh(rim),
    segments = 128,
    rows = 40;
  function point(t, angle) {
    const r = radius * Math.cos((t * Math.PI) / 2),
      y = sign * height * Math.sin((t * Math.PI) / 2);
    const u = Math.sin(angle),
      v = Math.cos(angle);
    const x = r * u,
      z = r * v;
    const normal = [x / (radius * radius), y / (height * height), z / (radius * radius)];
    return piece.vertex([x, y, z], normal, [0.5 + (u * (1 - t)) / 2, 0.5 + (v * (1 - t)) / 2]);
  }
  function triangle(part, a, b, c) {
    if (sign === 1) part.indices.push(a, b, c);
    else part.indices.push(a, c, b);
  }
  for (let j = 0; j < rows; j++) {
    for (let i = 0; i < segments; i++) point(j / rows, (tau * i) / segments);
  }
  const top = point(1, 0);
  const hub = disk.vertex([0, 0, 0], [0, -sign, 0], [0.5, 0.5]);
  for (let i = 0; i < segments; i++) {
    const x = Math.sin((tau * i) / segments),
      z = Math.cos((tau * i) / segments);
    disk.vertex([radius * x, 0, radius * z], [0, -sign, 0], [0.5 + x / 2, 0.5 - (sign * z) / 2]);
  }
  for (let i = 0; i < segments; i++) {
    const next = (i + 1) % segments;
    for (let j = 0; j < rows; j++) {
      const a = j * segments + i,
        b = j * segments + next;
      if (j === rows - 1) triangle(piece, a, b, top);
      else {
        triangle(piece, a, b, a + segments);
        triangle(piece, b, b + segments, a + segments);
      }
    }
    triangle(disk, hub, hub + 1 + next, hub + 1 + i);
  }
  return [piece, disk];
}

// Round only the outer edges of a true six-sided command block. Print a
// complete prompt on every upright face so a viewer can orbit the mesh.
function block() {
  const sides = mesh(prompt),
    ends = mesh(cap),
    half = 4.13,
    edge = half - 0.15;
  const steps = [-half, -half + 0.07, -edge, edge, half - 0.07, half];
  function face(piece, N, U, V) {
    const start = piece.positions.length / 3,
      size = steps.length;
    for (const v of steps)
      for (const u of steps) {
        const p = N.map((n, k) => half * n + U[k] * u + V[k] * v);
        const core = p.map((x) => Math.max(-edge, Math.min(edge, x)));
        const n = unit(p.map((x, k) => x - core[k]));
        piece.vertex(
          core.map((x, k) => x + n[k] * (half - edge)),
          n,
          [0.5 + u / (2 * half), 0.5 - v / (2 * half)],
        );
      }
    for (let i = 0; i < size - 1; i++)
      for (let j = 0; j < size - 1; j++) {
        const a = start + i * size + j,
          b = a + size;
        piece.indices.push(a, a + 1, b, b, a + 1, b + 1);
      }
  }
  for (const s of [-1, 1]) {
    face(sides, [0, 0, s], [s, 0, 0], [0, 1, 0]);
    face(sides, [s, 0, 0], [0, 0, -s], [0, 1, 0]);
    face(ends, [0, s, 0], [1, 0, 0], [0, 0, -s]);
  }
  return [sides, ends];
}

// Mirror internal/brand.NewFrame. The last key closes the five-second loop.
// The cube's local yaw precedes its pitch about the horizontal screen axis.
const cycle = times.map((t) => (t * tau) / duration);
for (const sign of [1, -1]) {
  model.part(
    sign === 1 ? "Lid" : "Base",
    dome(sign),
    cycle.map((a) => {
      const open = (1 - Math.cos(a)) * 0.5;
      const tilt = (-sign * (0.225 + open * 0.045)) / 2;
      return {
        translation: [0, sign * (9.9 + open * (sign === 1 ? 1.1 : 0.9)), 0],
        rotation: [Math.sin(tilt), 0, 0, Math.cos(tilt)],
      };
    }),
  );
}
model.part(
  "Command",
  block(),
  cycle.map((a) => {
    const x = (0.28 + 0.1 * Math.sin(a)) / 2,
      y = (a - 0.16 * Math.sin(4 * a) - 0.21) / 2;
    return {
      translation: [0, -0.76 * Math.cos(a), 0],
      rotation: [
        Math.sin(x) * Math.cos(y),
        Math.cos(x) * Math.sin(y),
        Math.sin(x) * Math.sin(y),
        Math.cos(x) * Math.cos(y),
      ],
    };
  }),
);
await writeFile(output, model.binary(), { flag: "wx" });
console.log("Created", output);

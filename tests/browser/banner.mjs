// Render original ASCII frames in Chromium. Use an empty output directory.
// Run npm ci in tests/browser before rendering. See tools/banner/README.md.
import { chromium } from "playwright";
import { execFileSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import path from "node:path";

const destination = process.argv[2];
if (!destination) throw Error("Supply a frame directory");
const count = Number(process.argv[3] ?? 100);
const art = JSON.parse(
  execFileSync("go", ["run", "./tools/banner", String(count)], {
    maxBuffer: 24e6,
  }),
);
await mkdir(destination, { recursive: true });
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  await page.setContent('<canvas width="1500" height="600"></canvas>');
  for (const [index, frame] of art.Frames.entries()) {
    const encoded = await page.evaluate(
      ({ frame, letters, palette, time }) => {
        const canvas = document.querySelector("canvas");
        const g = canvas.getContext("2d", { alpha: false });
        const tau = 2 * Math.PI;
        const f = time * tau;
        let seed = 105;
        const rand = () =>
          (seed = (seed * 1664525 + 1013904223) >>> 0) / 4294967296;
        function glow(x, y, r, ink) {
          const light = g.createRadialGradient(x, y, 0, x, y, r);
          light.addColorStop(0, ink);
          light.addColorStop(1, "transparent");
          g.fillStyle = light;
          g.fillRect(x - r, y - r, 2 * r, 2 * r);
        }
        function text(s, x, y, tone, size = 13) {
          g.font = "bold " + size + "px Menlo, monospace";
          g.fillStyle = tone;
          g.fillText(s, x, y);
        }
        g.fillStyle = "#0d0e16";
        g.fillRect(0, 0, 1500, 600);
        glow(640, -220, 900, "#242027");
        glow(1160, 290, 580, "#39211b");
        glow(1100, 300, 330, "#441e16");
        // Quiet dot matrix with a sparse registration grid.
        for (let y = 20; y < 600; y += 20)
          for (let x = 10; x < 1500; x += 20) {
            g.fillStyle = "rgba(255,230,200," + (rand() * 0.07 + 0.035) + ")";
            g.fillRect(x, y, 1.3, 1.3);
          }
        for (let x = 110; x < 1500; x += 240)
          for (const y of [80, 520]) {
            text("+", x, y, "#5b4641", 12);
          }

        // Each square in the five-letter mask holds two terminal characters.
        const ox = 85,
          oy = 208,
          p = 16.5;
        const glyphs = ["H", "a", "t", "c", "h"];
        const wave = (time * 1.6 - 0.23) * 900;
        for (let shift = 12; shift > 0; shift--) {
          g.fillStyle =
            shift === 12 ? "#ec762e" : shift > 4 ? "#74361f" : "#ae5c32";
          for (let y = 0; y < letters.length; y++)
            for (let x = 0; x < letters[y].length; x++) {
              if (letters[y][x] === "#")
                g.fillRect(
                  ox + x * p - shift / 2,
                  oy + y * p + shift,
                  p + 0.2,
                  p + 0.2,
                );
            }
        }
        for (let y = 0; y < letters.length; y++) {
          for (let x = 0; x < letters[y].length; x++) {
            if (letters[y][x] !== "#") continue;
            const px = ox + x * p,
              py = oy + y * p;
            const active = wave - (px + 0.5 * py - ox - 100);
            const shine = Math.exp(-((active - 15) ** 2) / 2200);
            const trail = Math.exp(-((active - 86) ** 2) / 2600);
            const tone = `rgb(255,${249 - y * 2.7 - trail * 104 + shine * 12},${219 - y * 5 - trail * 87 + shine * 26})`;
            g.fillStyle = `rgb(${176 - y * 4.4 + shine * 58},${137 - y * 6 + shine * 25 - trail * 46},${114 - y * 8 + shine * 8 - trail * 30})`;
            g.fillRect(px, py, p + 0.12, p + 0.12);
            for (let q = 0; q < 2; q++) {
              const c =
                glyphs[x < 9 ? 0 : x < 18 ? 1 : x < 26 ? 2 : x < 35 ? 3 : 4];
              text(c, px + (q * p) / 2 - 0.3, py + 13.5, tone, 13.4);
            }
          }
        }
        const cursor = 0.78 + 0.22 * Math.cos(f * 3);
        g.globalAlpha = cursor;
        glow(823, 374, 60, "#b64d1a");
        g.fillStyle = "#ff873b";
        g.fillRect(806, oy + 9 * p, 34, p + 10);
        g.globalAlpha = 1;
        // A column of rising bits lands in the prompt when the shell opens.
        for (let i = 0; i < 11; i++) {
          const p = (time + i * 0.37) % 1;
          const x = 1130 + Math.cos(5.3 * i) * 60 * (1 - 0.4 * p);
          text(
            i % 2 ? "1" : "0",
            x,
            408 - 202 * p,
            "rgba(255,172,80," + 0.5 * Math.sin(Math.PI * p) ** 2 + ")",
            11,
          );
        }

        // Each character is sampled from the 3D shell, rim or core.
        const sx = 5.9,
          sy = 9.95,
          cx = 1130,
          cy = 303;
        const a = time * tau;
        glow(cx, cy, 177, "rgba(255,90,8," + (0.4 + 0.09 * Math.sin(f)) + ")");
        for (let i = 0; i < 54; i++) {
          const theta = rand() * tau,
            dx = Math.sin(theta) * (236 + 95 * rand()),
            dy = Math.cos(theta) * (215 + 67 * rand());
          if (
            (cx + dx < 856 && Math.abs(dy) < 112) ||
            (Math.abs(dx) < 237 && Math.abs(dy) < 235)
          )
            continue;
          const drift = time + rand();
          const v = 0.5 + 0.5 * Math.sin(drift * tau);
          text(
            ["+", "*", ".", ".", ":"][i % 5],
            cx + dx,
            cy + dy - 5 * Math.cos(a + i),
            "rgba(255,157,60," + (0.25 + 0.58 * v) + ")",
            11 + 4 * v,
          );
        }
        for (let row = 0; row < frame.length; row++) {
          const [characters, shades] = frame[row];
          for (let i = 0; i < characters.length; i++) {
            const c = characters[i];
            if (c === " ") continue;
            const shade = parseInt(shades[i], 16);
            const x = cx + sx * (i - characters.length / 2),
              y = cy + sy * (row - frame.length / 2);
            if (shade >= 8) {
              g.shadowColor = shade >= 11 ? "#ff9b35" : "#f94f05";
              g.shadowBlur = shade >= 11 ? 9 : 4;
            }
            text(c, x, y + 8.8, palette[shade], 11.2);
            g.shadowBlur = 0;
          }
        }
        return canvas.toDataURL("image/png").split(",")[1];
      },
      {
        frame,
        letters: art.Letters,
        palette: art.Palette,
        time: index / count,
      },
    );
    await writeFile(
      path.join(destination, String(index).padStart(4, "0") + ".png"),
      Buffer.from(encoded, "base64"),
      { flag: "wx" },
    );
  }
} finally {
  await browser.close();
}

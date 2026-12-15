# From the terminal to a five-second film

[internal/brand](../../internal/brand) casts orthographic rays through two sliced ellipsoids and an oriented box. The CLI samples two vertical pixels per character and keeps a readable prompt. The 42-pixel mask supplies the lettering. The browser renderer samples the model at higher resolution, draws lit ASCII characters and adds reflected light. The terminal runs without Chromium or Node.

## Render from a checkout

Use a Go toolchain, Node 22+, Chromium from Playwright and FFmpeg. Run from the repository root. The renderer uses Menlo with the system monospace fallback. Font metrics may differ across machines.

```sh
(cd tests/browser && npm ci --ignore-scripts && npx playwright install chromium)
out="$(mktemp -d)"
node tests/browser/banner.mjs "$out/frames" 120
ffmpeg -v error -framerate 24 -i "$out/frames/%04d.png" \
  -filter_complex "[0:v]fps=20,scale=1200:480:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
  -loop 0 "$out/banner.gif"
ffmpeg -v error -framerate 24 -i "$out/frames/%04d.png" \
  -c:v libx264 -crf 15 -preset slow -an -pix_fmt yuv420p -movflags +faststart "$out/hatch.mp4"
ffmpeg -v error -i "$out/frames/0000.png" -frames:v 1 -q:v 2 "$out/banner.jpg"
node tools/banner/export.mjs "$out/hatch.glb"
```

The GLB exporter builds a separate animated mesh for 3D viewers. Lighting, bloom and materials depend on the viewer. The exported clip closes at exactly five seconds. The film omits a duplicate final frame to avoid a pause at the seam.

Inspect the full loop and the still before replacing [README artwork](../../assets). Run `go test ./internal/brand ./internal/ui` for geometry, background palettes, ASCII fallback and readable prompt coverage. Use `hatch --no-motion` to keep the terminal still and `NO_COLOR=1 hatch` to inspect the plain mark.

// Command banner samples the same artwork as the TUI at a higher density.
// Run node tests/browser/banner.mjs <empty-directory> from the repository root.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/drblury/hatch/internal/brand"
)

const cols, rows = 108, 48

type image struct {
	Letters []string
	Palette []string
	Frames  [][rows][2]string
}

func main() {
	count := 1
	if len(os.Args) > 1 {
		n, err := strconv.Atoi(os.Args[1])
		if err != nil || n < 1 || n > 240 {
			panic("use 1 to 240 frames")
		}
		count = n
	}
	render := image{Letters: brand.Mask[:], Palette: brand.Dark[:]}
	for f := range count {
		var frame [rows][2]string
		model := brand.NewFrame(float64(f) / float64(count))
		for y := range rows {
			var text, palette [cols]byte
			for x := range cols {
				cell := model.Sample((float64(x)+.5)*42/cols, (float64(y)+.5)*36/rows)
				if cell.Char == 0 {
					cell.Char = ' '
				}
				text[x] = cell.Char
				palette[x] = "0123456789abcd"[cell.Shade]
			}
			frame[y] = [2]string{string(text[:]), string(palette[:])}
		}
		render.Frames = append(render.Frames, frame)
	}
	if err := json.NewEncoder(os.Stdout).Encode(render); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

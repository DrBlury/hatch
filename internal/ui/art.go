package ui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/brand"
	"github.com/muesli/termenv"
)

// Keep the word readable through the whole animation. A subtle amber glint
// crosses the lettering and settles at the terminal cursor.
func wordmark(phase int) []string {
	var rows []string
	plain := lipgloss.ColorProfile() == termenv.Ascii
	for y := 0; y < len(brand.Mask); y += 2 {
		var row artRow
		for x := range len(brand.Mask[y]) {
			i := 0
			if brand.Mask[y][x] == '#' {
				i += 2
			}
			if brand.Mask[y+1][x] == '#' {
				i++
			}
			if i == 0 {
				row.add(' ', 0, 0)
				continue
			}
			if plain {
				row.add('#', 0, 0)
				continue
			}
			shade := 6
			switch phase%60 - x - y/2 {
			case 6, 7:
				shade = 10
			case 4, 5, 8, 9:
				shade = 12
			}
			row.add([]rune(" ▄▀█")[i], shade, 0)
		}
		if y == len(brand.Mask)-2 {
			if plain {
				row.add(' ', 0, 0)
				row.add('_', 0, 0)
			} else {
				shade := 10
				if phase%12 > 8 {
					shade = 8
				}
				row.add(' ', 0, 0)
				row.add('▄', shade, 0)
			}
		}
		row.flush()
		rows = append(rows, row.line.String())
	}
	return rows
}

// A short row of half blocks can include hundreds of colour changes. Coalesce
// adjacent pixels with the same paint into one run before adding ANSI codes.
type artRow struct {
	line, run strings.Builder
	fg, bg    int
}

func (r *artRow) flush() {
	if r.run.Len() == 0 {
		return
	}
	text := r.run.String()
	if r.fg != 0 {
		color := func(i int) lipgloss.AdaptiveColor {
			return lipgloss.AdaptiveColor{Dark: brand.Dark[i], Light: brand.Light[i]}
		}
		style := lipgloss.NewStyle().Foreground(color(r.fg))
		if r.bg != 0 {
			style = style.Background(color(r.bg))
		}
		text = style.Render(text)
	}
	r.line.WriteString(text)
	r.run.Reset()
}

func (r *artRow) add(c rune, fg, bg int) {
	if r.fg != fg || r.bg != bg {
		r.flush()
		r.fg, r.bg = fg, bg
	}
	r.run.WriteRune(c)
}

// Each terminal cell carries two samples, preserving the rim and making
// the prompt readable even in an 18-line panel. NO_COLOR uses ASCII only.
func capsule(phase int) []string {
	const cols, rows = 42, 18
	plain := lipgloss.ColorProfile() == termenv.Ascii
	t := float64(phase%40) / 40
	model := brand.NewFrame(t)
	out := make([]string, rows)
	for y := range rows {
		var row artRow
		for x := 0; x < cols; x++ {
			top := model.Sample(float64(x)+.5, float64(y*2)+.5)
			bottom := model.Sample(float64(x)+.5, float64(y*2)+1.5)
			if top.Shade == 0 && bottom.Shade == 0 {
				spark := model.Spark(x, y)
				if spark == 0 {
					row.add(' ', 0, 0)
				} else if plain {
					row.add(rune(spark), 0, 0)
				} else {
					row.add(rune(spark), 10, 0)
				}
				continue
			}
			if x >= 18 && x < 23 && y == 9+int(math.Round(.6*math.Cos(t*math.Pi*2))) {
				// A real >_ at this scale is more readable than five-pixel lettering.
				if plain {
					row.add(rune(" >_  "[x-18]), 0, 0)
				} else {
					row.flush()
					row.line.WriteString(lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("#FF913D")).Foreground(lipgloss.Color("#34201F")).Render(" >_  "))
					x += 4
				}
				continue
			}
			if plain {
				if top.Char == 0 {
					top = bottom
				}
				row.add(rune(top.Char), 0, 0)
				continue
			}
			fg, bg := top.Shade, bottom.Shade
			if fg == 13 {
				fg = 10
			}
			if bg == 13 {
				bg = 10
			}
			switch fg {
			case 0:
				row.add('▄', bg, 0)
			case bg:
				row.add('█', fg, 0)
			default:
				row.add('▀', fg, bg)
			}
		}
		row.flush()
		out[y] = row.line.String()
	}
	return out
}

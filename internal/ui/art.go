package ui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Two vertical pixels per cell keep the little terminal capsule proportional.
// All artwork is drawn from geometry, so the shell and core can move separately.
func capsule(phase int) []string {
	if lipgloss.ColorProfile() == termenv.Ascii {
		return []string{
			"            ________", "         .-'        '-.", "       .'          /   '.", "      /___________/______\\",
			"      (__________________)", "                ·", "             ┌────┐", "             │ >_ │", "             └────┘",
			"                ·", "      .------------------.", "      (__________________)", "       '._          _.'", "          '--------'",
		}
	}
	const w, h = 42, 36
	var img [h][w]uint8
	colors := []lipgloss.AdaptiveColor{
		{}, {Dark: "#2C292B", Light: "#EAE0D7"}, {Dark: "#544C48", Light: "#E0CFC3"},
		{Dark: "#8D8580", Light: "#B0A398"}, {Dark: "#C0B9AF", Light: "#998D83"},
		{Dark: "#E8E2D9", Light: "#665E59"}, {Dark: "#FFF8EC", Light: "#373537"},
		{Dark: "#633018", Light: "#FFDEC2"}, {Dark: "#AC4816", Light: "#FFBE84"},
		{Dark: "#EF6111", Light: "#F47C32"}, {Dark: "#FF8628", Light: "#D8570C"},
		{Dark: "#FFB052", Light: "#BE4407"}, {Dark: "#FFE4A9", Light: "#F58424"},
		{Dark: "#FFFFED", Light: "#FFFDE0"},
	}
	put := func(x, y int, c uint8) {
		if x >= 0 && x < w && y >= 0 && y < h {
			img[y][x] = c
		}
	}
	angle := float64(phase) * math.Pi / 12
	lift := int(math.Round(math.Sin(angle)))
	for i, p := range [][2]int{{3, 11}, {8, 17}, {35, 16}, {37, 9}, {30, 3}, {6, 28}, {32, 31}, {12, 5}, {29, 22}, {11, 23}} {
		color := uint8(2)
		if (phase+i*3)%17 < 5 {
			color = 9
		}
		put(p[0], p[1], color)
		if (phase+i*3)%29 < 3 {
			for _, d := range []int{-1, 1} {
				put(p[0]+d, p[1], 8)
				put(p[0], p[1]+d, 8)
			}
			put(p[0], p[1], 12)
		}
	}
	for half, y0 := range []int{7 - lift, 28 + lift} {
		direction := 1
		if half == 0 {
			direction = -1
		}
		for dy := 0; dy <= 7; dy++ {
			for dx := -14; dx <= 14; dx++ {
				if math.Pow(float64(dx)/14.5, 2)+math.Pow(float64(dy)/7.6, 2) > 1 {
					continue
				}
				shade := max(1, min(6, 4+(dy-dx)/5-half))
				if dx > 5-dy/3 && dx < 8-dy/3 {
					shade = 10
				}
				put(20+dx, y0+direction*dy, uint8(shade))
			}
		}
		for dy := -4; dy <= 4; dy++ {
			for dx := -14; dx <= 14; dx++ {
				r := math.Pow(float64(dx)/14.5, 2) + math.Pow(float64(dy)/3.7, 2)
				if r > 1 {
					continue
				}
				var shade int
				switch {
				case r > 0.8:
					shade = 4 - dx/7
				case r > 0.67:
					shade = 2
				case r > 0.53:
					shade = 8 + half
				case r > 0.42:
					shade = 7
				case r > 0.2:
					shade = 10 + half
				case r > 0.11:
					shade = 8
				default:
					shade = 12
				}
				put(20+dx, y0+dy, uint8(shade))
			}
		}
	}
	// The glowing core floats independently of the two halves.
	mid := 17 + int(math.Round(math.Sin(angle+0.9)))
	for dx := -5; dx <= 5; dx++ {
		slope := int(math.Round(float64(abs(dx)) * 0.4))
		for dy := -5 + slope; dy <= 5-slope; dy++ {
			shade := 10
			if dx > 2 {
				shade = 9
			}
			if dy <= -1-slope {
				shade = 11
			}
			if dy == -5+slope || dx == -5 {
				shade = 12
			}
			if dy == 5-slope {
				shade = 8
			}
			put(20+dx, mid+dy, uint8(shade))
		}
	}
	for _, p := range [][2]int{{-3, -1}, {-2, 0}, {-1, 1}, {-2, 2}, {-3, 3}, {1, 3}, {2, 3}, {3, 3}} {
		put(20+p[0], mid+p[1], 13)
	}
	var out []string
	for y := 0; y < h; y += 2 {
		var row strings.Builder
		for x := 0; x < w; {
			top, bottom := img[y][x], img[y+1][x]
			end := x + 1
			for end < w && top == img[y][end] && bottom == img[y+1][end] {
				end++
			}
			style := lipgloss.NewStyle()
			symbol := "▀"
			if top == 0 && bottom == 0 {
				symbol = " "
			} else if top == 0 {
				symbol = "▄"
				style = style.Foreground(colors[bottom])
			} else {
				style = style.Foreground(colors[top])
				if top == bottom {
					symbol = "█"
				} else if bottom != 0 {
					style = style.Background(colors[bottom])
				}
			}
			row.WriteString(style.Render(strings.Repeat(symbol, end-x)))
			x = end
		}
		out = append(out, row.String())
	}
	return out
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestHomeArtAcrossProfiles(t *testing.T) {
	initialProfile, initialDark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(initialProfile)
		lipgloss.SetHasDarkBackground(initialDark)
	})
	for _, p := range []struct {
		name    string
		profile termenv.Profile
		dark    bool
	}{
		{"no_color", termenv.Ascii, true},
		{"ansi", termenv.ANSI, false},
		{"dark", termenv.TrueColor, true},
		{"light", termenv.TrueColor, false},
	} {
		t.Run(p.name, func(t *testing.T) {
			lipgloss.SetColorProfile(p.profile)
			lipgloss.SetHasDarkBackground(p.dark)
			for i := range 40 {
				body, title := capsule(i), wordmark(i)
				if len(body) != 18 || len(title) != 5 {
					t.Fatal("unexpected mark height")
				}
				if n := strings.Count(ansi.Strip(strings.Join(body, "\n")), ">_"); n != 1 {
					t.Fatalf("frame %d has %d prompts", i, n)
				}
				for row, line := range append(body, title...) {
					want := 42
					if row == 22 {
						want += 2
					}
					if got := lipgloss.Width(line); got != want {
						t.Fatalf("frame %d row %d has width %d, want %d", i, row, got, want)
					}
					if p.profile == termenv.Ascii && strings.IndexFunc(line, func(c rune) bool { return c < 32 || c > 126 }) != -1 {
						t.Fatalf("non-ASCII row %q", line)
					}
				}
			}
			if strings.Join(capsule(0), "") != strings.Join(capsule(40), "") {
				t.Fatal("motion loop jumped")
			}
		})
	}
}

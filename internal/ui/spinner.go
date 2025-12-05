package ui

import (
	"fmt"
	"os"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/lipgloss"
)

type Spinner struct {
	spinner spinner.Model
	text    string
	done    bool
}

func NewSpinner(text string) *Spinner {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().
		Foreground(lipgloss.Color("205")).
		Bold(true)

	return &Spinner{
		spinner: s,
		text:    text,
	}
}

func (s *Spinner) Start() {
	s.done = false
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		frameIndex := 0

		for !s.done {
			select {
			case <-ticker.C:
				frame := frames[frameIndex%len(frames)]
				fmt.Fprintf(os.Stderr, "\r%s %s", frame, s.text)
				frameIndex++
			}
		}
	}()
}

func (s *Spinner) Stop() {
	s.done = true
	fmt.Fprintf(os.Stderr, "\r\033[K") // Clear line
}

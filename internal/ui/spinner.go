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
	stop    chan struct{}
	stopped chan struct{}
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
	if s.stop != nil {
		return
	}
	s.stop = make(chan struct{})
	s.stopped = make(chan struct{})
	go func() {
		defer close(s.stopped)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		frameIndex := 0

		for {
			select {
			case <-s.stop:
				return
			case <-ticker.C:
				frame := frames[frameIndex%len(frames)]
				fmt.Fprintf(os.Stderr, "\r%s %s", frame, s.text)
				frameIndex++
			}
		}
	}()
}

func (s *Spinner) Stop() {
	if s.stop == nil {
		return
	}
	close(s.stop)
	<-s.stopped
	s.stop = nil
	fmt.Fprintf(os.Stderr, "\r\033[K") // Clear line
}

package ui

import (
	"fmt"
	"os"
	"time"

	"github.com/charmbracelet/x/term"
)

type Spinner struct {
	text          string
	stop, stopped chan struct{}
}

func NewSpinner(text string) *Spinner { return &Spinner{text: text} }
func (s *Spinner) Start() {
	if s.stop != nil || !term.IsTerminal(os.Stderr.Fd()) || os.Getenv("TERM") == "dumb" || os.Getenv("HATCH_NO_MOTION") != "" {
		return
	}
	s.stop, s.stopped = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(s.stopped)
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		for i := 0; ; i++ {
			select {
			case <-s.stop:
				return
			case <-tick.C:
				fmt.Fprintf(os.Stderr, "\r  %s  %s", accent.Render(string(frames[i%len(frames)])), s.text)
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
	fmt.Fprint(os.Stderr, "\r\033[K")
}

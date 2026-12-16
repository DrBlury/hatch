package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/drblury/hatch/internal/dev"
	"github.com/drblury/hatch/internal/queues"
)

const sampleID = "01JGWYYHQWGBQX0A184W5QJB5V"

func consoleSample(t *testing.T, sample *dev.Example) *devScreen {
	t.Helper()
	d := &devScreen{ctx: t.Context(), width: 80, height: 22, still: true}
	d.Update(dev.Event{State: "running", Example: sample})
	return d
}

func consoleKey(d *devScreen, k string) tea.Cmd {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "pgdown":
		msg = tea.KeyMsg{Type: tea.KeyPgDown}
	}
	_, cmd := d.Update(msg)
	return cmd
}

func expectConsole(t *testing.T, d *devScreen, parts ...string) {
	t.Helper()
	v := d.View()
	assertBounds(t, v, d.width, d.height)
	for _, part := range parts {
		if !strings.Contains(ansi.Strip(v), part) {
			t.Fatalf("expected %q in\n%s", part, v)
		}
	}
}

func TestConsoleOpensCurrentExplorer(t *testing.T) {
	d := consoleSample(t, nil)
	if consoleKey(d, "o") != nil {
		t.Fatal("shortcut offered without an explorer")
	}
	checks, opens := 0, 0
	ready, fail := true, false
	explorer := &dev.Explorer{
		Ready: func(context.Context) bool { checks++; return ready },
		Open: func() error {
			if fail {
				return errors.New("private process details")
			}
			opens++
			return nil
		},
	}
	run := dev.Event{State: "running", Explorer: explorer}
	d.Update(run)
	expectConsole(t, d, "o API explorer")
	consoleKey(d, "/")
	if consoleKey(d, "o") != nil || d.filter != "o" {
		t.Fatal("intercepted filter")
	}
	consoleKey(d, "esc")
	d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o"), Paste: true})
	if d.checking {
		t.Fatal("pasted a browser command")
	}
	consoleKey(d, "tab")
	expectConsole(t, d, "Open the local API explorer")
	check := consoleKey(d, "o")
	if check == nil || consoleKey(d, "o") != nil || opens != 0 {
		t.Fatal("expected one check")
	}
	d.Update(check())
	expectConsole(t, d, "Opening the API explorer")
	if checks != 1 || opens != 1 {
		t.Fatal("wrong number of checks or opens")
	}
	ready = false
	d.Update(consoleKey(d, "o")())
	expectConsole(t, d, "Check the service and port")
	ready, fail = true, true
	d.Update(consoleKey(d, "o")())
	expectConsole(t, d, "Use tab")
	if strings.Contains(d.View(), "private") {
		t.Fatal("raw launcher error exposed")
	}
	fail = false
	late := consoleKey(d, "o")()
	d.Update(dev.Event{State: "building"})
	d.Update(late)
	if opens != 1 || consoleKey(d, "o") != nil {
		t.Fatal("used a stale explorer")
	}
	d.Update(run)
	d.width, d.height = 32, 12
	expectConsole(t, d, "o API")
	d.Update(tea.WindowSizeMsg{Width: 80, Height: 22})
	late = consoleKey(d, "o")()
	consoleKey(d, "r")
	d.Update(late)
	if opens != 1 {
		t.Fatal("opened during manual restart")
	}
}

func TestConsoleFirstRequest(t *testing.T) {
	calls := 0
	sample := &dev.Example{Method: "POST", Address: "127.0.0.1:8080", Path: "/x", Body: `{"units":1}`, Send: func(context.Context) dev.Outcome {
		calls++
		return dev.Outcome{Code: 202, RequestID: sampleID, Published: true}
	}}
	d := consoleSample(t, sample)
	expectConsole(t, d, "t test request")
	consoleKey(d, "/")
	consoleKey(d, "t")
	if d.panel != nil || d.filter != "t" {
		t.Fatal("t intercepted while searching")
	}
	consoleKey(d, "esc")
	d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t"), Paste: true})
	if d.panel != nil {
		t.Fatal("paste opened a request")
	}
	consoleKey(d, "tab")
	consoleKey(d, "t")
	expectConsole(t, d, "POST http://127.0.0.1:8080/x", `"units": 1`, "real request", "enter send once")
	consoleKey(d, "esc")
	if d.panel != nil || calls != 0 {
		t.Fatal("cancel")
	}
	consoleKey(d, "t")
	if _, cmd := d.Update(tea.KeyMsg{Type: tea.KeyEnter, Paste: true}); cmd != nil {
		t.Fatal("pasted enter sent")
	}
	send := consoleKey(d, "enter")
	if send == nil || consoleKey(d, "enter") != nil || calls != 0 {
		t.Fatal("dispatch")
	}
	expectConsole(t, d, "Sending once")
	d.Update(send())
	expectConsole(t, d, "HTTP 202", sampleID)
	if strings.Contains(d.View(), "f follow") || consoleKey(d, "enter") != nil || calls != 1 {
		t.Fatal("sent again or offered an unavailable dashboard")
	}
	consoleKey(d, "tab")
	expectConsole(t, d, "Local addresses")
	consoleKey(d, "t")
	send = consoleKey(d, "enter")
	reply := send()
	d.Update(dev.Event{State: "building"})
	if d.panel != nil || d.example != nil {
		t.Fatal("stale request on build")
	}
	d.Update(dev.Event{State: "running", Example: sample})
	consoleKey(d, "t")
	d.Update(reply)
	expectConsole(t, d, "enter send once")
}

func TestConsoleReviewBounds(t *testing.T) {
	sample := &dev.Example{Method: "POST", Address: "[::1]:54321", Path: "/" + strings.Repeat("x", 77), Body: `{"names":"` + strings.Repeat("entry", 132) + `"}`, Send: func(context.Context) dev.Outcome { return dev.Outcome{} }}
	d := consoleSample(t, sample)
	consoleKey(d, "t")
	for _, size := range [][2]int{{11, 4}, {29, 13}, {40, 14}, {43, 17}, {76, 17}, {80, 24}} {
		d.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		expectConsole(t, d)
		if d.fitsRequest() && len(sample.Body) > d.width*d.height {
			expectConsole(t, d, "review more")
		}
		if !strings.Contains(d.View(), "enter send once") && consoleKey(d, "enter") != nil {
			t.Fatal("incomplete preview sent")
		}
	}
	d.Update(tea.WindowSizeMsg{Width: 40, Height: 14})
	for i := 0; i < 20 && !strings.Contains(d.View(), "enter send once"); i++ {
		consoleKey(d, "pgdown")
	}
	expectConsole(t, d, "enter send once", "real request")
	if consoleKey(d, "enter") == nil {
		t.Fatal("could not send after reviewing the body")
	}
	for _, code := range []int{0, 200, 201, 202, 307, 400, 401, 403, 404, 409, 413, 503} {
		d.Update(requestResult{panel: d.panel, result: dev.Outcome{Code: code, RequestID: sampleID}})
		expectConsole(t, d, sampleID)
	}
}

func TestConsoleFirstFlow(t *testing.T) {
	requests, reads := 0, 0
	sample := &dev.Example{Method: "POST", Address: "127.0.0.1:9000", Path: "/rooms", Send: func(context.Context) dev.Outcome {
		requests++
		return dev.Outcome{Code: 201, RequestID: sampleID, Published: true}
	}, Read: func(ctx context.Context, id string) ([]queues.Step, error) {
		reads++
		if id != sampleID {
			t.Fatal("wrong request")
		}
		if reads > 1 {
			return nil, errors.New("do not show this raw error")
		}
		return []queues.Step{{Kind: "published", Topic: "rooms.a"}, {Kind: "failed", Topic: "audit.rooms"}, {Kind: "processed", Topic: "rooms.b", Handler: "prepare"}}, nil
	}}
	d := consoleSample(t, sample)
	consoleKey(d, "t")
	d.Update(consoleKey(d, "enter")())
	expectConsole(t, d, "f follow flow")
	if reads != 0 {
		t.Fatal("automatically contacted dashboard")
	}
	read := consoleKey(d, "f")
	if consoleKey(d, "f") != nil {
		t.Fatal("opened two polls")
	}
	first := read()
	if _, next := d.Update(first); next == nil {
		t.Fatal("no refresh")
	}
	for _, size := range [][2]int{{40, 14}, {56, 18}, {100, 32}} {
		d.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		expectConsole(t, d, "FAILED", "audit.rooms", "rooms.b", "3 observed")
	}
	previous := d.panel.watch.ctx
	consoleKey(d, "esc")
	if previous.Err() == nil {
		t.Fatal("poll still active")
	}
	d.Update(consoleKey(d, "f")())
	d.Update(first)
	expectConsole(t, d, "Read failed")
	if strings.Contains(d.View(), "raw error") || requests != 1 || reads != 2 {
		t.Fatal("unexpected response or repeat")
	}
	d.Update(dev.Event{State: "stopped"})
	if d.panel != nil || d.example != nil {
		t.Fatal("flow still visible")
	}
}

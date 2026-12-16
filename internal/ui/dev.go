package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/drblury/hatch/internal/dev"
)

type devLine struct{ stamp, level, message string }
type devScreen struct {
	ctx                          context.Context
	example                      *dev.Example
	explorer                     *dev.Explorer
	checking                     bool
	explorerNote                 string
	panel                        *requestPanel
	title, info, state           string
	links                        []dev.Link
	showLinks                    bool
	linkOffset                   int
	activity                     [16]int
	burst                        int
	events                       <-chan dev.Event
	restart                      chan struct{}
	width, height, offset, phase int
	lines, paused                []devLine
	filter                       string
	searching, still, errorsOnly bool
}
type devDone struct{}
type devTick struct{}
type explorerCheck struct {
	target *dev.Explorer
	ready  bool
}

// Develop owns the child process for the entire terminal session. Stop the
// child and wait for cleanup even if the terminal goes away unexpectedly.
func Develop(parent context.Context, opts dev.Options, title, info string, still bool) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream := make(chan dev.Event, 128)
	done := make(chan error, 1)
	restart := make(chan struct{}, 1)
	opts.Restart = restart
	program := &devScreen{ctx: ctx, title: title, info: info, width: 80, height: 24, state: "starting", events: stream, restart: restart, still: still || os.Getenv("HATCH_NO_MOTION") != ""}
	go func() {
		done <- dev.Run(ctx, opts, func(e dev.Event) {
			select {
			case stream <- e:
			case <-ctx.Done():
			}
		})
		close(stream)
	}()
	_, err := tea.NewProgram(program, tea.WithContext(parent), tea.WithAltScreen(), tea.WithOutput(os.Stderr), tea.WithInput(os.Stdin)).Run()
	cancel()
	if errors.Is(err, tea.ErrProgramKilled) && parent.Err() != nil {
		err = nil
	}
	return errors.Join(err, <-done)
}
func (d *devScreen) receive() tea.Msg {
	e, ok := <-d.events
	if !ok {
		return devDone{}
	}
	return e
}
func (d *devScreen) tick() tea.Cmd {
	if d.still {
		return nil
	}
	return tea.Tick(time.Millisecond*150, func(time.Time) tea.Msg { return devTick{} })
}
func (d *devScreen) Init() tea.Cmd { return tea.Batch(d.receive, d.tick()) }

func formatLog(e dev.Event) devLine {
	line := devLine{stamp: time.Now().Format(time.TimeOnly), level: "INFO", message: plain(ansi.Strip(e.Line))}
	if e.State != "" {
		line.level = "HATCH"
	}
	if e.IsError {
		line.level = "ERROR"
	}
	if len(e.Line) > 0 && e.Line[0] == '{' {
		var obj map[string]any
		if json.Unmarshal([]byte(e.Line), &obj) == nil {
			if s, ok := obj["msg"].(string); ok {
				line.message = plain(s)
				if level, ok := obj["level"].(string); ok {
					line.level = plain(level)
				}
				for _, key := range []string{"handler", "handler_name", "topic", "address", "status", "duration", "error", "id", "total_cents"} {
					if v, ok := obj[key]; ok {
						line.message += "  " + key + "=" + plain(fmt.Sprint(v))
					}
				}
			}
		}
	}
	return line
}
func (d *devScreen) filtered() []devLine {
	all := d.lines
	if d.paused != nil {
		all = d.paused
	}
	if !d.errorsOnly && d.filter == "" {
		return all
	}
	var out []devLine
	needle := strings.ToLower(d.filter)
	for _, line := range all {
		if d.errorsOnly && line.level != "ERROR" && line.level != "WARN" {
			continue
		}
		if strings.Contains(strings.ToLower(line.level+" "+line.message), needle) {
			out = append(out, line)
		}
	}
	return out
}
func (d *devScreen) pause() {
	if d.paused == nil {
		d.paused = append([]devLine{}, d.lines...)
	}
}
func (d *devScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		d.width, d.height = key.Width, key.Height
		if d.panel != nil {
			d.panel.offset = 0
		}
	case devDone:
		d.closeRequest()
		return d, tea.Quit
	case explorerCheck:
		// A rebuild, quit or new request can supersede an in-flight check.
		if d.explorer != key.target || !d.checking {
			return d, nil
		}
		d.checking = false
		switch {
		case !key.ready:
			d.explorerNote = "Check the service and port · tab links · o retry"
		case key.target.Open() != nil:
			d.explorerNote = "Use tab for the API explorer address"
		default:
			d.explorerNote = "Opening the API explorer · tab for the address"
		}
		return d, nil
	case flowReply:
		return d, d.updateFlow(key)
	case requestResult:
		if d.panel == key.panel && d.panel != nil {
			d.panel.cancel = nil
			d.panel.result = &key.result
		}
		return d, nil
	case devTick:
		d.phase++
		if d.phase%5 == 0 {
			copy(d.activity[:], d.activity[1:])
			d.activity[len(d.activity)-1], d.burst = d.burst, 0
		}
		return d, d.tick()
	case dev.Event:
		if key.State != "" {
			d.closeRequest()
			d.example = nil
			d.explorer, d.checking, d.explorerNote = nil, false, ""
			d.state = key.State
			if key.State == "running" {
				d.explorer = key.Explorer
			}
			if key.State == "running" && key.Example != nil && key.Example.Send != nil {
				d.example = key.Example
			}
			switch key.State {
			case "running", "stopped":
				d.links = key.Links
				d.linkOffset = 0
			}
		} else if !d.still {
			d.burst++
		}
		d.lines = append(d.lines, formatLog(key))
		if len(d.lines) > 500 {
			d.lines = d.lines[len(d.lines)-500:]
		}
		return d, d.receive
	case tea.KeyMsg:
		k := key.String()
		if key.Paste && !d.searching {
			return d, nil
		}
		if k == "ctrl+c" {
			d.checking = false
			d.closeRequest()
			return d, tea.Quit
		}
		if d.panel != nil {
			return d, d.requestKey(k)
		}
		if !d.searching && k == "o" && d.explorer != nil && d.state == "running" {
			if d.checking {
				return d, nil
			}
			target, ctx := d.explorer, d.ctx
			d.checking = true
			d.explorerNote = "Checking the local API explorer…"
			return d, func() tea.Msg { return explorerCheck{target: target, ready: target.Ready(ctx)} }
		}
		d.explorerNote = ""
		if !d.searching && k == "t" && d.example != nil && d.state == "running" {
			d.checking = false
			d.panel = &requestPanel{example: d.example}
			return d, nil
		}
		if !d.searching && key.Type == tea.KeyRunes && len(key.Runes) > 1 && !key.Paste {
			for _, r := range key.Runes {
				if _, cmd := d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}); cmd != nil {
					return d, cmd
				}
			}
			return d, nil
		}
		if d.searching {
			switch k {
			case "esc":
				d.filter = ""
				d.searching = false
			case "enter":
				d.searching = false
			case "ctrl+u":
				d.filter = ""
			case "backspace":
				r := []rune(d.filter)
				if len(r) > 0 {
					d.filter = string(r[:len(r)-1])
				}
			default:
				if key.Type == tea.KeyRunes || key.Type == tea.KeySpace {
					d.filter = appendQuery(d.filter, key)
				}
			}
			d.offset = 0
			return d, nil
		}
		if k == "tab" || k == "?" || k == "f1" || (k == "esc" && d.showLinks) {
			d.showLinks = !d.showLinks
			d.linkOffset = 0
			return d, nil
		}
		if d.showLinks && k != "q" && k != "r" {
			switch k {
			case "down", "j", "pgdown":
				d.linkOffset = min(max(0, len(d.linkLines())-max(1, d.height-9)), d.linkOffset+1)
			case "up", "k", "pgup":
				d.linkOffset = max(0, d.linkOffset-1)
			}
			return d, nil
		}
		switch k {
		case "q":
			d.checking = false
			return d, tea.Quit
		case "r":
			d.explorer, d.checking = nil, false
			d.example = nil
			select {
			case d.restart <- struct{}{}:
			default:
			}
			d.paused, d.offset = nil, 0
		case "p", " ":
			if d.paused == nil {
				d.pause()
			} else {
				d.paused, d.offset = nil, 0
			}
		case "esc":
			d.filter, d.errorsOnly, d.paused, d.offset = "", false, nil, 0
		case "c":
			d.lines, d.paused, d.offset = nil, nil, 0
		case "/":
			d.searching = true
		case "e":
			d.errorsOnly = !d.errorsOnly
			d.offset = 0
		case "up", "k", "pgup", "down", "j", "pgdown", "home", "end":
			d.pause()
			step := 1
			if k == "pgup" || k == "pgdown" {
				step = max(1, d.height-9)
			}
			count := len(d.filtered())
			switch k {
			case "home":
				d.offset = count
			case "end":
				d.offset = 0
			case "up", "k", "pgup":
				d.offset += step
			default:
				d.offset -= step
			}
			d.offset = max(0, min(max(0, count-max(1, d.height-9)), d.offset))
		}
	}
	return d, nil
}

func (d *devScreen) View() string {
	if d.panel != nil {
		return d.requestView()
	}
	if d.width < 24 || d.height < 10 {
		return trim("Resize · q stops", max(1, d.width-1))
	}
	w := d.width - 4
	n := d.height - 9
	status := mint.Render("● " + d.state)
	if d.state == "building" || d.state == "restarting" {
		status = accent.Render(string([]rune("◐◓◑◒")[d.phase%4]) + " " + d.state)
	} else if d.state != "running" {
		status = warn.Render("● " + d.state)
	}
	detail := muted.Render(trim(plain(d.info), w))
	if d.explorerNote != "" {
		detail = accent.Render(trim(d.explorerNote, w))
	}
	lines := []string{pair(accent.Render("◢██◤  Hatch")+faint.Render("  /  ")+strong.Render(plain(d.title)), status, w), detail, faint.Render(strings.Repeat("─", w))}
	if d.showLinks {
		list := d.linkLines()
		start := min(d.linkOffset, max(0, len(list)-n))
		lines = append(lines, strong.Render("Local addresses"), "")
		lines = append(lines, section(list[start:], w, n)...)
		lines = append(lines, "", faint.Render(strings.Repeat("─", w)), muted.Render(trim(d.requestHint("tab logs   ↑↓ scroll   r rebuild   q stop"), w)))
		return "  " + strings.Join(lines, "\n  ")
	}
	data := d.filtered()
	active := mint.Render("LIVE")
	if d.paused != nil {
		active = accent.Render("PAUSED")
	}
	filter := d.filter
	if d.searching {
		filter += "▌"
	}
	if filter != "" {
		active += muted.Render("   / ") + filter
	}
	if d.errorsOnly {
		active += "   " + warn.Render("warnings & errors")
	}
	lines = append(lines, pair(active, d.activityBar(w)+muted.Render(fmt.Sprintf("%d lines", len(data))), w), "")
	if len(data) == 0 {
		lines = append(lines, muted.Render(trim("No matching logs. Press Esc to reset.", w)))
	}
	end := max(0, len(data)-d.offset)
	start := max(0, end-n)
	for _, line := range data[start:end] {
		style := muted
		switch line.level {
		case "ERROR":
			style = warn
		case "HATCH", "WARN":
			style = accent
		case "INFO":
			style = mint
		}
		prefix := ""
		if w > 54 {
			prefix = muted.Render(line.stamp) + "  "
		}
		lines = append(lines, trim(prefix+style.Render(pad(line.level, 5))+"  "+line.message, w))
	}
	for len(lines) < n+5 {
		lines = append(lines, "")
	}
	hint := d.requestHint("q stop   r rebuild   tab links   p pause   / find   e errors   c clear   ↑↓ scroll")
	if d.paused != nil {
		hint = strings.Replace(hint, "p pause", "p resume", 1)
	}
	if d.searching {
		hint = "enter apply   esc clear"
	}
	lines = append(lines, "", faint.Render(strings.Repeat("─", w)), muted.Render(trim(hint, w)))
	return "  " + strings.Join(lines, "\n  ")
}

func (d *devScreen) requestHint(hint string) string {
	test, open := "t test request   ", "o API explorer   "
	if d.width < 52 {
		test, open = "t test  ", "o API  "
	}
	if d.explorer != nil {
		hint = open + hint
	}
	if d.example != nil {
		hint = test + hint
	}
	return hint
}

func (d *devScreen) linkLines() []string {
	var lines []string
	if len(d.links) == 0 {
		lines = append(lines, muted.Render("No local addresses to show yet."))
	}
	for _, link := range d.links {
		if d.width < 62 {
			lines = append(lines, accent.Render(link.Name), link.URL)
		} else {
			lines = append(lines, accent.Render(pad(link.Name, 20))+link.URL)
		}
	}
	lines = append(lines, "", strong.Render("Console controls"), "")
	if d.example != nil {
		lines = append(lines, accent.Render(pad("t", 14))+"Review a local request before sending")
	}
	if d.explorer != nil {
		lines = append(lines, accent.Render(pad("o", 14))+"Open the local API explorer")
	}
	for _, shortcut := range [][2]string{
		{"p or space", "Pause or resume the view"},
		{"↑↓  PgUp", "Scroll through the last 500 lines"},
		{"/  enter", "Find text and apply the filter"},
		{"e", "Show warnings and errors"},
		{"esc", "Reset filters and return to live logs"},
		{"c", "Clear the log buffer"},
		{"r", "Compile and restart the service"},
		{"q", "Stop the service and quit"},
	} {
		lines = append(lines, accent.Render(pad(shortcut[0], 14))+shortcut[1])
	}
	return lines
}

func (d *devScreen) activityBar(w int) string {
	if d.still || w < 66 || d.paused != nil || d.filter != "" || d.errorsOnly {
		return ""
	}
	var b strings.Builder
	bars := []rune("▁▂▃▄▅▆▇█")
	for _, count := range d.activity {
		switch {
		case count == 0:
			b.WriteString(faint.Render("·"))
		case count > 5:
			b.WriteString(accent.Render(string(bars[min(7, count)])))
		default:
			b.WriteString(mint.Render(string(bars[count])))
		}
	}
	return b.String() + "  "
}

package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/drblury/hatch/internal/queues"
)

type requestFlow struct {
	cancel                context.CancelFunc
	ctx                   context.Context
	end                   time.Time
	rows                  []queues.Step
	offset                int
	unavailable, finished bool
}

type flowReply struct {
	watch *requestFlow
	rows  []queues.Step
	ok    bool
}

func (p *requestPanel) canFollow() bool {
	return p.result != nil && p.result.Published && p.result.RequestID != "" && p.example.Read != nil
}

// Follow an acknowledged publication for a short window. Only one read is
// outstanding at a time. Each reply replaces the bounded snapshot.
func (d *devScreen) followRequest() tea.Cmd {
	p := d.panel
	if p.watch != nil && !p.watch.finished {
		return nil
	}
	ctx, cancel := context.WithTimeout(d.ctx, 15*time.Second)
	end, _ := ctx.Deadline()
	p.watch = &requestFlow{ctx: ctx, cancel: cancel, end: end}
	return p.readFlow(0)
}

func (p *requestPanel) readFlow(delay time.Duration) tea.Cmd {
	f, id, read := p.watch, p.result.RequestID, p.example.Read
	return func() tea.Msg {
		if delay > 0 {
			select {
			case <-f.ctx.Done():
				return flowReply{watch: f}
			case <-time.After(delay):
			}
		}
		rows, err := read(f.ctx, id)
		return flowReply{watch: f, rows: rows, ok: err == nil}
	}
}

func (d *devScreen) updateFlow(reply flowReply) tea.Cmd {
	p, f := d.panel, reply.watch
	if p == nil || f == nil || p.watch != f || f.finished {
		return nil
	}
	if reply.ok {
		f.rows = reply.rows
	} else if f.ctx.Err() == nil {
		f.unavailable = true
	}
	if !reply.ok || time.Until(f.end) < time.Second {
		f.finished = true
		f.cancel()
		return nil
	}
	return p.readFlow(time.Second)
}

func (d *devScreen) flowLines() ([]string, int) {
	f := d.panel.watch
	w := d.width - 4
	var lines []string
	for _, row := range f.rows {
		style := muted
		switch row.Kind {
		case "processed":
			style = mint
		case "failed", "poisoned":
			style = warn
		case "replayed":
			style = accent
		}
		label := plain(row.Topic)
		if row.Handler != "" && w >= 54 {
			label += "   ·   " + plain(row.Handler)
		}
		prefix := style.Render(pad(strings.ToUpper(row.Kind), 11))
		if w >= 66 {
			prefix = muted.Render(row.At.UTC().Format("15:04:05  ")) + prefix
		}
		lines = append(lines, trim(prefix+label, w))
	}
	if len(lines) == 0 {
		switch {
		case f.unavailable:
			lines = append(lines, "Check the dashboard and reader key.")
		case f.finished:
			lines = append(lines, strings.Split(ansi.Wrap("No recent events matched. The service may have restarted or older events may have expired.", w, ""), "\n")...)
		default:
			lines = append(lines, "Waiting for the first event…")
		}
	}
	return lines, d.height - 10
}

func (d *devScreen) flowView() string {
	p, w := d.panel, d.width-4
	f := p.watch
	rule := faint.Render(strings.Repeat("─", w))
	status := mint.Render("● Following")
	if f.unavailable {
		status = warn.Render("Read failed")
	} else if f.finished {
		status = muted.Render("Paused")
	}
	body, n := d.flowLines()
	start := min(f.offset, max(0, len(body)-n))
	title := "Recent events"
	if w >= 66 {
		title += "   ·   UTC"
	}
	lines := []string{pair(accent.Render("◢██◤  Hatch")+faint.Render("  /  ")+strong.Render("Flow"), status, w), rule, "", muted.Render("Request  ") + p.result.RequestID, "", pair(strong.Render(title), muted.Render(fmt.Sprintf("%d observed", len(f.rows))), w)}
	lines = append(lines, section(body[start:], w, n)...)
	hint := "esc back   tab links   q stop"
	if f.finished {
		hint = "f follow   esc back   tab links"
	}
	if len(body) > n {
		hint = "↑↓ scroll   " + hint
	}
	advice := "Check the service for the outcome."
	if f.unavailable {
		advice = "Check dashboard access. Press f to retry."
	}
	if w >= 68 && !f.unavailable {
		advice = "These are recent events. Check the service for the outcome."
	}
	lines = append(lines, muted.Render(trim(advice, w)), rule, strong.Render(trim(hint, w)))
	return "  " + strings.Join(lines, "\n  ")
}

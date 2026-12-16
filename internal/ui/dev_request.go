package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/drblury/hatch/internal/dev"
)

// Each opening has its own identity. A reply for an older process or a
// dismissed panel can never become the result of a new request.
type requestPanel struct {
	example *dev.Example
	offset  int
	cancel  context.CancelFunc
	result  *dev.Outcome
	watch   *requestFlow
}
type requestResult struct {
	panel  *requestPanel
	result dev.Outcome
}

func (d *devScreen) closeRequest() {
	if d.panel != nil && d.panel.cancel != nil {
		d.panel.cancel()
	}
	if d.panel != nil && d.panel.watch != nil {
		d.panel.watch.cancel()
	}
	d.panel = nil
}

func (d *devScreen) requestKey(k string) tea.Cmd {
	p := d.panel
	if k == "q" {
		d.closeRequest()
		return tea.Quit
	}
	if p.cancel != nil {
		// Once dispatched, cancellation of the client cannot undo a write.
		return nil
	}
	if k == "f" && p.canFollow() && d.fitsRequest() {
		return d.followRequest()
	}
	if f := p.watch; f != nil && k != "tab" {
		if k == "esc" {
			f.cancel()
			p.watch = nil
		} else if d.fitsRequest() {
			lines, n := d.flowLines()
			switch k {
			case "down", "j":
				f.offset = min(max(0, len(lines)-n), f.offset+1)
			case "up", "k":
				f.offset = max(0, f.offset-1)
			}
		}
		return nil
	}
	if k == "esc" || (k == "tab" && p.result != nil) {
		d.closeRequest()
		d.showLinks = k == "tab"
		d.linkOffset = 0
		return nil
	}
	if p.result != nil || !d.fitsRequest() {
		return nil
	}
	body, n := d.requestLines()
	last := max(0, len(body)-n)
	switch k {
	case "down", "j":
		p.offset = min(last, p.offset+1)
	case "up", "k":
		p.offset = max(0, p.offset-1)
	case "pgdown":
		p.offset = min(last, p.offset+n)
	case "pgup":
		p.offset = max(0, p.offset-n)
	case "enter":
		if p.offset != last || d.state != "running" || p.example != d.example {
			return nil
		}
		ctx, cancel := context.WithCancel(d.ctx)
		p.cancel = cancel
		return func() tea.Msg {
			defer cancel()
			return requestResult{panel: p, result: p.example.Send(ctx)}
		}
	}
	return nil
}

func (d *devScreen) fitsRequest() bool { return d.width >= 40 && d.height >= 14 }

func (d *devScreen) requestLines() ([]string, int) {
	e := d.panel.example
	w := d.width - 4
	lines := strings.Split(ansi.Hardwrap(e.Method+" http://"+e.Address+plain(e.Path), w, true), "\n")
	if e.Body != "" {
		body := e.Body
		var b bytes.Buffer
		if json.Indent(&b, []byte(body), "", "  ") == nil && strings.Count(b.String(), "\n") < d.height-10 {
			body = b.String()
		}
		lines = append(lines, "")
		lines = append(lines, strings.Split(ansi.Hardwrap(body, w, true), "\n")...)
	}
	return lines, d.height - 9
}

func (d *devScreen) requestView() string {
	w := d.width - 4
	if !d.fitsRequest() {
		return trim("Resize to 40×14 · Esc back · q stop", max(1, d.width-1))
	}
	p := d.panel
	rule := faint.Render(strings.Repeat("─", w))
	title := pair(accent.Render("◢██◤  Hatch")+faint.Render("  /  ")+strong.Render("Test request"), muted.Render("LOCAL"), w)
	lines := []string{title, rule, ""}
	hint := ""
	switch {
	case p.watch != nil:
		return d.flowView()
	case p.cancel != nil:
		lines = append(lines, accent.Render("Sending once…"), "", "Waiting up to 10 seconds.")
		hint = "q stop service"
	case p.result != nil:
		out := p.result
		headline, detail := requestAdvice(out.Code)
		label := mint
		if out.Code < 200 || out.Code >= 300 {
			label = warn
		}
		lines = append(lines, label.Render(headline), "")
		lines = append(lines, strings.Split(ansi.Wrap(detail, w, ""), "\n")...)
		if out.RequestID != "" {
			lines = append(lines, "", muted.Render("Request  ")+out.RequestID)
		}
		hint = "esc logs   tab links   q stop"
		if p.canFollow() {
			hint = "f follow flow   esc logs   tab links"
		}
	default:
		body, n := d.requestLines()
		start := min(p.offset, max(0, len(body)-n))
		lines = append(lines, section(body[start:], w, n)...)
		lines = append(lines, "", warn.Render("This sends a real request."), muted.Render("It may write data or run handlers."))
		if start+n < len(body) {
			hint = "↓ PgDn review more   esc cancel"
		} else {
			hint = "enter send once   esc cancel"
		}
	}
	for len(lines) < d.height-3 {
		lines = append(lines, "")
	}
	lines = append(lines, rule, strong.Render(hint))
	return "  " + strings.Join(lines, "\n  ")
}

func requestAdvice(code int) (string, string) {
	switch code {
	case 0:
		return "No confirmed response", "Check the logs before trying again. A write may have reached the service."
	case 202:
		return "HTTP 202 · Accepted", "Processing can still fail. Check the logs or follow the event."
	case 201:
		return "HTTP 201 · Created", "The service created a record. Check the collection to see its data."
	case 401, 403:
		return fmt.Sprintf("HTTP %d · Access denied", code), "Check the local API key in .env and look for a shell override."
	case 404, 405:
		return fmt.Sprintf("HTTP %d · Route unavailable", code), "Check the address and method against hatch api routes."
	case 409:
		return "HTTP 409 · Conflict", "The sample may already exist. Check the records before trying again."
	case 400, 413, 422:
		return fmt.Sprintf("HTTP %d · Check the input", code), "Compare the sample with the fields and size limit in your API."
	}
	if code >= 200 && code < 300 {
		return fmt.Sprintf("HTTP %d · Success", code), "The service responded. Press Esc to return to the logs."
	}
	if code >= 300 && code < 400 {
		return fmt.Sprintf("HTTP %d · Redirect stopped", code), "Review the route. Hatch stays on the selected address."
	}
	return fmt.Sprintf("HTTP %d · Check the service", code), "Inspect the logs before trying again. The request was sent only once."
}

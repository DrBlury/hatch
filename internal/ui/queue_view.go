package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/queues"
)

func (m *queueScreen) dimensions() (int, int) {
	return max(32, min(114, m.width-2*max(1, min(4, m.width/26)))), max(5, m.height-9)
}

func (m *queueScreen) View() string {
	if m.width < 36 || m.height < 14 {
		if m.width < 1 || m.height < 1 {
			return ""
		}
		return trim("Resize to 36 × 14 or press q", m.width)
	}
	w, h := m.dimensions()
	frame := faint.Render(strings.Repeat("─", w))
	title, position := m.headline(w)
	head := accent.Render("◢██◤") + "  " + strong.Render("Hatch") + muted.Render("  /  ") + "Dead letters"
	if w < 52 {
		head = accent.Render("◢██◤") + "  " + strong.Render("Dead letters")
	}
	sub := muted.Render(m.subtitle())
	switch {
	case m.problem != nil:
		sub = warn.Render(m.subtitle())
	case m.view == queueConfirm:
		sub = accent.Render(m.subtitle())
	case m.notice != "" && m.view == queueDelivery:
		sub = mint.Render(m.subtitle())
	}
	actions, help := m.keys(w)
	lines := []string{pair(head, m.status(w), w), frame, pair(strong.Render(title), muted.Render(position), w), sub, ""}
	lines = append(lines, section(m.body(w, h), w, h)...)
	lines = append(lines, "", frame, actions, muted.Render(help))
	margin := strings.Repeat(" ", (m.width-w)/2)
	for i, line := range lines {
		lines[i] = margin + trim(line, w)
	}
	return strings.Join(lines, "\n")
}

func (m *queueScreen) status(w int) string {
	var state string
	switch {
	case m.loading:
		sign := "•"
		if !m.still {
			sign = string([]rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[m.phase%10])
		}
		state = accent.Render(sign + " Syncing")
		if m.sending {
			state = accent.Render(sign + " Sending")
		}
	case m.problem != nil:
		state = warn.Render("! Check")
	case !m.pollable():
		state = muted.Render("Snapshot")
	case m.paused:
		state = accent.Render("Ⅱ Paused")
	default:
		label := "● Live"
		if !m.updated.IsZero() && w >= 68 {
			label += "  " + m.updated.Format("15:04:05") + " UTC"
		}
		state = mint.Render(label)
	}
	if w >= 52 {
		mode := "Reader"
		if m.remote.CanReplay() {
			mode = "Operator"
		}
		return muted.Render(mode+"  ·  ") + state
	}
	return state
}

func (m *queueScreen) headline(w int) (string, string) {
	pos := ""
	if m.view == queueRows && len(m.page.Items) > 0 {
		pos = fmt.Sprintf("%d / %d", m.query.Offset+m.cursor+1, m.page.Total)
	}
	if m.view == queueTopics && len(m.summary.Items) > 0 {
		pos = fmt.Sprintf("%d / %d", m.cursor+1, len(m.summary.Items))
	}
	if m.view == queueConfirm || m.view == queueDelivery || m.view == queueFlow {
		if extra := m.maxScroll(); extra > 0 {
			pos = fmt.Sprintf("↕ %d / %d", m.scroll+1, extra+1)
		}
	}
	switch m.view {
	case queueTopics:
		return "Input topics", pos
	case queueRows:
		return m.query.Topic, pos
	case queueDelivery:
		return "Delivery #" + m.row.ID, pos
	case queueSearch:
		if m.query.Topic == "" {
			return "Find across topics", ""
		}
		return "Find a delivery", trim(m.query.Topic, w/2)
	case queueConfirm:
		return "Replay #" + m.row.ID, pos
	case queueFlow:
		return "Request trace", pos
	}
	return "", ""
}

func (m *queueScreen) keys(w int) (string, string) {
	if m.sending {
		return "Sending once…", "Wait for the result."
	}
	if w < 66 {
		switch m.view {
		case queueTopics:
			return "↑↓ move   ↵ open   / find  x clear", "space pause  g refresh  q quit"
		case queueRows:
			return "↑↓ move  ↵ open  ←→ page  / find", "x clear  g sync  space  esc back"
		case queueSearch:
			return "tab field   ↵ find   esc back", "ctrl+u clear   empty = all"
		case queueDelivery:
			line := "↑↓ scroll  esc back"
			if m.remote.CanTrace(m.row.CorrelationID) {
				line += "  t trace"
			}
			if m.canSubmit() {
				return accent.Render("r review replay"), line
			}
			return line, "q quit"
		case queueFlow:
			return "↑↓ scroll  space pause/resume", "g refresh   esc back   q quit"
		case queueConfirm:
			return warn.Render("enter replay once   esc cancel"), "↑↓ scroll   ctrl+u clear"
		}
	}
	refresh := "space pause"
	if m.paused {
		refresh = "space resume"
	}
	switch m.view {
	case queueTopics:
		return "↑↓ move    enter inspect    / find across topics    x clear", refresh + "    g refresh    q quit"
	case queueRows:
		return "↑↓ move    enter inspect    ←→ page    / find    x clear filter", refresh + "    g refresh    esc topics    q quit"
	case queueSearch:
		return "tab change field    ctrl+u clear    enter apply    esc cancel", "Search using one complete identifier. IDs are case-sensitive."
	case queueDelivery:
		lines := []string{"↑↓ scroll"}
		if m.remote.CanTrace(m.row.CorrelationID) {
			lines = append(lines, "t live trace")
		}
		if m.canSubmit() {
			lines = append(lines, accent.Render("r review replay"))
		}
		lines = append(lines, "esc back", "q quit")
		return strings.Join(lines, "    "), "This snapshot stays fixed while you inspect it. Return to refresh."
	case queueConfirm:
		return warn.Render("enter replay once    esc cancel") + "    ctrl+u clear    ↑↓ scroll", "A changed revision stops replay. A successful move still needs verification."
	case queueFlow:
		density := "d details"
		if m.expanded {
			density = "d compact"
		}
		if w < 84 {
			density = ""
		}
		return "↑↓ scroll   " + refresh + "   g refresh   esc back   q quit   " + density, "Recent events in this process only. Restarting clears the trace."
	}
	return "", ""
}

func choice(line string, width int, selected bool) string {
	if selected {
		return selectedStyle.Render(pad(" ›  "+line, width))
	}
	return "    " + trim(line, width-4)
}

func (m *queueScreen) body(w, h int) []string {
	switch m.view {
	case queueTopics:
		return m.inputs(w, h)
	case queueRows:
		return m.deliveries(w, h)
	case queueSearch:
		return m.search(w)
	default:
		lines := m.details(w)
		start := min(m.scroll, max(0, len(lines)-h))
		return lines[start:]
	}
}

func (m *queueScreen) empty(label string) []string {
	if m.loading {
		return []string{muted.Render("  Reading the dashboard…")}
	}
	if m.problem != nil {
		return []string{warn.Render("  No current snapshot."), "  Press g to retry."}
	}
	return []string{mint.Render("  ✓  " + label)}
}

func (m *queueScreen) inputs(w, h int) []string {
	if len(m.summary.Items) == 0 {
		return m.empty("No registered inputs.")
	}
	label := "WAITING  "
	if m.scope.Key != "" {
		label = "MATCHES  "
	}
	lines := []string{muted.Render(pair("    TOPIC", label, w))}
	count := len(m.summary.Items)
	a, b := window(count, m.cursor, h-1)
	high := int64(1)
	for _, item := range m.summary.Items {
		high = max(high, item.Count)
	}
	for i := a; i < b; i++ {
		entry := m.summary.Items[i]
		number := strconv.FormatInt(entry.Count, 10)
		marker := ""
		if w >= 67 {
			size := min(24, w/4)
			full := 0
			if entry.Count > 0 {
				full = max(1, int(float64(entry.Count)/float64(high)*float64(size)))
			}
			bar, rest := strings.Repeat("━", full), strings.Repeat("─", size-full)
			if i != m.cursor {
				bar = accent.Render(bar)
				rest = faint.Render(rest)
			}
			marker = bar + rest + "  "
			number = fmt.Sprintf("%8s", number)
		}
		lines = append(lines, choice(pair(entry.Topic, marker+number+"  ", w-4), w, i == m.cursor))
	}
	if len(lines)+4 <= h {
		lines = append(lines, "", muted.Render("  ╰─ SELECTED INPUT"))
		for _, s := range splitQueueValue(m.selected(), w-5) {
			lines = append(lines, "     "+s)
		}
		if len(lines)+2 <= h {
			if m.scope.Key != "" {
				lines = append(lines, "", muted.Render("  Enter opens this topic with the same filter."))
			} else {
				lines = append(lines, "", muted.Render("  Press / to find a delivery across all input topics."))
			}
		}
	}
	return lines
}

func deliveryColumns(e queues.Entry, w, idWidth int, header bool) string {
	id, stamp, attempts, request, message := "#"+e.ID, e.FailedAt.UTC().Format("Jan 02 15:04:05"), strconv.Itoa(e.RetryCount), e.CorrelationID, e.MessageID
	if request == "" {
		request = "—"
	}
	if message == "" {
		message = "—"
	}
	if header {
		id, stamp, attempts, request, message = "QUEUE ID", "FAILED · UTC", "RETRIES", "CORRELATION", "MESSAGE"
	}
	if w < 44 {
		if !header {
			stamp = e.FailedAt.UTC().Format("15:04:05")
		}
		if header {
			stamp = "UTC"
		}
		return pair(id, stamp+" ", w)
	}
	idWidth = min(idWidth, w/4)
	line := pad(id, idWidth) + "  " + pad(stamp, 15) + "  "
	if w >= 65 {
		line += pad(attempts, 8) + "  "
	}
	remaining := w - lipgloss.Width(line)
	if remaining >= 42 {
		return line + pad(request, remaining/2-1) + "  " + trim(message, remaining-remaining/2-1)
	}
	return line + trim(request, remaining)
}

func (m *queueScreen) deliveries(w, h int) []string {
	if len(m.page.Items) == 0 {
		if m.query.Key != "" {
			return m.empty("No matches. Press x to clear.")
		}
		return m.empty("No failed deliveries waiting.")
	}
	idWidth := 10
	for _, e := range m.page.Items {
		idWidth = max(idWidth, len(e.ID)+1)
	}
	lines := []string{muted.Render("    " + deliveryColumns(queues.Entry{}, w-4, idWidth, true))}
	preview := w >= 60 && h >= 13
	rows := h - 1
	if preview {
		rows -= 5
	}
	a, b := window(len(m.page.Items), m.cursor, rows)
	for i := a; i < b; i++ {
		lines = append(lines, choice(deliveryColumns(m.page.Items[i], w-4, idWidth, false), w, i == m.cursor))
	}
	if preview {
		e := m.page.Items[m.cursor]
		lines = append(lines, "", muted.Render("  ╰─ DELIVERY ")+strong.Render("#"+e.ID),
			muted.Render("     Message       ")+e.MessageID,
			muted.Render("     Correlation   ")+e.CorrelationID,
			muted.Render("     Failed        ")+e.FailedAt.UTC().Format(time.RFC3339Nano)+muted.Render(fmt.Sprintf("   ·   Retries  %d", e.RetryCount)))
	}
	return lines
}

// The client admits only visible ASCII values. Keep every byte of a
// reviewed identity reachable at small widths without interpreting markup.
func splitQueueValue(s string, w int) []string {
	if s == "" {
		return []string{"—"}
	}
	lines := []string{}
	for len(s) > w {
		lines = append(lines, s[:w])
		s = s[w:]
	}
	return append(lines, s)
}

func entryBox(s string, w int) string {
	if len(s) > w-2 {
		s = "…" + s[len(s)-w+2:]
	}
	return selectedStyle.Render(pad(s+"▎", w))
}

func (m *queueScreen) search(w int) []string {
	fields := []string{}
	for i, name := range lookupNames {
		if i == m.field {
			fields = append(fields, accent.Render("● "+name))
		} else {
			fields = append(fields, muted.Render("○ "+name))
		}
	}
	labels := strings.Join(fields, "   ")
	if lipgloss.Width(labels) > w {
		labels = pair(fields[m.field], fmt.Sprintf("%d / 3", m.field+1), w)
	}
	return []string{labels, "", entryBox(m.input, w), "", muted.Render("Only non-secret IDs, up to 256 visible ASCII characters.")}
}

func (m *queueScreen) maxScroll() int {
	switch m.view {
	case queueDelivery, queueConfirm, queueFlow:
		w, h := m.dimensions()
		return max(0, len(m.details(w))-h)
	}
	return 0
}

// Fit a full request in the viewport when the identifiers are short enough.
// Fall back to wrapped values if a column would hide even one character.
func (m *queueScreen) compactFlow(w int) []string {
	if m.expanded || len(m.steps) == 0 {
		return nil
	}
	topic, handler, message := len("TOPIC"), len("HANDLER"), len("MESSAGE")
	for _, s := range m.steps {
		topic = max(topic, len(s.Topic))
		handler = max(handler, len(s.Handler))
		message = max(message, len(s.MessageID))
	}
	if topic+handler+message+34 > w {
		return nil
	}
	title := "     " + pad("UTC", 10) + pad("EVENT", 12) + pad("TOPIC", topic+2) + pad("HANDLER", handler+2) + "MESSAGE"
	lines := []string{muted.Render(title)}
	for i := len(m.steps) - 1; i >= 0; i-- {
		s := m.steps[i]
		marker := faint.Render("  ○  ")
		if s.MessageID != "" && s.MessageID == m.row.MessageID {
			marker = accent.Render("  ◆  ")
		}
		actor := s.Handler
		if actor == "" {
			actor = "—"
		}
		name := strings.ToUpper(s.Kind)
		color := mint
		switch s.Kind {
		case "failed", "poisoned":
			color = warn
		case "published":
			color = muted
		case "replayed":
			color = accent
		}
		line := marker + muted.Render(s.At.UTC().Format("15:04:05")+"  ") + color.Render(pad(name, 12)) + pad(s.Topic, topic+2) + muted.Render(pad(actor, handler+2)) + s.MessageID
		lines = append(lines, line)
	}
	return append(lines, "", accent.Render("  ◆  ")+muted.Render("Reviewed message     ○  Other messages on this request"))
}

func (m *queueScreen) details(w int) []string {
	lines := []string{}
	field := func(label, value string) {
		col := 14
		if w < 48 {
			col = 11
		}
		for _, s := range splitQueueValue(value, w-col-2) {
			lines = append(lines, "  "+muted.Render(pad(label, col))+s)
			label = ""
		}
	}
	if m.view == queueFlow {
		field("Request", m.row.CorrelationID)
		lines = append(lines, "")
		if len(m.steps) == 0 {
			return append(lines, m.empty("No recent events here.")...)
		}
		if table := m.compactFlow(w); len(table) > 0 {
			return append(lines, table...)
		}
		for i := len(m.steps) - 1; i >= 0; i-- {
			step := m.steps[i]
			color := mint
			if step.Kind == "failed" || step.Kind == "poisoned" {
				color = warn
			}
			if step.Kind == "published" {
				color = accent
			}
			first := color.Render("  ●  " + pad(strings.ToUpper(step.Kind), 10))
			stamp := muted.Render(step.At.UTC().Format("15:04:05") + " UTC")
			inline := !m.expanded && w >= 60 && len(step.Handler) <= w-33
			if inline {
				first += muted.Render("  " + step.Handler)
			}
			lines = append(lines, pair(first, stamp, w))
			if !inline && step.Handler != "" {
				field("Handler", step.Handler)
			}
			if m.expanded {
				field("Observed", step.At.UTC().Format(time.RFC3339Nano))
			}
			field("Topic", step.Topic)
			field("Message", step.MessageID)
			lines = append(lines, "")
		}
		return lines
	}
	if m.view == queueConfirm {
		lines = append(lines, accent.Render("Type ID "+m.row.ID), entryBox(m.input, w), "")
	}
	field("Topic", m.query.Topic)
	field("Queue ID", m.row.ID)
	field("Message", m.row.MessageID)
	field("Request", m.row.CorrelationID)
	field("Failed", m.row.FailedAt.UTC().Format(time.RFC3339Nano))
	field("Retries", strconv.Itoa(m.row.RetryCount))
	lines = append(lines, "")
	field("Revision", m.row.Revision)
	if m.view == queueDelivery && m.canSubmit() {
		lines = append(lines, "", muted.Render("  ╰─ BEFORE REPLAY"))
		for _, line := range note("Confirm the cause is fixed and check whether any side effects already happened. Only this delivery will be queued again.", w-5, 6) {
			lines = append(lines, "     "+line)
		}
	}
	return lines
}

package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/drblury/hatch/internal/queues"
)

type queueView uint8

const (
	queueTopics queueView = iota
	queueRows
	queueDelivery
	queueSearch
	queueConfirm
	queueFlow
)

var lookupKeys = [...]string{"correlation_id", "message_id", "id"}
var lookupNames = [...]string{"Correlation ID", "Message ID", "Queue ID"}

type queueScreen struct {
	ctx                                          context.Context
	remote                                       queues.Service
	view                                         queueView
	width, height, cursor, source, scroll, phase int
	still, paused, loading, sending, submitted   bool
	expanded                                     bool
	ticket                                       uint64
	cancel                                       context.CancelFunc
	summary                                      queues.Summary
	scope                                        queues.Lookup
	page                                         queues.Page
	query                                        queues.Query
	row                                          queues.Entry
	steps                                        []queues.Step
	field                                        int
	input, notice                                string
	problem, outcome                             error
	updated                                      time.Time
}

type queueReply struct {
	ticket  uint64
	summary queues.Summary
	page    queues.Page
	steps   []queues.Step
	err     error
}
type queueRefresh uint64
type queueFrame uint64

// QueueConsole keeps credentials in the dashboard client and uses the
// alternate screen so identifiers do not become part of the shell transcript.
func QueueConsole(parent context.Context, remote queues.Service, still bool, scope queues.Lookup) error {
	if !Interactive() {
		return errors.New("open a terminal to use --interactive, or run hatch dlq --json")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	m := &queueScreen{ctx: ctx, remote: remote, scope: scope, width: 80, height: 24, still: still || os.Getenv("HATCH_NO_MOTION") != ""}
	_, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithAltScreen(), tea.WithOutput(os.Stderr), tea.WithInput(os.Stdin)).Run()
	if err != nil && m.sending {
		return queues.ErrUnconfirmed
	}
	return err
}

func (m *queueScreen) Init() tea.Cmd { return m.load() }

func (m *queueScreen) invalidate() {
	m.ticket++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.loading = false
}

func (m *queueScreen) frame() tea.Cmd {
	if m.still {
		return nil
	}
	ticket := m.ticket
	return tea.Tick(115*time.Millisecond, func(time.Time) tea.Msg { return queueFrame(ticket) })
}

// Snapshot every request input. Canceled reads and timers may finish after a
// new search. Only the current ticket may replace the visible delivery.
func (m *queueScreen) load() tea.Cmd {
	m.invalidate()
	m.loading = true
	ctx, cancel := context.WithTimeout(m.ctx, 6*time.Second)
	m.cancel = cancel
	remote, screen, query, row, ticket, scope := m.remote, m.view, m.query, m.row, m.ticket, m.scope
	return tea.Batch(m.frame(), func() tea.Msg {
		defer cancel()
		msg := queueReply{ticket: ticket}
		switch screen {
		case queueTopics:
			msg.summary, msg.err = remote.Summary(ctx, scope)
		case queueRows:
			msg.page, msg.err = remote.List(ctx, query)
		case queueFlow:
			msg.steps, msg.err = remote.Timeline(ctx, row.CorrelationID)
		case queueConfirm:
			msg.err = remote.Replay(ctx, query.Topic, row)
		}
		return msg
	})
}

func (m *queueScreen) selected() string {
	switch m.view {
	case queueTopics:
		if m.cursor < len(m.summary.Items) {
			return m.summary.Items[m.cursor].Topic
		}
	case queueRows:
		if m.cursor < len(m.page.Items) {
			return m.page.Items[m.cursor].ID
		}
	}
	return ""
}

func (m *queueScreen) receive(msg queueReply) tea.Cmd {
	if msg.ticket != m.ticket {
		return nil
	}
	m.loading = false
	m.problem = msg.err
	if m.sending {
		m.view, m.sending, m.submitted = queueDelivery, false, true
		m.outcome = msg.err
		m.input = ""
		if msg.err == nil {
			m.notice = "Returned to the queue. Check processing separately."
		}
		return nil
	}
	selected := m.selected()
	if msg.err == nil {
		m.updated = time.Now().UTC()
		switch m.view {
		case queueTopics:
			m.summary = msg.summary
			if selected == "" {
				for i, item := range m.summary.Items {
					if item.Count > 0 {
						m.cursor = i
						break
					}
				}
			}
			m.cursor = min(m.cursor, max(0, len(m.summary.Items)-1))
			for i, item := range m.summary.Items {
				if item.Topic == selected {
					m.cursor = i
					break
				}
			}
		case queueRows:
			m.page = msg.page
			if m.query.Offset > 0 && m.page.Total <= int64(m.query.Offset) {
				m.query.Offset = max(0, (int(m.page.Total)-1)/m.query.Limit*m.query.Limit)
				return m.load()
			}
			m.cursor = min(m.cursor, max(0, len(m.page.Items)-1))
			for i, item := range m.page.Items {
				if item.ID == selected {
					m.cursor = i
					break
				}
			}
		case queueFlow:
			m.steps = msg.steps
			m.scroll = min(m.scroll, m.maxScroll())
		}
	}
	if m.paused {
		return nil
	}
	interval := 5 * time.Second
	if m.view == queueFlow {
		interval = time.Second
	}
	ticket := m.ticket
	return tea.Tick(interval, func(time.Time) tea.Msg { return queueRefresh(ticket) })
}

func (m *queueScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll = min(m.scroll, m.maxScroll())
	case queueReply:
		return m, m.receive(msg)
	case queueRefresh:
		if uint64(msg) == m.ticket && !m.loading && !m.paused && m.pollable() {
			return m, m.load()
		}
	case queueFrame:
		if uint64(msg) == m.ticket && m.loading {
			m.phase++
			return m, m.frame()
		}
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *queueScreen) pollable() bool {
	return m.view == queueTopics || m.view == queueRows || m.view == queueFlow
}

func (m *queueScreen) key(key tea.KeyMsg) tea.Cmd {
	k := key.String()
	if m.sending {
		return nil
	}
	if key.Paste && m.view != queueSearch && m.view != queueConfirm {
		return nil
	}
	if k == "ctrl+c" || k == "q" && (m.view != queueSearch || m.width < 36 || m.height < 14) {
		m.invalidate()
		return tea.Quit
	}
	if k == "esc" {
		return m.back()
	}
	if m.width < 36 || m.height < 14 {
		return nil
	}
	if m.view == queueConfirm || m.view == queueSearch {
		return m.edit(key)
	}
	if m.pollable() {
		switch k {
		case " ":
			m.paused = !m.paused
			if !m.paused {
				return m.load()
			}
			return nil
		case "g":
			return m.load()
		}
	}
	switch m.view {
	case queueDelivery:
		switch k {
		case "t":
			if m.remote.CanTrace(m.row.CorrelationID) {
				m.view, m.scroll, m.steps, m.problem = queueFlow, 0, nil, nil
				return m.load()
			}
		case "r":
			if m.canSubmit() {
				m.view, m.input, m.problem = queueConfirm, "", nil
				m.scroll = 0
			}
		default:
			m.move(k)
		}
	case queueFlow:
		if k == "d" {
			m.expanded = !m.expanded
			m.scroll = 0
			return nil
		}
		m.move(k)
	case queueTopics, queueRows:
		return m.browse(k)
	}
	return nil
}

func (m *queueScreen) canSubmit() bool {
	return m.remote.CanReplay() && !m.submitted && m.row.Reviewed(m.query.Topic)
}

func (m *queueScreen) move(k string) {
	pos, top := &m.cursor, len(m.summary.Items)-1
	switch m.view {
	case queueRows:
		top = len(m.page.Items) - 1
	case queueDelivery, queueFlow, queueConfirm:
		pos, top = &m.scroll, m.maxScroll()
	}
	step := max(1, m.height-12)
	switch k {
	case "up", "k":
		*pos--
	case "down", "j":
		*pos++
	case "home":
		*pos = 0
	case "end":
		*pos = top
	case "pgup":
		*pos -= step
	case "pgdown":
		*pos += step
	}
	*pos = max(0, min(*pos, top))
}

func (m *queueScreen) browse(k string) tea.Cmd {
	switch k {
	case "/":
		m.invalidate()
		lookup := m.scope
		if m.view == queueRows {
			lookup = queues.Lookup{Key: m.query.Key, Value: m.query.Value}
		}
		m.view, m.input, m.problem = queueSearch, lookup.Value, nil
		m.field = 0
		for i, name := range lookupKeys {
			if name == lookup.Key {
				m.field = i
			}
		}
		return nil
	case "x":
		if m.view == queueTopics {
			return m.openTopics(queues.Lookup{})
		}
		m.query.Key, m.query.Value, m.query.Offset = "", "", 0
		return m.openPage()
	}
	if m.view == queueRows {
		switch k {
		case "left", "h":
			if m.query.Offset > 0 {
				m.query.Offset -= m.query.Limit
				return m.openPage()
			}
		case "right", "l":
			next := m.query.Offset + m.query.Limit
			if next <= 1_000_000 && int64(next) < m.page.Total {
				m.query.Offset = next
				return m.openPage()
			}
		}
	}
	if k != "enter" {
		m.move(k)
		return nil
	}
	if m.problem != nil || m.selected() == "" {
		return nil
	}
	if m.view == queueTopics {
		m.source = m.cursor
		m.query = queues.Query{Topic: m.selected(), Limit: 20, Key: m.scope.Key, Value: m.scope.Value}
		return m.openPage()
	}
	m.invalidate()
	m.view, m.row = queueDelivery, m.page.Items[m.cursor]
	m.submitted, m.scroll, m.notice, m.outcome = false, 0, "", nil
	return nil
}

// A new search may select the first topic with a match. Refreshes and
// returning from a page keep the operator's selected topic instead.
func (m *queueScreen) openTopics(scope queues.Lookup) tea.Cmd {
	m.scope, m.view, m.summary, m.cursor = scope, queueTopics, queues.Summary{}, 0
	m.query, m.input, m.notice, m.problem = queues.Query{}, "", "", nil
	return m.load()
}

func (m *queueScreen) openPage() tea.Cmd {
	m.page, m.view, m.cursor, m.scroll = queues.Page{}, queueRows, 0, 0
	m.input, m.notice, m.problem = "", "", nil
	return m.load()
}

func (m *queueScreen) edit(key tea.KeyMsg) tea.Cmd {
	m.problem = nil
	switch key.String() {
	case "ctrl+u":
		m.input = ""
	case "backspace", "ctrl+h":
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
	case "tab", "shift+tab":
		if m.view == queueSearch {
			dir := 1
			if key.String() == "shift+tab" {
				dir = -1
			}
			m.field = (m.field + dir + len(lookupKeys)) % len(lookupKeys)
			m.input = ""
		}
	case "up", "down", "pgup", "pgdown", "home", "end":
		if m.view == queueConfirm {
			m.move(key.String())
		}
	case "enter":
		if m.view == queueSearch {
			lookup := queues.Lookup{Value: m.input}
			if lookup.Value != "" {
				lookup.Key = lookupKeys[m.field]
			}
			if err := lookup.Validate(); err != nil {
				m.problem = err
				return nil
			}
			if m.query.Topic == "" {
				return m.openTopics(lookup)
			}
			m.query.Offset, m.query.Value, m.query.Key = 0, lookup.Value, lookup.Key
			return m.openPage()
		}
		if m.input != m.row.ID || !m.canSubmit() {
			m.input = ""
			m.problem = errors.New("type the displayed queue ID to confirm")
			return nil
		}
		m.sending = true
		return m.load()
	default:
		if key.Type != tea.KeyRunes && key.Type != tea.KeySpace {
			return nil
		}
		value := m.input + string(key.Runes)
		if key.Type == tea.KeySpace {
			value += " "
		}
		if m.view == queueConfirm {
			if len(value) > 19 || strings.Trim(value, "0123456789") != "" {
				m.problem = errors.New("use the decimal queue ID")
				m.input = ""
				return nil
			}
		} else if !m.remote.SafeLookup(value) {
			m.input = ""
			m.problem = errors.New("use a non-secret identifier without spaces")
			return nil
		}
		m.input = value
		if m.view == queueConfirm {
			m.scroll = 0
		}
	}
	return nil
}

func (m *queueScreen) back() tea.Cmd {
	m.problem, m.input, m.scroll = nil, "", 0
	switch m.view {
	case queueTopics:
		m.invalidate()
		return tea.Quit
	case queueDelivery, queueSearch:
		if m.query.Topic == "" {
			m.view = queueTopics
			return m.load()
		}
		m.view, m.notice = queueRows, ""
		if m.submitted {
			m.page = queues.Page{}
			m.submitted = false
		}
		return m.load()
	case queueFlow, queueConfirm:
		m.invalidate()
		m.view, m.problem = queueDelivery, m.outcome
	case queueRows:
		m.view, m.cursor = queueTopics, m.source
		m.query = queues.Query{}
		return m.load()
	}
	return nil
}

func (m *queueScreen) matches(total int64, key, value string) string {
	noun := "matches"
	if total == 1 {
		noun = "match"
	}
	if m.width >= 66 {
		for i, k := range lookupKeys {
			if k == key {
				value = lookupNames[i] + "  " + value
				break
			}
		}
	}
	return fmt.Sprintf("%d %s  ·  %s", total, noun, value)
}

func (m *queueScreen) subtitle() string {
	if m.problem != nil {
		return m.problem.Error()
	}
	if m.view == queueDelivery && m.notice != "" {
		return m.notice
	}
	switch m.view {
	case queueTopics:
		if m.scope.Key != "" {
			return m.matches(m.summary.Total, m.scope.Key, m.scope.Value)
		}
		if len(m.summary.Items) == 1 {
			return fmt.Sprintf("%d waiting  ·  1 input", m.summary.Total)
		}
		return fmt.Sprintf("%d waiting  ·  %d inputs", m.summary.Total, len(m.summary.Items))
	case queueRows:
		if m.query.Key != "" {
			return m.matches(m.page.Total, m.query.Key, m.query.Value)
		}
		return fmt.Sprintf("%d waiting  ·  newest first", m.page.Total)
	case queueSearch:
		if m.query.Topic == "" {
			return "Search every registered input. Leave empty to clear."
		}
		return "Exact match on this topic. Leave empty to clear."
	case queueDelivery:
		if m.canSubmit() {
			return "Review the failure and check for repeated effects."
		}
		if m.submitted {
			return "Check delivery and business effects separately."
		}
		if !m.remote.CanReplay() {
			return "Read-only access. Replay requires an operator."
		}
		return "Missing review revision. Check the service version or identifiers."
	case queueConfirm:
		if m.sending {
			return "Submitting the reviewed delivery once…"
		}
		return "Side effects may repeat. Check partial work first."
	case queueFlow:
		if len(m.steps) == 1 {
			return "1 recent observation"
		}
		return fmt.Sprintf("%d recent observations  ·  newest first", len(m.steps))
	}
	return ""
}

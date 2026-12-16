package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/scaffold"
	pftransport "github.com/drblury/protoflow/transport"
)

type sampleInbox struct {
	writer  bool
	rows    []queues.Entry
	calls   []string
	failure error
	last    queues.Query
}

func (s *sampleInbox) CanReplay() bool      { return s.writer }
func (*sampleInbox) CanTrace(v string) bool { return v != "" }
func (*sampleInbox) SafeLookup(v string) bool {
	return v != "private" && (pftransport.DeadLetterFilter{MessageID: v}).Valid()
}
func (s *sampleInbox) Summary(_ context.Context, scope queues.Lookup) (queues.Summary, error) {
	q := queues.Query{Key: scope.Key, Value: scope.Value}
	var n int64
	for _, r := range s.rows {
		if q.Matches(r) {
			n++
		}
	}
	return queues.Summary{Total: n, Items: []queues.Count{{Topic: "audit"}, {Topic: "stock", Count: n}}}, nil
}

func (s *sampleInbox) List(_ context.Context, q queues.Query) (queues.Page, error) {
	s.last = q
	page := queues.Page{Topic: q.Topic, Limit: q.Limit, Offset: q.Offset, Items: []queues.Entry{}}
	for _, r := range s.rows {
		if q.Topic == "stock" && q.Matches(r) {
			if int(page.Total) >= q.Offset && len(page.Items) < q.Limit {
				page.Items = append(page.Items, r)
			}
			page.Total++
		}
	}
	return page, nil
}
func (s *sampleInbox) Replay(_ context.Context, topic string, e queues.Entry) error {
	s.calls = append(s.calls, topic+" "+e.ID+" "+e.Revision)
	if s.failure != nil {
		return s.failure
	}
	s.rows = slices.DeleteFunc(s.rows, func(row queues.Entry) bool { return row.ID == e.ID })
	return nil
}
func (*sampleInbox) Timeline(_ context.Context, id string) ([]queues.Step, error) {
	return []queues.Step{{Kind: "published", Topic: "audit", MessageID: "sibling"}, {Kind: "failed", Topic: "stock", Handler: "reserve", MessageID: "m-" + id}}, nil
}

func openInbox(t *testing.T, writer bool) (*queueScreen, *sampleInbox) {
	t.Helper()
	s := &sampleInbox{writer: writer}
	for i := 1; i <= 27; i++ {
		id := strconv.Itoa(i)
		row := pftransport.DeadLetter{ID: int64(i), MessageID: "m-q" + id, CorrelationID: "q" + id, FailedAt: time.Unix(int64(1700000100-i), 0)}
		s.rows = append(s.rows, queues.Entry{ID: id, MessageID: row.MessageID, CorrelationID: row.CorrelationID, FailedAt: row.FailedAt, Revision: row.Revision("stock")})
	}
	m := &queueScreen{remote: s, ctx: t.Context(), width: 108, height: 24, still: true}
	t.Cleanup(m.invalidate)
	queueResult(t, m, m.Init())
	if m.selected() != "stock" {
		t.Fatal("did not select the waiting queue")
	}
	queueResult(t, m, m.key(tea.KeyMsg{Type: tea.KeyEnter}))
	if m.view != queueRows || m.page.Total != 27 {
		t.Fatal("expected 27 rows")
	}
	return m, s
}

func queueResult(t *testing.T, m *queueScreen, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing operation")
	}
	reply, ok := cmd().(queueReply)
	if !ok {
		t.Fatal("operation did not produce a reply")
	}
	m.Update(reply)
}
func typeQueueText(m *queueScreen, s string) tea.Cmd {
	return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func TestQueueCrossTopicLookup(t *testing.T) {
	m, s := openInbox(t, true)
	enter, esc := tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEsc}
	queueResult(t, m, m.key(esc))
	// Start at a topic with no work, type a request and check the matching topic opens.
	m.key(tea.KeyMsg{Type: tea.KeyHome})
	pending := typeQueueText(m, "g")
	typeQueueText(m, "/")
	if m.view != queueSearch || !strings.Contains(m.View(), "Find across topics") {
		t.Fatal("missing topic search")
	}
	typeQueueText(m, "private")
	if m.input != "" || m.problem == nil || strings.Contains(m.View(), "private") {
		t.Fatal("accepted credential")
	}
	typeQueueText(m, "q19")
	queueResult(t, m, m.key(enter))
	queueResult(t, m, pending)
	if m.selected() != "stock" || m.view != queueTopics || m.scope.Key != "correlation_id" || m.summary.Total != 1 || !strings.Contains(m.View(), "1 match") || !strings.Contains(m.View(), "Correlation ID  q19") {
		t.Fatal("late unfiltered result replaced the matching topics")
	}
	queueResult(t, m, m.key(enter))
	if m.selected() != "19" || m.page.Total != 1 || s.last.Topic != "stock" || s.last.Value != "q19" {
		t.Fatal("lost filter on opening queue")
	}
	queueResult(t, m, typeQueueText(m, "x"))
	if m.page.Total != 27 {
		t.Fatal("could not clear the local filter")
	}
	queueResult(t, m, m.key(esc))
	if m.scope.Value != "q19" || m.summary.Total != 1 {
		t.Fatal("topic search lost after returning from the page")
	}
	typeQueueText(m, "/")
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	m.key(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeQueueText(m, "m-q2")
	queueResult(t, m, m.key(enter))
	if m.scope.Key != "message_id" || m.summary.Total != 1 {
		t.Fatal("message lookup")
	}
	m.key(tea.KeyMsg{Type: tea.KeyHome})
	queueResult(t, m, typeQueueText(m, "g"))
	if m.selected() != "audit" {
		t.Fatal("polling changed the current topic")
	}
	typeQueueText(m, "/")
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	m.key(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeQueueText(m, "04")
	if m.key(enter) != nil || m.problem == nil {
		t.Fatal("accepted malformed row ID")
	}
	queueResult(t, m, m.key(esc))
	if m.view != queueTopics || m.scope.Value != "m-q2" {
		t.Fatal("cancel lost search")
	}
	queueResult(t, m, typeQueueText(m, "x"))
	if m.summary.Total != 27 || m.scope.Key != "" || len(s.calls) != 0 {
		t.Fatal("unexpected change or replay")
	}
}

func TestQueueBrowseAndFind(t *testing.T) {
	m, s := openInbox(t, true)
	enter, esc := tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEsc}
	queueResult(t, m, m.key(tea.KeyMsg{Type: tea.KeyRight}))
	if m.page.Offset != 20 || m.selected() != "21" {
		t.Error("wrong second page")
	}
	pending := typeQueueText(m, "g")
	typeQueueText(m, "/")
	typeQueueText(m, "q7")
	if m.input != "q7" {
		t.Fatal("q should be available inside a lookup")
	}
	queueResult(t, m, m.key(enter))
	queueResult(t, m, pending)
	if m.query.Key != "correlation_id" || m.query.Offset != 0 || m.selected() != "7" || len(m.page.Items) != 1 {
		t.Fatal("stale refresh overwrote the new search")
	}
	typeQueueText(m, "/")
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	typeQueueText(m, "private")
	if m.problem == nil || m.input != "" || strings.Contains(m.View(), "private") {
		t.Error("accepted a secret")
	}
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m-q19"), Paste: true})
	queueResult(t, m, m.key(enter))
	if m.selected() != "19" || s.last.Key != "message_id" {
		t.Error("paste did not select exact message")
	}
	typeQueueText(m, "/")
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	typeQueueText(m, "07")
	if m.key(enter) != nil || m.problem == nil {
		t.Error("accepted noncanonical ID")
	}
	m.key(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeQueueText(m, "27")
	queueResult(t, m, m.key(enter))
	if m.selected() != "27" || s.last.Key != "id" {
		t.Fatal("wrong row")
	}
	queueResult(t, m, typeQueueText(m, "x"))
	if m.page.Total != 27 || m.query.Key != "" {
		t.Error("clear did not restore topic")
	}
	m.key(tea.KeyMsg{Type: tea.KeySpace})
	if !m.paused {
		t.Fatal("expected pause")
	}
	if _, cmd := m.Update(queueRefresh(m.ticket)); cmd != nil {
		t.Error("paused view polled")
	}
	queueResult(t, m, m.key(tea.KeyMsg{Type: tea.KeySpace}))
	m.key(tea.KeyMsg{Type: tea.KeyDown})
	selected := m.selected()
	s.rows = append([]queues.Entry{{ID: "28"}}, s.rows...)
	queueResult(t, m, typeQueueText(m, "g"))
	if m.selected() != selected {
		t.Error("refresh silently changed selection")
	}
	queueResult(t, m, m.key(esc))
	if m.view != queueTopics || m.selected() != "stock" {
		t.Error("lost selected input")
	}
}

func TestQueueReviewIsFrozen(t *testing.T) {
	enter, esc := tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEsc}
	for _, failure := range []error{nil, queues.ErrChanged, queues.ErrUnconfirmed} {
		t.Run(fmt.Sprint(failure), func(t *testing.T) {
			m, s := openInbox(t, true)
			s.failure = failure
			old := typeQueueText(m, "g")
			m.key(enter)
			row := m.row
			queueResult(t, m, old)
			if m.view != queueDelivery || m.row != row || !m.canSubmit() {
				t.Fatal("read changed frozen identity")
			}
			queueResult(t, m, typeQueueText(m, "t"))
			if !strings.Contains(m.View(), "◆") || strings.Index(m.View(), "FAILED") >= strings.Index(m.View(), "PUBLISHED") {
				t.Fatal("missing or reordered trace")
			}
			typeQueueText(m, "d")
			if !strings.Contains(m.View(), "Handler") {
				t.Fatal("missing details")
			}
			m.key(esc)
			typeQueueText(m, "r")
			typeQueueText(m, "777")
			if m.key(enter) != nil || m.problem == nil || len(s.calls) != 0 {
				t.Fatal("wrong ID submitted")
			}
			m.key(esc)
			if m.view != queueDelivery || m.row != row || m.input != "" {
				t.Fatal("cancel lost original row")
			}
			typeQueueText(m, "r")
			typeQueueText(m, row.ID)
			send := m.key(enter)
			if !m.sending || send == nil || m.key(enter) != nil || m.key(esc) != nil || typeQueueText(m, "q") != nil {
				t.Fatal("duplicate send or interrupted pending response")
			}
			queueResult(t, m, send)
			typeQueueText(m, "r")
			if m.canSubmit() || !m.submitted || m.view != queueDelivery || len(s.calls) != 1 || s.calls[0] != "stock "+row.ID+" "+row.Revision {
				t.Fatal("unexpected repeat submission")
			}
			queueResult(t, m, typeQueueText(m, "t"))
			m.key(esc)
			if !errors.Is(m.problem, failure) || failure == nil && !strings.Contains(m.View(), "Returned to the queue") {
				t.Error("trace erased the replay outcome")
			}
			reload := m.key(esc)
			if m.selected() != "" || m.key(enter) != nil {
				t.Error("stale submitted row still selectable")
			}
			queueResult(t, m, reload)
			if failure == nil && m.selected() == row.ID {
				t.Error("replayed row still selected")
			}
		})
	}
}

func TestQueueReaderAndLegacyEntries(t *testing.T) {
	for _, writer := range []bool{false, true} {
		m, s := openInbox(t, writer)
		if writer {
			m.page.Items[0].Revision = ""
		}
		m.key(tea.KeyMsg{Type: tea.KeyEnter})
		typeQueueText(m, "r")
		if m.view != queueDelivery || m.canSubmit() || len(s.calls) > 0 || strings.Contains(m.View(), "r review replay") {
			t.Error("suggested or attempted an unsafe replay")
		}
	}
}

func TestQueueLayout(t *testing.T) {
	m, _ := openInbox(t, true)
	m.row = m.page.Items[0]
	m.steps = []queues.Step{{Kind: "failed", Topic: strings.Repeat("x", 240), Handler: strings.Repeat("y", 200), MessageID: m.row.MessageID}}
	for _, size := range [][2]int{{0, 0}, {4, 5}, {35, 12}, {36, 14}, {43, 17}, {54, 19}, {80, 24}, {99, 26}, {132, 32}} {
		for _, screen := range []queueView{queueTopics, queueRows, queueDelivery, queueSearch, queueConfirm, queueFlow} {
			m.view = screen
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if m.width >= 36 {
				if screen == queueSearch {
					m.input = strings.Repeat("a", 256)
				} else {
					m.input = ""
				}
				if screen != queueSearch {
					m.move("end")
				}
			}
			view := m.View()
			if view != "" && (lipgloss.Width(view) > m.width || lipgloss.Height(view) > m.height) {
				t.Fatalf("overflow on %v %v", size, screen)
			}
			if m.width >= 36 && screen == queueDelivery && !strings.Contains(view, m.row.Revision[len(m.row.Revision)-5:]) && m.height >= 20 {
				t.Error("review truncated")
			}
		}
	}
}

func TestQueueMenu(t *testing.T) {
	p, err := scaffold.LoadProject("../../examples/parcel-desk.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		transport, role string
		enabled, want   bool
	}{
		{"sqlite", "read", true, true}, {"postgres", "replay", true, true},
		{"sqlite", "read", false, false}, {"postgres", "off", true, false}, {"kafka", "read", true, false},
	} {
		p.Transport, p.Runtime.Operations, p.WebUIEnabled = test.transport, test.role, test.enabled
		if slices.ContainsFunc(homeItems(&p), func(row item) bool { return row.id == "dlq" }) != test.want {
			t.Errorf("wrong queue visibility for %+v", test)
		}
	}
}

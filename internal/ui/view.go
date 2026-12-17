package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/drblury/hatch/internal/scaffold"
)

func ink(dark, light string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Dark: dark, Light: light})
}

var (
	accent        = ink("#FF944F", "#B44604").Bold(true)
	muted         = ink("#A3A6B0", "#636775")
	faint         = ink("#555865", "#B4B5BD")
	mint          = ink("#76DCC0", "#087158")
	warn          = ink("#FF827B", "#AD252C").Bold(true)
	strong        = lipgloss.NewStyle().Bold(true)
	selectedStyle = lipgloss.NewStyle().Bold(true).
			Background(lipgloss.AdaptiveColor{Dark: "#40291F", Light: "#FFE6D1"}).
			Foreground(lipgloss.AdaptiveColor{Dark: "#FFAE72", Light: "#953900"})
	button = lipgloss.NewStyle().Bold(true).
		Background(lipgloss.AdaptiveColor{Dark: "#FF944F", Light: "#C94E08"}).
		Foreground(lipgloss.AdaptiveColor{Dark: "#231B17", Light: "#FFFFFF"})
)

func trim(text string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(text, w, "…")
}
func pad(text string, w int) string {
	s := trim(text, w)
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}
func pair(left, right string, w int) string {
	if lipgloss.Width(right) > w-8 {
		return trim(left, w)
	}
	return pad(left, w-lipgloss.Width(right)) + right
}
func center(text string, w int) string {
	return strings.Repeat(" ", max(0, (w-lipgloss.Width(text))/2)) + trim(text, w)
}
func note(text string, w, n int) []string {
	if n <= 0 || w < 1 {
		return nil
	}
	lines := strings.Split(ansi.Wordwrap(plain(text), w, ""), "\n")
	if len(lines) > n {
		lines = append(lines[:n-1], strings.Join(lines[n-1:], " "))
	}
	for i, line := range lines {
		lines[i] = trim(line, w)
	}
	return lines
}
func section(lines []string, w, h int) []string {
	out := make([]string, h)
	for i, line := range lines[:min(h, len(lines))] {
		out[i] = trim(line, w)
	}
	return out
}
func window(n, index, rows int) (int, int) {
	rows = min(n, max(1, rows))
	start := min(n-rows, max(0, index-rows/2))
	return start, start + rows
}
func (m *wizard) canvasWidth() int {
	return min(112, max(8, m.width-2*min(4, m.width/26)))
}
func (m *wizard) bodyHeight() int { return max(2, min(25, m.height-6)) }
func (m *wizard) sideWidth() int {
	w := m.canvasWidth()
	if w < 72 || m.bodyHeight() < 13 || len(m.steps) < 2 || m.help || m.showFiles {
		return 0
	}
	return min(30, w/3)
}
func (m *wizard) inputWidth() int { return max(3, m.canvasWidth()-m.sideWidth()-9) }

func (m *wizard) mode() string {
	if m.action == "scenarios" {
		return "Business scenarios"
	}
	if m.action == "exercise" {
		return "Live exercise"
	}
	if m.action == "routes" {
		return "OpenAPI"
	}
	if m.action == "events" {
		return "AsyncAPI"
	}
	if m.action == "receipt" {
		return "Receipt lookup"
	}
	if m.action == "smoke" {
		return "Live smoke test"
	}
	return map[string]string{"configure": "Local setup", "quick": "Quick start", "init": "New service", "add": "Add handler", "resource": "New collection", "try": "Try an event", "stack": "Docker Compose", "browse": "Templates", "discover": "Integrations", "examples": "Examples"}[m.action]
}

func (m *wizard) header(w int) string {
	brand := accent.Render("◢██◤") + strong.Render("  Hatch")
	if m.mode() != "" && w >= 42 {
		brand += faint.Render("  /  ") + muted.Render(m.mode())
	}
	var right string
	if len(m.steps) > 1 {
		width := max(4, min(26, w-lipgloss.Width(brand)-16))
		filled := max(0, min(width, int(math.Round(float64(width)*m.motion.position))))
		right = accent.Render(strings.Repeat("━", filled)) + faint.Render(strings.Repeat("─", width-filled)) + "  " + muted.Render(fmt.Sprintf("%02d / %02d", m.index+1, len(m.steps)))
	} else {
		right = muted.Render("Go services  ") + mint.Render("●")
		if m.options.Current != nil {
			right = mint.Render("● ") + strong.Render(trim(plain(m.options.Current.ProjectName), w/2))
		}
	}
	return pair(brand, right, w)
}

func (m *wizard) sidebar(w, h int) []string {
	if m.action == "configure" || m.current() == review && m.action == "init" {
		return m.planSidebar(w, h)
	}
	lines := []string{muted.Render("WORKFLOW"), ""}
	double := h >= 2*len(m.steps)+3
	for i, s := range m.steps {
		text := short(s)
		entry := faint.Render(fmt.Sprintf("%02d", i+1)) + "  " + muted.Render(text)
		if i == m.index {
			entry = accent.Render("▸   " + text)
		} else if i < m.index || m.editing {
			entry = mint.Render("✓") + "   " + text
		}
		lines = append(lines, entry)
		if double {
			detail := ""
			if i < m.index || m.editing {
				detail = muted.Render(trim(plain(m.value(s)), w-10))
			}
			lines = append(lines, "    "+detail)
		}
	}
	if !double && m.action == "init" && m.project.ProjectName != "" && len(lines)+3 <= h {
		context := m.project.Template + " · " + m.project.Transport
		if m.project.Scenario != "" {
			context = m.project.Scenario
		}
		lines = append(lines, "", strong.Render(m.project.ProjectName), muted.Render(context))
	}
	return section(lines, w-4, h)
}

func (m *wizard) heading() string {
	if m.current() == environment && m.input.Focused() {
		return m.field.label
	}
	switch m.current() {
	case routeActions:
		return plain(m.endpoint.Method + " " + m.endpoint.Path)
	case topicActions:
		return m.topic
	case home:
		if m.options.Current != nil {
			return "Project actions"
		}
		return "Start building"
	case review:
		if m.options.DryRun {
			return "Review changes"
		}
		switch m.action {
		case "configure":
			return "Review .env changes"
		case "init":
			return "Review your service"
		case "add":
			return "Review your handler"
		case "resource":
			return "Review your collection"
		case "try":
			return "Review your event"
		case "receipt":
			return "Check an existing receipt"
		case "smoke":
			return smokeTarget(m.options.Current).label
		case "exercise":
			return projectTitle(*m.options.Current) + "   ·   Live exercise"
		case "stack":
			return "Review command"
		}
	}
	return string(m.current())
}

func (m *wizard) subtitle() string {
	switch m.current() {
	case scenario:
		return "Choose a working service with a command API, persistence and a guided exercise."
	case scenarioProfile:
		if m.action == "scenarios" {
			return projectTitle(scaffold.Project{Scenario: m.choice}) + "   ·   Review the full setup before creating files."
		}
		return "Changing profile replaces the transport, database, key-value store and tools."
	case database:
		if m.project.Scenario != "" {
			return "Store the command journal in SQLite or PostgreSQL."
		}
	case submissionID:
		if m.options.Current.ScenarioPath() != "" {
			return "Optional. Use Hatch-Submission-ID from the POST, including on replay."
		}
	case endpoints:
		return "Search by path, operation, access or topic. Enter opens a route."
	case routeActions:
		return routeDetail(m.endpoint)
	case contracts:
		if len(m.report.Channels) == 0 {
			return "No topics yet. Add a handler to document your first event."
		}
		return "Select a topic to inspect its message or run a local test."
	case topicActions:
		return m.eventFlow(m.topic)
	case payload:
		return m.eventHint()
	}
	if m.current() == environment && m.input.Focused() {
		if m.field.id == "secrets" {
			return "Variable names only. Hatch generates the values."
		}
		return "Enter a value or leave it empty for the default."
	}
	if m.current() == name && m.quick {
		if m.project.Scenario != "" {
			return m.scenarioSummary()
		}
		return m.project.Template + "   ·   " + m.project.Transport + "   ·   " + m.project.DB() + "   ·   " + m.project.KVName() + "   ·   " + m.startup()
	}
	if m.current() == home {
		if p := m.options.Current; p != nil {
			return projectTitle(*p) + "   ·   " + p.Transport + "   ·   " + p.DB() + "   ·   " + p.KVName()
		}
		return "Build an event-driven Go service."
	}
	if m.current() == review {
		if m.action == "configure" {
			if len(m.rotate) > 0 {
				return quantity(len(m.rotate), "key") + " selected for rotation. Keep a backup of .env."
			}
			return "Only .env changes. Your project recipe stays the same."
		}
		if m.action == "try" {
			return "Run your Go code with in-memory storage and messaging."
		}
		if m.action == "receipt" {
			return "GET  " + m.options.Current.SubmissionPath() + "/{id}   ·   Read only   ·   30s timeout"
		}
		if m.action == "smoke" {
			return smokeTarget(m.options.Current).detail
		}
		if m.action == "exercise" {
			return "Writes to a new demo scope on the running service. Data and receipts persist."
		}
		if m.action == "stack" {
			return "Run Docker Compose in the current project."
		}
		if m.action == "init" && m.project.Scenario != "" {
			return m.scenarioSummary()
		}
		if m.options.DryRun {
			return "Preview file changes without writing anything."
		}
		if m.action == "init" && m.operation != "" {
			if m.operation == "dev" {
				return "Start dependencies and run Go with live reload. Press q to stop."
			}
			if m.operation == "deps" {
				return "Create files and start dependencies in Docker. Choose a row to edit."
			}
			return "Create files and start the service in Docker. Choose a row to edit."
		}
		return "Choose any row to edit it before confirming."
	}
	return map[step]string{
		destination:     "Choose an environment. Only files are created unless you select local startup.",
		recipient:       "An interrupted worker can send the same message again.",
		recipientName:   "Use a logical name. Supply the actual URL and token on the worker.",
		recipientAction: "Give this operation a stable ID. Enter uses post.",
		recipientFields: "Map public fields as output=input.path. Empty sends the full JSON.",
		recipientPolicy: "Choose the guarantees this API supports. If unsure, wait for review.",
		traffic:         "Steady is a safe first choice. Queue scaling needs KEDA.",
		profiles:        "Start with an orders API or press s for business scenarios.",
		environment:     "Enter edits a setting. Use ← → to switch options.",
		name:            "Choose a name for the new project directory.",
		starter:         "Pick a starter or press s for business scenarios.",
		module:          "Use the repository path or press Enter to use the service name.",
		transport:       "How should handlers exchange messages?",
		database:        "Where should receipts and HTTP collections live?",
		keys:            "Choose a separate store for expiring keys.",
		tools:           "Use Space to select any local tools you need.",
		features:        "Customize the starter. Space turns a feature on or off.",
		handlerName:     "Choose a Go identifier for the registration.",
		kind:            "How should the handler read incoming data?",
		consume:         "Which topics should trigger this handler?",
		publish:         "List destinations in order, or leave empty to stop here.",
		resourceName:    "Name the record in singular form.",
		route:           "Press Enter for the suggested collection path.",
		fields:          "List the fields or press Enter to start with a title and status.",
		change:          "Leave empty to skip change notifications.",
		browse:          "Pick a starter or press s for business scenarios.",
		recipes:         "Pick a complete recipe. Press / to find a stack or use case.",
		discover:        "Pick an integration to start a new service with it enabled.",
		receiptID:       "Use the ID or Location from your original submission.",
		submissionID:    "Optional. Match the receipt to the original POST.",
		event:           "Choose a registered handler to run without a broker.",
		stack:           "Choose a Docker Compose operation. Review before running.",
	}[m.current()]
}

func (m *wizard) contextNote() string {
	if m.current() == environment {
		if m.field.id == "secrets" {
			return "Separate names with commas. Use suffixes like _KEY, _SECRET or _TOKEN. Values stay in the ignored .env file."
		}
		return m.field.detail
	}
	if m.current() == name && m.quick {
		return "Enter opens the full plan. Choose Setup there to change credentials, ports and startup."
	}
	switch m.current() {
	case name:
		return "Use letters, numbers, hyphens or underscores. Hatch never replaces an existing directory."
	case module:
		return "For a shared repository, try github.com/team/" + m.project.ProjectName
	case recipientName:
		return "Use 1–32 lowercase letters, digits and interior hyphens, starting with a letter. Reuse a name only to share its endpoint and credential."
	case recipientAction:
		return "For example, capture-v1. The recipient and action identify a delivery. Keep both stable across retries and releases."
	case recipientFields:
		return "For a generated resource, try id=record.id,sku=record.data.sku. A missing path stops delivery. Omit private fields."
	case handlerName:
		return "For example, OrderCreated or Dispatch. Hatch adds the Go file and registers it for you."
	case subscription:
		return "Leave blank for one shared queue. Give each independent consumer a name, like billing or audit, so one can retry while the other continues."
	case consume:
		return "Separate topics with commas. Each event runs independently, without waiting for the other inputs."
	case publish:
		return "Separate topics with commas. Every result goes to each output. A retry can repeat an earlier send."
	case resourceName:
		return "One collection includes create, list, get, replace and delete operations."
	case route:
		return "Use a static path such as /tickets. The item route adds /{id}."
	case fields:
		return "Separate fields with commas. Try units:int32:required:min=1 or title:string:nonblank:max=80. Also supports uint32, integer, number, boolean, object and array."
	case change:
		return "For example, tickets.changed includes the action, record ID, revision and data."
	case receiptID:
		return "Paste the record ID or its local path. Hatch only reads an existing result and never repeats the POST."
	case submissionID:
		if m.options.Current.ScenarioPath() != "" {
			return "A replay has a new X-Request-ID. The saved operation keeps the ID of the first submission."
		}
		return "Use X-Request-ID from the POST or request_id from hatch smoke --json. A later GET has a different ID."
	case payload:
		return m.eventFlow(m.topic)
	}
	return ""
}

func (m *wizard) textField(w, h int) []string {
	lines := []string{strong.Render(m.heading())}
	if h < 3 {
		lines = nil
	}
	if h >= 6 {
		lines = append(lines, muted.Render(trim(m.subtitle(), w)), "")
	}
	lines = append(lines, "  "+m.input.View(), accent.Render(strings.Repeat("─", max(1, w-1))))
	if h > 8 {
		lines = append(lines, "")
		for _, l := range note(m.contextNote(), w-2, 3) {
			lines = append(lines, "  "+muted.Render(l))
		}
	}
	if m.current() == name || m.current() == module {
		field := m.input.Value()
		if field == "" {
			field = m.input.Placeholder
		}
		path := "./" + field + "/"
		if m.current() == module {
			path = "module " + field
		}
		if len(lines)+4 <= h {
			lines = append(lines, "", faint.Render("  ┌ ")+muted.Render("PREVIEW"), faint.Render("  │ ")+mint.Render(trim(plain(path), w-5)))
			if len(lines) < h {
				if m.current() == name {
					lines = append(lines, faint.Render("  └── ")+muted.Render("hatch.yaml   go.mod   handlers/"))
				} else {
					lines = append(lines, faint.Render("  └── ")+muted.Render("go 1.26.0"))
				}
			}
		}
	}
	return section(lines, w, h)
}

func (m *wizard) row(row item, index, width int) string {
	active := index == m.cursor
	prefix := fmt.Sprintf("  %2d  ", index+1)
	text := plain(row.label)
	multi := m.current() == features || m.current() == tools
	if multi {
		prefix = "  ○   "
		if row.checked {
			prefix = "  ✓   "
		}
		if row.lock != "" && !row.checked {
			prefix = "  ─   "
		}
	} else if m.current() == review {
		if index == 0 {
			prefix = "  →   "
		} else {
			prefix = fmt.Sprintf("  %-2d  ", index)
		}
	}
	if active {
		marker := "›"
		if m.motion.flash >= 4 {
			marker = "»"
		}
		prefix = marker + prefix[1:]
	}
	labelWidth := min(21, max(12, width/3))
	if m.current() == starter || m.current() == browse || m.current() == review {
		labelWidth = 13
	}
	if m.current() == tools {
		labelWidth = 18
	}
	if m.current() == environment || m.action == "configure" && m.current() == review {
		labelWidth = min(22, max(12, width/2-2))
	}
	if m.current() == endpoints {
		labelWidth = min(36, max(21, width/2-2))
	}
	if m.current() == profiles || m.current() == scenarioProfile {
		labelWidth = 14
	}
	if m.current() == scenario {
		labelWidth = 24
	}
	showNote := width >= 55 || m.current() == scenario && width >= 47 || m.current() == review || m.current() == discover || m.current() == environment || m.current() == profiles || m.current() == scenarioProfile
	if m.current() == home {
		showNote = false
	}
	if showNote && width > 22 {
		if m.current() == discover && width < 52 {
			text = pair(text, strings.ToUpper(row.detail), width-8)
		} else {
			if m.current() == review && index == 0 {
				labelWidth = max(labelWidth, len(row.label)+2)
			}
			if width < 45 && m.current() != environment {
				labelWidth = min(12, width/2)
			}
			if m.current() == review && index == 0 && width < labelWidth+22 {
				labelWidth = len(row.label) + 1
			}
			right := plain(row.note)
			if m.current() == tools {
				right = fmt.Sprintf("localhost:%d", scaffold.ToolPorts[row.id])
			}
			if row.lock != "" {
				right = "Required"
				if !row.checked {
					right = "Unavailable"
				}
			}
			if active {
				text = pad(text, labelWidth) + " " + right
			} else {
				text = pad(text, labelWidth) + " " + muted.Render(trim(right, width-labelWidth-9))
			}
		}
	}
	if active {
		line := pad(prefix+text, width-2) + "  "
		if (index == 0 && m.current() == review && m.planError == nil) || row.id == "continue" {
			return button.Render(line)
		}
		return selectedStyle.Render(line)
	}
	if multi && row.checked {
		prefix = mint.Render(prefix)
	} else {
		prefix = faint.Render(prefix)
	}
	if row.lock != "" && !row.checked {
		return prefix + muted.Render(text)
	}
	return prefix + text
}

func (m *wizard) list(w, h int) []string {
	rows := m.filtered()
	n := len(rows)
	title := strong.Render(m.heading())
	if n > 0 && m.current() != review && m.current() != home && w >= 34 {
		title = pair(title, muted.Render(fmt.Sprintf("%d / %d", m.cursor+1, n)), w)
	}
	lines := []string{title}
	if h < 5 && !m.searching {
		lines = nil
	}
	if m.current() == home && m.options.Current == nil && h >= 20 && w >= 44 && !m.searching {
		lines = wordmark(m.motion.phase)
		lines = append(lines, "")
	}
	if m.searching {
		if h < 4 {
			lines = nil
		}
		lines = append(lines, accent.Render("/ ")+trim(m.filter, w-5)+accent.Render("▌"))
	} else if h >= 12 || (h >= 9 && n+4 <= h) {
		for _, row := range note(m.subtitle(), w, 2) {
			lines = append(lines, muted.Render(row))
		}
	}
	if m.action == "exercise" && m.current() == review && h >= 7 {
		lines = append(lines, mint.Render("POST "+m.options.Current.ScenarioPath()+"/{scope}/commands"))
	}
	if h >= 10 {
		lines = append(lines, "")
	}
	if n == 0 {
		lines = append(lines, muted.Render("No matches. Esc clears the search."))
		return section(lines, w, h)
	}
	selected := rows[m.cursor]
	detail := selected.note
	if selected.detail != "" && m.current() != discover {
		detail = selected.detail
	}
	if selected.lock != "" {
		detail = selected.lock
	}
	if m.current() == review && m.cursor == 0 {
		if m.action == "configure" {
			detail = "Your project recipe stays the same. Apply changes to the private .env and run hatch up to refresh containers."
			if m.options.DryRun {
				detail = "Dry run. Preview changes without writing .env."
			}
		}
		if m.action == "init" {
			detail = "./" + m.project.ProjectName + "   ·   " + m.project.Description()
			if m.project.Scenario != "" {
				detail = "POST " + m.project.ScenarioPath() + "/{scope}/commands  →  " + m.project.ScenarioTopic() + "  →  GET /operations/{id}"
			} else {
				for _, s := range scaffold.Starters {
					if s.Name == m.project.Template && s.Flow != "" {
						detail = s.Flow
						break
					}
				}
			}
		}
		if m.steps[0] == handlerName {
			detail = strings.Join(m.handler.Inputs(), ", ") + " → " + m.handler.Name
			if m.handler.Publish != "" {
				detail += " → " + strings.Join(m.handler.Outputs(), ", ")
			} else if m.handler.Recipient != "" {
				detail += " → HTTPS · " + m.handler.Recipient + " · manual review requires replay access."
			} else if m.handler.DeliverHTTP {
				detail += " → HTTPS · set the worker URL and token after reviewing the payload."
			}
		}
		if m.action == "resource" {
			detail = "GET   POST   PUT   DELETE    " + m.resource.Route()
		}
		if m.action == "stack" {
			detail = "hatch stack " + m.operation
		}
		if m.action == "smoke" {
			detail = "hatch smoke   ·   Check running stack is available for read-only checks."
		}
		if m.action == "receipt" {
			detail = "GET   " + m.receiptPath
			if m.requestID != "" {
				detail += "   ·   Verify request ID"
			}
		}
		if m.action == "try" {
			detail = m.eventFlow(m.topic)
		}
	}
	if m.current() == home && m.options.Current == nil && h >= 15 {
		lines = append(lines, "")
	}
	tailRows := 0
	if h >= 12 {
		tailRows = 4
	} else if h >= 7 && m.current() != review {
		tailRows = 2
	}
	capacity := max(1, h-len(lines)-tailRows)
	start, end := window(n, m.cursor, capacity)
	roomy := capacity >= n*2-1 && (m.current() == home || m.current() == starter || m.current() == browse || m.current() == tools || m.current() == profiles || m.current() == scenario || m.current() == scenarioProfile)
	for i := start; i < end; i++ {
		lines = append(lines, m.row(rows[i], i, w))
		if roomy && i < end-1 {
			lines = append(lines, "")
		}
	}
	if tailRows > 0 {
		if len(lines) < h-tailRows+1 {
			lines = append(lines, "")
		}
		if tailRows == 4 {
			label := "DETAILS"
			switch m.current() {
			case starter, browse:
				label = "EVENT FLOW"
			case contracts, event:
				if !strings.HasPrefix(selected.id, "#") {
					label = "EVENT FLOW"
				}
			case endpoints:
				if !strings.HasPrefix(selected.id, "#") {
					label = "OPERATION"
				}
			case profiles, scenarioProfile:
				label = "INCLUDED"
			case destination, traffic:
				label = "WHY THIS OPTION"
			case scenario, recipes:
				label = "WHAT IT DOES"
			case environment:
				label = "LOCAL SETUP"
			case review:
				label = "SUMMARY"
			case discover:
				label = strings.ToUpper(selected.detail)
			case home:
				label = "NEXT"
			}
			lines = append(lines, faint.Render("╰─ ")+accent.Render(label))
		}
		for _, s := range note(detail, w-2, h-len(lines)) {
			lines = append(lines, "  "+muted.Render(s))
		}
		if m.current() == contracts || m.current() == event || m.current() == topicActions {
			topic := selected.id
			if m.current() == topicActions {
				topic = m.topic
			}
			lines = m.previewMessage(lines, topic, w, h)
		}
	}
	return section(lines, w, h)
}

func (m *wizard) body(w, h int) []string {
	if m.help {
		lines := []string{strong.Render("Keyboard shortcuts"), ""}
		keys := [][]string{{"↑ ↓   j k", "Move through choices"}, {"Enter", "Accept a field or choice"}, {"Space", "Turn a feature or tool on or off"}, {"/   Ctrl+F", "Filter choices by name or purpose"}, {"1–9", "Highlight a numbered row"}, {"PgUp  PgDn", "Jump one screen"}, {"Shift+Tab", "Go back one step"}, {"Ctrl+R", "Review with remaining defaults"}, {"f", "Inspect the planned files at review"}, {"Ctrl+U", "Clear the current input or filter"}, {"Esc", "Close the overlay or cancel setup"}, {"Ctrl+C", "Quit without writing"}}
		for _, k := range keys {
			lines = append(lines, accent.Render(pad(k[0], 14))+k[1])
		}
		return section(lines, w, h)
	}
	if m.showFiles {
		title := "Planned files"
		if m.action == "configure" {
			title = "Changed .env keys"
		}
		lines := []string{pair(strong.Render(title), muted.Render(fmt.Sprintf("%d / %d", m.fileCursor+1, len(m.files))), w), ""}
		start, end := window(len(m.files), m.fileCursor, h-2)
		for i := start; i < end; i++ {
			if i == m.fileCursor {
				lines = append(lines, selectedStyle.Render(pad("› "+plain(m.files[i]), w)))
			} else {
				lines = append(lines, "  "+plain(m.files[i]))
			}
		}
		return section(lines, w, h)
	}
	side := m.sideWidth()
	art := m.current() == home && w >= 72 && h >= 18
	available := w - side
	if art {
		available -= 45
	}
	var rows []string
	if m.input.Focused() {
		rows = m.textField(available, h)
	} else {
		rows = m.list(available, h)
	}
	if side > 0 {
		nav := m.sidebar(side, h)
		for i := range rows {
			rows[i] = pad(nav[i], side-4) + faint.Render("│") + "   " + rows[i]
		}
	}
	if art {
		icon := capsule(m.motion.phase)
		offset := (h - len(icon)) / 2
		for i, s := range icon {
			rows[offset+i] = pad(rows[offset+i], available+3) + center(s, 42)
		}
	}
	return rows
}
func (m *wizard) footer(w int) string {
	if m.help {
		return muted.Render("Esc or ?  close shortcuts")
	}
	if m.showFiles {
		return muted.Render("↑↓ move   PgUp PgDn jump   Esc back")
	}
	if m.searching {
		return muted.Render("↑↓ move   enter choose   esc clear")
	}
	if m.current() == environment {
		if m.input.Focused() {
			return muted.Render("enter save   esc discard   ctrl+u clear   ctrl+r save & review")
		}
		return muted.Render("↑↓ move   enter edit   ctrl+r review   / search   ←→ change   ? help")
	}
	hints := []string{}
	if !m.input.Focused() {
		hints = append(hints, "↑↓ move")
		if m.current() == features || m.current() == tools {
			hints = append(hints, "space toggle")
		}
	}
	apply := "next"
	if m.current() == home {
		apply = "select"
	}
	if m.current() == review {
		apply = "confirm"
		if m.cursor > 0 {
			apply = "edit"
			if m.action == "smoke" || m.action == "exercise" {
				apply = "cancel"
			}
		}
	}
	if m.editing {
		apply = "review"
	}
	hints = append(hints, "enter "+apply)
	if m.current() == starter || m.current() == browse || m.current() == profiles {
		hints = append(hints, "s scenarios")
	}
	if m.index > 0 {
		hints = append(hints, "⇧tab back")
	}
	if m.current() == review && len(m.files) > 0 {
		if m.action == "configure" {
			hints = append(hints, "f keys")
		} else {
			hints = append(hints, "f files")
		}
	}
	if !m.input.Focused() && m.current() != review {
		hints = append(hints, "/ search")
	}
	if m.current() == home {
		hints = append(hints, "q quit")
	} else {
		hints = append(hints, "esc cancel")
	}
	if m.input.Focused() {
		hints = append(hints, "F1 help")
	} else {
		hints = append(hints, "? help")
	}
	if m.action == "init" && m.current() != review {
		hints = append(hints, "ctrl+r review")
	}
	var parts []string
	for _, hint := range hints {
		a, b, _ := strings.Cut(hint, " ")
		next := append(parts, strong.Render(a)+muted.Render(" "+b))
		if lipgloss.Width(strings.Join(next, "   ")) > w {
			break
		}
		parts = next
	}
	return strings.Join(parts, "   ")
}
func (m *wizard) View() string {
	if m.confirmed {
		return ""
	}
	w, h := m.canvasWidth(), m.bodyHeight()
	if m.width < 20 || m.height < 8 {
		return trim("Resize · Esc quits", max(1, m.width-1))
	}
	lines := []string{m.header(w), faint.Render(strings.Repeat("─", w)), ""}
	issue := m.problem
	if issue == nil {
		issue = m.planError
	}
	var messages []string
	if issue != nil && !m.help && !m.showFiles {
		for _, row := range note(issue.Error(), w-3, min(2, h-1)) {
			messages = append(messages, warn.Render("!  "+row))
		}
	}
	body := append(m.body(w, h-len(messages)), messages...)
	lines = append(lines, body...)
	lines = append(lines, faint.Render(strings.Repeat("─", w)), m.footer(w))
	offset := strings.Repeat(" ", max(0, (m.width-w)/2))
	for i, line := range lines {
		lines[i] = offset + trim(line, w)
	}
	return strings.Repeat("\n", max(0, (m.height-len(lines))/2)) + strings.Join(lines, "\n")
}

func (m *wizard) planSidebar(w, h int) []string {
	p := m.project
	parts := []string{muted.Render("PROJECT"), "", strong.Render(trim(p.ProjectName+"/", w-6))}
	if m.action == "configure" {
		parts = append(parts, faint.Render("├─ ")+"hatch.yaml", faint.Render("└─ ")+".env "+mint.Render("· private"), "", muted.Render("LOCAL SETUP"), "", strong.Render(m.environmentSummary()))
		if len(p.Secrets()) > 0 {
			parts = append(parts, "", muted.Render("MANAGED KEYS"), "")
			for i, key := range p.Secrets() {
				if len(parts) >= h-1 && i < len(p.Secrets())-1 {
					parts = append(parts, muted.Render(fmt.Sprintf("+ %d more", len(p.Secrets())-i)))
					break
				}
				symbol := mint.Render("●  ")
				for _, k := range m.rotate {
					if k == key.Key {
						symbol = accent.Render("↻  ")
					}
				}
				parts = append(parts, symbol+trim(key.Key, w-9))
			}
		}
		return section(parts, w-5, h)
	}
	files := []string{"go.mod", "hatch.yaml", "handlers/", "internal/"}
	if p.Scenario != "" {
		files = []string{"CASE.md", "exercise.json", "expected.json", "internal/domain/", "hatch.yaml"}
	}
	for _, name := range files {
		parts = append(parts, faint.Render("├─ ")+name)
	}
	if p.WithAPIWeaver {
		parts = append(parts, faint.Render("├─ ")+"api/")
	}
	parts = append(parts, faint.Render("├─ ")+".env "+mint.Render("· private"))
	parts = append(parts, faint.Render("└─ ")+"docker-compose.yml", "", muted.Render("LOCAL STACK"), "")
	deps := p.DependencyLabels()
	if len(deps) == 0 {
		parts = append(parts, mint.Render("No server required"))
	}
	for i, dep := range deps {
		if len(parts) == h-1 && i < len(deps)-1 {
			parts = append(parts, muted.Render(fmt.Sprintf("+ %d more", len(deps)-i)))
			break
		}
		parts = append(parts, mint.Render("●  ")+trim(dep, w-9))
	}
	return section(parts, w-5, h)
}

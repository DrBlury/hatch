package ui

import (
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/harmonica"
	"github.com/drblury/hatch/internal/scaffold"
)

type frame time.Time

type motion struct {
	position, speed, target float64
	flash                   int
	phase                   int
}

var spring = harmonica.NewSpring(harmonica.FPS(40), 18, 0.84)

func (m *wizard) progress() float64 { return float64(m.index+1) / float64(len(m.steps)) }
func (a *motion) open(target float64, still bool) {
	a.target = target
	a.flash = 10
	if still {
		a.position = target
		a.speed = 0
		a.flash = 0
	}
}
func (m *wizard) tick() tea.Cmd {
	if m.options.NoMotion {
		return nil
	}
	// Render quickly only while moving. The home illustration breathes at rest.
	delay := time.Second / 40
	if m.motion.flash == 0 && math.Abs(m.motion.position-m.motion.target) < 0.001 {
		delay = 150 * time.Millisecond
		if m.current() != home {
			delay = 200 * time.Millisecond
		}
	}
	return tea.Tick(delay, func(t time.Time) tea.Msg { return frame(t) })
}
func (m *wizard) advance() tea.Cmd {
	if m.options.NoMotion {
		return nil
	}
	a := &m.motion
	a.position, a.speed = spring.Update(a.position, a.speed, a.target)
	if math.Abs(a.position-a.target) < 0.0001 && math.Abs(a.speed) < 0.001 {
		a.position, a.speed = a.target, 0
	}
	if a.flash > 0 {
		a.flash--
	}
	a.phase = (a.phase + 1) % 120
	return m.tick()
}
func (m *wizard) move(key string, n int, index *int) {
	if n == 0 {
		*index = 0
		return
	}
	switch key {
	case "up", "k":
		*index = (*index + n - 1) % n
	case "down", "j", "tab":
		*index = (*index + 1) % n
	case "home", "g":
		*index = 0
	case "end", "G":
		*index = n - 1
	case "pgdown":
		*index = min(n-1, *index+max(3, m.bodyHeight()-6))
	case "pgup":
		*index = max(0, *index-max(3, m.bodyHeight()-6))
	}
}
func appendQuery(current string, key tea.KeyMsg) string {
	value := string(key.Runes)
	if key.Type == tea.KeySpace {
		value = " "
	}
	s := []rune(current + plain(value))
	return string(s[:min(len(s), 60)])
}

func (m *wizard) search(k tea.KeyMsg) bool {
	switch k.String() {
	case "esc":
		m.searching, m.filter, m.cursor = false, "", 0
	case "ctrl+u":
		m.filter, m.cursor = "", 0
	case "backspace":
		runes := []rune(m.filter)
		if len(runes) > 0 {
			m.filter = string(runes[:len(runes)-1])
			m.cursor = 0
		}
	case "enter", "up", "down", "tab", "shift+tab", "ctrl+b", "pgdown", "pgup", "home", "end":
		return false
	default:
		if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
			m.filter = appendQuery(m.filter, k)
			m.cursor = 0
		}
	}
	return true
}
func (m *wizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		if key.Width > 0 && key.Height > 0 {
			m.width, m.height = key.Width, key.Height
		}
		m.input.Width = m.inputWidth()
		return m, nil
	case frame:
		return m, m.advance()
	case tea.KeyMsg:
		m.problem = nil
		k := key.String()
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		if m.help {
			if k == "?" || k == "esc" || k == "f1" || k == "enter" || k == "q" {
				m.help = false
			}
			return m, nil
		}
		if m.showFiles {
			if k == "f" || k == "esc" || k == "enter" || k == "q" {
				m.showFiles = false
			} else {
				m.move(k, len(m.files), &m.fileCursor)
			}
			return m, nil
		}
		if m.searching && k != "f1" && k != "ctrl+r" && m.search(key) {
			return m, nil
		}
		if k == "f1" || (k == "?" && !m.input.Focused()) {
			m.help = true
			return m, nil
		}
		if m.current() == environment && m.input.Focused() && (k == "esc" || k == "shift+tab" || k == "ctrl+b") {
			m.endEdit()
			return m, nil
		}
		if k == "esc" {
			if m.fromHome && m.current() != home {
				m.begin("", []step{home})
				return m, nil
			}
			return m, tea.Quit
		}
		if k == "shift+tab" || k == "ctrl+b" || (!m.input.Focused() && k == "backspace") {
			m.back()
			return m, m.blink()
		}
		if k == "enter" || k == "ctrl+r" || (m.input.Focused() && k == "tab") {
			if k == "enter" && m.searching && (m.current() == features || m.current() == tools) {
				rows := m.filtered()
				if len(rows) > 0 {
					id := rows[m.cursor].id
					m.problem = m.toggle()
					m.filter, m.searching = "", false
					for i, x := range m.items() {
						if x.id == id {
							m.cursor = i
							break
						}
					}
				}
				return m, nil
			}
			// Ctrl+R jumps to review using the current choice and remaining defaults.
			if k == "ctrl+r" && m.current() == review {
				return m, nil
			}
			if k == "ctrl+r" && m.current() == environment && !m.input.Focused() {
				m.filter, m.searching, m.cursor = "", false, 0
			}
			m.problem = m.next()
			if m.confirmed {
				return m, tea.Quit
			}
			if k == "ctrl+r" && m.problem == nil && (m.action == "init" || m.action == "configure") && m.project.ProjectName != "" {
				if m.project.Module == "" {
					m.project.Module = scaffold.DefaultModule(m.project.ProjectName)
				}
				m.project.Resolve()
				m.editing = false
				if m.current() != review {
					m.goTo(len(m.steps) - 1)
				}
			}
			return m, m.blink()
		}
		if !m.input.Focused() {
			if k == "s" && (m.current() == starter || m.current() == browse || m.current() == profiles) {
				m.openScenarios()
				return m, nil
			}
			if key.Type == tea.KeyRunes && len(key.Runes) > 1 && !key.Paste {
				var cmd tea.Cmd
				for _, r := range key.Runes {
					_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
					if m.confirmed {
						break
					}
				}
				return m, cmd
			}
			if m.current() == review {
				if k == "f" && len(m.files) > 0 {
					m.showFiles = true
					return m, nil
				}
			} else if k == "/" || k == "ctrl+f" || key.Paste {
				m.searching, m.filter, m.cursor = true, "", 0
				if key.Paste {
					m.search(key)
				}
				return m, nil
			}
			if k == "q" && m.current() == home {
				m.confirmed = true
				return m, tea.Quit
			}
			if (k == " " || k == "left" || k == "right") && m.current() == environment && !m.searching {
				rows := m.filtered()
				if len(rows) > 0 && rows[m.cursor].id != "continue" {
					dir := 1
					if k == "left" {
						dir = -1
					}
					m.problem = m.setting(rows[m.cursor], dir)
					if !m.options.NoMotion {
						m.motion.flash = 6
					}
				}
				return m, m.blink()
			}
			if k == " " && (m.current() == features || m.current() == tools) {
				m.problem = m.toggle()
				if !m.options.NoMotion {
					m.motion.flash = 6
				}
				return m, nil
			}
			n := len(m.filtered())
			if k == "0" && m.current() == review && m.action == "init" && n > 10 {
				m.cursor = 10
			} else if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
				index := int(k[0] - '1')
				if m.current() == review {
					index++
				}
				if index < n {
					m.cursor = index
				}
			} else {
				m.move(k, n, &m.cursor)
			}
			return m, nil
		}
	}
	if !m.input.Focused() {
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// Never interpret control codes from a project file as terminal instructions.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || (r >= 127 && r < 160) {
			return ' '
		}
		return r
	}, s)
}

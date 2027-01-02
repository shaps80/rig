package main

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

var interactive = term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
var colors = term.IsTerminal(int(os.Stdout.Fd())) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"

func paint(code, text string) string {
	if !colors {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}
func icon(mark string) string {
	return paint(map[string]string{"✓": "32", "↑": "36", "!": "33", "?": "36", "✗": "31", "○": "2", "◇": "2"}[mark], mark)
}

// A menu can be a single-choice prompt or a checklist. Only interactive
// rows participate in navigation, even when section headings wrap.
type row struct {
	label, id, branch, section string
}
type summary struct {
	title string
	items []string
}
type itemState struct {
	locked, invalid, reserveWarnings bool
	warning, guidance                string
	detail, description              string
}
type menu struct {
	title, action        string
	rows                 []row
	summaries            []summary
	index, width, height int
	accepted             bool
	choices              Selection
	evaluate             func(Selection) map[string]itemState
	onSelect             func(Selection, string)
}

func (m menu) firstInvalid(states map[string]itemState) int {
	for i, item := range m.rows {
		if states[item.id].invalid {
			return i
		}
	}
	return -1
}

func (m menu) Init() tea.Cmd { return nil }
func (m menu) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = key.Width, key.Height
	case tea.KeyMsg:
		switch key.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "enter":
			if m.evaluate != nil {
				if i := m.firstInvalid(m.evaluate(m.choices)); i >= 0 {
					m.index = i
					return m, nil
				}
			}
			m.accepted = true
			return m, tea.Quit
		case "up", "k":
			m.index = max(0, m.index-1)
		case "down", "j":
			m.index = min(max(0, len(m.rows)-1), m.index+1)
		case "home":
			m.index = 0
		case "end":
			m.index = max(0, len(m.rows)-1)
		case " ":
			if m.evaluate != nil && len(m.rows) > 0 {
				id := m.rows[m.index].id
				if !m.evaluate(m.choices)[id].locked {
					m.choices[id] = !m.choices[id]
					if m.choices[id] && m.onSelect != nil {
						m.onSelect(m.choices, id)
					}
				}
			}
		}
	}
	return m, nil
}
func (m menu) run() (int, bool, error) {
	end, err := tea.NewProgram(m).Run()
	if err != nil {
		return 0, false, err
	}
	result := end.(menu)
	return result.index, result.accepted, nil
}
func (m menu) itemLine(i, width int, state itemState) string {
	item := m.rows[i]
	cursor := "  "
	if i == m.index {
		cursor = paint("2", "❯ ")
	}
	prefix := cursor
	if m.evaluate != nil {
		box := "[ ]"
		if state.invalid {
			box = paint("2", "[!]")
		} else if state.locked {
			box = paint("2", "[✓]")
		} else if m.choices[item.id] {
			box = "[" + icon("✓") + "]"
		}
		branch := item.branch
		if branch != "" && ansi.StringWidth(branch)+12 > width {
			branch = "└─ "
		}
		prefix += paint("2", branch) + box + " "
	}
	text := ansi.Truncate(prefix+item.label, width, "…")
	if m.evaluate == nil && i != m.index {
		return paint("2", text)
	}
	return text
}
func (m menu) summaryLines(w int) []string {
	var lines []string
	for _, s := range m.summaries {
		if len(s.items) == 0 {
			continue
		}
		lines = append(lines, paint("1", s.title))
		for _, l := range strings.Split(ansi.Wrap(strings.Join(s.items, ", "), w, ""), "\n") {
			lines = append(lines, paint("2", l))
		}
		lines = append(lines, "")
	}

	return lines
}

func contentWidth() int {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w <= 0 {
		w = 80
	}
	return max(1, w-3)
}

func (m menu) printSummaries() {
	lines := m.summaryLines(contentWidth())
	if len(lines) == 0 {
		return
	}
	fmt.Println()
	for _, l := range lines[:len(lines)-1] {
		if l == "" {
			fmt.Println()
		} else {
			fmt.Println("  " + l)
		}
	}
}

func (m menu) View() string {
	if m.accepted {
		return ""
	}
	w, h := m.width, m.height
	if w == 0 {
		w = 80
	}
	if h == 0 {
		h = 24
	}
	w = max(1, w-3)
	h = max(1, h-1)
	var states map[string]itemState
	if m.evaluate != nil {
		states = m.evaluate(m.choices)
	}
	var lines []string
	if m.evaluate != nil {
		lines = append(lines, "")
	}
	if m.title != "" {
		lines = append(lines, paint("1", m.title), "")
	}
	lines = append(lines, m.summaryLines(w)...)
	focus := 0
	var footer []string
	for i, item := range m.rows {
		if item.section != "" {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, paint("1", item.section), "")
		}
		if i == m.index {
			focus = len(lines)
		}
		lines = append(lines, m.itemLine(i, w, states[item.id]))
	}
	if m.evaluate != nil && len(m.rows) > 0 {
		action := m.action
		if m.firstInvalid(states) >= 0 {
			action = "Review"
		}
		footer = checklistFooter(states[m.rows[m.index].id], w, h, keyHints(w, action))
	} else {
		footer = []string{"", singleHints(w, m.action)}
	}
	// Reserve the footer before slicing the viewport so focus never scrolls
	// behind the description or shortcuts.
	if len(footer) >= h {
		footer = footer[len(footer)-h+1:]
	}
	limit := h - len(footer)
	if len(lines) > limit {
		start := min(max(0, focus-limit+min(3, limit)), len(lines)-limit)
		lines = lines[start : start+limit]
	}
	lines = append(lines, footer...)
	for i, l := range lines {
		if l != "" {
			lines[i] = "  " + ansi.Truncate(l, w, "…")
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func singleHints(width int, action string) string {
	if action == "" {
		action = "Select"
	}
	full := "↑↓ " + paint("2", "Move") + "   enter " + paint("2", action) + "   esc " + paint("2", "Cancel")
	if ansi.StringWidth(full) <= width {
		return full
	}
	if compact := "↑↓  enter " + paint("2", action) + "  esc"; action != "Select" && ansi.StringWidth(compact) <= width {
		return compact
	}
	return "↑↓  enter  esc"
}

func keyHints(width int, action string) string {
	key := func(name, action string) string {
		return name + " " + paint("2", action)
	}
	move, cancel := key("↑↓", "Move"), key("esc", "Cancel")
	if action == "" {
		return singleHints(width, "")
	}
	toggle, save := key("space", "Toggle"), key("enter", action)
	full := strings.Join([]string{move, toggle, save, cancel}, "   ")
	if ansi.StringWidth(full) <= width {
		return full
	}
	compact := strings.Join([]string{"↑↓", toggle, save, "esc"}, "  ")
	if ansi.StringWidth(compact) <= width {
		return compact
	}
	if compact = "↑↓ space  " + save + "  esc"; ansi.StringWidth(compact) <= width {
		return compact
	}
	if width >= 18 {
		return "↑↓ space enter esc"
	}
	return "space enter esc"
}

func divider(width int) string {
	return paint("2", strings.Repeat("─", min(32, width)))
}

func checklistFooter(state itemState, w, h int, hints string) []string {
	var ret []string
	if h >= 12 {
		ret = []string{"", divider(w)}
	}
	if state.reserveWarnings {
		// Reserve the same space on every row so toggling a warning never moves the list.
		rows := min(max(5, (100+w-1)/w+2), max(2, h-len(ret)-4))
		var lines []string
		add := func(text string, limit int, secondary bool) {
			if limit <= 0 || text == "" {
				return
			}
			parts := strings.Split(ansi.Wrap(text, w, ""), "\n")
			if len(parts) > limit {
				parts[limit-1] = ansi.Truncate(strings.Join(parts[limit-1:], " "), w, "…")
				parts = parts[:limit]
			}
			for _, l := range parts {
				if secondary {
					l = paint("2", l)
				}
				lines = append(lines, l)
			}
		}
		if state.warning == "" {
			available := rows
			if state.guidance != "" {
				available = max(1, rows-2)
			}
			add(state.description, min(2, available-1), true)
			add(state.detail, available-len(lines), true)
			if state.guidance != "" {
				if len(lines)+1 < rows {
					lines = append(lines, "")
				}
				add(state.guidance, rows-len(lines), false)
			}
		} else {
			height := func(text string) int {
				if text == "" {
					return 0
				}
				return 1 + strings.Count(ansi.Wrap(text, w, ""), "\n")
			}
			lock := 0
			if state.locked {
				lock = 1
			}
			guide := min(height(state.guidance), max(0, rows-lock-1))
			available := rows - lock - guide
			gap := guide > 0 && available > 1
			if gap {
				available--
			}
			add(state.description, min(2, available-height(state.warning)), true)
			add(state.warning, available-len(lines), true)
			add(state.detail, lock, true)
			if gap {
				lines = append(lines, "")
			}
			add(state.guidance, guide, false)
		}
		ret = append(ret, lines...)
		for i := len(lines); i < rows; i++ {
			ret = append(ret, "")
		}
		if h >= 7 {
			ret = append(ret, "")
		}
		return append(ret, hints)
	}
	rows := min(3, (56+w-1)/w)
	text := strings.Split(ansi.Wrap(state.detail, w, ""), "\n")
	if state.description != "" {
		desc := strings.Split(ansi.Wrap(state.description, w, ""), "\n")
		rows += min(2, (44+w-1)/w)
		rows = min(rows, max(2, h-len(ret)-5))
		// Reserve space for the status even when the description wraps.
		limit := max(1, rows-len(text))
		if len(desc) > limit {
			desc[limit-1] = ansi.Truncate(strings.Join(desc[limit-1:], " "), w, "…")
			desc = desc[:limit]
		}
		text = append(desc, text...)
	} else {
		rows = min(rows, max(1, h-len(ret)-5))
	}
	for i := 0; i < rows; i++ {
		line := ""
		if i < len(text) {
			line = text[i]
		}
		if i == rows-1 && len(text) > rows {
			line = ansi.Truncate(strings.Join(text[i:], " "), w, "…")
		}
		ret = append(ret, paint("2", line))
	}
	if h >= 10 {
		ret = append(ret, "", "")
	} else if h >= 6 {
		ret = append(ret, "")
	}
	return append(ret, hints)
}
func targets(command, target string) ([]Machine, error) {
	if target == "local" {
		return []Machine{{}}, nil
	}
	all := machines()
	if target == "all" {
		if command == "install" {
			return nil, fmt.Errorf("install targets one machine at a time")
		}
		return all, nil
	}
	if target != "" {
		for _, host := range all[1:] {
			if strings.EqualFold(target, host.Label) {
				return []Machine{host}, nil
			}
		}
		return nil, fmt.Errorf("unknown or unavailable Rex host %q", target)
	}
	if !interactive || len(all) == 1 {
		return all[:1], nil
	}
	m := menu{title: "Select a machine"}
	for _, host := range all {
		m.rows = append(m.rows, row{label: host.name()})
	}
	if command != "install" {
		m.rows = append(m.rows, row{label: "All Machines"})
	}
	i, ok, err := m.run()
	if !ok {
		return nil, err
	}
	if i == len(all) {
		return all, nil
	}
	return all[i : i+1], nil
}

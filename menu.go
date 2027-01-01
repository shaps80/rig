package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"
	"os"
	"strings"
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

type row struct{ label, id string }
type menu struct {
	title, comparison string
	rows              []row
	index, height     int
	accepted          bool
	report            *Report
}

func (m menu) Init() tea.Cmd { return nil }
func (m menu) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = key.Height
	case tea.KeyMsg:
		switch key.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "enter":
			m.accepted = true
			return m, tea.Quit
		case "up", "k":
			if m.index > 0 {
				m.index--
			}
		case "down", "j":
			if m.index < len(m.rows)-1 {
				m.index++
			}
		case " ":
			if r := m.report; r != nil {
				id := m.rows[m.index].id
				if r.Manifest.supported(id, r.OS) && r.Manifest.required(r.Selected)[id] == "" {
					r.Selected[id] = !r.Selected[id]
				}
			}
		}
	}
	return m, nil
}
func (m menu) View() string {
	if m.accepted {
		return ""
	}
	var b strings.Builder
	if m.comparison != "" {
		fmt.Fprintf(&b, "  %s\n\n", m.comparison)
	} else if m.title != "" {
		fmt.Fprintf(&b, "  %s\n\n", paint("1", m.title))
	}
	start := 0
	end := len(m.rows)
	if limit := m.height - 6; limit > 0 && limit < end {
		start = max(0, min(m.index-limit/2, end-limit))
		end = start + limit
	}
	var locked map[string]string
	if m.report != nil {
		locked = m.report.Manifest.required(m.report.Selected)
	}
	for i := start; i < end; i++ {
		item := m.rows[i]
		cursor := "  "
		if i == m.index {
			cursor = paint("36", "❯ ")
		}
		text := item.label
		if r := m.report; r != nil {
			id := item.id
			box := "[ ]"
			note := ""
			if r.Selected[id] || locked[id] != "" {
				box = "[" + icon("✓") + "]"
			}
			if r.Found[id] {
				note = "detected"
			}
			if _, ok := r.Selected[id]; !ok {
				note = "new"
			}
			if locked[id] != "" {
				note = "required by " + r.Manifest.Tools[locked[id]].Name
			}
			if !r.Manifest.supported(id, r.OS) {
				box = "[–]"
				note = "unsupported"
			}
			text = fmt.Sprintf("%s %-29s %s", box, item.label, paint("2", note))
		}
		fmt.Fprintln(&b, "  "+cursor+text)
	}
	hint := "↑↓ Move   Enter Select   Esc Cancel"
	if m.report != nil {
		hint = "↑↓ Move   Space Toggle   Enter Save choices   Esc Cancel"
	}
	return b.String() + "\n  " + paint("2", hint) + "\n"
}
func (m menu) run() (int, bool, error) {
	end, e := tea.NewProgram(m).Run()
	if e != nil {
		return 0, false, e
	}
	result := end.(menu)
	return result.index, result.accepted, nil
}
func toolRows(m Manifest) []row {
	var rows []row
	deps := map[string]bool{}
	for _, t := range m.Tools {
		for _, d := range t.Dependencies {
			deps[d] = true
		}
	}
	expanded := map[string]bool{}
	var add func(string, string)
	add = func(id, prefix string) {
		t := m.Tools[id]
		label := t.Name
		if prefix != "" {
			label = prefix + "↳ " + label
		}
		rows = append(rows, row{label, id})
		if expanded[id] {
			return
		}
		expanded[id] = true
		for _, d := range t.Dependencies {
			add(d, prefix+"  ")
		}
	}
	for _, id := range m.ids() {
		if !deps[id] {
			add(id, "")
		}
	}
	return rows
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

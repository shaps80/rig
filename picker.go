package main

import (
	"maps"
	"strings"
)

// Dependency rows follow the manifest, independently of the current choices.
// Hide redundant direct edges, e.g. A -> C when A -> B -> C already exists.
func toolRows(m Manifest, visible Selection, title string) []row {
	ids := m.ids()
	children := map[string][]string{}
	parents := map[string]int{}
	for _, id := range ids {
		if !visible[id] {
			continue
		}
		direct := Selection{}
		for _, d := range m.Tools[id].Dependencies {
			if visible[d] {
				direct[d] = true
			}
		}
		indirect := m.required(direct)
		for _, d := range m.Tools[id].Dependencies {
			if direct[d] && indirect[d] == "" {
				children[id] = append(children[id], d)
				parents[d]++
				delete(direct, d)
			}
		}
	}
	var rows []row
	section := title
	var visit func(id, branch, indent string)
	visit = func(id, branch, indent string) {
		rows = append(rows, row{id: id, label: m.Tools[id].Name, branch: branch, section: section})
		section = ""
		var nested []string
		for _, child := range children[id] {
			if parents[child] == 1 {
				nested = append(nested, child)
			}
		}
		for i, child := range nested {
			if i == len(nested)-1 {
				visit(child, indent+"└── ", indent+"    ")
			} else {
				visit(child, indent+"├── ", indent+"│   ")
			}
		}
	}
	for _, id := range ids {
		if visible[id] && parents[id] == 0 {
			visit(id, "", "    ")
		}
	}
	section = "Shared dependencies"
	for _, id := range ids {
		if visible[id] && parents[id] > 1 {
			visit(id, "", "    ")
		}
	}
	return rows
}

// List the selected roots responsible for each dependency. An intermediate
// tool only becomes a root when no selected parent needs it.
func (m Manifest) reasons(selected Selection) map[string][]string {
	reasons := map[string][]string{}
	locked := m.required(selected)
	for _, root := range m.ids() {
		if !selected[root] || locked[root] != "" {
			continue
		}
		for dep := range m.required(Selection{root: true}) {
			reasons[dep] = append(reasons[dep], m.Tools[root].Name)
		}
	}
	return reasons
}

func listNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

type pickerMode int

const (
	installChoices pickerMode = iota
	manageChoices
)

func newPicker(r Report, mode pickerMode) menu {
	manage := mode == manageChoices
	visible := Selection{}
	var installed, unsupported, managed []string
	title := "Select tools"
	choices := maps.Clone(r.Selected)
	if manage {
		title = "Manage tools"
		choices = maps.Clone(r.Managed)
	}
	if choices == nil {
		choices = Selection{}
	}
	for _, id := range r.Manifest.ids() {
		name := r.Manifest.Tools[id].Name
		switch {
		case !r.Manifest.supported(id, r.OS):
			unsupported = append(unsupported, name)
		case !manage && r.Found[id]:
			if r.Managed[id] {
				managed = append(managed, name)
			} else {
				installed = append(installed, name)
			}
		default:
			visible[id] = true
		}
	}
	ui := menu{
		rows:      toolRows(r.Manifest, visible, title),
		summaries: []summary{{"Installed", installed}, {"Managed", managed}, {"Unsupported", unsupported}},
		choices:   choices,
	}
	if mode == installChoices {
		ui.action = "Install"
	} else {
		ui.action = "Save"
	}
	if manage {
		for i, item := range ui.rows {
			info := r.Providers[item.id]
			if strings.HasPrefix(info.Approval, "system:") {
				ui.rows[i].label += paint("2", "  System → Homebrew")
			}
		}
		// Older preferences could exclude installed dependencies. Complete
		// the draft without changing saved ownership until the user confirms.
		r.Manifest.includeRequired(choices)
		ui.onSelect = func(s Selection, _ string) { r.Manifest.includeRequired(s) }
	}
	ui.evaluate = func(s Selection) map[string]itemState {
		reasons := r.Manifest.reasons(s)
		states := map[string]itemState{}
		changed := false
		for id := range visible {
			tool := r.Manifest.Tools[id]
			state := itemState{detail: tool.Description, reserveWarnings: manage}
			if mode == installChoices && r.Managers != nil {
				ref, problem := resolvePackage(r.OS, tool.Providers[r.OS], r.Managers)
				state.description = tool.Description
				if problem != "" {
					state.detail = problem
				} else {
					state.detail = managerNames[ref.Manager] + " • " + ref.Name
				}
			}
			if manage {
				state.description = state.detail
				changed = changed || s[id] != r.Managed[id]
			}
			parents := reasons[id]
			switch {
			case len(parents) > 0:
				state.locked = true
				state.detail = "Required by " + listNames(parents) + "."
			case manage:
				availability := "Not installed"
				if r.Found[id] {
					availability = "Installed"
				}
				ownership := "Unmanaged"
				if s[id] {
					ownership = "Managed"
				}
				state.detail = availability + " • " + ownership
			}
			if info, ok := r.Providers[id]; manage && ok {
				if info.Problem != "" {
					state.warning = info.message()
					state.invalid = s[id]
					if state.invalid {
						state.guidance = info.guidance()
					}
					if !state.locked {
						state.detail = ""
					}
				} else if state.locked {
					state.detail = info.Detail + " • " + state.detail
				} else if s[id] {
					state.detail = "Managed • " + info.Detail
				} else {
					state.detail = "Unmanaged • " + info.Detail
				}
			}
			states[id] = state
		}
		if changed && ui.firstInvalid(states) < 0 {
			hint := "Run '" + paint("32", "rig update") + "' to apply."
			for id, state := range states {
				state.guidance = hint
				states[id] = state
			}
		}
		return states
	}
	return ui
}

func pickTools(r Report, mode pickerMode) (Selection, bool, error) {
	picker := newPicker(r, mode)
	if len(picker.rows) == 0 {
		picker.printSummaries()
		return nil, false, nil
	}
	_, ok, err := picker.run()
	return picker.choices, ok, err
}

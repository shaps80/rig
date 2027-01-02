package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func windowsReport(t *testing.T) Report {
	t.Helper()
	m, err := parse(example)
	if err != nil {
		t.Fatal(err)
	}
	r := Report{Manifest: m, OS: "windows", Selected: Selection{}, Managed: Selection{}, Found: map[string]bool{}}
	for id := range m.Tools {
		r.Selected[id] = m.supported(id, r.OS)
	}
	return r
}

func TestPickerTree(t *testing.T) {
	r := windowsReport(t)
	r.OS = "darwin"
	for id := range r.Selected {
		r.Selected[id] = r.Manifest.supported(id, r.OS)
	}
	p := newPicker(r)
	counts := map[string]int{}
	for _, row := range p.rows {
		counts[row.id]++
		if row.id == "git" && row.section != "Shared dependencies" {
			t.Error("missing shared heading")
		}
		if row.id == "neovim" && row.branch != "" {
			t.Errorf("incorrect depth: %q", row.branch)
		}
	}
	for id := range r.Manifest.Tools {
		want := 0
		if r.Selected[id] {
			want = 1
		}
		if counts[id] != want {
			t.Error(id, counts[id], want)
		}
	}
	git := p.evaluate(p.choices)["git"]
	if !git.locked || git.detail != "Required by Oh My Zsh and tig." {
		t.Fatal(git)
	}
	p.choices["omz"] = false
	if got := p.evaluate(p.choices)["git"].detail; got != "Required by tig." {
		t.Fatal(got)
	}
	p.choices["tig"] = false
	if p.evaluate(p.choices)["git"].locked {
		t.Fatal("Git still locked")
	}
}

func TestExistingDependencyOwnership(t *testing.T) {
	r := windowsReport(t)
	for id := range r.Manifest.Tools {
		r.Found[id] = id != "fd" && id != "rg"
	}
	p := newPicker(r)
	p.height = 40
	if !p.choices["fd"] || !p.choices["rg"] || p.choices["git"] || p.choices["tig"] {
		t.Fatal(p.choices)
	}
	if v := ansi.Strip(p.View()); !strings.Contains(v, "Unsupported") || !strings.Contains(v, "enter Apply") || strings.Count(v, "Neovim") != 1 {
		t.Fatal(v)
	}
	r.Managed["tig"] = true
	p = newPicker(r)
	for i, item := range p.rows {
		if item.id == "git" {
			p.index = i
			break
		}
	}
	if p.rows[p.index].id != "git" || p.rows[p.index].branch == "" {
		t.Fatal(p.rows)
	}
	state := p.evaluate(p.choices)["git"]
	if !state.locked || !p.choices["git"] || r.Managed["git"] {
		t.Fatal("expected a locked dependency in the draft only")
	}
	old := colors
	defer func() { colors = old }()
	colors = true
	if !strings.Contains(p.itemLine(p.index, 60, state), "\x1b[2m[✓]\x1b[0m") {
		t.Fatal("expected dim checkbox")
	}
	p.Update(tea.KeyMsg{Type: tea.KeySpace})
	if !p.choices["git"] {
		t.Fatal("toggled locked Git")
	}
}

func TestPickerViewport(t *testing.T) {
	p := newPicker(windowsReport(t))
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 40}, {Width: 32, Height: 12}, {Width: 22, Height: 8}, {Width: 64, Height: 15}} {
		model, _ := p.Update(size)
		p = model.(menu)
		footer := -1
		for i := range p.rows {
			p.index = i
			v := ansi.Strip(p.View())
			if !strings.Contains(v, "❯") || !strings.Contains(v, "enter") {
				t.Fatal(v)
			}
			lines := strings.Split(v, "\n")
			if len(lines) > size.Height {
				t.Fatal(v)
			}
			for j, l := range lines {
				if ansi.StringWidth(l) >= size.Width {
					t.Fatal(l)
				}
				if strings.Contains(l, "enter") {
					if footer != -1 && footer != j {
						t.Fatal("footer moved")
					}
					footer = j
				}
			}
		}
	}
}

func TestInstallReviewRequired(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, q := range []Request{{Command: "install", Ownership: Selection{"git": true}}, {Command: "install", Save: Selection{"git": true}}, {Command: "tools", Ownership: Selection{}}} {
		if _, err := inspect(q); err == nil {
			t.Fatal("accepted unreviewed request", q)
		}
	}
}

func TestManageTree(t *testing.T) {
	r := windowsReport(t)
	r.OS = "darwin"
	for id := range r.Manifest.Tools {
		r.Found[id] = true
	}
	p := newPicker(r)
	toggle := func(id string) {
		t.Helper()
		for i, item := range p.rows {
			if item.id == id {
				p.index = i
				p.Update(tea.KeyMsg{Type: tea.KeySpace})
				return
			}
		}
		t.Fatal("missing row", id)
	}
	if mark, state := toolState(r, "git", nil); mark != "✓" || state != "Installed" {
		t.Fatal(mark, state)
	}
	if got := p.evaluate(p.choices)["omz"].detail; got != "Installed • Unmanaged" {
		t.Fatal(got)
	}
	toggle("omz")
	for _, id := range []string{"omz", "zsh", "git"} {
		if !p.choices[id] || r.Managed[id] {
			t.Fatalf("unexpected ownership for %s", id)
		}
		state := p.evaluate(p.choices)[id]
		if id == "omz" {
			if state.locked || state.detail != "Installed • Managed" {
				t.Fatal(state)
			}
		} else {
			if !state.locked || state.detail != "Required by Oh My Zsh." {
				t.Fatal(state)
			}
			toggle(id)
			if !p.choices[id] {
				t.Fatalf("toggled locked %s", id)
			}
		}
	}
	if p.choices["tig"] {
		t.Fatal("selected unrelated parent")
	}
	toggle("tig")
	toggle("omz")
	if !p.choices["git"] || !p.choices["tig"] {
		t.Fatal("lost shared dependency")
	}
	toggle("git")
	if !p.choices["git"] {
		t.Fatal("Git should remain locked")
	}
	toggle("zsh")
	toggle("git")
	if !p.choices["git"] {
		t.Fatal("Tig still requires Git")
	}
	toggle("tig")
	toggle("git")
	if p.choices["git"] {
		t.Fatal("Git should unlock once every parent is deselected")
	}
	if view := ansi.Strip(p.View()); !strings.Contains(view, "Version control\n  Installed • Unmanaged") || strings.Contains(view, "Run 'rig update' to apply.") {
		t.Fatal(p.View())
	}
}

func TestKeyHints(t *testing.T) {
	old := colors
	defer func() { colors = old }()
	for _, tc := range []struct {
		width  int
		action string
		want   string
	}{
		{80, "", "↑↓ Move   enter Select   esc Cancel"},
		{20, "", "↑↓  enter  esc"},
		{80, "Install", "↑↓ Move   space Toggle   enter Install   esc Cancel"},
		{80, "Apply", "↑↓ Move   space Toggle   enter Apply   esc Cancel"},
		{36, "Review", "↑↓  space Toggle  enter Review  esc"},
		{36, "Apply", "↑↓  space Toggle  enter Apply  esc"},
		{19, "Apply", "↑↓ space enter esc"},
	} {
		colors = false
		if got := keyHints(tc.width, tc.action); got != tc.want {
			t.Errorf("plain: %q", got)
		}
		colors = true
		want := tc.want
		for _, action := range []string{"Move", "Select", "Toggle", "Apply", "Review", "Install", "Cancel"} {
			want = strings.ReplaceAll(want, action, "\x1b[2m"+action+"\x1b[0m")
		}
		if got := keyHints(tc.width, tc.action); got != want {
			t.Errorf("styled: %q", got)
		}
	}
}

func TestDividerWidth(t *testing.T) {
	for width, want := range map[int]int{20: 20, 32: 32, 80: 32} {
		line := divider(width)
		t.Logf("%d: %s", width, line)
		if got := ansi.StringWidth(line); got != want {
			t.Errorf("width %d: got %d, want %d", width, got, want)
		}
	}
}

func TestSingleSelectFocus(t *testing.T) {
	old := colors
	defer func() { colors = old }()
	colors = true
	m := menu{rows: []row{{label: "Update"}, {label: "Skip"}}}
	for _, width := range []int{7, 40} {
		for _, key := range []tea.KeyType{tea.KeyDown, tea.KeyUp} {
			next, _ := m.Update(tea.KeyMsg{Type: key})
			m = next.(menu)
			for i, item := range m.rows {
				want := paint("2", ansi.Truncate("  "+item.label, width, "…"))
				if i == m.index {
					want = paint("2", "❯ ") + ansi.Truncate(item.label, width-2, "…")
				}
				if got := m.itemLine(i, width, itemState{}); got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
			}
		}
	}
	m.evaluate = func(Selection) map[string]itemState { return nil }
	if got := m.itemLine(1, 40, itemState{}); !strings.HasSuffix(got, "[ ] Skip") {
		t.Fatal(got)
	}
	colors = false
	m.evaluate = nil
	if got := m.itemLine(1, 40, itemState{}); got != "  Skip" {
		t.Fatal(got)
	}
}

func TestManageInvalidChoice(t *testing.T) {
	prev := colors
	defer func() { colors = prev }()
	r := windowsReport(t)
	r.Found["c3"] = true
	r.Providers = map[string]ownership{"c3": {Problem: "Unknown provider", Path: "~/.local/bin/c3c"}}
	p := newPicker(r)
	key := func(k tea.KeyType) { next, _ := p.Update(tea.KeyMsg{Type: k}); p = next.(menu) }
	for i, row := range p.rows {
		if row.id == "c3" {
			p.index = i
		}
	}
	for _, width := range []int{39, 90} {
		p.width = width
		colors = true
		view := p.View()
		if strings.Contains(view, "!") || !strings.Contains(view, paint("2", "Unknown provider • ~/.local/bin/c3c")) || strings.Contains(view, "Uninstall") {
			t.Fatal(view)
		}
		key(tea.KeySpace)
		if !strings.Contains(p.View(), paint("2", "[!]")) || strings.Contains(p.View(), "\x1b[33m") || !strings.Contains(p.View(), "enter "+paint("2", "Review")) {
			t.Fatal(p.View())
		}
		if width == 90 {
			want := paint("2", "C3 compiler and standard library") + "\n  " + paint("2", "Unknown provider • ~/.local/bin/c3c") + "\n\n  Uninstall the current version, then re-run '" + paint("32", "rig install") + "'."
			if !strings.Contains(p.View(), want) {
				t.Fatal(p.View())
			}
		}
		key(tea.KeyDown)
		if !strings.Contains(p.View(), "enter "+paint("2", "Review")) {
			t.Fatal("Apply enabled on another row")
		}
		key(tea.KeyEnter)
		if p.accepted || p.rows[p.index].id != "c3" || r.Managed["c3"] {
			t.Fatal("invalid choice accepted")
		}
		colors = false
		view = p.View()
		if !strings.Contains(view, "[!] C3") || !strings.Contains(view, "Unknown provider • ~/.local/bin/c3c") || !strings.Contains(strings.Join(strings.Fields(view), " "), "Uninstall the current version, then re-run 'rig install'.") || !strings.Contains(view, "enter Review") || strings.Contains(view, "[✓] C3") {
			t.Fatal(view)
		}
		key(tea.KeySpace)
		colors = true
		if !strings.Contains(p.View(), "enter "+paint("2", "Apply")) {
			t.Fatal("Apply did not re-enable")
		}
	}
	key(tea.KeyEnter)
	if !p.accepted || p.choices["c3"] {
		t.Fatal("valid choices rejected")
	}
}

func TestInvalidRequiredTool(t *testing.T) {
	r := windowsReport(t)
	r.Providers = map[string]ownership{"git": {Problem: "Unknown provider", Path: "~/bin/git"}}
	r.Managed["tig"] = true
	p := newPicker(r)
	next, _ := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = next.(menu)
	if p.accepted || p.rows[p.index].id != "git" || !strings.Contains(ansi.Strip(p.View()), "Required by tig.") {
		t.Fatal(p.View())
	}
}

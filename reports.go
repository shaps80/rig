package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func showTools(r Report) { renderTools(r, contentWidth()) }

func renderTools(r Report, width int) {
	required := r.Manifest.reasons(r.active())
	ids := r.Manifest.ids()
	nameWidth, versionWidth := 6, 9
	for _, id := range ids {
		nameWidth = max(nameWidth, ansi.StringWidth(r.Manifest.Tools[id].Name)+2)
		versionWidth = max(versionWidth, len(shortVersion(r.Versions[id].Installed))+2)
	}
	prefix := nameWidth + 13 + versionWidth
	compact := width-prefix < 22
	if !compact {
		fmt.Printf("    %-*s%-13s%-*s%s\n", nameWidth, "TOOL", "STATUS", versionWidth, "VERSION", "DESCRIPTION")
	}
	for _, id := range ids {
		t := r.Manifest.Tools[id]
		mark, status := toolState(r, id, required)
		v := shortVersion(r.Versions[id].Installed)
		if v == "" && r.Found[id] {
			v = "—"
		}
		if compact {
			title := t.Name
			if v != "" && v != "—" {
				title += " " + paint("2", v)
			}
			if ansi.StringWidth(title)+len(status)+5 <= width {
				title += " • " + status
			} else {
				title += "\n" + status
			}
			line(mark, wrapped(title, width-2, 4))
			fmt.Println("    " + paint("2", wrapped(t.Description, width-2, 4)))
			continue
		}
		name := t.Name + strings.Repeat(" ", nameWidth-ansi.StringWidth(t.Name))
		versionCell := paint("2", fmt.Sprintf("%-*s", versionWidth, v))
		line(mark, fmt.Sprintf("%s%-13s%s%s", name, status, versionCell, wrapped(t.Description, width-prefix-2, 4+prefix)))
	}
}

func wrapped(text string, width, indent int) string {
	return strings.ReplaceAll(ansi.Wrap(text, max(1, width), ""), "\n", "\n"+strings.Repeat(" ", indent))
}

func versionPair(current, target string, newer bool) (string, string) {
	if !newer {
		target = paint("2", target)
	}
	return paint("2", current), "→ " + target
}

func versionChange(name string, v ToolVersion, width, nameWidth int) string {
	name = ansi.Truncate(name, nameWidth, "…")
	prefix := name + strings.Repeat(" ", nameWidth-ansi.StringWidth(name)+2)
	from, to := versionPair(shortVersion(v.Installed), shortVersion(v.Latest), v.newer())
	from = prefix + from
	if ansi.StringWidth(from+" "+to) <= width {
		return from + " " + to
	}
	return from + "\n" + strings.Repeat(" ", nameWidth+2) + to
}

func showToolUpdates(r Report) bool {
	if r.Versions == nil {
		if len(r.Found) > 0 && stable(r.Version) && r.Version != version {
			line("?", "Tool versions unavailable")
		}
		return false
	}
	var unknown []string
	cached := 0
	var oldest time.Time
	var updates []string
	for _, id := range r.Manifest.ids() {
		if !r.Found[id] || !r.Manifest.supported(id, r.OS) {
			continue
		}
		name := r.Manifest.Tools[id].Name
		v := r.Versions[id]
		if v.Bundled {
			continue
		}
		if v.Latest == "" {
			unknown = append(unknown, name)
			continue
		}
		if v.Cached {
			cached++
			if oldest.IsZero() || v.Checked.Before(oldest) {
				oldest = v.Checked
			}
		}
		if v.newer() {
			updates = append(updates, id)
		}
	}
	showVersions("Available updates", r, updates)
	if cached > 0 && (r.Live || oldest.Sub(r.Release.Checked).Abs() > time.Minute) {
		line("○", wrapped(paint("32", age(oldest))+" • "+toolCount(cached, "cached"), contentWidth()-2, 4))
	}
	if len(unknown) > 3 {
		line("?", fmt.Sprintf("Updates unknown for %d tools", len(unknown)))
	} else if len(unknown) > 0 {
		line("?", wrapped("Update check unavailable • "+strings.Join(unknown, ", "), contentWidth()-2, 4))
	}
	return len(updates) > 0
}

func showAccounts(r Report) {
	d := r.Diagnostics
	if d == nil {
		return
	}
	for _, id := range r.Manifest.ids() {
		if v, ok := r.Versions[id]; ok && v.Installed == "" {
			line("!", r.Manifest.Tools[id].Name+" version unavailable")
		}
	}
	if r.Versions["git"].Installed != "" {
		fmt.Println("\n  " + paint("1", "Git"))
		missing := false
		for _, f := range []struct{ name, value string }{{"Name", d.GitName}, {"Email", d.GitEmail}} {
			if f.value != "" {
				line("✓", wrapped(f.name+" • "+f.value, contentWidth()-2, 4))
			} else {
				line("!", f.name+" missing")
				missing = true
			}
		}
		if missing {
			fmt.Println("\n  Run '" + paint("32", "git config --global --edit") + "'.")
		}
	}
	if d.GitHub != "" {
		fmt.Println("\n  " + paint("1", "GitHub CLI"))
		switch d.GitHub {
		case "authenticated":
			line("✓", "Signed in to github.com")
		case "login":
			line("!", "Sign-in required")
			fmt.Println("\n  Run '" + paint("32", "gh auth login") + "'.")
		default:
			line("?", "Could not verify sign-in")
		}
	}
}

func showVersions(title string, r Report, updates []string) {
	if len(updates) > 0 {
		fmt.Println("\n  " + paint("1", title))
		nameWidth := 0
		for _, id := range updates {
			nameWidth = max(nameWidth, ansi.StringWidth(r.Manifest.Tools[id].Name))
		}
		width := max(1, contentWidth()-2)
		nameWidth = min(nameWidth, 20, max(1, width/3))
		for _, id := range updates {
			v := r.Versions[id]
			text := versionChange(r.Manifest.Tools[id].Name, v, width, nameWidth)
			if v.Cached && (r.Live || v.Checked.Sub(r.Release.Checked).Abs() > time.Minute) {
				text += paint("2", " • cached")
			}
			line("↑", wrapped(text, width, 4))
		}
	}
}

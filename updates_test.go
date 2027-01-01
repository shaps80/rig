package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const brewInfo = `{"formulae":[{"name":"gh","outdated":true,"installed":[{"version":"2.0.0_1"}],"versions":{"stable":"2.1.0"}}]}`

func TestUpdateOffers(t *testing.T) {
	for _, tc := range []struct{ manager, name, id, current, output, target string }{
		{"apt", "git", "git", "2.43.0", "  Installed: 1:2.43.0-1ubuntu1\n  Candidate: 1:2.44.0-1ubuntu2", "1:2.44.0-1ubuntu2"},
		{"apt", "gh", "gh", "2.1.0", "Installed: 2.1.0\nCandidate: 2.0.0", ""},
		{"brew", "gh", "gh", "2.0.0", brewInfo, "2.1.0"},
		{"brew", "gh", "gh", "2.0.0", strings.Replace(brewInfo, "{\"name\"", "{\"pinned\":true,\"name\"", 1), ""},
		{"brew", "gh", "gh", "1.0.0", brewInfo, ""},
		{"winget", "Git.Git", "git", "2.47.0.windows.1", "Git Git.Git 2.47.0 2.48.0.2 winget", "2.48.0.2"},
		{"winget", "sharkdp.fd", "fd", "10.0.0", "fd sharkdp.fd 10.0.0 10.1.0 winget", "10.1.0"},
		{"winget", "sharkdp.fd", "fd", "10.0.0", "fd sharkdp.fd 10.0.0 winget", ""},
		{"winget", "sharkdp.fd", "fd", "10.0.0", "fd other.fd 10.0.0 10.1.0 winget", ""},
	} {
		p := packageRef{tc.manager, tc.name}
		target, reason := p.offer(tc.id, tc.current, tc.output)
		if target != tc.target {
			t.Errorf("%s: got %q (%s), want %q", tc.output, target, reason, tc.target)
		}
	}
	for _, tc := range []struct{ manager, args string }{
		{"apt", "install --only-upgrade --no-remove -y gh=2.1.0"},
		{"winget", "upgrade --id gh --exact --source winget --version 2.1.0 --silent --disable-interactivity"},
		{"brew", "upgrade --formula gh"},
	} {
		p := packageRef{tc.manager, "gh"}
		cmd, err := p.packageCommand(context.Background(), "2.1.0")
		if err != nil || !strings.HasSuffix(strings.Join(cmd.Args, " "), " "+tc.args) {
			t.Fatal(cmd, err)
		}
		if _, err := p.packageCommand(context.Background(), "--all"); err == nil {
			t.Fatal("accepted flag")
		}
	}
}

func TestUpdateWorker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("RIG_NO_UPDATE_CHECK", "1")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("gh", "echo gh version 2.0.0")
	write("brew", `if test "$1" = info; then echo '`+brewInfo+`'; exit 0; fi
test "$*" = "upgrade --formula gh" || exit 1
printf '#!/bin/sh\necho gh version 2.1.0\n' > "$PATH/gh"`)
	if err := os.Mkdir(filepath.Join(dir, "rig"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rig", "rig.toml"), []byte(`schema=1
name="trial"
[tools.gh]
name="GitHub CLI"
description="GitHub from the terminal"
command="gh"
providers={darwin="brew:gh",linux="brew:gh"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := packageStep{ID: "gh", Current: "2.0.0", Target: "2.1.0", Package: packageRef{"brew", "gh"}}
	call := func(step packageStep) (Report, error) {
		var q Request
		if err := decode(encode(Request{Command: "update", Update: &step}), &q); err != nil {
			t.Fatal(err)
		}
		return inspect(q)
	}
	if _, err := call(s); err == nil {
		t.Fatal("unmanaged upgrade")
	}
	if _, err := inspect(Request{Command: "tools manage", Ownership: Selection{"gh": true}}); err != nil {
		t.Fatal(err)
	}
	r, err := inspect(Request{Command: "install"})
	if err != nil {
		t.Fatal(err)
	}
	r.Versions = map[string]ToolVersion{"gh": {Installed: "2.0.0", Latest: "2.9.0"}}
	steps := r.updatePlan()
	if len(steps) != 1 || steps[0] != s {
		t.Fatal(steps)
	}
	stale := s
	stale.Target = "2.9.0"
	if _, err := call(stale); err == nil {
		t.Fatal("accepted changed offer")
	}
	stale = s
	stale.Package.Name = "other"
	if _, err := call(stale); err == nil {
		t.Fatal("accepted changed package")
	}
	if localVersion("gh", "") != "2.0.0" {
		t.Fatal("premature upgrade")
	}
	out := renderOutput(t, func() {
		if err := runSteps(Machine{}, r, steps, true); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "✓ 1 tool updated") || !strings.Contains(out, "2.1.0") {
		t.Fatal(out)
	}
	if reply, err := call(s); err != nil || !reply.Reused {
		t.Fatal(reply, err)
	}
}

func TestUpdateReview(t *testing.T) {
	prev := interactive
	interactive = false
	defer func() { interactive = prev }()
	r := Report{OS: "darwin", Manifest: Manifest{Tools: map[string]Tool{"gh": {Name: "GitHub CLI"}, "fd": {Name: "fd"}, "rex": {Name: "Rex"}}}, Managers: Selection{"brew": true}, Found: Selection{"gh": true, "fd": true, "rex": true}, Managed: Selection{"gh": true, "rex": true}, Versions: map[string]ToolVersion{"fd": {Installed: "1.0.0", Latest: "2.0.0"}}, Updates: []packageStep{{ID: "gh", Package: packageRef{"brew", "gh"}, Current: "2.0.0", Target: "2.1.0"}, {ID: "rex", Blocked: "No package configured"}}}
	display := func() string {
		return renderOutput(t, func() {
			if err := reviewUpdates(Machine{}, r); err != nil {
				t.Error(err)
			}
		})
	}
	out := display()
	if !strings.Contains(out, "Unmanaged updates\n  ↑ fd") || !strings.Contains(out, "Managed tools skipped\n  ○ Rex") || !strings.Contains(out, "Available updates\n  ↑ GitHub CLI") {
		t.Fatal(out)
	}
	r.Managed["fd"] = true
	if out := display(); strings.Contains(out, "package manager or installer") {
		t.Fatal(out)
	}
	m := updatePicker(r, r.Updates[:1])
	for _, w := range []int{32, 80} {
		m.width = w
		for _, l := range strings.Split(m.View(), "\n") {
			if ansi.StringWidth(l) > w {
				t.Fatal(l)
			}
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	if m.choices["gh"] || !r.Managed["gh"] {
		t.Fatal("toggle changed ownership")
	}
	end, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if end.(menu).accepted {
		t.Fatal("cancel accepted")
	}
}

func TestUpdateDependencyToggle(t *testing.T) {
	r := Report{Manifest: Manifest{Tools: map[string]Tool{"git": {Name: "Git"}, "tig": {Name: "Tig", Dependencies: []string{"git"}}}}}
	m := updatePicker(r, []packageStep{{ID: "git"}, {ID: "tig"}})
	toggle := func(i int) { m.index = i; m.Update(tea.KeyMsg{Type: tea.KeySpace}) }
	toggle(0)
	if !m.choices["git"] || !m.evaluate(m.choices)["git"].locked {
		t.Fatal("required upgrade unlocked")
	}
	toggle(1)
	toggle(0)
	if m.choices["git"] {
		t.Fatal("dependency locked after deselection")
	}
	toggle(1)
	if !m.choices["git"] {
		t.Fatal("dependency not restored")
	}
}

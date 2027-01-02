package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProviderAndLauncher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX launcher")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_STATE_HOME", root)
	t.Setenv("SHELL", "")
	bin := filepath.Join(root, "brew", "bin")
	local := filepath.Join(root, "local")
	formula := filepath.Join(root, "brew", "opt", "tig", "bin")
	for _, d := range []string{bin, local, formula} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", local+":"+bin)
	write(filepath.Join(bin, "brew"), "#!/bin/sh\nexit 1\n")
	write(filepath.Join(formula, "tig"), "#!/bin/sh\necho tig version 2.1.0\n")
	if err := os.Symlink(filepath.Join(formula, "tig"), filepath.Join(bin, "tig")); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(local, "tig")
	script := "#!/bin/sh\nexec '" + filepath.Join(bin, "tig") + "' \"$@\"\n"
	write(launcher, script)
	manual := filepath.Join(local, "c3c")
	write(manual, "manual installation")
	m, _ := parse(example)
	r := Report{Manifest: m, OS: "darwin", Managers: Selection{"brew": true}, Managed: Selection{"c3": true}, Found: Selection{"c3": true, "tig": true}}
	r.Providers = r.ownershipInfo()
	if r.Providers["tig"].Detail != "Homebrew" || localVersion("tig", "") != "2.1.0" {
		t.Fatal(r.Providers)
	}
	if !strings.Contains(r.Providers["c3"].Path, "~/local/c3c") {
		t.Fatal(r.Providers)
	}
	p := newPicker(r, manageChoices)
	if !strings.Contains(p.evaluate(p.choices)["c3"].warning, "~/local/c3c") {
		t.Fatal("missing executable path")
	}
	steps := r.updatePlan()
	if len(steps) != 1 || !strings.Contains(steps[0].Failure, "~/local/c3c") {
		t.Fatal(steps)
	}
	if err := r.saveOwnership(Selection{"c3": true}, r.Providers); err == nil {
		t.Fatal("saved unknown provider")
	}
	for path, want := range map[string]string{launcher: script, manual: "manual installation"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatal("modified", path)
		}
	}
	write(launcher, "manual copy")
	if got := r.owner("tig"); !strings.Contains(got.Path, "~/local/tig") {
		t.Fatal(got)
	}
	if err := r.saveOwnership(Selection{"tig": true}, r.Providers); err == nil {
		t.Fatal("accepted changed provider")
	}
}

func TestProviderApproval(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Swiftly")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_STATE_HOME", root)
	bin := filepath.Join(root, ".swiftly", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "swiftly"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	m, _ := parse(example)
	if err := saveJSON(m.Name+"-managed.json", Selection{"swiftly": true}); err != nil {
		t.Fatal(err)
	}
	saved, err := m.management()
	if err != nil || !saved.Choices["swiftly"] {
		t.Fatal(err)
	}
	r := Report{Manifest: m, OS: "darwin", Found: Selection{"swiftly": true}, Managed: saved.Choices, Versions: map[string]ToolVersion{"swiftly": {Installed: "1.0.0", Latest: "1.1.0"}}}
	if step := r.updatePlan()[0]; step.Blocked != "Review provider" {
		t.Fatal(step)
	}
	if err := r.saveOwnership(r.Managed, r.ownershipInfo()); err != nil {
		t.Fatal(err)
	}
	saved, err = m.management()
	if err != nil {
		t.Fatal(err)
	}
	r.approved = saved.Approved
	s := r.updatePlan()[0]
	if s.Target != "1.1.0" || s.Package.Manager != "swiftly" {
		t.Fatal(s)
	}
	cmd, err := s.Package.packageCommand(context.Background(), s.Target)
	if err != nil || strings.Join(cmd.Args, " ") != "swiftly self-update --assume-yes" {
		t.Fatal(err, cmd)
	}
	if err := r.saveOwnership(Selection{}, r.ownershipInfo()); err != nil {
		t.Fatal(err)
	}
	saved, err = m.management()
	if err != nil || len(saved.Approved) != 0 {
		t.Fatal(saved, err)
	}
}

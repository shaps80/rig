package main

import (
	"crypto/sha256"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestCommands(t *testing.T) {
	for _, args := range [][]string{{"status", "all"}, {"tools"}, {"tools", "manage", "all"}, {"sync", "local"}, {"doctor", "all"}, {"update", "self", "all"}, {"install", "office"}} {
		if _, err := parseArgs(args); err != nil {
			t.Error(args, err)
		}
	}
	for _, args := range [][]string{{"install", "all"}, {"install", "--dryrun"}, {"install", "--non-interactive"}, {"status", "--refresh"}, {"wrong"}, {"sync", "one", "two"}} {
		if _, err := parseArgs(args); err == nil {
			t.Error("accepted", args)
		}
	}
}
func TestGraph(t *testing.T) {
	m, err := parse(example)
	if err != nil {
		t.Fatal(err)
	}
	s := Selection{"tig": true, "omz": true}
	if got := m.required(s); got["git"] == "" || got["zsh"] == "" || got["gh"] != "" || got["rg"] != "" || got["fd"] != "" {
		t.Fatal(got)
	}
	s["omz"] = false
	if got := m.required(s); got["git"] != "tig" || got["zsh"] != "" {
		t.Fatal(got)
	}
	s["tig"] = false
	s["git"] = true
	if len(m.required(s)) != 0 {
		t.Fatal("standalone Git should be unlocked")
	}
	if m.supported("omz", "windows") {
		t.Fatal("macOS/Linux shell on Windows")
	}
	for _, id := range []string{"unknown", "broken"} {
		_, err = parse([]byte(fmt.Sprintf(`schema=1
name="test"
[tools.broken]
name="test"
description="invalid"
dependencies=["%s"]`, id)))
		if err == nil {
			t.Fatal("invalid dependency accepted", id)
		}
	}
}
func TestSelections(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m, _ := parse(example)
	s, err := m.choices()
	if err != nil || !s["tig"] {
		t.Fatal(s, err)
	}
	s["tig"] = false
	delete(s, "c3")
	if err = saveJSON(m.Name+"-selections.json", s); err != nil {
		t.Fatal(err)
	}
	got, err := m.choices()
	if err != nil || got["tig"] {
		t.Fatal(got, err)
	}
	if _, ok := got["c3"]; ok {
		t.Fatal("new tool was silently opted in")
	}
}
func TestRelease(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	old := releases
	defer func() { releases = old }()
	content := []byte("#!/bin/sh\necho rig v0.1.1\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/download/checksums.txt":
			fmt.Fprintf(w, "# v0.1.1\n%x  %s\n", sha256.Sum256(content), asset())
		case "/download/v0.1.1/" + asset():
			w.Write(content)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	releases = srv.URL
	rel, live := currentRelease(true)
	if !live || !rel.newer("v0.1.0") || rel.newer("v0.1.1") || rel.newer("v0.1.2") || stable("v0.2.0-beta.1") {
		t.Fatal(rel)
	}
	exe := filepath.Join(t.TempDir(), "rig")
	if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	bad := rel
	bad.Digest = "wrong"
	if err := replaceBinary(exe, bad, nil); err == nil {
		t.Fatal("accepted incorrect hash")
	}
	if data, _ := os.ReadFile(exe); string(data) != "old" {
		t.Fatal("damaged installed binary")
	}
	if runtime.GOOS != "windows" {
		if err := replaceBinary(exe, rel, nil); err != nil {
			t.Fatal(err)
		}
	}
	srv.Close()
	cached, live := currentRelease(true)
	if live || cached.Version != rel.Version || time.Since(cached.Checked) > time.Minute {
		t.Fatal(cached)
	}
}

func TestMenuLocksAndStandaloneChoices(t *testing.T) {
	m, _ := parse(example)
	r := Report{Manifest: m, OS: "darwin", Selected: Selection{"omz": true}}
	ui := newPicker(r, installChoices)
	ui.rows = []row{{id: "zsh"}, {id: "omz"}}
	space := tea.KeyMsg{Type: tea.KeySpace}
	ui.Update(space)
	if ui.choices["zsh"] {
		t.Fatal("toggled a required tool")
	}
	ui.index = 1
	ui.Update(space)
	ui.index = 0
	ui.Update(space)
	if !ui.choices["zsh"] || ui.choices["omz"] {
		t.Fatal("expected standalone Zsh")
	}
}

func TestRemoteReportRoundTrip(t *testing.T) {
	m, _ := parse(example)
	src := Report{Manifest: m, OS: "darwin", Selected: Selection{"tig": true}}
	var dest Report
	if err := decode(encode(src), &dest); err != nil {
		t.Fatal(err)
	}
	if !dest.Selected["tig"] || dest.Manifest.required(dest.Selected)["git"] != "tig" {
		t.Fatal("lost remote selections")
	}
}

func TestSelfUpdateWithoutPrompt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	oldURL, oldVersion, oldInteractive := releases, version, interactive
	defer func() { releases, version, interactive = oldURL, oldVersion, oldInteractive }()
	version = "v0.1.0"
	// Stop at checksum verification so the test executable is never replaced.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest/download/checksums.txt" {
			fmt.Fprintf(w, "# v0.1.1\n%064d  %s\n", 0, asset())
			return
		}
		w.Write([]byte("invalid download"))
	}))
	defer srv.Close()
	releases = srv.URL
	for _, tty := range []bool{false, true} {
		interactive = tty
		err := process(options{command: "update self"}, Machine{})
		if err == nil || err.Error() != "checksum mismatch" {
			t.Fatalf("interactive=%t: %v", tty, err)
		}
	}
}

func TestStandaloneNeovim(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m, err := parse(example)
	if err != nil {
		t.Fatal(err)
	}
	old := Selection{"rex": true, "lazyvim": true, "lazy": true, "neovim": true, "git": false}
	for _, kind := range []string{"selections", "managed"} {
		if err := saveJSON(m.Name+"-"+kind+".json", old); err != nil {
			t.Fatal(err)
		}
	}
	choices, err := m.choices()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := m.management()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []Selection{choices, saved.Choices} {
		if len(s) != 2 || !s["neovim"] || s["git"] {
			t.Fatal(s)
		}
	}
	n := m.Tools["neovim"]
	if n.Config != "nvim" || n.Command != "nvim" || len(n.Dependencies) > 0 {
		t.Fatal(n)
	}
	for _, platform := range []string{"linux", "darwin", "windows"} {
		r := Report{OS: platform, Manifest: m, Selected: choices, Managed: saved.Choices, Managers: Selection{"brew": true, "apt": true, "winget": true}}
		steps := installationPlan(r)
		if len(steps) != 1 || steps[0].ID != "neovim" || steps[0].Blocked != "" {
			t.Fatal(steps)
		}
		for _, mode := range []pickerMode{manageChoices, installChoices} {
			p := newPicker(r, mode)
			for _, item := range p.rows {
				if item.id == "rex" || item.id == "lazy" || item.id == "lazyvim" || item.id == "neovim" && (item.branch != "" || p.evaluate(p.choices)[item.id].locked) {
					t.Fatal(item)
				}
			}
		}
	}
}

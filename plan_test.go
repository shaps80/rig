package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPlanOrderAndFailures(t *testing.T) {
	m := Manifest{Tools: map[string]Tool{}}
	for id, deps := range map[string][]string{"a": {"b", "c"}, "b": {"d"}, "c": {"d"}, "d": nil, "e": nil, "f": nil} {
		m.Tools[id] = Tool{Name: id, Dependencies: deps, Providers: map[string]string{"linux": "apt:" + id}}
	}
	r := Report{OS: "linux", Manifest: m, Managers: Selection{"apt": true}, Selected: Selection{"a": true, "e": true}, Found: map[string]bool{"b": true}}
	steps := installationPlan(r)
	var ids, run []string
	executePlan(m, steps, func(s packageStep) error {
		run = append(run, s.ID)
		if s.ID == "d" {
			return errors.New("offline")
		}
		return nil
	}, func(res planResult) {
		ids = append(ids, res.step.ID)
		if (res.step.ID == "a" || res.step.ID == "c") && res.step.Blocked == "" {
			t.Fatal("dependent was not blocked")
		}
	})
	if strings.Join(ids, "") != "dcae" || strings.Join(run, "") != "de" {
		t.Fatal(ids, run)
	}
	if r.Selected["d"] || r.Managed["d"] {
		t.Fatal("plan changed ownership or selection")
	}
}

func TestProviderCommands(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ platform, spec, verb string }{
		{"darwin", "brew:git", "fetch"}, {"linux", "apt:fd-find", "download"}, {"windows", "winget:Git.Git", "download"},
	} {
		p, reason := resolvePackage(tc.platform, tc.spec, Selection{"brew": true, "apt": true, "winget": true})
		if reason != "" {
			t.Fatal(reason)
		}
		cmd, err := p.downloadCommand(context.Background(), dir)
		if err != nil || cmd.Dir != dir || cmd.Args[1] != tc.verb {
			t.Fatal(cmd, err)
		}
		if p.Manager == "brew" && !strings.Contains(strings.Join(cmd.Env, "\n"), "HOMEBREW_CACHE="+dir) {
			t.Fatal("cache not isolated")
		}
		if p.Manager == "winget" && !strings.Contains(strings.Join(cmd.Args, " "), "--download-directory "+dir) {
			t.Fatal(cmd.Args)
		}
	}
	for _, spec := range []string{"", "apt:--help", "apt:../../bad", "apt:one;two", "unknown:foo", "brew:git", "winget:Git.Git"} {
		if _, reason := resolvePackage("linux", spec, Selection{"apt": true, "winget": true}); reason == "" {
			t.Fatal(spec)
		}
	}
}

func TestDryRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX test executable")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("RIG_NO_UPDATE_CHECK", "1")
	t.Setenv("PATH", dir)
	if err := os.Mkdir(filepath.Join(dir, "rig"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rig", "rig.toml"), []byte(`schema=1
name="trial"
[tools.hello]
name="Hello"
command="hello"
description="Greeting"
providers={darwin="brew:hello",linux="brew:hello"}
`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "brew"), []byte(`#!/bin/sh
test "$*" = "fetch --formula hello" || exit 1
test . -ef "$HOMEBREW_CACHE" || exit 1
echo ok > downloaded
`), 0700); err != nil {
		t.Fatal(err)
	}
	old := interactive
	interactive = false
	defer func() { interactive = old }()
	out := renderOutput(t, func() {
		if err := run([]string{"install", "local", "--dryrun"}); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "✓ 1 tool downloaded") || !strings.Contains(out, "Dry run") {
		t.Fatal(out)
	}
	var saved Selection
	if readJSON("trial-selections.json", &saved) != nil || !saved["hello"] {
		t.Fatal(saved)
	}
	if _, err := os.Stat(filepath.Join(stateDir(), "dryrun", "brew", "downloaded")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(stateDir(), "trial-managed.json")); !os.IsNotExist(err) {
		t.Fatal("management changed")
	}
	if _, err := inspect(Request{Command: "install", DryRun: true, Download: &packageStep{ID: "hello", Package: packageRef{"brew", "other"}}}); err == nil {
		t.Fatal("accepted substituted package")
	}
	if err := saveJSON("trial-selections.json", Selection{"hello": false}); err != nil {
		t.Fatal(err)
	}
	repeat := renderOutput(t, func() {
		if err := run([]string{"install", "local", "--dryrun"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(repeat, "No downloads needed") {
		t.Fatal(repeat)
	}
	if _, err := inspect(Request{Command: "install", DryRun: true, Download: &packageStep{ID: "hello", Package: packageRef{"brew", "hello"}}}); err == nil {
		t.Fatal("accepted deselected package")
	}
}

func TestProgress(t *testing.T) {
	for _, w := range []int{10, 19, 32, 80} {
		for frame := range 24 {
			s := progressLine("Downloading", -1, frame, w)
			if ansi.StringWidth(s) > w || w >= 14 && strings.Count(s, "◆") != 1 {
				t.Fatal(w, s)
			}
		}
	}
	if got := ansi.Strip(progressLine("Swift", .61, 0, 40)); got != "━━━━━━━◆────   61%  Swift" {
		t.Fatal(got)
	}
	var values []float64
	d := downloadProgress{Writer: io.Discard, total: 4, report: func(x float64) { values = append(values, x) }}
	d.Write([]byte("abc"))
	d.Write([]byte("d"))
	if !reflect.DeepEqual(values, []float64{.75, 1}) {
		t.Fatal(values)
	}
	var out bytes.Buffer
	if err := animate(&out, "Short", func() int { return 32 }, func(p progressFunc) error { p(1); return nil }); err != nil || out.Len() > 0 {
		t.Fatal(out.String(), err)
	}
}

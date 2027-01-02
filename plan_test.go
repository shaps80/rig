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
	for _, tc := range []struct{ os, spec, args string }{
		{"darwin", "brew:gh", "install --formula gh"},
		{"linux", "apt:fd-find", "install --no-upgrade --no-remove -y fd-find"},
		{"windows", "winget:sharkdp.fd", "install --id sharkdp.fd --exact --source winget --no-upgrade --silent --disable-interactivity"},
		{"windows", "winget:BurntSushi.ripgrep.MSVC", "install --id BurntSushi.ripgrep.MSVC --exact --source winget --no-upgrade --silent --disable-interactivity"},
	} {
		ref, reason := resolvePackage(tc.os, tc.spec, Selection{"brew": true, "apt": true, "winget": true})
		if reason != "" {
			t.Fatal(reason)
		}
		cmd, err := ref.packageCommand(context.Background(), "")
		if err != nil || !strings.HasSuffix(strings.Join(cmd.Args, " "), " "+tc.args) {
			t.Fatal(cmd, err)
		}
		if ref.Manager == "brew" && !strings.Contains(strings.Join(cmd.Env, "\n"), "HOMEBREW_NO_INSTALL_UPGRADE=1") {
			t.Fatal("upgrades enabled")
		}
	}
	for _, spec := range []string{"", "apt:--help", "apt:../../bad", "apt:one;two", "unknown:foo", "brew:git", "winget:Git.Git"} {
		if _, reason := resolvePackage("linux", spec, Selection{"apt": true, "winget": true}); reason == "" {
			t.Fatal(spec)
		}
	}
}

func TestInstallWorker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX package manager fixture")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("RIG_NO_UPDATE_CHECK", "1")
	t.Setenv("PATH", dir)
	if err := os.Mkdir(filepath.Join(dir, "rig"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("rig/rig.toml", `schema=1
name="trial"
[tools.gh]
name="GitHub CLI"
command="gh"
description="GitHub from the terminal"
providers={darwin="brew:gh",linux="brew:gh"}
[tools.git]
name="Git"
command="git"
description="Version control"
providers={darwin="brew:git",linux="brew:git"}
`)
	write("git", "#!/bin/sh\necho git version 2.52.0\n")
	write("brew", "#!/bin/sh\nexit 0\n")
	action := Request{Command: "install", Install: &packageStep{ID: "gh", Package: packageRef{"brew", "gh"}}}
	call := func(q Request) (Report, error) {
		var decoded Request
		if err := decode(encode(q), &decoded); err != nil {
			t.Fatal(err)
		}
		return inspect(decoded)
	}
	review, err := call(Request{Command: "install"})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(on bool) error {
		_, err := call(Request{Command: "install", Ownership: Selection{"gh": on}, Reviewed: review.Providers})
		return err
	}
	if err := apply(false); err != nil {
		t.Fatal(err)
	}
	if _, err := call(action); err == nil || !strings.Contains(err.Error(), "selection changed") {
		t.Fatal("deselected package", err)
	}
	if err := apply(true); err != nil {
		t.Fatal(err)
	}
	other := Request{Command: "install", Install: &packageStep{ID: "gh", Package: packageRef{"brew", "other"}}}
	if _, err := call(other); err == nil || !strings.Contains(err.Error(), "package or selection changed") {
		t.Fatal("substituted package", err)
	}
	if _, err := call(action); err == nil || !strings.Contains(err.Error(), "could not find gh") {
		t.Fatal("unverified success", err)
	}
	if report, err := call(Request{Command: "install"}); err != nil || report.Managed["gh"] || !newPicker(report).choices["gh"] {
		t.Fatal("failed install changed ownership")
	}
	write("brew", `#!/bin/sh
test "$*" = "install --formula gh" || exit 1
printf '#!/bin/sh\necho gh version 2.108.0\n' > "$PATH/gh"
/bin/chmod +x "$PATH/gh"
`)
	r, err := call(Request{Command: "install"})
	if err != nil {
		t.Fatal(err)
	}
	if len(installationPlan(r)) != 1 {
		t.Fatal(installationPlan(r))
	}
	out := renderOutput(t, func() {
		if err := runInstalls(Machine{}, r); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "✓ 1 tool installed") || !strings.Contains(out, "2.108.0") {
		t.Fatal(out)
	}
	after, err := call(Request{Command: "install"})
	if err != nil || !after.Managed["gh"] || after.Managed["git"] || len(installationPlan(after)) != 0 {
		t.Fatal(after, err)
	}
	if repeat, err := call(action); err != nil || !repeat.Reused {
		t.Fatal(repeat, err)
	}
	if err := apply(false); err != nil {
		t.Fatal(err)
	}
	unmanaged, err := call(Request{Command: "install"})
	if err != nil || unmanaged.Managed["gh"] || !unmanaged.Found["gh"] || newPicker(unmanaged).choices["gh"] {
		t.Fatal(unmanaged, err)
	}
	if err := apply(true); err == nil {
		t.Fatal("stale provider accepted")
	}
}

func TestSystemInstallPlan(t *testing.T) {
	m, _ := parse(example)
	r := Report{Manifest: m, OS: "darwin", Found: Selection{"git": true}, Managers: Selection{"brew": true}, Selected: Selection{"git": true}, Providers: map[string]ownership{"git": {Approval: "system:/usr/bin/git:/opt/homebrew/bin"}}}
	steps := installationPlan(r)
	if len(steps) != 1 || !steps[0].System || steps[0].Package.Name != "git" {
		t.Fatal(steps)
	}
	if _, err := r.installStep(steps[0], nil); err == nil {
		t.Fatal("accepted unapproved system switch")
	}
	if _, err := r.applyUpdate(steps[0], nil); err == nil {
		t.Fatal("system install accepted as upgrade")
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

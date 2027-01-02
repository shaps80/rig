package main

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMachineHeader(t *testing.T) {
	old := colors
	colors = false
	defer func() { colors = old }()
	r := Report{OS: "darwin", Arch: "arm64", Live: true}
	var out strings.Builder
	machineHeader(&out, Machine{}, r)
	if got := out.String(); got != "\n  This Machine • macOS • Apple Silicon\n  Last checked just now\n" {
		t.Fatalf("live header: %q", got)
	}
	out.Reset()
	r.Live = false
	r.Release.Checked = time.Now().Add(-3 * time.Hour)
	machineHeader(&out, Machine{Label: "Studio"}, r)
	if got := out.String(); got != "\n  Studio • macOS • Apple Silicon\n  Last checked 3 hours ago\n" {
		t.Fatalf("cached header: %q", got)
	}
}

func TestEnvironmentStatus(t *testing.T) {
	r := Report{OS: "darwin", Manifest: Manifest{Tools: map[string]Tool{
		"git": {Name: "Git"}, "tig": {Name: "Tig", Dependencies: []string{"git"}},
		"gh": {Name: "GitHub CLI"}, "win": {Name: "Windows tool", Platforms: []string{"windows"}},
	}}, Selected: Selection{"git": false, "tig": true, "gh": false}, Found: map[string]bool{"git": true, "tig": true, "gh": true}}
	check := func(changes bool, want ...string) {
		t.Helper()
		f, err := os.CreateTemp(t.TempDir(), "status")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		orig := os.Stdout
		os.Stdout = f
		got := showEnvironment(r)
		os.Stdout = orig
		if _, err = f.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		if got.install != changes || got.update {
			t.Fatalf("unexpected review state %v: %s", got, b)
		}
		for _, s := range want {
			if !strings.Contains(string(b), s) {
				t.Errorf("missing %q in %s", s, b)
			}
		}
		for _, unwanted := range []string{"optional tool", "disabled •", "unsupported on this platform", "All dependencies satisfied", "No dependencies required"} {
			if strings.Contains(string(b), unwanted) {
				t.Errorf("unexpected %q in %s", unwanted, b)
			}
		}
	}
	check(false, "3 tools installed", "1 tool unsupported")
	r.Managed = Selection{"tig": true}
	check(false, "1 tool managed", "2 tools installed")
	r.Managed = Selection{}
	r.Selected["gh"] = true
	r.Found["gh"] = false
	r.Found["tig"] = false
	check(false, icon("○")+" 2 tools disabled")
	r.Selected["gh"] = false
	check(false, "2 tools disabled")
	r.Found["tig"] = true
	r.Found["git"] = false
	check(true, "1 tool installed", "Missing Git • required by Tig")
	delete(r.Selected, "gh")
	r.Found["tig"] = false
	check(true, "1 tool disabled", "New • GitHub CLI")
}

func TestToolUpdateHint(t *testing.T) {
	r := Report{OS: "darwin", Version: "v0.1.0", Release: Release{Version: "v0.1.0"}, Live: true,
		Manifest: Manifest{Tools: map[string]Tool{"fd": {Name: "fd"}}}, Found: map[string]bool{"fd": true}, Versions: map[string]ToolVersion{}}
	const hint = "Run 'rig update' to review changes.\n"
	for _, latest := range []string{"", "1.0.0", "1.1.0"} {
		r.Versions["fd"] = ToolVersion{Installed: "1.0.0", Latest: latest}
		out := renderOutput(t, func() { showReport(r, showEnvironment) })
		if strings.HasSuffix(out, hint) != (latest == "1.1.0") {
			t.Fatal(out)
		}
	}
	r.Release.Version = "v0.1.1"
	out := renderOutput(t, func() { showReport(r, showEnvironment) })
	if strings.Count(out, hint) != 1 {
		t.Fatal(out)
	}
}

func TestMissingInstallHint(t *testing.T) {
	r := Report{OS: "darwin", Applied: true, Manifest: Manifest{Tools: map[string]Tool{"gh": {Name: "GitHub CLI"}}}, Selected: Selection{"gh": true}}
	for _, show := range []func(Report) reportActions{showEnvironment, showDiagnostics} {
		out := renderOutput(t, func() { showReport(r, show) })
		if !strings.Contains(out, "Missing GitHub CLI") || !strings.Contains(out, "Run 'rig install'") || strings.Contains(out, "Run 'rig update'") {
			t.Fatal(out)
		}
	}
}

package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestInstalledVersions(t *testing.T) {
	for _, tc := range []struct{ id, out, want string }{
		{"git", "git version 2.51.0.windows.1", "2.51.0.windows.1"},
		{"git", "git version 2.50.1 (Apple Git-155)", "2.50.1"},
		{"neovim", "NVIM v0.12.4\nBuild type: Release", "0.12.4"},
		{"rex", "rex 1.1.0-preview.4\ncommit: 123", "1.1.0-preview.4"},
		{"rg", "ripgrep 16.0.0 (rev 1234)", "16.0.0"},
		{"swift", "swift-driver version: 1.168.6 Apple Swift version 6.4.4 (swiftlang-6.4.4)", "6.4.4"},
		{"swift", "Swift version 6.3 (swift-6.3-RELEASE)", "6.3"},
		{"swift", "swift-driver version: 1.0.1", ""},
		{"zsh", "zsh 5.9 (arm64-apple-darwin26.0)", "5.9"},
		{"c3", "C3 Compiler Version:      0.8.7", "0.8.7"},
		{"gh", "gh version 2.108.0 (2026-12-31)", "2.108.0"},
		{"tig", "tig version 2.5.11\nncurses version 6.5", "2.5.11"},
		{"fd", "fd 10.3.0", "10.3.0"},
		{"swiftly", "1.1.4", "1.1.4"},
	} {
		if got := installedVersion(tc.id, tc.out); got != tc.want {
			t.Errorf("%s: %q want %q", tc.id, got, tc.want)
		}
	}
}

func TestToolComparison(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"5.9", "5.9.0", false}, {"5.9", "5.10", true}, {"1.1.0-preview.9", "1.1.0-preview.10", true},
		{"2.51.0.windows.1", "2.51.0.windows.2", true}, {"2.52.0.windows.1", "2.51.0.windows.2", false},
		{"1.1.0-preview.4", "1.0.1", false}, {"", "1.0.0", false}, {"2.1.3", "", false},
	} {
		if (ToolVersion{Installed: tc.a, Latest: tc.b}).newer() != tc.want {
			t.Error(tc)
		}
	}
}

type versionTransport func(*http.Request) (*http.Response, error)

func (f versionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVersionSources(t *testing.T) {
	orig := versionClient.Transport
	defer func() { versionClient.Transport = orig }()
	sha, tip := strings.Repeat("a", 40), strings.Repeat("b", 40)
	versionClient.Transport = versionTransport(func(r *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: r, StatusCode: 200, Header: http.Header{}}
		var body string
		switch r.URL.Path {
		case "/cli/cli/releases/latest", "/jonas/tig/releases/latest", "/swiftlang/swift/releases/latest":
			tag := map[string]string{"cli": "v2.108.0", "jonas": "tig-2.6.1", "swiftlang": "swift-6.4-RELEASE"}[strings.Split(r.URL.Path, "/")[1]]
			resp.StatusCode = 302
			resp.Header.Set("Location", strings.TrimSuffix(r.URL.Path, "latest")+"tag/"+tag)
		case "/api/releases/rex/preview":
			body = `{"channel":"preview","version":"1.1.0-preview.5"}`
		case "/api/releases/rex/stable":
			body = `{"channel":"preview","version":"1.1.0-preview.5"}`
		case "/api/formula/zsh.json":
			body = `{"versions":{"stable":"5.9.2"}}`
		case "/repos/ohmyzsh/ohmyzsh/commits/master":
			body = fmt.Sprintf(`{"sha":%q}`, tip)
		case "/repos/ohmyzsh/ohmyzsh/compare/" + sha + "..." + tip:
			body = `{"status":"ahead"}`
		case "/repos/ohmyzsh/ohmyzsh/compare/" + strings.Repeat("c", 40) + "..." + tip:
			body = `{"status":"diverged"}`
		case "/neovim/neovim/releases/latest":
			resp.StatusCode = 429
		default:
			t.Errorf("unexpected URL %s", r.URL)
		}
		resp.Body = io.NopCloser(strings.NewReader(body))
		return resp, nil
	})
	for _, tc := range []struct{ id, local, want string }{
		{"gh", "2.100.0", "2.108.0"}, {"swift", "6.2", "6.4"}, {"tig", "2.5.1", "2.6.1"},
		{"rex", "1.1.0-preview.4", "1.1.0-preview.5"}, {"rex", "1.0.1", ""},
		{"omz", sha, tip}, {"omz", tip, tip}, {"omz", strings.Repeat("c", 40), ""}, {"zsh", "5.9", "5.9.2"}, {"neovim", "0.10.0", ""},
	} {
		if got := remoteVersion(tc.id, tc.local); got != tc.want {
			t.Errorf("%v: %q", tc, got)
		}
	}
}

func TestToolCache(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	calls := 0
	lookup := func(id, local string) string {
		calls++
		if calls == 1 {
			return "2.0.0"
		}
		return ""
	}
	first := checkTool("fd", "1.0.0", ToolVersion{}, lookup)
	if first.Cached || !first.newer() || first.Checked.IsZero() {
		t.Fatal(first)
	}
	if err := saveJSON("tools.json", first); err != nil {
		t.Fatal(err)
	}
	var old ToolVersion
	if err := readJSON("tools.json", &old); err != nil {
		t.Fatal(err)
	}
	cached := checkTool("fd", "1.0.0", old, lookup)
	if !cached.Cached || !cached.Checked.Equal(first.Checked) || !cached.newer() {
		t.Fatal(cached)
	}
	if changed := checkTool("fd", "3.0.0", old, lookup); changed.Latest != "" || changed.Cached || calls != 3 {
		t.Fatal(changed)
	}
}

func renderOutput(t *testing.T, fn func()) string {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	prev, c := os.Stdout, colors
	defer func() { os.Stdout, colors = prev, c }()
	os.Stdout, colors = out, false
	fn()
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestToolReports(t *testing.T) {
	m, _ := parse(example)
	m.Tools["rex"] = Tool{Name: "Rex", Command: "rex"}
	r := Report{OS: "darwin", Manifest: m, Found: map[string]bool{"git": true, "gh": true, "rex": true}, Versions: map[string]ToolVersion{
		"rex": {Installed: "1.1.0-preview.4", Latest: "1.1.0-preview.5", Checked: time.Now().Add(-time.Hour), Cached: true},
		"git": {Installed: "2.49.0", Latest: "2.49.0"}, "gh": {Installed: "2.105.0"},
	}, Live: true, Diagnostics: &Diagnostics{GitName: "Sample User", GitHub: "login"}}
	var decoded Report
	if err := decode(encode(r), &decoded); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{32, 80, 110} {
		table := renderOutput(t, func() { renderTools(decoded, width) })
		for _, line := range strings.Split(table, "\n") {
			if ansi.StringWidth(line) > width+2 {
				t.Errorf("width %d: %q", width, line)
			}
		}
		if !strings.Contains(table, "1.1.0-preview.4") || !strings.Contains(table, "Version control") {
			t.Fatal(table)
		}
	}
	status := renderOutput(t, func() { showEnvironment(decoded) })
	if !strings.Contains(status, "↑ Rex  1.1.0-preview.4 → 1.1.0-preview.5 • cached") || !strings.Contains(status, "Update check unavailable • GitHub CLI") || strings.Contains(status, "Sample User") {
		t.Fatal(status)
	}
	doctor := renderOutput(t, func() { showDiagnostics(decoded) })
	for _, s := range []string{"Name • Sample User", "Email missing", "git config --global --edit", "gh auth login"} {
		if !strings.Contains(doctor, s) {
			t.Fatal(doctor)
		}
	}
}

func TestCustomCommandsAreLookupOnly(t *testing.T) {
	r := Report{Manifest: Manifest{Tools: map[string]Tool{"git": {Command: "other"}, "custom": {Command: "other"}}}, Found: map[string]bool{"git": true, "custom": true}}
	r.inspectTools(nil, "doctor")
	if r.Versions["git"].Installed != "" || r.Diagnostics.GitName != "" {
		t.Fatal(r)
	}
}

func TestNarrowComparison(t *testing.T) {
	v := ToolVersion{Installed: "1.1.0-preview.4", Latest: "1.1.0-preview.5"}
	if got := versionChange("Rex", v, 32, 3); got != "Rex  1.1.0-preview.4\n     → 1.1.0-preview.5" {
		t.Fatal(got)
	}
}

func TestUpdateColumns(t *testing.T) {
	r := Report{OS: "darwin", Manifest: Manifest{Tools: map[string]Tool{
		"a": {Name: "Git"}, "b": {Name: "GitHub CLI"}, "c": {Name: "Long name without an update"},
	}}, Found: map[string]bool{"a": true, "b": true, "c": true}, Versions: map[string]ToolVersion{
		"a": {Installed: "2.3.0", Latest: "2.4.0"}, "b": {Installed: "2.107.0", Latest: "2.108.0"}, "c": {Installed: "1.0", Latest: "1.0"},
	}}
	got := renderOutput(t, func() { showToolUpdates(r) })
	if !strings.Contains(got, "↑ Git         2.3.0 → 2.4.0\n  ↑ GitHub CLI  2.107.0 → 2.108.0") {
		t.Fatal(got)
	}
	r.Manifest.Tools["b"] = Tool{Name: "界" + strings.Repeat("x", 25)}
	got = renderOutput(t, func() { showToolUpdates(r) })
	if !strings.Contains(got, "界"+strings.Repeat("x", 17)+"…  2.107.0") {
		t.Fatal(got)
	}
}

func TestVersionColours(t *testing.T) {
	old := colors
	defer func() { colors = old }()
	colors = true
	v := ToolVersion{Installed: "1.2.3", Latest: "1.2.3"}
	if got := versionChange("Git", v, 40, 3); got != "Git  \x1b[2m1.2.3\x1b[0m → \x1b[2m1.2.3\x1b[0m" {
		t.Fatal(got)
	}
	v.Latest = "1.2.4"
	if got := versionChange("Git", v, 18, 3); got != "Git  \x1b[2m1.2.3\x1b[0m → 1.2.4" {
		t.Fatal(got)
	}
	colors = false
	if got := versionChange("Git", v, 18, 3); got != "Git  1.2.3 → 1.2.4" {
		t.Fatal(got)
	}
}

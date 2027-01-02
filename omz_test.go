package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOMZProvider(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix provider")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("ZSH", "")
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	git := func(dir string, args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(file, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(file, content string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil || string(b) != content {
			t.Fatalf("%s: %v %q", file, err, b)
		}
	}
	repo := filepath.Join(root, "upstream")
	dir := filepath.Join(root, ".oh-my-zsh")
	git(root, "init", "-q", "-b", "master", repo)
	git(root, "config", "--global", "url.file://"+repo+".insteadOf", "https://github.com/ohmyzsh/ohmyzsh.git")
	commit := func(content string) string {
		write(filepath.Join(repo, "oh-my-zsh.sh"), content)
		git(repo, "add", ".")
		git(repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "revision")
		return git(repo, "rev-parse", "HEAD")
	}
	write(filepath.Join(repo, "templates", "zshrc.zsh-template"), "starter")
	write(filepath.Join(repo, ".gitignore"), "themes/ignored.zsh-theme\n")
	first := commit("first")
	rc := filepath.Join(root, ".zshrc")
	write(rc, "my settings")
	m, err := parse(example)
	if err != nil {
		t.Fatal(err)
	}
	r := Report{OS: runtime.GOOS, Manifest: m, Found: Selection{"git": true, "zsh": true}, Selected: Selection{"omz": true}}
	plan := installationPlan(r)
	if len(plan) != 1 || plan[0].Package != omzPackage {
		t.Fatal(plan)
	}
	step := plan[0]
	result, err := r.installStep(step, nil)
	if err != nil || result.Installed != shortVersion(first) {
		t.Fatal(result, err)
	}
	check(rc, "my settings")
	if err := step.apply(nil); err == nil {
		t.Fatal("replaced existing checkout")
	}
	saved, err := m.management()
	if err != nil || !saved.Choices["omz"] || saved.Approved["omz"] == "" {
		t.Fatal(saved, err)
	}
	r.Found["omz"] = true
	legacy := "https://github.com/robbyrussell/oh-my-zsh.git"
	git(dir, "remote", "set-url", "origin", legacy)
	theme := filepath.Join(dir, "themes", "personal.zsh-theme")
	write(theme, "custom theme")
	info := r.owner("omz")
	if info.Problem != "" || info.Approval == "" {
		t.Fatal(info)
	}
	// Standalone manifest isolates adoption from package ownership on the test host.
	tool := m.Tools["omz"]
	tool.Dependencies = nil
	m.Tools["omz"] = tool
	if err := r.saveOwnership(Selection{"omz": true}, map[string]ownership{"omz": info}); err != nil {
		t.Fatal(err)
	}
	saved, err = m.management()
	if err != nil {
		t.Fatal(err)
	}
	r.Managed, r.approved = saved.Choices, saved.Approved
	write(filepath.Join(repo, "themes", "ignored.zsh-theme"), "official")
	git(repo, "add", "-f", "themes/ignored.zsh-theme")
	second := commit("second")
	prior := versionClient.Transport
	defer func() { versionClient.Transport = prior }()
	versionClient.Transport = versionTransport(func(req *http.Request) (*http.Response, error) {
		body := `{"status":"ahead"}`
		if strings.HasSuffix(req.URL.Path, "commits/master") {
			body = fmt.Sprintf(`{"sha":%q}`, second)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	r.Versions = map[string]ToolVersion{"omz": {Installed: first, Latest: second}}
	steps := r.updatePlan()
	if len(steps) != 1 || steps[0].Target != second {
		t.Fatal(steps)
	}
	s := steps[0]
	git(dir, "remote", "set-url", "origin", "https://github.com/other/fork.git")
	if _, err := r.applyUpdate(s, nil); err == nil {
		t.Fatal("accepted changed origin")
	}
	git(dir, "remote", "set-url", "origin", legacy)
	write(filepath.Join(dir, "oh-my-zsh.sh"), "local edit")
	if _, err := r.applyUpdate(s, nil); err == nil {
		t.Fatal("overwrote local edits")
	}
	check(filepath.Join(dir, "oh-my-zsh.sh"), "local edit")
	write(filepath.Join(dir, "oh-my-zsh.sh"), "first")
	collision := filepath.Join(dir, "themes", "ignored.zsh-theme")
	write(collision, "personal")
	if _, err := r.applyUpdate(s, nil); err == nil {
		t.Fatal("ignored theme overwritten")
	}
	check(collision, "personal")
	if err := os.Rename(collision, filepath.Join(root, "saved-theme")); err != nil {
		t.Fatal(err)
	}
	result, err = r.applyUpdate(s, func(float64) {})
	if err != nil || result.Installed != shortVersion(second) {
		t.Fatal(result, err)
	}
	check(theme, "custom theme")
	check(rc, "my settings")
	check(filepath.Join(dir, "oh-my-zsh.sh"), "second")
	if git(dir, "remote", "get-url", "origin") != legacy {
		t.Fatal("changed origin")
	}
	if reply, err := r.applyUpdate(s, nil); err != nil || !reply.Reused {
		t.Fatal(reply, err)
	}
	// A new user gets a starter file without changing the login shell.
	fresh := filepath.Join(root, "new home")
	if err := os.Mkdir(fresh, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fresh)
	if err := step.apply(nil); err != nil {
		t.Fatal(err)
	}
	check(filepath.Join(fresh, ".zshrc"), "starter")
}

func TestOMZSource(t *testing.T) {
	for _, url := range []string{"git@github.com:ohmyzsh/ohmyzsh.git", "https://github.com/robbyrussell/oh-my-zsh", "ssh://git@github.com/ohmyzsh/ohmyzsh.git"} {
		if !officialOMZ(url) {
			t.Error(url)
		}
	}
	for _, url := range []string{"https://github.com/other/ohmyzsh", "https://example.org/ohmyzsh/ohmyzsh", "https://github.com/ohmyzsh/ohmyzsh.git/other"} {
		if officialOMZ(url) {
			t.Error(url)
		}
	}
	for _, provider := range []string{"../install.sh", "custom", "omz"} {
		if _, err := parse([]byte("schema=1\nname='example'\n[tools.other]\nname='other'\ndescription='other'\nprovider='" + provider + "'")); err == nil {
			t.Fatal(provider)
		}
	}
}

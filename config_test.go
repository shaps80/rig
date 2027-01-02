package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func configFixture(t *testing.T) (Report, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX symlinks")
	}
	dir := t.TempDir()
	for k, v := range map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, "config"), "XDG_STATE_HOME": filepath.Join(dir, "state"), "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": filepath.Join(dir, ".gitconfig"), "GIT_ALLOW_PROTOCOL": "file", "RIG_NO_UPDATE_CHECK": "1", "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "test@example.invalid", "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "test@example.invalid"} {
		t.Setenv(k, v)
	}
	remote := filepath.Join(dir, "remote.git")
	mustGit(t, dir, "init", "-q", "--bare", "-b", "stable", remote)
	mustGit(t, dir, "config", "--global", "url."+remote+".insteadOf", "https://github.com/test/env.git")
	repo := filepath.Join(dir, "work")
	mustGit(t, dir, "clone", remote, repo)
	putConfig(t, filepath.Join(repo, "config/nvim/init.lua"), "one")
	putConfig(t, filepath.Join(repo, "config/tig/config"), "tig")
	putConfig(t, filepath.Join(repo, "config/private/key"), "private")
	putConfig(t, filepath.Join(repo, ".gitignore"), "*.cache\n")
	mustGit(t, repo, "add", ".")
	mustGit(t, repo, "commit", "-qm", "first")
	mustGit(t, repo, "push", "origin", "HEAD")
	m, err := parse(example)
	if err != nil {
		t.Fatal(err)
	}
	return Report{Manifest: m, Found: Selection{"neovim": true, "git": true, "tig": true}}, repo
}
func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := envGit(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func putConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func expectConfig(t *testing.T, path, body string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != body {
		t.Fatalf("%s: got %q want %q: %v", path, got, body, err)
	}
}
func TestSyncRestore(t *testing.T) {
	r, repo := configFixture(t)
	live := filepath.Join(destination("nvim"), "init.lua")
	putConfig(t, live, "original")
	sync := func(q configRequest) configResult {
		t.Helper()
		result, err := r.configuration("sync", &q)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	sync(configRequest{Repository: "https://github.com/test/env.git"})
	expectConfig(t, live, "one")
	if !linked("nvim") || !linked("tig") || linked("private") {
		t.Fatal("allowlist")
	}
	if sync(configRequest{}).Message != "Already in sync" {
		t.Fatal("expected no-op")
	}
	putConfig(t, filepath.Join(repo, "config/nvim/init.lua"), "two")
	mustGit(t, repo, "commit", "-am", "second")
	mustGit(t, repo, "push")
	sync(configRequest{})
	expectConfig(t, live, "two")
	putConfig(t, filepath.Join(destination("nvim"), "ignore.cache"), "local")
	putConfig(t, live, "three")
	review := sync(configRequest{})
	if len(review.Files) != 1 || review.Token == "" || mustGit(t, repo, "rev-parse", "HEAD") != mustGit(t, envDir(), "rev-parse", "HEAD") {
		t.Fatal(review)
	}
	putConfig(t, live, "four")
	if _, err := r.configuration("sync", &configRequest{Approval: review.Token}); err == nil {
		t.Fatal("stale approval accepted")
	}
	review = sync(configRequest{})
	sync(configRequest{Approval: review.Token, Machine: "Studio"})
	mustGit(t, repo, "pull", "--ff-only")
	if msg := mustGit(t, repo, "log", "-1", "--format=%s"); msg != "Update Neovim configuration – Studio" {
		t.Fatal(msg)
	}
	expectConfig(t, filepath.Join(repo, "config/nvim/init.lua"), "four")
	list, err := snapshots()
	if err != nil || len(list) != 2 || list[0].ID == list[1].ID {
		t.Fatal(list, err)
	}
	restore := func(i int) error {
		_, err := inspect(Request{Command: "restore", Config: &configRequest{Backup: list[i].ID}})
		return err
	}
	if err := restore(0); err != nil {
		t.Fatal(err)
	}
	expectConfig(t, live, "one")
	if linked("nvim") {
		t.Fatal("restore still linked")
	}
	if err := restore(1); err != nil {
		t.Fatal(err)
	}
	expectConfig(t, live, "original")
	if _, err := os.Lstat(destination("tig")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if now, err := snapshots(); err != nil || len(now) != 2 {
		t.Fatal(now, err)
	}
	putConfig(t, filepath.Join(backupsDir(), list[0].ID, "tig/config"), "damaged")
	if err := restore(0); err == nil {
		t.Fatal("accepted corrupted snapshot")
	}
	expectConfig(t, live, "original")
	if err := restoreSnapshot(r.Manifest, "../"); err == nil {
		t.Fatal("accepted traversal")
	}
}
func TestSyncGuards(t *testing.T) {
	r, _ := configFixture(t)
	delete(r.Found, "git")
	if _, err := r.configuration("sync", &configRequest{Repository: "https://github.com/test/env.git"}); err == nil {
		t.Fatal("missing dependency")
	}
	if linked("nvim") {
		t.Fatal("partial sync")
	}
	r.Found["git"] = true
	if _, err := r.configuration("sync", &configRequest{}); err != nil {
		t.Fatal(err)
	}
	putConfig(t, filepath.Join(envDir(), "outside"), "secret")
	if _, err := r.configuration("sync", &configRequest{}); err == nil {
		t.Fatal("unrelated changes")
	}
	if _, err := r.configuration("sync", &configRequest{Approval: "wrong"}); err == nil {
		t.Fatal("unguarded push")
	}
}
func TestBackupDates(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, day := range []int{2, 12} {
		id := time.Date(2027, time.January, day, 9, 15, 0, 0, time.Local).UTC().Format(backupClock)
		if err := os.MkdirAll(filepath.Join(backupsDir(), id), 0700); err != nil {
			t.Fatal(err)
		}
	}
	list, err := snapshots()
	if err != nil || len(list) != 2 || list[0].Label != "12 Jan 2027  09:15" || list[1].Label != "02 Jan 2027  09:15" {
		t.Fatal(list, err)
	}
}
func TestRepositoryInput(t *testing.T) {
	for _, s := range []string{"user/repo", "https://github.com/user/repo.git", "git@github.com:user/repo.git"} {
		if _, err := repository(s); err != nil {
			t.Error(err)
		}
	}
	for _, s := range []string{"../path", "https://token@github.com/user/repo", "--local", "user/..", "file:///bad"} {
		if _, err := repository(s); err == nil {
			t.Error(s)
		}
	}
	for _, s := range []string{"config/tig/.env", "config/tig/../a", "config/nvim/test", "config/tig/secret.pem"} {
		if safeChange(s, []string{"tig"}) {
			t.Error(s)
		}
	}
	if !strings.Contains(singleHints(34, "Restore"), "Restore") {
		t.Fatal("missing action")
	}
}

func TestSeparateConfigFiles(t *testing.T) {
	r, repo := configFixture(t)
	for _, name := range r.Manifest.Files {
		putConfig(t, filepath.Join(repo, "config", name), "shared")
	}
	mustGit(t, repo, "add", "config")
	mustGit(t, repo, "commit", "-qm", "app settings")
	mustGit(t, repo, "push")
	putConfig(t, destination("gh/config.yml"), "machine")
	putConfig(t, destination("gh/hosts.yml"), "private")
	putConfig(t, destination("zed/prompts/state"), "local")
	if _, err := r.configuration("sync", &configRequest{Repository: "https://github.com/test/env.git"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range r.Manifest.Files {
		if strings.HasPrefix(name, "powershell/") {
			if linked(name) {
				t.Fatal("linked Windows file on Unix", name)
			}
			continue
		}
		if !linked(name) {
			t.Fatal(name)
		}
		expectConfig(t, destination(name), "shared")
	}
	expectConfig(t, destination("gh/hosts.yml"), "private")
	expectConfig(t, destination("zed/prompts/state"), "local")
	snapshots, err := snapshots()
	if err != nil || len(snapshots) != 1 {
		t.Fatal(snapshots, err)
	}
	if _, err := os.Lstat(filepath.Join(backupsDir(), snapshots[0].ID, "gh", "hosts.yml")); !os.IsNotExist(err) {
		t.Fatal("credential file copied")
	}
	putConfig(t, destination("rex/init.lua"), "updated")
	review, err := r.configuration("sync", &configRequest{})
	if err != nil || len(review.Files) != 1 || review.Files[0] != "config/rex/init.lua" {
		t.Fatal(review, err)
	}
	if _, err = r.configuration("sync", &configRequest{Approval: review.Token, Machine: "Test"}); err != nil {
		t.Fatal(err)
	}
	if err = restoreSnapshot(r.Manifest, snapshots[0].ID); err != nil {
		t.Fatal(err)
	}
	expectConfig(t, destination("gh/config.yml"), "machine")
	expectConfig(t, destination("gh/hosts.yml"), "private")
	expectConfig(t, destination("zed/prompts/state"), "local")
	if _, err := os.Lstat(destination("rex/init.lua")); !os.IsNotExist(err) {
		t.Fatal("expected missing file")
	}
}

func TestFileAllowlist(t *testing.T) {
	for _, bad := range []string{"gh/hosts.yml", "../path", "gh/../file", "gh/.", "rig/rig.toml", "nvim/init.lua", "gh/evil\\path", "gh", "gh/hosts.yml/extra"} {
		m := Manifest{Files: []string{bad}, Tools: map[string]Tool{"editor": {Config: "nvim"}}}
		if _, err := configTools(m); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if safeChange("config/gh/hosts.yml", []string{"gh/config.yml"}) {
		t.Fatal("sibling accepted")
	}
}

func TestShellEntryAndAtomicFileEdits(t *testing.T) {
	r, repo := configFixture(t)
	r.Found["zsh"] = true
	for _, f := range []string{"zsh/.zshenv", "zsh/.zprofile", "zsh/.zshrc", "rex/init.lua"} {
		putConfig(t, filepath.Join(repo, "config", f), "shared")
	}
	mustGit(t, repo, "add", "config")
	mustGit(t, repo, "commit", "-qm", "shell and Rex")
	mustGit(t, repo, "push")
	entry := filepath.Join(home(), ".zshenv")
	profile := filepath.Join(home(), ".zprofile")
	putConfig(t, entry, "original")
	putConfig(t, profile, "unchanged")
	sync := func(q configRequest) configResult {
		t.Helper()
		result, err := r.configuration("sync", &q)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	sync(configRequest{Repository: "https://github.com/test/env.git"})
	if !linked(zshEntry) || !linked("zsh") {
		t.Fatal("missing shell links")
	}
	expectConfig(t, entry, "shared")
	expectConfig(t, profile, "unchanged")
	putConfig(t, entry, "edit")
	expectConfig(t, filepath.Join(envDir(), "config/zsh/.zshenv"), "edit")
	rex := destination("rex/init.lua")
	putConfig(t, rex+".new", "replacement")
	if err := os.Rename(rex+".new", rex); err != nil {
		t.Fatal(err)
	}
	review := sync(configRequest{})
	if len(review.Files) != 2 || review.Token == "" {
		t.Fatal(review)
	}
	expectConfig(t, sourceDir("rex/init.lua"), "shared")
	sync(configRequest{Approval: review.Token, Machine: "Test"})
	if !linked("rex/init.lua") {
		t.Fatal("missing replacement link")
	}
	mustGit(t, repo, "pull", "--ff-only")
	expectConfig(t, filepath.Join(repo, "config/rex/init.lua"), "replacement")
	expectConfig(t, filepath.Join(repo, "config/zsh/.zshenv"), "edit")
	list, err := snapshots()
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	if _, err := r.configuration("restore", &configRequest{Backup: list[1].ID}); err != nil {
		t.Fatal(err)
	}
	expectConfig(t, entry, "original")
	expectConfig(t, profile, "unchanged")
	if c := sync(configRequest{}); c.Token != "" || !linked(zshEntry) {
		t.Fatal(c)
	}
}

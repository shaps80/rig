package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type environment struct {
	Repository, Branch string
	FileLinks          map[string]string `json:",omitempty"`
}

var githubRepo = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)?([a-zA-Z0-9][a-zA-Z0-9-]*)/([a-zA-Z0-9_.-]+)$`)

func repository(input string) (string, error) {
	input = strings.TrimSuffix(strings.TrimSpace(input), "/")
	m := githubRepo.FindStringSubmatch(input)
	if m == nil || strings.Trim(strings.TrimSuffix(m[2], ".git"), ".") == "" {
		return "", fmt.Errorf("enter owner/repo or a GitHub URL")
	}
	prefix := "https://github.com/"
	if strings.HasPrefix(input, "git@") || strings.HasPrefix(input, "ssh://") {
		prefix = "git@github.com:"
	}
	return prefix + m[1] + "/" + strings.TrimSuffix(m[2], ".git") + ".git", nil
}

func envGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	opts := []string{"-c", "push.followTags=false"}
	if commandPath("gh") != "" {
		opts = append(opts, "-c", "credential.https://github.com.helper=!gh auth git-credential")
	}
	git, err := executable("git", "git")
	if err != nil || appleStub(git) {
		return "", fmt.Errorf("Git required")
	}
	cmd := exec.CommandContext(ctx, git, append(opts, args...)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(key) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_PREFIX", "GIT_NAMESPACE":
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "GIT_MERGE_AUTOEDIT=no")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		detail := err.Error()
		if e, ok := err.(*exec.ExitError); ok && len(e.Stderr) > 0 {
			detail = strings.TrimSpace(string(e.Stderr))
		}
		return "", fmt.Errorf("git %s: %s", args[0], detail)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func checkout(repo string) (environment, error) {
	var e environment
	dir := envDir()
	err := readJSON("environment.json", &e)
	if os.IsNotExist(err) {
		e.Repository, err = repository(repo)
		if err != nil {
			return e, err
		}
		if _, err = os.Lstat(dir); !os.IsNotExist(err) {
			return e, fmt.Errorf("checkout path already in use")
		}
		temp, err := os.MkdirTemp(filepath.Dir(dir), ".rigenv-")
		if err != nil {
			return e, err
		}
		defer os.RemoveAll(temp)
		if _, err = envGit(temp, "clone", "--single-branch", "--no-tags", "--", e.Repository, "."); err != nil {
			return e, err
		}
		e.Branch, err = envGit(temp, "symbolic-ref", "--short", "HEAD")
		if err != nil {
			return e, err
		}
		if _, err = envGit(temp, "rev-parse", "--verify", "HEAD"); err != nil {
			return e, fmt.Errorf("environment repository has no commits")
		}
		// Keep machine-generated clutter local without editing the user's repository.
		excludes := filepath.Join(temp, ".git", "info", "exclude")
		if err := os.MkdirAll(filepath.Dir(excludes), 0700); err != nil {
			return e, err
		}
		f, err := os.OpenFile(excludes, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return e, err
		}
		_, err = f.WriteString("\n.DS_Store\nThumbs.db\n*.swp\n*.swo\n*~\n.zcompdump*\n.zsh_history\n.env\n.env.*\n*.pem\n*.key\n")
		closeErr := f.Close()
		if err != nil {
			return e, err
		}
		if closeErr != nil {
			return e, closeErr
		}
		if err = os.Rename(temp, dir); err != nil {
			return e, err
		}
		if err = saveJSON("environment.json", e); err != nil {
			return e, err
		}
	} else if err != nil {
		return e, err
	}
	if normalized, err := repository(e.Repository); err != nil || normalized != e.Repository || repo != "" && repo != e.Repository {
		return e, fmt.Errorf("environment changed, retry sync")
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return e, fmt.Errorf("environment checkout unavailable")
	}
	root, err := envGit(dir, "rev-parse", "--show-toplevel")
	if err != nil || !sameFile(root, dir) {
		return e, fmt.Errorf("invalid checkout")
	}
	origin, err := envGit(dir, "config", "--local", "--get", "remote.origin.url")
	if err != nil || origin != e.Repository {
		return e, fmt.Errorf("environment origin changed")
	}
	branch, err := envGit(dir, "symbolic-ref", "--short", "HEAD")
	if err != nil || branch != e.Branch {
		return e, fmt.Errorf("expected branch %s", e.Branch)
	}
	return e, nil
}

func (r Report) configNames(tools map[string]string, rev string) ([]string, error) {
	var names []string
	tree, err := envGit(envDir(), "ls-tree", "-z", "-r", "-t", rev, "--", "config/")
	if err != nil {
		return nil, err
	}
	entries := map[string]string{}
	for _, item := range strings.Split(tree, "\x00") {
		if meta, path, ok := strings.Cut(item, "\t"); ok {
			mode, _, _ := strings.Cut(meta, " ")
			entries[strings.TrimPrefix(path, "config/")] = mode
		}
	}
	for name, id := range tools {
		mode := entries[name]
		if mode == "" {
			if linked(name) {
				return nil, fmt.Errorf("linked config/%s missing from %s", name, rev)
			}
			continue
		}
		if fileTarget(name) {
			if id == "pwsh" && !r.Found[id] {
				if linked(name) || r.Managed[id] || r.Applied && r.Selected[id] {
					return nil, fmt.Errorf("missing PowerShell • run 'rig install'")
				}
				continue
			}
			if mode != "100644" && mode != "100755" {
				return nil, fmt.Errorf("expected a regular file at config/%s", name)
			}
			names = append(names, name)
			continue
		}
		if mode != "040000" {
			return nil, fmt.Errorf("expected a directory at config/%s", name)
		}
		if !r.Found[id] && !linked(name) && !r.Managed[id] && !(r.Applied && r.Selected[id]) {
			continue
		}
		needed := r.Manifest.required(Selection{id: true})
		needed[id] = id
		for dep := range needed {
			if !r.Found[dep] {
				return nil, fmt.Errorf("missing %s • run 'rig install'", r.Manifest.Tools[dep].Name)
			}
		}
		names = append(names, name)
		if id == "zsh" && name == "zsh" {
			mode := entries["zsh/"+zshEntry]
			if mode == "100644" || mode == "100755" {
				if rc := entries["zsh/.zshrc"]; rc != "100644" && rc != "100755" {
					return nil, fmt.Errorf("expected config/zsh/.zshrc")
				}
				names = append(names, zshEntry)
			} else if mode != "" || linked(zshEntry) {
				return nil, fmt.Errorf("expected config/zsh/.zshenv")
			}
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no matching configuration directories for installed tools")
	}
	sort.Strings(names)
	return names, nil
}

func (e environment) fetch() (string, error) {
	ref := "refs/heads/" + e.Branch
	if _, err := envGit(envDir(), "fetch", "--no-tags", e.Repository, ref); err != nil {
		return "", err
	}
	return envGit(envDir(), "rev-parse", "--verify", "FETCH_HEAD")
}

func (r Report) syncEnvironment(q configRequest) (configResult, error) {
	var result configResult
	if !r.Found["git"] && commandPath("git") == "" {
		return result, fmt.Errorf("Git required • run 'rig install'")
	}
	tools, err := configTools(r.Manifest)
	if err != nil {
		return result, err
	}
	e, err := checkout(q.Repository)
	if err != nil {
		return result, err
	}
	dir := envDir()
	target, err := e.fetch()
	if err != nil {
		return result, err
	}
	head, err := envGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return result, err
	}
	base, err := envGit(dir, "merge-base", head, target)
	if err != nil {
		return result, err
	}
	if base != head && base != target {
		return result, fmt.Errorf("branches diverged, resolve the checkout before syncing")
	}
	rev := target
	if base == target {
		rev = head
	}
	names, err := r.configNames(tools, rev)
	if err != nil {
		return result, err
	}
	review, err := e.reviewChanges(names, head, target, base)
	if err != nil {
		return result, err
	}
	if review.Token != "" {
		if q.Approval == "" {
			return review, nil
		}
		if q.Approval != review.Token {
			return result, fmt.Errorf("files changed during review, retry sync")
		}
		if err = applyReplacements(review.replaced); err != nil {
			return result, err
		}
		if err = pushChanges(e, review, q.Machine, tools, r.Manifest); err != nil {
			return result, err
		}
		target, err = envGit(dir, "rev-parse", "HEAD")
		if err != nil {
			return result, err
		}
		head = target
		names, err = r.configNames(tools, target)
		if err != nil {
			return result, err
		}
	}
	var links []string
	for _, name := range names {
		if !linked(name) {
			links = append(links, name)
		}
	}
	if head == target && len(links) == 0 {
		if review.Token != "" {
			result.Message = "Synced"
			return result, nil
		}
		result.Message = "Already in sync"
		return result, nil
	}
	if err = takeSnapshot(names); err != nil {
		return result, fmt.Errorf("backup failed: %w", err)
	}
	if head != target {
		if _, err = envGit(dir, "merge", "--ff-only", "--no-autostash", "--no-overwrite-ignore", target); err != nil {
			return result, err
		}
	}
	for _, name := range names {
		path := filepath.Join(dir, "config")
		source := name
		if name == zshEntry {
			source = "zsh/" + zshEntry
		}
		for _, part := range append([]string{""}, strings.Split(source, "/")...) {
			path = filepath.Join(path, part)
			info, e := os.Lstat(path)
			file := fileTarget(name) && path == filepath.Join(dir, "config", source)
			if e != nil || (file && !info.Mode().IsRegular()) || (!file && !info.IsDir()) {
				return result, fmt.Errorf("unexpected configuration path %s", path)
			}
		}
	}
	err = replaceConfigs(links, func(name, path string) (bool, error) { return true, os.Symlink(sourceDir(name), path) })
	if err != nil {
		return result, err
	}
	e.FileLinks = map[string]string{}
	for _, name := range names {
		if fileTarget(name) {
			e.FileLinks[name] = destination(name)
		}
	}
	if err = saveJSON("environment.json", e); err != nil {
		return result, err
	}
	result.Message = "Synced"
	return result, nil
}

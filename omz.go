package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

//go:embed providers/omz/install.sh
var omzInstall string

//go:embed providers/omz/update.sh
var omzUpdate string

var omzPackage = packageRef{"omz", "ohmyzsh/ohmyzsh"}

func officialOMZ(url string) bool {
	for _, prefix := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if repo, ok := strings.CutPrefix(strings.ToLower(url), prefix); ok {
			switch strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git") {
			case "ohmyzsh/ohmyzsh", "robbyrussell/oh-my-zsh":
				return true
			}
		}
	}
	return false
}

func omzOwner(dir string, found bool) ownership {
	if !found {
		if _, err := os.Lstat(dir); os.IsNotExist(err) {
			return ownership{Detail: "Not installed"}
		}
		return ownership{Problem: "Installation path in use", Path: displayPath(dir)}
	}
	problem := ownership{Problem: "Unverified Oh My Zsh checkout", Path: displayPath(dir)}
	if git, err := exec.LookPath("git"); err != nil || appleStub(git) {
		return ownership{Problem: "Git unavailable"}
	}
	root, err := probe("git", "-C", dir, "rev-parse", "--show-toplevel")
	if err != nil || !sameFile(root, dir) {
		return problem
	}
	origin, err := probe("git", "-C", dir, "config", "--local", "--get", "remote.origin.url")
	if err != nil || !officialOMZ(origin) {
		return problem
	}
	branch, err := probe("git", "-C", dir, "symbolic-ref", "-q", "HEAD")
	if err != nil || branch != "refs/heads/master" {
		return ownership{Problem: "Expected the master branch", Path: displayPath(dir)}
	}
	if _, err = probe("git", "-C", dir, "ls-files", "--error-unmatch", "oh-my-zsh.sh"); err != nil {
		return problem
	}
	return ownership{Detail: "Git", Approval: "omz:" + root}
}

func omzCommand(ctx context.Context, current, target string) (*exec.Cmd, error) {
	dir := checkouts()["omz"]
	script := omzInstall
	if target != "" {
		if !revision.MatchString(target) || !revision.MatchString(current) {
			return nil, fmt.Errorf("invalid Oh My Zsh revision")
		}
		script = omzUpdate
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script, "rig-omz", dir, current, target)
	cmd.Dir = home()
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_MERGE_AUTOEDIT=no", "LC_ALL=C")
	return cmd, nil
}

package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func safeChange(path string, names []string) bool {
	parts := strings.Split(path, "/")
	if len(parts) < 3 || parts[0] != "config" || !slices.Contains(names, parts[1]) || !filepath.IsLocal(filepath.FromSlash(path)) || strings.ContainsAny(path, "\\\r\n\t\x1b") {
		return false
	}
	for _, part := range parts {
		lower := strings.ToLower(part)
		switch lower {
		case "", ".", "..", ".git", ".env", ".ssh", "credentials", "credentials.json", "auth.json", "id_rsa", "id_ed25519", "tokens.json", "secrets", "secrets.json":
			return false
		}
		if strings.HasPrefix(lower, ".env.") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".pem") {
			return false
		}
	}
	return true
}

// Bind approval to HEAD, the remote tip and the exact files under review.
// No changes are staged until the user chooses to push.
func reviewChanges(names []string, head, target, base string) (configResult, error) {
	var result configResult
	dir := envDir()
	status, err := envGit(dir, "status", "--porcelain=v1", "--no-renames", "--untracked-files=all", "-z")
	if err != nil {
		return result, err
	}
	if status == "" && head == base {
		return result, nil
	}
	if base != target {
		return result, fmt.Errorf("local and remote changes pending, reconcile the checkout before syncing")
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s %s %q", head, target, status)
	for _, entry := range strings.Split(status, "\x00") {
		if entry == "" {
			continue
		}
		if len(entry) < 4 || (entry[:3] != "?? " && entry[:3] != " M " && entry[:3] != " D ") {
			return result, fmt.Errorf("resolve staged or conflicting changes before syncing")
		}
		file := entry[3:]
		if !safeChange(file, names) {
			return result, fmt.Errorf("changes outside the configuration allowlist")
		}
		if entry[:3] != " D " {
			path := filepath.Join(dir, filepath.FromSlash(file))
			info, err := os.Lstat(path)
			if err != nil {
				return result, err
			}
			if !info.Mode().IsRegular() {
				return result, fmt.Errorf("review non-file change in %s", file)
			}
			fmt.Fprintf(h, "%o %d:", info.Mode(), info.Size())
			f, err := os.Open(path)
			if err != nil {
				return result, err
			}
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return result, err
			}
		}
		result.Files = append(result.Files, file)
	}
	if head != base {
		paths, err := envGit(dir, "log", "--format=", "--name-only", "--no-renames", "-m", "-z", base+".."+head)
		if err != nil {
			return result, err
		}
		for _, path := range strings.Split(paths, "\x00") {
			if path == "" {
				continue
			}
			if !safeChange(path, names) {
				return result, fmt.Errorf("unpushed commits outside the configuration allowlist")
			}
		}
		result.Ahead = true
	}
	result.Token = fmt.Sprintf("%x", h.Sum(nil))
	return result, nil
}

func pushChanges(e environment, review configResult, machine string, tools map[string]string, m Manifest) error {
	dir := envDir()
	if len(review.Files) > 0 {
		group := strings.Split(review.Files[0], "/")[1]
		for _, f := range review.Files {
			if strings.Split(f, "/")[1] != group {
				group = ""
				break
			}
		}
		label := "configuration"
		if group != "" {
			label = m.Tools[tools[group]].Name + " configuration"
		}
		if machine == "" || machine == "This Machine" {
			machine, _ = os.Hostname()
		}
		if machine == "" || strings.ContainsAny(machine, "\r\n") {
			return fmt.Errorf("invalid machine name")
		}
		msg := "Update " + label + " – " + machine
		args := append([]string{"--literal-pathspecs", "add", "--"}, review.Files...)
		if _, err := envGit(dir, args...); err != nil {
			return err
		}
		if _, err := envGit(dir, append([]string{"--literal-pathspecs", "commit", "--only", "-m", msg, "--"}, review.Files...)...); err != nil {
			return err
		}
	}
	_, err := envGit(dir, "push", e.Repository, "HEAD:refs/heads/"+e.Branch)
	return err
}

package main

import (
	"bytes"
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
	if len(parts) < 3 || parts[0] != "config" || parts[1] == zshEntry || !filepath.IsLocal(filepath.FromSlash(path)) || strings.ContainsAny(path, "\\\r\n\t\x1b") {
		return false
	}
	if !slices.Contains(names, parts[1]) && !slices.Contains(names, strings.TrimPrefix(path, "config/")) {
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
func (e environment) reviewChanges(names []string, head, target, base string) (configResult, error) {
	var result configResult
	dir := envDir()
	status, err := envGit(dir, "status", "--porcelain=v1", "--no-renames", "--untracked-files=all", "-z")
	if err != nil {
		return result, err
	}
	replaced, err := e.replacedFiles(names)
	if err != nil {
		return result, err
	}
	result.replaced = replaced
	if status == "" && head == base && len(replaced) == 0 {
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
	for _, name := range names {
		if body, ok := replaced[name]; ok {
			path := repoFile(name)
			if !safeChange(path, names) || slices.Contains(result.Files, path) {
				return result, fmt.Errorf("conflicting edits to %s", path)
			}
			fmt.Fprintf(h, "%q:%x", path, sha256.Sum256(body))
			result.Files = append(result.Files, path)
		}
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
			title := m.Tools[tools[group]].Name
			if title == "" {
				title = group
			}
			label = title + " configuration"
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

func repoFile(name string) string {
	if name == zshEntry {
		return "config/zsh/.zshenv"
	}
	return "config/" + name
}

// Some apps save by renaming a new file over the link. Only import edits
// from paths this checkout linked, never first-run or restored originals.
func (e environment) replacedFiles(names []string) (map[string][]byte, error) {
	changes := map[string][]byte{}
	for _, name := range names {
		if !fileTarget(name) || e.FileLinks[name] != destination(name) || linked(name) {
			continue
		}
		path := destination(name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("configuration link changed: %s", path)
		}
		source := filepath.Join(envDir(), filepath.FromSlash(repoFile(name)))
		for _, dir := range []string{filepath.Join(envDir(), "config"), filepath.Dir(source), filepath.Dir(path)} {
			st, err := os.Lstat(dir)
			if err != nil || !st.IsDir() {
				return nil, fmt.Errorf("configuration directory changed: %s", dir)
			}
		}
		if st, err := os.Lstat(source); err != nil || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular file at %s", source)
		}
		current, err := os.ReadFile(source)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(current, data) {
			changes[name] = data
		}
	}
	return changes, nil
}

func applyReplacements(changes map[string][]byte) error {
	for name, data := range changes {
		dest := filepath.Join(envDir(), filepath.FromSlash(repoFile(name)))
		f, err := os.CreateTemp(filepath.Dir(dest), ".pending-")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err = os.Rename(f.Name(), dest); err != nil {
			return err
		}
	}
	return nil
}

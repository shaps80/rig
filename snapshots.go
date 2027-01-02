package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

func envDir() string     { return filepath.Join(filepath.Dir(stateDir()), "rigenv") }
func backupsDir() string { return filepath.Join(stateDir(), "backups") }

var documentsDir string

const zshEntry = ".zshenv"

func sourceDir(name string) string {
	if name == zshEntry {
		return filepath.Join(destination("zsh"), zshEntry)
	}
	return filepath.Join(envDir(), "config", name)
}
func destination(name string) string {
	if name == zshEntry {
		return filepath.Join(home(), zshEntry)
	}
	if file, ok := strings.CutPrefix(name, "powershell/"); ok && runtime.GOOS == "windows" {
		return filepath.Join(documentsDir, "PowerShell", file)
	}
	root := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(root) {
		root = filepath.Join(home(), ".config")
		if runtime.GOOS == "windows" && name == "nvim" && filepath.IsAbs(os.Getenv("LOCALAPPDATA")) {
			root = os.Getenv("LOCALAPPDATA")
		}
	}
	return filepath.Join(root, name)
}

var configFileName = regexp.MustCompile(`^[a-z][a-z0-9_-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func fileTarget(name string) bool { return name == zshEntry || strings.Contains(name, "/") }

func configTools(m Manifest) (map[string]string, error) {
	tools := map[string]string{}
	for id, t := range m.Tools {
		if t.Config == "" || !m.supported(id, runtime.GOOS) {
			continue
		}
		if !identifier.MatchString(t.Config) || !filepath.IsLocal(t.Config) || t.Config == "rig" || tools[t.Config] != "" {
			return nil, fmt.Errorf("invalid configuration directory for %s", t.Name)
		}
		tools[t.Config] = id
	}
	for _, name := range m.Files {
		app, _, _ := strings.Cut(name, "/")
		if !configFileName.MatchString(name) || !filepath.IsLocal(filepath.FromSlash(name)) || app == "rig" || tools[app] != "" || tools[name] != "" || name == "gh/hosts.yml" {
			return nil, fmt.Errorf("invalid configuration file %q", name)
		}
		if app == "powershell" {
			if runtime.GOOS != "windows" || m.Tools["pwsh"].Command != "pwsh" || !m.supported("pwsh", runtime.GOOS) {
				continue
			}
			if !filepath.IsAbs(documentsDir) {
				return nil, fmt.Errorf("cannot locate the Windows Documents folder")
			}
			tools[name] = "pwsh"
		} else {
			tools[name] = app
		}
	}
	return tools, nil
}

type backupEntry struct {
	Destination string
	Name        string
	Missing     bool
	Digest      string
}
type snapshot struct {
	ID, Label string
	Entries   []backupEntry `json:",omitempty"`
}

const backupClock = "20060102T150405.000000000Z"

func snapshots() ([]snapshot, error) {
	files, err := os.ReadDir(backupsDir())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var list []snapshot
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		t, err := time.Parse(backupClock, f.Name())
		if err == nil && f.IsDir() {
			list = append(list, snapshot{ID: f.Name(), Label: t.Local().Format("02 Jan 2006  15:04")})
		}
	}
	return list, nil
}

// Copy without following nested links. Include names, permissions, empty folders
// and link destinations in the digest. Never publish a partial snapshot.
func copyConfig(src, dst string) (string, error) {
	h := sha256.New()
	var modes []struct {
		path string
		mode os.FileMode
	}
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := info.Mode()
		fmt.Fprintf(h, "%q %o ", rel, mode)
		switch {
		case mode.IsDir():
			if err := os.Mkdir(out, 0700); err != nil {
				return err
			}
			modes = append(modes, struct {
				path string
				mode os.FileMode
			}{out, mode.Perm()})
		case mode&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%q", link)
			return os.Symlink(link, out)
		case mode.IsRegular():
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%d:", info.Size())
			n, err := io.Copy(io.MultiWriter(f, h), in)
			if err == nil && n != info.Size() {
				err = fmt.Errorf("file changed during copy: %s", path)
			}
			if err == nil {
				err = f.Chmod(mode.Perm())
			}
			if err == nil {
				err = f.Sync()
			}
			return errors.Join(err, f.Close())
		default:
			return fmt.Errorf("unsupported file: %s", path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	for i := len(modes) - 1; i >= 0; i-- {
		if err := os.Chmod(modes[i].path, modes[i].mode); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func linked(name string) bool {
	path := destination(name)
	target, err := os.Readlink(path)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target) == sourceDir(name)
}

// Refuse layouts where a copy or replacement would include Rig's own state.
func checkLayout(names []string) error {
	for _, name := range names {
		dir := destination(name)
		if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
		if err != nil {
			return err
		}
		path := filepath.Join(parent, filepath.Base(dir))
		if fileTarget(name) {
			if info, err := os.Lstat(filepath.Dir(dir)); err != nil || !info.IsDir() {
				return fmt.Errorf("expected a local directory at %s", filepath.Dir(dir))
			}
			if info, err := os.Lstat(dir); err == nil && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
				return fmt.Errorf("expected a file at %s", dir)
			} else if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		for _, base := range []string{stateDir(), envDir()} {
			real, err := filepath.EvalSymlinks(base)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			for _, pair := range [][2]string{{real, path}, {path, real}} {
				rel, err := filepath.Rel(pair[0], pair[1])
				if err == nil && (rel == "." || filepath.IsLocal(rel)) {
					return fmt.Errorf("configuration overlaps Rig state: %s", path)
				}
			}
		}
	}
	return nil
}

func takeSnapshot(names []string) error {
	if err := checkLayout(names); err != nil {
		return err
	}
	if err := os.MkdirAll(backupsDir(), 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(backupsDir(), ".pending-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	s := snapshot{ID: time.Now().UTC().Format(backupClock)}
	for _, name := range names {
		src := destination(name)
		e := backupEntry{Name: name, Destination: src}
		if _, err := os.Lstat(src); os.IsNotExist(err) {
			e.Missing = true
		} else {
			if err != nil {
				return err
			}
			if linked(name) {
				src = sourceDir(name)
			}
			saved := filepath.Join(tmp, name)
			if err := os.MkdirAll(filepath.Dir(saved), 0700); err != nil {
				return err
			}
			e.Digest, err = copyConfig(src, saved)
			if err != nil {
				return err
			}
		}
		s.Entries = append(s.Entries, e)
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(tmp, "snapshot.json"), data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(backupsDir(), s.ID))
}

// Stage all replacements next to their destinations, then swap by rename.
// A failed swap rolls the earlier ones back before any old files are removed.
func replaceConfigs(names []string, stage func(name, path string) (bool, error)) (err error) {
	if err = checkLayout(names); err != nil {
		return err
	}
	type swap struct {
		dst, tmp        string
		old, put, ready bool
	}
	var changes []*swap
	defer func() {
		rollback := err != nil
		for i := len(changes) - 1; i >= 0; i-- {
			c := changes[i]
			if rollback {
				if c.put {
					if e := os.Rename(c.dst, filepath.Join(c.tmp, "new")); e != nil {
						err = errors.Join(err, e)
						continue
					}
				}
				if c.old {
					if e := os.Rename(filepath.Join(c.tmp, "old"), c.dst); e != nil {
						err = errors.Join(err, e)
						continue
					}
				}
			}
			if e := os.RemoveAll(c.tmp); e != nil {
				err = errors.Join(err, e)
			}
		}
	}()
	for _, name := range names {
		dst := destination(name)
		tmp, e := os.MkdirTemp(filepath.Dir(dst), ".rig-")
		if e != nil {
			return e
		}
		c := &swap{dst: dst, tmp: tmp}
		changes = append(changes, c)
		c.ready, e = stage(name, filepath.Join(tmp, "new"))
		if e != nil {
			return e
		}
	}
	for _, c := range changes {
		if e := os.Rename(c.dst, filepath.Join(c.tmp, "old")); e == nil {
			c.old = true
		} else if !os.IsNotExist(e) {
			return e
		}
		if c.ready {
			if e := os.Rename(filepath.Join(c.tmp, "new"), c.dst); e != nil {
				return e
			}
			c.put = true
		}
	}
	return nil
}

func restoreSnapshot(m Manifest, id string) error {
	if _, err := time.Parse(backupClock, id); err != nil || !filepath.IsLocal(id) {
		return fmt.Errorf("invalid backup")
	}
	tools, err := configTools(m)
	if err != nil {
		return err
	}
	base := filepath.Join(backupsDir(), id)
	if info, err := os.Lstat(base); err != nil || !info.IsDir() {
		return fmt.Errorf("backup unavailable")
	}
	data, err := os.ReadFile(filepath.Join(base, "snapshot.json"))
	if err != nil {
		return err
	}
	var s snapshot
	if json.Unmarshal(data, &s) != nil || s.ID != id || len(s.Entries) == 0 {
		return fmt.Errorf("invalid backup")
	}
	entries := map[string]backupEntry{}
	var names []string
	for _, e := range s.Entries {
		if (tools[e.Name] == "" && !(e.Name == zshEntry && tools["zsh"] == "zsh")) || destination(e.Name) != e.Destination || entries[e.Name].Name != "" || e.Missing != (e.Digest == "") {
			return fmt.Errorf("invalid backup entry %q", e.Name)
		}
		entries[e.Name] = e
		names = append(names, e.Name)
	}
	sort.Strings(names)
	return replaceConfigs(names, func(name, path string) (bool, error) {
		e := entries[name]
		if e.Missing {
			return false, nil
		}
		digest, err := copyConfig(filepath.Join(base, name), path)
		if err != nil {
			return false, err
		}
		if !strings.EqualFold(digest, e.Digest) {
			return false, fmt.Errorf("backup damaged: %s", name)
		}
		return true, nil
	})
}

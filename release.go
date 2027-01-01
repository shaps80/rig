package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

var version = "dev"
var releases = "https://github.com/shaps80/rig/releases"

type Release struct {
	Version string
	Digest  string
	Checked time.Time
}

func asset() string {
	file := "rig-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	return file
}
func fetch(url string, w io.Writer, limit int64, timeout time.Duration, progress progressFunc) error {
	client := http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("GitHub: %s", resp.Status)
	}
	if progress != nil && resp.ContentLength > 0 {
		w = &downloadProgress{Writer: w, total: resp.ContentLength, report: progress}
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return fmt.Errorf("release asset too large")
	}
	return err
}
func stable(v string) bool {
	return semver.IsValid(v) && semver.Canonical(v) == v && semver.Prerelease(v) == ""
}
func latest(timeout time.Duration) (Release, error) {
	var b bytes.Buffer
	// A cached GitHub redirect can point at the previous stable release.
	url := fmt.Sprintf("%s/latest/download/checksums.txt?check=%d", releases, time.Now().UnixNano())
	if err := fetch(url, &b, 65536, timeout, nil); err != nil {
		return Release{}, err
	}
	lines := strings.Split(b.String(), "\n")
	v := strings.TrimPrefix(lines[0], "# ")
	if !stable(v) {
		return Release{}, fmt.Errorf("invalid release version")
	}
	for _, l := range lines[1:] {
		fields := strings.Fields(l)
		if len(fields) == 2 && fields[1] == asset() && len(fields[0]) == 64 {
			return Release{v, fields[0], time.Now()}, nil
		}
	}
	return Release{}, fmt.Errorf("release missing %s", asset())
}
func refreshRelease(timeout time.Duration) (Release, error) {
	r, err := latest(timeout)
	if err == nil {
		_ = saveJSON("release.json", r)
	}
	return r, err
}

func currentRelease(live bool) (Release, bool) {
	var r Release
	_ = readJSON("release.json", &r)
	if live {
		if fresh, err := refreshRelease(8 * time.Second); err == nil {
			return fresh, true
		}
	} else if os.Getenv("RIG_NO_UPDATE_CHECK") == "" && time.Since(r.Checked) > 24*time.Hour {
		var last time.Time
		_ = readJSON("attempt.json", &last)
		if time.Since(last) > 24*time.Hour {
			if exe, err := os.Executable(); err == nil {
				cmd := exec.Command(exe, "__refresh")
				if cmd.Start() == nil {
					_ = cmd.Process.Release()
				}
			}
		}
	}
	return r, false
}
func (r Release) newer(v string) bool {
	return stable(v) && stable(r.Version) && semver.Compare(r.Version, v) > 0
}

// Verify the target still sees the same release before replacing its binary.
func upgrade(want string, progress progressFunc) error {
	r, err := latest(8 * time.Second)
	if err != nil {
		return err
	}
	if want != r.Version || !r.newer(version) {
		return fmt.Errorf("release changed or not newer, review again")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	return replaceBinary(exe, r, progress)
}
func replaceBinary(exe string, r Release, progress progressFunc) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".rig-*.exe")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	err = fetch(releases+"/download/"+r.Version+"/"+asset(), io.MultiWriter(f, hash), 128<<20, 2*time.Minute, progress)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != r.Digest {
		return fmt.Errorf("checksum mismatch")
	}
	if err = os.Chmod(f.Name(), 0755); err != nil {
		return err
	}
	out, err := exec.Command(f.Name(), "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "rig "+r.Version {
		return fmt.Errorf("new Rig executable failed validation")
	}
	if runtime.GOOS != "windows" {
		return os.Rename(f.Name(), exe)
	}
	// Windows allows renaming a running executable but forbids replacing it in place.
	backup := exe + ".previous"
	if err = os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = os.Rename(exe, backup); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), exe); err != nil {
		if restore := os.Rename(backup, exe); restore != nil {
			return fmt.Errorf("%w; restore %s manually: %v", err, backup, restore)
		}
		return err
	}
	return nil
}

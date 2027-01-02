package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"
)

// Only run known probes. Custom command names in a manifest are lookup-only.
var binaries = map[string]string{
	"pwsh": "pwsh", "omp": "oh-my-posh",
	"git": "git", "gh": "gh", "neovim": "nvim", "rg": "rg", "fd": "fd", "tig": "tig",
	"rex": "rex", "swiftly": "swiftly", "swift": "swift", "c3": "c3c", "zsh": "zsh",
}

func checkouts() map[string]string {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home(), ".local", "share")
	}
	base := filepath.Join(data, "nvim")
	if runtime.GOOS == "windows" {
		base = filepath.Join(os.Getenv("LOCALAPPDATA"), "nvim-data")
	}
	omz := os.Getenv("ZSH")
	if !filepath.IsAbs(omz) {
		omz = filepath.Join(home(), ".oh-my-zsh")
	}
	return map[string]string{"lazyvim": filepath.Join(base, "lazy", "LazyVim"), "lazy": filepath.Join(base, "lazy", "lazy.nvim"), "omz": omz}
}

func appleStub(path string) bool {
	if runtime.GOOS != "darwin" || (path != "/usr/bin/git" && path != "/usr/bin/swift") {
		return false
	}
	// Running a developer tool shim without a selected developer directory opens a system installer.
	_, err := exec.Command("/usr/bin/xcode-select", "-p").Output()
	return err != nil
}

// WinGet portable commands may be linked after the shell or Rex server
// inherited PATH. Check those links without changing the user's environment.
func executable(id, name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil || name != binaries[id] {
		return path, err
	}
	if runtime.GOOS == "linux" && id == "fd" {
		return exec.LookPath("fdfind")
	}
	if runtime.GOOS == "windows" {
		switch id {
		case "fd", "rg":
			if bin, err := exec.LookPath(portableExe(id)); err == nil {
				return bin, nil
			}
		case "c3":
			for _, path := range []string{c3Exe(), filepath.Join(home(), ".c3", "c3c.exe")} {
				if bin, err := exec.LookPath(path); err == nil {
					return bin, nil
				}
			}
		case "tig":
			if matchesLauncher(tigLauncher(), bundledTig()) {
				return tigLauncher(), nil
			}
		}
		return wingetExecutable(id, name)
	}
	return "", err
}

var portablePackages = map[string]string{"fd": "sharkdp.fd", "rg": "BurntSushi.ripgrep.MSVC"}

func wingetExecutable(id, name string) (string, error) {
	local, programs := os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles")
	dirs := []string{filepath.Join(local, "Microsoft", "WinGet", "Links"), filepath.Join(programs, "WinGet", "Links")}
	// Without symlink support WinGet adds the extracted directory to
	// future shells' PATH instead of creating a link.
	if pkg := portablePackages[id]; pkg != "" {
		for _, root := range []string{filepath.Join(local, "Microsoft"), programs} {
			if !filepath.IsAbs(root) {
				continue
			}
			base := filepath.Join(root, "WinGet", "Packages", pkg+"_Microsoft.Winget.Source_8wekyb3d8bbwe")
			dirs = append(dirs, base)
			entries, _ := os.ReadDir(base)
			for _, entry := range entries {
				if entry.IsDir() {
					dirs = append(dirs, filepath.Join(base, entry.Name()))
				}
			}
		}
	}
	switch id {
	case "pwsh":
		dirs = append(dirs, filepath.Join(programs, "PowerShell", "7"))
	case "omp":
		dirs = append(dirs, filepath.Join(local, "Microsoft", "WindowsApps"), filepath.Join(local, "Programs", "oh-my-posh", "bin"), filepath.Join(programs, "oh-my-posh", "bin"))
	case "gh":
		dirs = append(dirs, filepath.Join(programs, "GitHub CLI"))
	case "neovim":
		dirs = append(dirs, filepath.Join(programs, "Neovim", "bin"))
	case "git":
		dirs = append(dirs, filepath.Join(programs, "Git", "cmd"), filepath.Join(local, "Programs", "Git", "cmd"))
	}
	for _, dir := range dirs {
		if filepath.IsAbs(dir) {
			if file, e := exec.LookPath(filepath.Join(dir, name+".exe")); e == nil {
				return file, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func detect(m Manifest, paths map[string]string) map[string]bool {
	found := map[string]bool{}
	for id, t := range m.Tools {
		if !m.supported(id, runtime.GOOS) {
			continue
		}
		if t.Provider == "psgallery" {
			found[id] = poshGitVersion() != ""
		} else if t.Command != "" {
			path, err := executable(id, t.Command)
			found[id] = err == nil && !appleStub(path)
		} else if dir := paths[id]; dir != "" {
			if id == "omz" {
				dir = filepath.Join(dir, "oh-my-zsh.sh")
			}
			info, err := os.Stat(dir)
			found[id] = err == nil && info.IsDir() == (id != "omz")
		}
	}
	return found
}

func probe(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = home()
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Env = append(os.Environ(), "GH_NO_UPDATE_NOTIFIER=1", "GH_PROMPT_DISABLED=1", "NVIM_LOG_FILE="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1")
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return strings.TrimSpace(string(out)), err
}

var versionNumber = regexp.MustCompile(`\b[vV]?([0-9]+\.[0-9]+(?:\.[0-9]+)?(?:\.windows\.[0-9]+|-[0-9A-Za-z.-]+)?)\b`)
var revision = regexp.MustCompile("^[0-9a-f]{40}$")

func installedVersion(id, output string) string {
	if id == "swift" {
		_, output, _ = strings.Cut(output, "Swift version ")
	}
	line, _, _ := strings.Cut(output, "\n")
	match := versionNumber.FindStringSubmatch(line)
	if match == nil {
		return ""
	}
	return match[1]
}

func localVersion(id, dir string) string {
	if id == "posh-git" {
		return poshGitVersion()
	}
	if dir != "" {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			return ""
		}
		if path, err := exec.LookPath("git"); err != nil || appleStub(path) {
			return ""
		}
		if id != "omz" {
			tags, _ := probe("git", "-C", dir, "tag", "--points-at", "HEAD")
			for _, tag := range strings.Fields(tags) {
				if stable(tag) {
					return tag[1:]
				}
			}
		}
		sha, err := probe("git", "-C", dir, "rev-parse", "HEAD")
		if err == nil && revision.MatchString(sha) {
			return sha
		}
		return ""
	}
	name, err := executable(id, binaries[id])
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" && id == "tig" {
		if bundle := bundledTig(); matchesLauncher(name, bundle) {
			name = bundle
		}
	}
	arg := "--version"
	if id == "rex" {
		arg = "version"
	}
	out, err := probe(name, arg)
	if err != nil {
		return ""
	}
	return installedVersion(id, out)
}

type Diagnostics struct {
	GitName, GitEmail, GitHub string
}

func gitField(field string) string {
	value, err := probe("git", "config", "--global", "--includes", "--get", field)
	if err != nil {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
}

func githubAuth() string {
	// Never persist or forward gh's output, which can contain account details.
	out, err := probe("gh", "auth", "status", "--active", "--hostname", "github.com", "--no-refresh")
	if err == nil {
		return "authenticated"
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		msg := strings.ToLower(out + " " + string(exit.Stderr))
		if strings.Contains(msg, "not logged") || strings.Contains(msg, "invalid token") || strings.Contains(msg, "token in") && strings.Contains(msg, "invalid") {
			return "login"
		}
	}
	return "unknown"
}

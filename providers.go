package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const downloadTimeout = 10 * time.Minute

// Manifest values select a package, never an executable or shell fragment.
var packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+@-]*$`)
var managers = map[string]string{"brew": "brew", "apt": "apt-get", "winget": "winget"}
var managerNames = map[string]string{"brew": "Homebrew", "apt": "APT", "winget": "WinGet"}

func availableManagers() Selection {
	available := Selection{}
	for id, name := range managers {
		_, err := exec.LookPath(name)
		available[id] = err == nil
	}
	return available
}

type packageRef struct{ Manager, Name string }

func resolvePackage(platform, spec string, available Selection) (packageRef, string) {
	manager, name, ok := strings.Cut(spec, ":")
	if !ok || !packageName.MatchString(name) || managers[manager] == "" {
		return packageRef{}, "No package"
	}
	if manager == "winget" && platform != "windows" || manager == "apt" && platform != "linux" || manager == "brew" && platform == "windows" {
		return packageRef{}, "Unsupported package manager"
	}
	if !available[manager] {
		return packageRef{}, managerNames[manager] + " unavailable"
	}
	return packageRef{manager, name}, ""
}

func (p packageRef) downloadCommand(ctx context.Context, dir string) (*exec.Cmd, error) {
	if !filepath.IsAbs(dir) || !packageName.MatchString(p.Name) {
		return nil, fmt.Errorf("invalid package download")
	}
	var args, env []string
	switch p.Manager {
	case "brew":
		args = []string{"fetch", "--formula", p.Name}
		env = []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1", "HOMEBREW_NO_INSTALL_CLEANUP=1", "HOMEBREW_CACHE=" + dir, "HOMEBREW_LOGS=" + dir}
	case "apt":
		args = []string{"download", p.Name}
	case "winget":
		args = []string{"download", "--id", p.Name, "--exact", "--source", "winget", "--download-directory", dir, "--skip-dependencies", "--disable-interactivity"}
	default:
		return nil, fmt.Errorf("unknown package manager")
	}
	cmd := exec.CommandContext(ctx, managers[p.Manager], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

func (p packageRef) download(progress progressFunc) error {
	dir := filepath.Join(stateDir(), "dryrun", p.Manager)
	if p.Manager == "winget" {
		dir = filepath.Join(dir, p.Name)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	defer cancel()
	cmd, err := p.downloadCommand(ctx, dir)
	if err != nil {
		return err
	}
	output, err := runTransfer(cmd, p.Manager, progress)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		detail := strings.TrimSpace(ansi.Strip(string(output)))
		if i := strings.LastIndexAny(detail, "\r\n"); i >= 0 {
			detail = detail[i+1:]
		}
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("%s • %s", managerNames[p.Manager], ansi.Truncate(detail, 160, "…"))
	}
	return nil
}

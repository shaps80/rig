package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const installTimeout = 10 * time.Minute

// Manifest values select a package, never an executable or shell fragment.
var packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+@-]*$`)
var managers = map[string]string{"brew": "brew", "apt": "apt-get", "winget": "winget"}
var managerNames = map[string]string{"psgallery": "PowerShell Gallery", "zip": "GitHub release", "git": "Git for Windows", "c3zip": "C3 release", "omz": "Git", "swiftly": "Swiftly", "brew": "Homebrew", "apt": "APT", "winget": "WinGet"}

func availableManagers() Selection {
	available := Selection{}
	for id, name := range managers {
		_, err := exec.LookPath(name)
		available[id] = err == nil
	}
	return available
}

type packageRef struct{ Manager, Name string }

func (r Report) resolve(id string) (packageRef, string) {
	t := r.Manifest.Tools[id]
	if r.OS == "windows" {
		if t.Provider == "psgallery" {
			return poshGitPackage, ""
		}
		if p := windowsPackage(id, t); p.Manager != "" {
			// Keep existing WinGet installations with their original provider.
			if p.Manager == "zip" && r.Found[id] {
				if path, err := executable(id, t.Command); err == nil && knownPackage(packageRef{"winget", portablePackages[id]}, id, path) {
					return resolvePackage("windows", "winget:"+portablePackages[id], r.Managers)
				}
			}
			return p, ""
		}
	}
	if t.Provider == "omz" {
		if r.OS != "darwin" && r.OS != "linux" {
			return packageRef{}, "Unsupported package manager"
		}
		return omzPackage, ""
	}
	return resolvePackage(r.OS, t.Providers[r.OS], r.Managers)
}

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

func (p packageRef) packageCommand(ctx context.Context, target string) (*exec.Cmd, error) {
	if !packageName.MatchString(p.Name) || target != "" && !releaseToken.MatchString(target) {
		return nil, fmt.Errorf("invalid package name")
	}
	name := managers[p.Manager]
	var args, env []string
	switch p.Manager {
	case "brew":
		args = []string{"install", "--formula", p.Name}
		env = []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1", "HOMEBREW_NO_INSTALL_CLEANUP=1"}
		if target != "" {
			args[0] = "upgrade"
			env = append(env, "HOMEBREW_NO_INSTALLED_DEPENDENTS_CHECK=1")
		} else {
			env = append(env, "HOMEBREW_NO_INSTALL_UPGRADE=1")
		}
	case "apt":
		args = []string{"install", "--no-upgrade", "--no-remove", "-y", p.Name}
		if target != "" {
			args = []string{"install", "--only-upgrade", "--no-remove", "-y", p.Name + "=" + target}
		}
		if os.Geteuid() != 0 {
			args = append([]string{"-n", name}, args...)
			name = "sudo"
		}
		env = []string{"DEBIAN_FRONTEND=noninteractive"}
	case "swiftly":
		if target == "" {
			return nil, fmt.Errorf("missing Swift release")
		}
		name = "swiftly"
		switch p.Name {
		case "swiftly":
			args = []string{"self-update", "--assume-yes"}
		case "swift":
			args = []string{"install", target, "--use", "--assume-yes"}
		default:
			return nil, fmt.Errorf("unknown Swift tool")
		}
	case "winget":
		args = []string{"install", "--id", p.Name, "--exact", "--source", "winget", "--no-upgrade", "--silent", "--disable-interactivity"}
		if target != "" {
			args = []string{"upgrade", "--id", p.Name, "--exact", "--source", "winget", "--version", target, "--silent", "--disable-interactivity"}
		}
	default:
		return nil, fmt.Errorf("unknown package manager")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = home()
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

func (s packageStep) apply(progress progressFunc) error {
	ctx, cancel := context.WithTimeout(context.Background(), installTimeout)
	defer cancel()
	p := s.Package
	if runtime.GOOS == "windows" {
		if p == poshGitPackage {
			return installPoshGit(ctx, s.Target)
		}
		if p.Manager == "zip" {
			return installPortable(p.Name, s.Target, progress)
		}
		switch p {
		case gitTig:
			return installTig()
		case c3Zip:
			return installC3(s.Target, progress)
		}
	}
	var cmd *exec.Cmd
	var err error
	if p == omzPackage {
		cmd, err = omzCommand(ctx, s.Current, s.Target)
	} else {
		cmd, err = p.packageCommand(ctx, s.Target)
	}
	if err != nil {
		return err
	}
	output, err := runTransfer(cmd, p.Manager, progress)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if p.Manager == "apt" && (strings.Contains(string(output), "sudo:") || strings.Contains(err.Error(), "sudo")) {
			return fmt.Errorf("APT requires administrator access")
		}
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

// Recheck the saved selection and the target's manifest before each install.
// A client can request a planned package, never a free-form command.
func (r Report) installStep(request packageStep, progress progressFunc) (Report, error) {
	t, exists := r.Manifest.Tools[request.ID]
	if !exists || (t.Command == "" && t.Provider == "") || !r.Manifest.supported(request.ID, runtime.GOOS) {
		return Report{}, fmt.Errorf("tool unavailable")
	}
	if request.System {
		info := r.owner(request.ID)
		if !info.system() || r.approved[request.ID] != info.Approval || !r.Selected[request.ID] {
			return Report{}, fmt.Errorf("provider changed, review again")
		}
		r.Providers = map[string]ownership{request.ID: info}
	} else if r.Found[request.ID] {
		return Report{Reused: true}, nil
	}
	for _, step := range installationPlan(r) {
		if step != request || step.Blocked != "" {
			continue
		}
		for dep := range r.Manifest.required(Selection{step.ID: true}) {
			if !r.Found[dep] {
				return Report{}, fmt.Errorf("missing %s", r.Manifest.Tools[dep].Name)
			}
		}
		if err := step.apply(progress); err != nil {
			return Report{}, err
		}
		if !detect(r.Manifest, checkouts())[step.ID] {
			return Report{}, fmt.Errorf("could not find %s after installation", step.ID)
		}
		if step.System {
			path, err := executable(step.ID, t.Command)
			if err != nil || !knownPackage(step.Package, step.ID, path) {
				return Report{}, fmt.Errorf("Homebrew installed but PATH still resolves to %s", path)
			}
			if err := verifyShell(step.ID); err != nil {
				return Report{}, err
			}
		}
		installed := "Installed"
		approval := ""
		if step.Package == omzPackage {
			dir := checkouts()["omz"]
			info := omzOwner(dir, true)
			sha := localVersion("omz", dir)
			if info.Problem != "" || !revision.MatchString(sha) {
				return Report{}, fmt.Errorf("could not verify Oh My Zsh at %s", dir)
			}
			installed, approval = shortVersion(sha), info.Approval
		} else if binaries[step.ID] == t.Command {
			v := localVersion(step.ID, "")
			if v == "" {
				return Report{}, fmt.Errorf("could not verify %s version", t.Command)
			}
			installed = v
		}
		managed, err := r.Manifest.management()
		if err != nil {
			return Report{}, err
		}
		managed.Choices[step.ID] = true
		delete(managed.Approved, step.ID)
		if approval != "" {
			if managed.Approved == nil {
				managed.Approved = map[string]string{}
			}
			managed.Approved[step.ID] = approval
		}
		if err := r.Manifest.saveManagement(managed); err != nil {
			return Report{}, fmt.Errorf("installed, but could not save management settings: %w", err)
		}
		return Report{Installed: installed}, nil
	}
	return Report{}, fmt.Errorf("package or selection changed")
}

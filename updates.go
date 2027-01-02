package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/mod/semver"
)

// Only display provider offers for the version actually in use. For example,
// an Apple Git executable must not trigger an upgrade of a different Git.
func packageVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if _, rest, ok := strings.Cut(v, ":"); ok {
		v = rest
	}
	v, _, _ = strings.Cut(v, "_")
	if i := strings.LastIndexByte(v, '-'); i >= 0 && i+1 < len(v) && v[i+1] >= '0' && v[i+1] <= '9' {
		v = v[:i]
	}
	return installedVersion("", v)
}

func matchesVersion(id, local, pkg string) bool {
	v := packageVersion(pkg)
	if id == "git" && strings.Contains(local, ".windows.") {
		base, rev, _ := strings.Cut(local, ".windows.")
		return v == local || v == base && (rev == "1" && pkg == base || pkg == base+"."+rev)
	}
	return v != "" && (local == v || semver.IsValid("v"+local) && semver.IsValid("v"+v) && semver.Compare("v"+local, "v"+v) == 0)
}

var releaseToken = regexp.MustCompile(`^[0-9][a-zA-Z0-9.+:~_-]*$`)

func (p packageRef) candidate(id, current string) (string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch p.Manager {
	case "brew":
		cmd = exec.CommandContext(ctx, "brew", "info", "--json=v2", "--formula", p.Name)
	case "apt":
		cmd = exec.CommandContext(ctx, "apt-cache", "policy", p.Name)
	case "winget":
		// PowerShell MSI registrations can be missing from WinGet's ID index.
		// The offer parser still requires the exact ID and installed version.
		if p.Name == "Microsoft.PowerShell" {
			cmd = exec.CommandContext(ctx, "winget", "list", "--name", "PowerShell", "--source", "winget", "--disable-interactivity")
		} else {
			cmd = exec.CommandContext(ctx, "winget", "list", "--id", p.Name, "--exact", "--source", "winget", "--disable-interactivity")
		}
	default:
		return "", "No package"
	}
	cmd.Dir = home()
	cmd.Env = append(os.Environ(), "LC_ALL=C", "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1")
	cmd.WaitDelay = time.Second
	raw, err := cmd.Output()
	if err != nil {
		return "", "Package check unavailable"
	}
	return p.offer(id, current, string(raw))
}

func (p packageRef) offer(id, current, out string) (string, string) {
	var target string
	switch p.Manager {
	case "brew":
		var info struct {
			Formulae []struct {
				Name             string
				Pinned, Outdated bool
				Versions         struct{ Stable string }
				Installed        []struct{ Version string }
			}
		}
		if json.Unmarshal([]byte(out), &info) != nil || len(info.Formulae) != 1 {
			return "", "Package check unavailable"
		}
		f := info.Formulae[0]
		if f.Name != p.Name || len(f.Installed) == 0 {
			return "", "Not installed by Homebrew"
		}
		if f.Pinned {
			return "", "Pinned"
		}
		matched := false
		for _, k := range f.Installed {
			if matchesVersion(id, current, k.Version) {
				matched = true
			}
		}
		if !matched {
			return "", "Installed version differs"
		}
		if !f.Outdated {
			return "", ""
		}
		target = f.Versions.Stable
	case "apt":
		var installed string
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			switch fields[0] {
			case "Installed:":
				installed = fields[1]
			case "Candidate:":
				target = fields[1]
			}
		}
		if !matchesVersion(id, current, installed) {
			return "", "Installed version differs"
		}
		if installed == target || target == "(none)" {
			return "", ""
		}
	case "winget":
		for _, line := range strings.Split(ansi.Strip(out), "\n") {
			fields := strings.Fields(line)
			for i := 0; i+1 < len(fields); i++ {
				if strings.EqualFold(fields[i], p.Name) {
					if !matchesVersion(id, current, fields[i+1]) {
						continue
					}
					if i+2 == len(fields) || strings.EqualFold(fields[i+2], "winget") {
						return "", ""
					}
					target = fields[i+2]
					break
				}
			}
		}
		if target == "" {
			return "", "Installed version differs"
		}
	}
	if !releaseToken.MatchString(target) {
		return "", "Package check unavailable"
	}
	next := packageVersion(target)
	if id == "git" && p.Manager == "winget" {
		parts := strings.Split(target, ".")
		if len(parts) == 3 {
			next = target + ".windows.1"
		} else if len(parts) == 4 {
			next = strings.Join(parts[:3], ".") + ".windows." + parts[3]
		}
	}
	if !(ToolVersion{Installed: current, Latest: next}).newer() {
		return "", ""
	}
	return target, ""
}

func (t Tool) canUpdate(id string) bool {
	return t.Provider != "" || (binaries[id] != "" && t.Command == binaries[id])
}

func (r Report) updateStep(id, current string) packageStep {
	step := packageStep{ID: id, Current: current}
	info := r.owner(id)
	if info.Problem != "" {
		step.Failure = info.message()
		return step
	}
	if info.system() || (info.Approval != "" && r.approved[id] != info.Approval) {
		step.Blocked = "Review provider"
		return step
	}
	tool := r.Manifest.Tools[id]
	if !r.Managed[id] || !r.Found[id] || !r.Manifest.supported(id, r.OS) || current == "" || !tool.canUpdate(id) {
		step.Blocked = "No verified package"
		return step
	}
	for dep := range r.Manifest.required(Selection{id: true}) {
		if !r.Found[dep] {
			step.Blocked = "Needs " + r.Manifest.Tools[dep].Name
			return step
		}
	}
	provider, problem := r.resolve(id)
	if provider == gitTig {
		return step
	}
	viaSwiftly := strings.HasPrefix(info.Approval, "swiftly:")
	if provider == poshGitPackage || provider == omzPackage || viaSwiftly || provider == c3Zip || provider.Manager == "zip" {
		step.Package = provider
		if viaSwiftly {
			step.Package = packageRef{"swiftly", id}
		}
		v, ok := r.Versions[id]
		if !ok {
			v = ToolVersion{Installed: current, Latest: remoteVersion(id, current)}
		}
		if v.Latest == "" || v.Cached {
			step.Blocked = "Update check unavailable"
		} else if v.newer() {
			step.Target = v.Latest
		}
		return step
	}
	step.Package, step.Blocked = provider, problem
	if step.Blocked == "" {
		step.Target, step.Blocked = step.Package.candidate(id, current)
		if step.Blocked == "Installed version differs" || step.Blocked == "Not installed by Homebrew" {
			path, _ := executable(id, tool.Command)
			step.Failure = step.Blocked + " • " + displayPath(path)
			step.Blocked = ""
		}
	}
	return step
}

func (r Report) updatePlan() []packageStep {
	var plan []packageStep
	seen := Selection{}
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, dep := range r.Manifest.Tools[id].Dependencies {
			visit(dep)
		}
		if !r.Managed[id] || !r.Found[id] {
			return
		}
		v := r.Versions[id]
		if r.Manifest.Tools[id].Provider == "" && r.Manifest.Tools[id].Providers[r.OS] == "" && id != "swift" && id != "swiftly" {
			if v.newer() {
				plan = append(plan, packageStep{ID: id, Blocked: r.owner(id).message()})
			}
			return
		}
		step := r.updateStep(id, v.Installed)
		if step.Failure != "" {
			plan = append(plan, step)
			return
		}
		if step.Target == "" && step.Blocked == "" && v.newer() && !v.Bundled {
			step.Blocked = "No newer package available"
		}
		if step.Target != "" || step.Blocked != "" {
			plan = append(plan, step)
		}
	}
	for _, id := range r.Manifest.ids() {
		visit(id)
	}
	return plan
}

func (r Report) applyUpdate(s packageStep, progress progressFunc) (Report, error) {
	tool := r.Manifest.Tools[s.ID]
	omz := tool.Provider == "omz"
	if !r.Managed[s.ID] || !r.Found[s.ID] || s.Target == "" || s.System || s.Blocked != "" || !tool.canUpdate(s.ID) {
		return Report{}, fmt.Errorf("tool unavailable or unmanaged")
	}
	dir := ""
	if omz {
		dir = checkouts()["omz"]
	}
	current := localVersion(s.ID, dir)
	currentMatches := current == s.Target
	if !omz {
		currentMatches = matchesVersion(s.ID, current, s.Target)
	}
	if currentMatches && r.owner(s.ID).Problem == "" {
		return Report{Reused: true}, nil
	}
	if current != s.Current || r.updateStep(s.ID, current) != s {
		return Report{}, fmt.Errorf("update changed, review again")
	}
	if err := s.apply(progress); err != nil {
		return Report{}, err
	}
	after := localVersion(s.ID, dir)
	if omz {
		if after != s.Target {
			return Report{}, fmt.Errorf("could not verify Oh My Zsh revision")
		}
		return Report{Installed: shortVersion(after)}, nil
	}
	if !matchesVersion(s.ID, after, s.Target) {
		return Report{}, fmt.Errorf("could not verify %s after update", s.Target)
	}
	if info := r.owner(s.ID); info.Problem != "" {
		return Report{}, fmt.Errorf("%s", info.message())
	}
	if err := verifyShell(s.ID); err != nil {
		return Report{}, err
	}
	return Report{Installed: after}, nil
}

func runUpdates(host Machine, r Report) error {
	if r.Managers == nil || (!host.local() && !r.ProviderChecks) {
		line("!", "Tool updates unavailable")
		fmt.Println("\n  Run '" + paint("32", "rig update self") + "' on this machine.")
		return errReported
	}
	var steps []packageStep
	var blocked, unmanaged []string
	needsReview := false
	for _, s := range r.Updates {
		if s.System {
			s.Blocked = "Review provider"
		}
		if s.Blocked != "" {
			if s.Blocked == "Review provider" {
				needsReview = true
			}
			blocked = append(blocked, r.Manifest.Tools[s.ID].Name+" • "+s.Blocked)
		} else if (s.Target != "" || s.Failure != "") && r.Managed[s.ID] {
			steps = append(steps, s)
		}
	}
	required := r.Manifest.reasons(r.active())
	var missing []string
	for _, id := range r.Manifest.ids() {
		_, state := toolState(r, id, required)
		if state == "Missing" || state == "New" {
			missing = append(missing, state+" • "+r.Manifest.Tools[id].Name)
		}
		if !r.Managed[id] && r.Found[id] && r.Versions[id].newer() {
			unmanaged = append(unmanaged, id)
		}
	}
	if len(missing) > 0 {
		fmt.Println()
		for _, msg := range missing {
			line("○", msg)
		}
	}
	if len(unmanaged) > 0 {
		showVersions("Unmanaged updates", r, unmanaged)
		fmt.Println("\n  " + wrapped("Update these tools with their package manager or installer.", contentWidth(), 2))
	}
	if len(blocked) > 0 {
		fmt.Println("\n  " + paint("1", "Managed tools skipped"))
		for _, msg := range blocked {
			line("○", wrapped(msg, contentWidth()-2, 4))
		}
	}
	if needsReview || len(missing) > 0 {
		fmt.Println("\n  Run '" + paint("32", "rig install") + "' to review tools.")
	}
	if len(steps) == 0 {
		if len(blocked) == 0 && len(unmanaged) == 0 && len(missing) == 0 {
			line("✓", "No managed updates available")
		}
		return nil
	}
	return runSteps(host, r, steps, true)
}

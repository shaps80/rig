package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

type options struct {
	command, target string
	dryRun          bool
}

func parseArgs(args []string) (options, error) {
	var o options
	if len(args) == 0 {
		return o, nil
	}
	o.command = args[0]
	switch o.command {
	case "install", "status", "sync", "doctor":
	case "tools":
		if len(args) > 1 && args[1] == "manage" {
			o.command = "tools manage"
			args = args[1:]
		}
	case "update":
		if len(args) > 1 && args[1] == "self" {
			o.command = "update self"
			args = args[1:]
		}
	default:
		return o, fmt.Errorf("unknown command %q • see rig help", o.command)
	}
	for _, a := range args[1:] {
		if a == "--dryrun" && o.command == "install" {
			o.dryRun = true
			continue
		}
		if o.target != "" || strings.HasPrefix(a, "-") {
			return o, fmt.Errorf("unexpected argument %q", a)
		}
		o.target = a
	}
	if o.command == "install" && strings.EqualFold(o.target, "all") {
		return o, fmt.Errorf("install targets one machine at a time")
	}
	return o, nil
}
func age(t time.Time) string {
	if t.IsZero() {
		return "No cached release information"
	}
	d := time.Since(t)
	if d < time.Minute {
		return "Last checked less than a minute ago"
	}
	count, unit := int(d.Minutes()), "minute"
	if d >= time.Hour {
		count, unit = int(d.Hours()), "hour"
	}
	if count != 1 {
		unit += "s"
	}
	return fmt.Sprintf("Last checked %d %s ago", count, unit)
}
func line(mark, text string) { fmt.Println("  " + icon(mark) + " " + text) }
func machineHeader(w io.Writer, host Machine, r Report) {
	platform := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[r.OS]
	arch := map[string]string{"amd64": "x86_64", "arm64": "ARM64"}[r.Arch]
	if r.OS == "darwin" && r.Arch == "arm64" {
		arch = "Apple Silicon"
	}
	if platform == "" {
		platform = r.OS
	}
	if arch == "" {
		arch = r.Arch
	}
	fmt.Fprintf(w, "\n  %s • %s • %s\n", paint("1", host.name()), platform, arch)
	if r.Live {
		fmt.Fprintln(w, "  "+paint("2", "Last checked just now"))
	} else {
		fmt.Fprintln(w, "  "+paint("32", age(r.Release.Checked)))
	}
}
func comparison(r Report) string {
	from, to := versionPair(r.Version, r.Release.Version, r.Release.newer(r.Version))
	return icon("↑") + " Rig  " + from + " " + to
}
func showRig(r Report) {
	current := paint("2", r.Version)
	switch {
	case !stable(r.Version):
		line("○", "Rig • development build")
	case r.Release.newer(r.Version):
		fmt.Println("  " + comparison(r))
	case !stable(r.Release.Version):
		line("!", "Rig  "+current+" • latest version unknown")
	case !r.Live:
		line("○", "Rig "+current+" "+paint("2", "<stable>"))
	default:
		line("✓", "Rig "+current+" "+paint("2", "<stable>"))
	}
}
func toolState(r Report, id string, required map[string][]string) (string, string) {
	if !r.Manifest.supported(id, r.OS) {
		return "◇", "Unsupported"
	}
	if r.Found[id] {
		if r.Managed[id] {
			return "✓", "Managed"
		}
		return "✓", "Installed"
	}
	if len(required[id]) > 0 || r.Managed[id] {
		return "!", "Missing"
	}
	if _, ok := r.Selected[id]; !ok {
		return "○", "New"
	}
	if !r.Selected[id] {
		return "○", "Disabled"
	}
	return "?", "Optional"
}
func toolCount(n int, label string) string {
	noun := "tools"
	if n == 1 {
		noun = "tool"
	}
	return fmt.Sprintf("%d %s %s", n, noun, label)
}

func showReport(r Report, environment func(Report) bool) {
	showRig(r)
	fmt.Println("\n  " + paint("1", "Environment"))
	if environment(r) || r.Release.newer(r.Version) {
		fmt.Println("\n  Run '" + paint("32", "rig update") + "' to review changes.")
	}
}

func showDiagnostics(r Report) bool {
	line("✓", "Manifest and dependency graph valid")
	missing := requirements(r)
	showAccounts(r)
	return missing > 0
}

func showEnvironment(r Report) bool {
	required := r.Manifest.reasons(r.active())
	counts := make(map[string]int)
	var added []string
	for _, id := range r.Manifest.ids() {
		_, status := toolState(r, id, required)
		counts[status]++
		if status == "New" {
			added = append(added, r.Manifest.Tools[id].Name)
		}
	}
	if n := counts["Managed"]; n > 0 {
		line("✓", toolCount(n, "managed"))
	}
	if n := counts["Installed"]; n > 0 {
		line("✓", toolCount(n, "installed"))
	}
	if n := counts["Disabled"] + counts["Optional"]; n > 0 {
		line("○", toolCount(n, "disabled"))
	}
	if n := counts["Unsupported"]; n > 0 {
		line("◇", toolCount(n, "unsupported"))
	}
	missing := missingRequirements(r, required)
	for _, name := range added {
		line("○", "New • "+name)
	}
	return showToolUpdates(r) || missing+len(added) > 0
}

func missingRequirements(r Report, required map[string][]string) int {
	count := 0
	for _, id := range r.Manifest.ids() {
		if len(required[id]) > 0 && !r.Found[id] {
			line("!", "Missing "+r.Manifest.Tools[id].Name+" • required by "+listNames(required[id]))
			count++
		} else if r.Managed[id] && !r.Found[id] {
			line("!", "Missing "+r.Manifest.Tools[id].Name+" • managed")
			count++
		}
	}
	return count
}

func requirements(r Report) int {
	required := r.Manifest.reasons(r.active())
	count := missingRequirements(r, required)
	if count == 0 {
		if len(required) == 0 {
			line("○", "No dependencies required")
		} else {
			line("✓", "All dependencies satisfied")
		}
	}
	return count
}
func review(host Machine, r Report, dryRun bool) error {
	if interactive {
		selection, ok, err := pickTools(r, installChoices)
		if !ok {
			return err
		}
		r.Selected = selection
	} else if !dryRun {
		fmt.Println()
		showTools(r)
		return nil
	}
	for id := range r.Manifest.Tools {
		if _, ok := r.Selected[id]; !ok {
			r.Selected[id] = false
		}
	}
	if _, err := host.query(Request{Command: "install", Save: r.Selected}); err != nil {
		return err
	}
	line("✓", "Saved")
	if dryRun {
		return runDownloads(host, r)
	}
	line("○", "Installed tools unchanged")
	return nil
}
func process(o options, host Machine) error {
	var r Report
	label := "Checking tools"
	if !host.local() {
		label = "Checking " + host.name()
	}
	if o.command == "update self" {
		label = "Checking Rig"
	}
	err := withProgress(label, func(progressFunc) error {
		if err := host.connect(o.command == "install" && !o.dryRun); err != nil {
			return err
		}
		var err error
		r, err = host.query(Request{Command: o.command, DryRun: o.dryRun})
		return err
	})
	if err != nil {
		return err
	}
	machineHeader(os.Stdout, host, r)
	if o.command != "tools manage" {
		fmt.Println()
	}
	newer := r.Release.newer(r.Version)
	switch o.command {
	case "status":
		showReport(r, showEnvironment)
		return nil
	case "doctor":
		showReport(r, showDiagnostics)
		return nil
	case "tools":
		showTools(r)
	case "tools manage":
		if r.Managed == nil {
			return fmt.Errorf("run 'rig update self' on this machine to enable tool management")
		}
		if !interactive {
			return fmt.Errorf("tool management requires an interactive terminal")
		}
		ownership, ok, err := pickTools(r, manageChoices)
		if !ok {
			return err
		}
		if _, err = host.query(Request{Command: o.command, Ownership: ownership}); err != nil {
			return err
		}
		line("✓", "Saved")
	case "install":
		if o.dryRun && r.Managers == nil {
			line("!", "Dry run unavailable")
			fmt.Println("\n  Run '" + paint("32", "rig update self") + "' on this machine.")
			return errReported
		}
		line("✓", "Rig "+r.Version)
		if o.dryRun {
			fmt.Println("\n  " + paint("1", "Dry run"))
		}
		if err := review(host, r, o.dryRun); err != nil {
			return err
		}
	case "sync":
		if requirements(r) > 0 {
			line("!", "Sync blocked • run '"+paint("32", "rig update")+"' to review dependencies")
		} else {
			line("○", "Sync preview • no configurations changed")
		}
	case "update", "update self":
		if newer && r.Live {
			err := withProgress("Updating Rig", func(progress progressFunc) error {
				if host.local() {
					return upgrade(r.Release.Version, progress)
				}
				_, err := host.query(Request{Upgrade: r.Release.Version})
				return err
			})
			if err != nil {
				return err
			}
			line("✓", "Updated Rig to "+r.Release.Version)
			if o.command == "update" {
				return resume(host)
			}
			return nil
		}
		showRig(r)
		if !r.Live {
			line("!", "Unable to verify current release • no update applied")
		}
		if o.command == "update" {
			if err := review(host, r, false); err != nil {
				return err
			}
			if showToolUpdates(r) {
				fmt.Println("\n  " + wrapped("Update these tools with their package manager or installer.", contentWidth(), 2))
			}
		}
	}
	if o.command != "status" && o.command != "doctor" && !strings.HasPrefix(o.command, "update") && newer && !o.dryRun && interactive && os.Getenv("RIG_NO_UPDATE_CHECK") == "" {
		showUpdate(r.Release)
	}
	return nil
}
func showUpdate(r Release) {
	line("↑", "Rig "+r.Version+" available • run 'rig update self'")
}

var errReported = errors.New("machine error already displayed")

func machineError(w io.Writer, host Machine, err error) {
	if missing, ok := err.(missingRig); ok {
		r := Report{OS: missing.os, Arch: missing.arch, Live: true}
		machineHeader(w, host, r)
		fmt.Fprintln(w, "\n  "+icon("✗")+" "+missing.Error())
		fmt.Fprintln(w, "\n  Run '"+paint("32", "rig install")+"' for that machine.")
		return
	}
	fmt.Fprintf(w, "\n  %s\n  %s %v\n", paint("1", host.name()), icon("✗"), err)
}

func run(args []string) error {
	if len(args) == 0 {
		if err := printHelp(nil); err != nil {
			return err
		}
		if interactive && os.Getenv("RIG_NO_UPDATE_CHECK") == "" && stable(version) {
			if r, err := refreshRelease(3 * time.Second); err == nil && r.newer(version) {
				fmt.Println()
				showUpdate(r)
			}
		}
		return nil
	}
	if isHelp(args[0]) {
		return printHelp(args[1:])
	}
	if len(args) > 1 && strings.HasPrefix(args[len(args)-1], "-") && isHelp(args[len(args)-1]) {
		return printHelp(args[:len(args)-1])
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("rig", version)
		return nil
	case "__refresh":
		_ = saveJSON("attempt.json", time.Now())
		currentRelease(true)
		return nil
	case "__worker":
		if len(args) != 2 {
			return fmt.Errorf("invalid request")
		}
		var q Request
		if e := decode(args[1], &q); e != nil {
			return e
		}
		if q.Stream && q.Download != nil {
			last := -1
			q.progress = func(v float64) {
				if pct := int(v * 100); pct != last {
					fmt.Printf("RIGP:%d\n", pct)
					last = pct
				}
			}
		}
		report, e := inspect(q)
		if e != nil {
			report.Problem = e.Error()
		}
		fmt.Println("RIG1:" + encode(report))
		return nil
	}
	o, err := parseArgs(args)
	if err != nil {
		return err
	}
	list, err := targets(o.command, o.target)
	if err != nil {
		return err
	}
	var result error
	for i, host := range list {
		if i > 0 {
			fmt.Println("\n  " + divider(contentWidth()))
		}
		if e := process(o, host); e != nil {
			if e != errReported {
				machineError(os.Stderr, host, e)
			}
			result = errReported
		}
	}
	return result
}
func main() {
	args := os.Args[1:]
	err := run(args)
	if err != nil && err != errReported {
		fmt.Fprintln(os.Stderr, "rig:", err)
	}
	internal := len(args) > 0 && (args[0] == "__worker" || args[0] == "__refresh")
	if interactive && !internal && os.Getenv("RIG_RESUMED") == "" {
		fmt.Println()
	}
	if err != nil {
		os.Exit(1)
	}
}

// Continue with the just-installed CLI so it can read newer manifest schemas.
func resume(host Machine) error {
	target := host.Label
	if host.local() {
		target = "local"
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "update", target)
	// The parent owns the space before the shell prompt.
	cmd.Env = append(os.Environ(), "RIG_RESUMED=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

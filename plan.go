package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type packageStep struct {
	ID              string
	Package         packageRef
	Blocked         string
	Current, Target string
	System          bool   `json:",omitempty"`
	Failure         string `json:",omitempty"`
}

// Walk through installed parents as well: they may have missing dependencies.
// Install missing tools and approved replacements for system commands. Shared dependencies appear exactly once.
func installationPlan(r Report) []packageStep {
	var steps []packageStep
	seen := Selection{}
	available := Selection{}
	var visit func(string) bool
	visit = func(id string) bool {
		if seen[id] {
			return available[id]
		}
		seen[id] = true
		t, ok := r.Manifest.Tools[id]
		if !ok || !r.Manifest.supported(id, r.OS) {
			return false
		}
		step := packageStep{ID: id}
		for _, dep := range t.Dependencies {
			if !visit(dep) && step.Blocked == "" {
				step.Blocked = "Needs " + r.Manifest.Tools[dep].Name
			}
		}
		step.System = r.Providers[id].system()
		if !r.Found[id] || step.System {
			if step.Blocked == "" {
				step.Package, step.Blocked = r.resolve(id)
			}
			steps = append(steps, step)
		}
		available[id] = step.Blocked == ""
		return available[id]
	}
	for _, id := range r.Manifest.ids() {
		if r.Selected[id] {
			visit(id)
		}
	}
	return steps
}

type planResult struct {
	step packageStep
	err  error
}

// Actions are independent of presentation and transport. A failed step blocks
// its dependents, but never prevents an unrelated selection from running.
func executePlan(m Manifest, steps []packageStep, run func(packageStep) error, complete func(planResult)) {
	failed := Selection{}
	for _, step := range steps {
		required := m.required(Selection{step.ID: true})
		for _, dep := range m.ids() {
			if required[dep] != "" && failed[dep] {
				step.Blocked = "Needs " + m.Tools[dep].Name
				break
			}
		}
		result := planResult{step: step}
		if step.Blocked == "" {
			result.err = run(step)
		}
		failed[step.ID] = step.Blocked != "" || result.err != nil
		complete(result)
	}
}

func runInstalls(host Machine, r Report) error {
	steps := installationPlan(r)
	if len(steps) == 0 {
		line("✓", "Applied")
		return nil
	}
	return runSteps(host, r, steps, false)
}
func runSteps(host Machine, r Report, steps []packageStep, updating bool) error {
	heading, verb := "Installing", "installed"
	if updating {
		heading, verb = "Updating", "updated"
	}
	width := contentWidth()
	nameWidth := 0
	for _, s := range steps {
		nameWidth = max(nameWidth, ansi.StringWidth(r.Manifest.Tools[s.ID].Name))
	}
	nameWidth = min(nameWidth, 20, max(1, width/2))
	header := newProgressHeader(heading, len(steps))
	fmt.Println("\n  " + header.text(0) + "\n")
	done, failed, skipped := 0, 0, 0
	var reply Report
	run := func(s packageStep) error {
		label := r.Manifest.Tools[s.ID].Name
		header.update(done + failed + skipped + 1)
		if animated() && done+failed+skipped > 0 {
			fmt.Println()
		}
		err := withProgress(label, func(progress progressFunc) error {
			if s.Failure != "" {
				return fmt.Errorf("%s", s.Failure)
			}
			var err error
			q := Request{Command: "install", Install: &s, progress: progress}
			if updating {
				q = Request{Command: "update", Update: &s, progress: progress}
			}
			reply, err = host.query(q)
			if err == nil && reply.Installed == "" && !reply.Reused {
				return fmt.Errorf("could not confirm result")
			}
			return err
		})
		if animated() && done+failed+skipped > 0 {
			fmt.Print("\x1b[1A\r")
		}
		return err
	}
	complete := func(result planResult) {
		step := result.step
		name := ansi.Truncate(r.Manifest.Tools[step.ID].Name, nameWidth, "…")
		name += strings.Repeat(" ", nameWidth-ansi.StringWidth(name)+2)
		mark, detail := "✓", reply.Installed
		switch {
		case step.Blocked != "":
			skipped++
			mark, detail = "○", step.Blocked
		case result.err != nil:
			failed++
			mark, detail = "✗", result.err.Error()
		case reply.Reused:
			skipped++
			detail = "Already installed"
			if updating {
				detail = "Already current"
			}
		default:
			done++
		}
		detail = wrapped(detail, width-nameWidth-4, nameWidth+6)
		line(mark, name+paint("2", detail))
		header.offset += 1 + strings.Count(detail, "\n")
		if step.Blocked != "" {
			header.update(done + failed + skipped)
		}
	}
	executePlan(r.Manifest, steps, run, complete)
	summary := toolCount(done, verb)
	mark := "✓"
	if skipped > 0 {
		summary += fmt.Sprintf(" • %d skipped", skipped)
		mark = "○"
	}
	if failed > 0 {
		summary += fmt.Sprintf(" • %d failed", failed)
		mark = "!"
	}
	fmt.Println()
	line(mark, wrapped(summary, width-2, 4))
	if failed > 0 {
		return errReported
	}
	return nil
}

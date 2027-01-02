package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type configRequest struct{ Repository, Approval, Machine, Backup string }
type configResult struct {
	replaced                 map[string][]byte
	Checkout, Message, Token string
	First, Ahead             bool
	Files                    []string
	Backups                  []snapshot
}

func (r Report) configuration(command string, q *configRequest) (configResult, error) {
	if q == nil {
		if command == "restore" {
			list, err := snapshots()
			return configResult{Backups: list}, err
		}
		var e environment
		err := readJSON("environment.json", &e)
		if err != nil && !os.IsNotExist(err) {
			return configResult{}, err
		}
		return configResult{First: os.IsNotExist(err), Checkout: envDir()}, nil
	}
	if err := os.MkdirAll(stateDir(), 0700); err != nil {
		return configResult{}, err
	}
	lock := filepath.Join(stateDir(), "config.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return configResult{}, fmt.Errorf("configuration locked: %w", err)
	}
	defer os.Remove(lock)
	if command == "restore" {
		var e environment
		if err := readJSON("environment.json", &e); err != nil && !os.IsNotExist(err) {
			return configResult{}, err
		}
		if err := restoreSnapshot(r.Manifest, q.Backup); err != nil {
			return configResult{}, err
		}
		if len(e.FileLinks) > 0 {
			e.FileLinks = nil
			if err := saveJSON("environment.json", e); err != nil {
				return configResult{}, err
			}
		}
		return configResult{Message: "Restored"}, nil
	}
	return r.syncEnvironment(*q)
}

type repoField struct {
	value, problem string
	width          int
	accepted       bool
}

func (f repoField) Init() tea.Cmd { return nil }
func (f repoField) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = k.Width
	case tea.KeyMsg:
		f.problem = ""
		switch k.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			return f, tea.Quit
		case tea.KeyCtrlU:
			f.value = ""
		case tea.KeyBackspace:
			if len(f.value) > 0 {
				f.value = f.value[:len(f.value)-1]
			}
		case tea.KeyRunes:
			for _, c := range k.Runes {
				if c > 32 && c < 127 && len(f.value) < 220 {
					f.value += string(c)
				}
			}
		case tea.KeyEnter:
			repo, err := repository(f.value)
			if err != nil {
				f.problem = err.Error()
			} else {
				f.value = repo
				f.accepted = true
				return f, tea.Quit
			}
		}
	}
	return f, nil
}
func (f repoField) View() string {
	if f.accepted {
		return ""
	}
	width := max(8, f.width-5)
	input := f.value + paint("2", "▏")
	if f.value == "" {
		input = paint("2", "owner/repo or GitHub URL")
	} else if len(f.value) >= width {
		input = "…" + f.value[len(f.value)-width+2:] + paint("2", "▏")
	}
	return "  " + paint("1", "Select environment") + "\n\n  " + paint("2", "❯ ") + ansi.Truncate(input, width, "…") + "\n  " + paint("2", ansi.Truncate(f.problem, width, "…")) + "\n\n  enter " + paint("2", "Sync") + "   esc " + paint("2", "Cancel") + "\n"
}

func runConfig(host Machine, command string, info *configResult) error {
	if info == nil {
		fmt.Println("  Run '" + paint("32", "rig update self") + "' on this machine.")
		return errReported
	}
	q := configRequest{Machine: host.Label}
	label := "Syncing"
	if command == "restore" {
		if len(info.Backups) == 0 {
			line("○", "No backups")
			return nil
		}
		if !interactive {
			return fmt.Errorf("restore requires an interactive terminal")
		}
		picker := menu{title: "Restore backup", action: "Restore"}
		for _, s := range info.Backups {
			picker.rows = append(picker.rows, row{label: s.Label})
		}
		i, ok, err := picker.run()
		if !ok {
			return err
		}
		q.Backup = info.Backups[i].ID
		label = "Restoring"
	} else if info.First {
		if !interactive {
			return fmt.Errorf("select an environment in an interactive terminal")
		}
		model, err := tea.NewProgram(repoField{width: contentWidth()}).Run()
		if err != nil {
			return err
		}
		field := model.(repoField)
		if !field.accepted {
			return nil
		}
		q.Repository = field.value
	}
	for {
		var result Report
		err := withProgress(label, func(_ progressFunc) error {
			var err error
			result, err = host.query(Request{Command: command, Config: &q})
			return err
		})
		if err != nil || result.Config == nil {
			if err == nil {
				err = fmt.Errorf("configuration unavailable")
			}
			line("✗", wrapped(err.Error(), contentWidth()-2, 4))
			if command == "sync" {
				fmt.Println("\n  " + info.Checkout)
			}
			return errReported
		}
		c := result.Config
		if c.Token == "" {
			line("✓", c.Message)
			return nil
		}
		fmt.Println("  " + paint("1", "Local changes"))
		for _, file := range c.Files {
			fmt.Println("  " + wrapped(file, contentWidth(), 2))
		}
		if c.Ahead {
			line("↑", "Unpushed commits")
		}
		fmt.Println()
		push := "Commit and push"
		if len(c.Files) == 0 {
			push = "Push"
		}
		if interactive {
			i, ok, err := (menu{rows: []row{{label: "Skip"}, {label: push}}}).run()
			if err != nil {
				return err
			}
			if ok && i == 1 {
				q.Approval = c.Token
				continue
			}
		}
		line("○", "Skipped")
		fmt.Println("\n  " + info.Checkout)
		if !interactive {
			return errReported
		}
		return nil
	}
}

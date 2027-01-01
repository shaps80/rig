package main

import (
	"fmt"
	"strings"
)

var commands = []struct{ name, description string }{
	{"install", "Save tool selections for one machine."},
	{"tools", "List tools, installed versions and management status."},
	{"tools manage", "Choose which tools Rig manages."},
	{"status", "Check for Rig and tool updates and missing dependencies."},
	{"update", "Update Rig and review tool selections."},
	{"update self", "Update only Rig."},
	{"doctor", "Check dependencies, Git identity and GitHub sign-in."},
	{"sync", "Check whether dependencies are ready for sync."},
}

func isHelp(arg string) bool {
	return arg == "help" || arg == "--help" || arg == "-h"
}

func helpText(command string) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Rig %s\n\n", version)
	if command == "" {
		b.WriteString("USAGE: rig <command> [machine] [options]\n\nCOMMANDS:\n")
		for _, c := range commands {
			if !strings.Contains(c.name, " ") {
				fmt.Fprintf(&b, "  %-16s%s\n", c.name, c.description)
			}
		}
	} else {
		description := ""
		for _, c := range commands {
			if command == c.name {
				description = c.description
				break
			}
		}
		if description == "" {
			return "", fmt.Errorf("unknown command %q • see rig help", command)
		}
		var children strings.Builder
		for _, c := range commands {
			if name, ok := strings.CutPrefix(c.name, command+" "); ok {
				fmt.Fprintf(&children, "  %-16s%s\n", name, c.description)
			}
		}
		fmt.Fprintf(&b, "OVERVIEW: %s\n\nUSAGE: rig %s", description, command)
		if children.Len() > 0 {
			b.WriteString(" [subcommand]")
		}
		b.WriteString(" [machine]")
		if command == "install" {
			b.WriteString(" [--dryrun]")
		}
		b.WriteString("\n")
		if children.Len() > 0 {
			b.WriteString("\nSUBCOMMANDS:\n" + children.String())
		}
	}
	b.WriteString("\nARGUMENTS:\n  <machine>       A Rex host name or 'local' for this machine.\n")
	if command == "" {
		b.WriteString("                  Use 'all' for every machine. Install takes one machine.\n")
	} else if command != "install" {
		b.WriteString("                  Use 'all' for every machine.\n")
	}
	b.WriteString("                  Omit to choose interactively.\n\nOPTIONS:\n")
	if command == "install" {
		b.WriteString("  --dryrun        Save choices and download missing packages without installing.\n")
	}
	if command == "" {
		b.WriteString("  -v, --version   Show the installed version.\n")
	}
	b.WriteString("  -h, --help      Show help.\n")
	if command == "" {
		b.WriteString("\nRun 'rig <command> --help' for command details.\n")
		b.WriteString("\nRun '" + paint("32", "rig update self") + "' to update Rig itself.\n")
	}
	return b.String(), nil
}

func printHelp(args []string) error {
	text, err := helpText(strings.Join(args, " "))
	if err != nil {
		return err
	}
	fmt.Print(text)
	return nil
}

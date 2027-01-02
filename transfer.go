package main

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

var transferSizes = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*([kmgt]?i?b)\s*/\s*([0-9]+(?:\.[0-9]+)?)\s*([kmgt]?i?b)\b`)
var transferPercent = regexp.MustCompile(`^\s*([0-9]{1,3}(?:\.[0-9]+)?)%`)

func transferFraction(manager, line string) (float64, bool) {
	if manager == "brew" && (!strings.Contains(line, "Downloading") || strings.Contains(line, "Bottle Manifest")) {
		return 0, false
	}
	if match := transferSizes.FindStringSubmatch(line); manager != "apt" && match != nil {
		size := func(number, unit string) float64 {
			v, _ := strconv.ParseFloat(number, 64)
			unit = strings.ToUpper(unit)
			base := 1000.
			if strings.Contains(unit, "I") || manager == "winget" {
				base = 1024
			}
			for n := strings.IndexByte("BKMGT", unit[0]); n > 0; n-- {
				v *= base
			}
			return v
		}
		total := size(match[3], match[4])
		if total > 0 {
			return min(1, size(match[1], match[2])/total), true
		}
	}
	if manager == "omz" {
		var receiving bool
		line, receiving = strings.CutPrefix(line, "Receiving objects:")
		if !receiving {
			return 0, false
		}
	}
	if manager == "apt" || manager == "winget" || manager == "omz" {
		if match := transferPercent.FindStringSubmatch(line); match != nil {
			n, _ := strconv.ParseFloat(match[1], 64)
			if n <= 100 {
				return n / 100, true
			}
		}
	}
	return 0, false
}

// Managers redraw with carriage returns. Keep only the current row and the
// last diagnostic, even if a redraw spans several writes.
type transferOutput struct {
	manager string
	report  progressFunc
	pending []byte
	detail  string
}

func (t *transferOutput) Write(data []byte) (int, error) {
	n := len(data)
	t.pending = append(t.pending, data...)
	for {
		i := bytes.IndexAny(t.pending, "\r\n")
		if i < 0 {
			break
		}
		line := strings.TrimSpace(ansi.Strip(string(t.pending[:i])))
		t.pending = t.pending[i+1:]
		if line == "" {
			continue
		}
		if v, ok := transferFraction(t.manager, line); ok {
			t.report(v)
		} else {
			t.detail = line
		}
	}
	if len(t.pending) > 8192 {
		t.pending = t.pending[len(t.pending)-8192:]
	}
	return n, nil
}

func runTransfer(cmd *exec.Cmd, manager string, report progressFunc) ([]byte, error) {
	if report == nil {
		return cmd.CombinedOutput()
	}
	out := &transferOutput{manager: manager, report: report}
	// Homebrew and APT suppress transfer counters when writing to a pipe.
	// Leave stdin disconnected so a provider cannot prompt during installation.
	reader, terminal, err := pty.Open()
	if err == nil {
		defer reader.Close()
		_ = pty.Setsize(terminal, &pty.Winsize{Rows: 24, Cols: 140})
		cmd.Stdout, cmd.Stderr = terminal, terminal
		drained := make(chan struct{})
		go func() { _, _ = io.Copy(out, reader); close(drained) }()
		err = cmd.Run()
		terminal.Close()
		<-drained
	} else {
		cmd.Stdout, cmd.Stderr = out, out
		err = cmd.Run()
	}
	_, _ = fmt.Fprintln(out)
	if err == nil {
		report(1)
	}
	return []byte(out.detail), err
}

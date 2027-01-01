package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// A negative fraction means the total is unknown. Producers don't need to
// know whether a terminal is attached or how often it refreshes.
type progressFunc func(float64)

func progressLine(label string, fraction float64, frame, width int) string {
	n := min(12, max(4, width/3))
	if width < 14 {
		return ansi.Truncate(label, max(1, width), "…")
	}
	var track string
	if fraction >= 0 {
		fraction = min(1, fraction)
		filled := min(n-1, int(fraction*float64(n)))
		if fraction == 1 {
			track = paint("36", strings.Repeat("━", n))
		} else {
			track = paint("36", strings.Repeat("━", filled)+"◆") + paint("2", strings.Repeat("─", n-filled-1))
		}
		track += fmt.Sprintf("  %3d%%", int(fraction*100))
	} else {
		// Reflect the diamond at both ends. The short trail follows its direction.
		pos := frame % (2 * (n - 1))
		dir := 1
		if pos >= n {
			pos = 2*(n-1) - pos
			dir = -1
		}
		for i := range n {
			switch (pos - i) * dir {
			case 0:
				track += paint("36", "◆")
			case 1:
				track += paint("36", "━")
			case 2:
				track += paint("2", "━")
			default:
				track += paint("2", "─")
			}
		}
	}
	return ansi.Truncate(track+"  "+label, width, "…")
}

func animated() bool { return interactive && os.Getenv("TERM") != "dumb" }
func withProgress(label string, work func(progressFunc) error) error {
	if !animated() {
		return work(nil)
	}
	return animate(os.Stdout, label, contentWidth, work)
}

func animate(out io.Writer, label string, width func() int, work func(progressFunc) error) error {
	var fraction atomic.Uint64
	set := func(v float64) { fraction.Store(math.Float64bits(v)) }
	set(-1)
	done := make(chan error, 1)
	go func() { done <- work(set) }()
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	for frame := 0; ; frame++ {
		select {
		case err := <-done:
			if frame > 0 {
				fmt.Fprint(out, "\r\x1b[2K")
			}
			return err
		case <-timer.C:
			fmt.Fprint(out, "\r\x1b[2K  ", progressLine(label, math.Float64frombits(fraction.Load()), frame, width()))
			timer.Reset(80 * time.Millisecond)
		}
	}
}

type downloadProgress struct {
	io.Writer
	written, total int64
	report         progressFunc
}

func (d *downloadProgress) Write(p []byte) (int, error) {
	n, err := d.Writer.Write(p)
	d.written += int64(n)
	d.report(float64(d.written) / float64(d.total))
	return n, err
}

// Keep the counter beside the heading while the list grows. Stop moving
// the cursor back if the terminal resized or the heading scrolled away.
type progressHeader struct {
	title                string
	total, width, offset int
}

func newProgressHeader(title string, total int) progressHeader {
	return progressHeader{title: title, total: total, width: contentWidth(), offset: 2}
}
func (h progressHeader) text(current int) string {
	if current == 0 {
		return paint("1", h.title)
	}
	count := fmt.Sprintf("%d/%d", current, h.total)
	pad := min(h.width, 32) - ansi.StringWidth(h.title) - len(count)
	if pad < 1 {
		return paint("1", h.title)
	}
	return paint("1", h.title) + strings.Repeat(" ", pad) + count
}
func (h progressHeader) update(current int) {
	if !animated() {
		return
	}
	_, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || h.width != contentWidth() || h.offset+2 >= height {
		return
	}
	fmt.Printf("\x1b[%dA\r  %s\r\x1b[%dB", h.offset, h.text(current), h.offset)
}

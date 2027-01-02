package main

import (
	"math"
	"testing"
)

func TestTransferMeasurements(t *testing.T) {
	for _, tc := range []struct {
		manager, line string
		want          float64
	}{
		{"brew", "⠴ Bottle gh (2.108.0) ###   Downloading   4.5MB/ 14.0MB", 4.5 / 14},
		{"brew", "Bottle gh Downloading 500.0KB/ 1.0MB", .5},
		{"brew", "Bottle Manifest gh Downloading 1MB/1MB", -1},
		{"brew", "Bottle gh Downloading 1KB/ -------", -1},
		{"brew", "Bottle gh Downloading 1KB/0KB", -1},
		{"apt", " 24% [1 fd-find 2 KB/9 KB]", .24},
		{"winget", "512 KB / 1 MB", .5},
		{"winget", "Waiting for source", -1},
		{"omz", "Receiving objects:  65% (13/20)", .65},
		{"omz", "remote: Compressing objects: 100%", -1},
	} {
		v, ok := transferFraction(tc.manager, tc.line)
		if ok != (tc.want >= 0) || ok && math.Abs(v-tc.want) > .00001 {
			t.Errorf("%s: got %v, %t", tc.line, v, ok)
		}
	}
}

func TestTransferOutput(t *testing.T) {
	var readings []float64
	out := transferOutput{manager: "brew", report: func(v float64) { readings = append(readings, v) }}
	for _, part := range []string{"\rBottle test Download", "ing 2MB/ 8MB\x1b[K\r", "Bottle test Downloading 4MB/ 8MB\r\nError: download failed\n"} {
		out.Write([]byte(part))
	}
	if len(readings) != 2 || readings[0] != .25 || readings[1] != .5 || out.detail != "Error: download failed" {
		t.Fatal(readings, out.detail)
	}
}

func TestWorkerProgress(t *testing.T) {
	v := -1.
	set := func(x float64) { v = x }
	readWorkerProgress("RIGP:20\nRIGP:65\r\n", set)
	if v != .65 {
		t.Fatal(v)
	}
	for _, line := range []string{"RIGP:bad", "RIGP:-1", "RIGP:101", "RIGP:", "RIG1:abc"} {
		readWorkerProgress(line, set)
		if v != .65 {
			t.Fatal(line, v)
		}
	}
	var req Request
	if err := decode(encode(Request{Stream: true, progress: set}), &req); err != nil || !req.Stream || req.progress != nil {
		t.Fatal("invalid worker request", err)
	}
}

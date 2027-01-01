package main

import (
	"strings"
	"testing"
)

func TestMissingRigOutput(t *testing.T) {
	old := colors
	colors = false
	defer func() { colors = old }()
	for probe, platform := range map[string]string{
		"missing Darwin arm64":  "macOS • Apple Silicon",
		"missing Linux x86_64":  "Linux • x86_64",
		"missing Linux aarch64": "Linux • ARM64",
		"missing windows AMD64": "Windows • x86_64",
	} {
		var out strings.Builder
		machineError(&out, Machine{Label: "Test Mac"}, probeResult(probe))
		want := "\n  Test Mac • " + platform + "\n  Last checked just now\n\n  ✗ Rig is not installed.\n\n  Run 'rig install' for that machine.\n"
		if out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	}
	if probeResult("present") != nil {
		t.Fatal("failed installed probe")
	}
	if _, ok := probeResult("unexpected").(missingRig); ok {
		t.Fatal("unexpected response should never trigger install")
	}
}

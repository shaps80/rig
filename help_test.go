package main

import (
	"strings"
	"testing"
)

func TestHelp(t *testing.T) {
	text, err := helpText("")
	if err != nil || !strings.HasPrefix(text, "Rig "+version+"\n\nUSAGE:") {
		t.Fatal(text, err)
	}
	for _, c := range commands {
		sub, err := helpText(c.name)
		if err != nil || !strings.Contains(text, c.name) || !strings.Contains(sub, "USAGE: rig "+c.name+" [machine]") {
			t.Fatal(c.name, sub, err)
		}
		if strings.Contains(sub, "--silent") != (c.name == "install") || strings.Contains(sub, "'all'") == (c.name == "install") {
			t.Fatal(sub)
		}
	}
	if _, err = helpText("unknown"); err == nil {
		t.Fatal("unknown command accepted")
	}
}

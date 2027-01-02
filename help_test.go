package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHelpFooterColour(t *testing.T) {
	old := colors
	defer func() { colors = old }()
	colors = true
	text, err := helpText("")
	if err != nil || !strings.HasSuffix(text, "\n\nRun '\x1b[32mrig update self\x1b[0m' to update Rig itself.\n") {
		t.Fatal(text, err)
	}
}

func TestHelp(t *testing.T) {
	old := colors
	defer func() { colors = old }()
	colors = false
	text, err := helpText("")
	if err != nil || !strings.HasPrefix(text, "Rig "+version+"\n\nUSAGE:") {
		t.Fatal(text, err)
	}
	if strings.Count(text, "update self") != 1 || !strings.HasSuffix(text, "\n\nRun 'rig update self' to update Rig itself.\n") {
		t.Fatal(text)
	}
	for _, c := range commands {
		sub, err := helpText(c.name)
		if err != nil {
			t.Fatal(err)
		}
		listing, name := text, c.name
		if parent, child, ok := strings.Cut(c.name, " "); ok {
			listing, err = helpText(parent)
			name = child
		}
		if err != nil || !strings.Contains(listing, fmt.Sprintf("  %-16s%s\n", name, c.description)) || !strings.Contains(strings.ReplaceAll(sub, " [subcommand]", ""), "USAGE: rig "+c.name+" [machine]") {
			t.Fatal(c.name, sub, err)
		}
		if strings.Contains(sub, "--dryrun") || strings.Contains(sub, "'all'") == (c.name == "install") {
			t.Fatal(sub)
		}
	}
	if tools, err := helpText("tools"); err != nil || strings.Contains(tools, "[subcommand]") {
		t.Fatal(tools, err)
	}
	if _, err = helpText("unknown"); err == nil {
		t.Fatal("unknown command accepted")
	}
}

func TestBareRigChecksLive(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("RIG_NO_UPDATE_CHECK", "")
	oldURL, oldVersion, oldInteractive := releases, version, interactive
	defer func() { releases, version, interactive = oldURL, oldVersion, oldInteractive }()
	version, interactive = "v0.1.0", true
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("check") == "" {
			t.Error("missing fresh release query")
		}
		requests.Add(1)
		fmt.Fprintf(w, "# v0.1.1\n%s  %s\n", strings.Repeat("a", 64), asset())
	}))
	defer server.Close()
	releases = server.URL
	output := func(args ...string) string {
		t.Helper()
		f, err := os.CreateTemp(t.TempDir(), "stdout")
		if err != nil {
			t.Fatal(err)
		}
		orig := os.Stdout
		defer func() { os.Stdout = orig; f.Close() }()
		os.Stdout = f
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for range 2 {
		if !strings.HasSuffix(output(), "Rig v0.1.1 available • run 'rig update self'\n") {
			t.Fatal("missing live notice")
		}
	}
	version = "v0.1.1"
	if strings.Contains(output(), "available") {
		t.Fatal("current version showed notice")
	}
	output("--help")
	t.Setenv("RIG_NO_UPDATE_CHECK", "1")
	output()
	if requests.Load() != 3 {
		t.Fatalf("got %d requests", requests.Load())
	}
}

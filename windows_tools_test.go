package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsProviders(t *testing.T) {
	r := windowsReport(t)
	r.Managers = Selection{"winget": true}
	r.Selected = Selection{"c3": true, "tig": true}
	steps := installationPlan(r)
	if len(steps) != 3 || steps[0].Package != c3Zip || steps[1].Package != (packageRef{"winget", "Git.Git"}) || steps[2].Package != gitTig {
		t.Fatal(steps)
	}
	p := newPicker(r)
	if !p.choices["git"] || !p.evaluate(p.choices)["git"].locked {
		t.Fatal("tig must require Git for Windows")
	}
	r.Found["tig"] = true
	r.Versions = map[string]ToolVersion{"tig": {Installed: "2.5.12", Bundled: true}}
	if got := renderOutput(t, func() { showToolUpdates(r) }); got != "" {
		t.Fatal(got)
	}
	for _, id := range []string{"c3", "tig"} {
		tool := r.Manifest.Tools[id]
		tool.Command = "other"
		if windowsPackage(id, tool).Manager != "" {
			t.Fatal("accepted another executable")
		}
	}
}
func TestBundledTig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	git := filepath.Join(dir, "Git", "cmd", "git.exe")
	bundle := filepath.Join(dir, "Git", "usr", "bin", "tig.exe")
	if gitTigPath(git) != "" {
		t.Fatal("missing bundle")
	}
	putConfig(t, bundle, "fixture")
	if gitTigPath(git) != bundle {
		t.Fatal(gitTigPath(git))
	}
	putConfig(t, tigLauncher(), launcherBody(bundle))
	shim := filepath.Join(dir, "Git", "cmd", "tig.exe")
	other := filepath.Join(dir, "Other", "cmd", "tig.exe")
	putConfig(t, shim, "shim")
	putConfig(t, other, "shim")
	for _, path := range []string{bundle, shim, tigLauncher()} {
		if !isBundledTig(path, bundle) {
			t.Fatal("expected bundled tig", path)
		}
	}
	if isBundledTig(other, bundle) || isBundledTig(shim, "") {
		t.Fatal("accepted unrelated shim or missing bundle")
	}
	putConfig(t, tigLauncher(), "custom")
	if isBundledTig(tigLauncher(), bundle) {
		t.Fatal("accepted custom launcher")
	}
}
func TestC3Archives(t *testing.T) {
	for arch, want := range map[string]string{"amd64": "c3-windows.zip", "arm64": "c3-windows-aarch64.zip"} {
		if c3Asset(arch) != want {
			t.Fatal(arch)
		}
		if dir := os.Getenv("RIG_TEST_C3_ARCHIVES"); dir != "" {
			if err := unpackC3(filepath.Join(dir, want), t.TempDir()); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, extra := range []string{"c3/c3fmt.exe", "../escape", "c3/../../escape", "c3/..\\escape", "c3/c3c.exe"} {
		tmp := t.TempDir()
		path := filepath.Join(tmp, "test.zip")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for _, name := range []string{"c3/c3c.exe", "c3/lib/std/core/builtin.c3", extra} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte("test")); err != nil {
				t.Fatal(err)
			}
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if err := unpackC3(path, filepath.Join(tmp, "out")); (err == nil) != strings.Contains(extra, "c3fmt") {
			t.Fatal(extra, err)
		}
	}
}

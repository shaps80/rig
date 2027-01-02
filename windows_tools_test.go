package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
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

func TestPortableWindowsPlan(t *testing.T) {
	r := windowsReport(t)
	r.Selected = Selection{"rg": true, "fd": true}
	steps := installationPlan(r)
	if len(steps) != 2 {
		t.Fatal(steps)
	}
	for _, step := range steps {
		if step.Blocked != "" || step.Package != (packageRef{"zip", step.ID}) {
			t.Fatal(step)
		}
		tool := r.Manifest.Tools[step.ID]
		tool.Command = "other"
		if windowsPackage(step.ID, tool).Manager != "" {
			t.Fatal("unexpected command accepted")
		}
	}
}

func TestPortableFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	for id, tag := range map[string]string{"fd": "v10.5.2", "rg": "16.0.0"} {
		dest := portableExe(id)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		for i, arch := range []string{"amd64", "arm64"} {
			asset := windowsAsset(id, tag, arch)
			entry := strings.TrimSuffix(asset, ".zip") + "/" + id + ".exe"
			tmp := t.TempDir()
			file := filepath.Join(tmp, asset)
			if archives := os.Getenv("RIG_TEST_PORTABLE_ARCHIVES"); archives != "" {
				file = filepath.Join(archives, asset)
			} else {
				f, err := os.Create(file)
				if err != nil {
					t.Fatal(err)
				}
				z := zip.NewWriter(f)
				w, err := z.Create(entry)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = w.Write([]byte(arch)); err != nil {
					t.Fatal(err)
				}
				if err = z.Close(); err != nil {
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			next := filepath.Join(tmp, id+".exe")
			if _, err := extractPortable(file, "wrong.exe", next); err == nil {
				t.Fatal("accepted wrong executable")
			}
			digest, err := extractPortable(file, entry, next)
			if err != nil {
				t.Fatal(err)
			}
			if err = publishPortable(id, next, digest, i > 0); err != nil {
				t.Fatal(err)
			}
			if !ownedPortable(id) {
				t.Fatal("lost ownership")
			}
		}
		putConfig(t, dest, "unmanaged")
		if ownedPortable(id) {
			t.Fatal("accepted replacement")
		}
		next := filepath.Join(dir, id+".exe")
		putConfig(t, next, "new")
		for _, update := range []bool{false, true} {
			if publishPortable(id, next, "digest", update) == nil {
				t.Fatal("overwrote unmanaged executable")
			}
		}
	}
}

func TestWindowsPortableLive(t *testing.T) {
	if os.Getenv("RIG_TEST_WINDOWS_PORTABLE") != "1" || runtime.GOOS != "windows" {
		t.Skip("requires Windows and live releases")
	}
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("ProgramFiles", dir)
	t.Setenv("PATH", filepath.Dir(portableExe("fd")))
	r := windowsReport(t)
	r.Versions = map[string]ToolVersion{}
	for _, id := range []string{"fd", "rg"} {
		if err := installPortable(id, "", nil); err != nil {
			t.Fatal(err)
		}
		r.Found[id], r.Managed[id] = true, true
		current := localVersion(id, "")
		if current == "" || r.owner(id).Problem != "" {
			t.Fatal(id, current, r.owner(id))
		}
		t.Log(id, current, r.owner(id).Detail)
		r.Versions[id] = ToolVersion{Installed: "1.0.0", Latest: current}
		step := r.updateStep(id, "1.0.0")
		if step.Target != current || step.Package.Manager != "zip" {
			t.Fatal(step)
		}
		if err := step.apply(nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExistingWindowsPortable(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows executable lookup")
	}
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	links := filepath.Join(dir, "Microsoft", "WinGet", "Links")
	t.Setenv("PATH", links)
	r := windowsReport(t)
	r.Managers = Selection{"winget": true}
	for id, name := range portablePackages {
		putConfig(t, filepath.Join(links, id+".exe"), "fixture")
		r.Found[id] = true
		if p, problem := r.resolve(id); problem != "" || p != (packageRef{"winget", name}) {
			t.Fatal(id, p, problem)
		}
	}
}

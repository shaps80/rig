package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPowerShellPlan(t *testing.T) {
	r := windowsReport(t)
	r.Managers = Selection{"winget": true}
	r.Selected = Selection{"omp": true, "posh-git": true}
	steps := installationPlan(r)
	want := []packageRef{{"winget", "Microsoft.PowerShell"}, {"winget", "JanDeDobbeleer.OhMyPosh"}, {"winget", "Git.Git"}, poshGitPackage}
	if len(steps) != len(want) {
		t.Fatal(steps)
	}
	for i, s := range steps {
		if s.Package != want[i] || s.Blocked != "" || r.Manifest.supported(s.ID, "darwin") && s.ID != "git" {
			t.Fatal(s)
		}
	}
	if v, problem := want[0].offer("pwsh", "7.6.11", "PowerShell 7.6.11.0-x64 Microsoft.PowerShell 7.6.11.0 7.7.1.0"); v != "7.7.1.0" || problem != "" {
		t.Fatal(v, problem)
	}
}

func TestPowerShellFiles(t *testing.T) {
	dir := t.TempDir()
	old := documentsDir
	documentsDir = filepath.Join(dir, "Redirected Documents")
	defer func() { documentsDir = old }()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	r := windowsReport(t)
	tools, err := configTools(r.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"powershell/Microsoft.PowerShell_profile.ps1", "powershell/shaps-mh.omp.json"}
	if runtime.GOOS != "windows" {
		for _, name := range names {
			if tools[name] != "" {
				t.Fatal(name)
			}
		}
		return
	}
	for _, name := range names {
		if tools[name] != "pwsh" || destination(name) != filepath.Join(documentsDir, "PowerShell", filepath.Base(name)) {
			t.Fatal(name)
		}
		putConfig(t, sourceDir(name), "new")
		putConfig(t, destination(name), "original")
	}
	private := filepath.Join(documentsDir, "PowerShell", "Modules", "private.ps1")
	putConfig(t, private, "local")
	if err := takeSnapshot(names); err != nil {
		t.Fatal(err)
	}
	if err := replaceConfigs(names, func(name, path string) (bool, error) { return true, os.Symlink(sourceDir(name), path) }); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if !linked(name) || !safeChange(repoFile(name), names) {
			t.Fatal(name)
		}
		putConfig(t, destination(name), "edit")
		expectConfig(t, sourceDir(name), "edit")
	}
	snaps, err := snapshots()
	if err != nil || len(snaps) != 1 {
		t.Fatal(err, snaps)
	}
	if err := restoreSnapshot(r.Manifest, snaps[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		expectConfig(t, destination(name), "original")
	}
	expectConfig(t, private, "local")
}

func TestPowerShellInstalled(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("RIG_TEST_POWERSHELL") != "1" {
		t.Skip("requires an existing Windows prompt")
	}
	r := windowsReport(t)
	r.Managers = availableManagers()
	r.Found = detect(r.Manifest, checkouts())
	for _, id := range []string{"pwsh", "omp", "posh-git"} {
		v := localVersion(id, "")
		info := r.owner(id)
		t.Log(id, v, info)
		if v == "" || !r.Found[id] || info.Problem != "" {
			t.Error(id)
		}
	}
	if v := latestPoshGit(); !stable("v" + v) {
		t.Error("Gallery version", v)
	}
}

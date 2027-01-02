package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var c3Zip = packageRef{"c3zip", "c3c"}
var gitTig = packageRef{"git", "tig"}

func windowsPackage(id string, t Tool) packageRef {
	if t.Command == binaries[id] {
		switch {
		case id == "c3" && t.Providers["windows"] == "c3zip:c3c":
			return c3Zip
		case id == "tig" && t.Providers["windows"] == "git:tig":
			return gitTig
		}
	}
	return packageRef{}
}

func c3Dir() string       { return filepath.Join(home(), ".local", "share", "rig", "c3") }
func c3Exe() string       { return filepath.Join(c3Dir(), "c3c.exe") }
func tigLauncher() string { return filepath.Join(home(), ".local", "bin", "tig.cmd") }

func gitTigPath(git string) string {
	if !filepath.IsAbs(git) {
		return ""
	}
	root := filepath.Dir(filepath.Dir(git))
	for _, dir := range []string{"usr", "mingw64", "clangarm64", "mingw32"} {
		p := filepath.Join(root, dir, "bin", "tig.exe")
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func bundledTig() string {
	git, err := executable("git", "git")
	if err != nil {
		return ""
	}
	return gitTigPath(git)
}

func launcherBody(path string) string {
	return "@echo off\r\nsetlocal DisableDelayedExpansion\r\n\"" + strings.ReplaceAll(path, "%", "%%") + "\" %*\r\n"
}

func matchesLauncher(file, bundle string) bool {
	if bundle == "" || !sameFile(file, tigLauncher()) {
		return false
	}
	data, err := os.ReadFile(file)
	return err == nil && string(data) == launcherBody(bundle)
}

func isBundledTig(path, bundle string) bool {
	if bundle == "" {
		return false
	}
	// Git for Windows can expose usr/bin/tig.exe through its own cmd shim.
	root := filepath.Dir(filepath.Dir(filepath.Dir(bundle)))
	return sameFile(path, bundle) || sameFile(path, filepath.Join(root, "cmd", "tig.exe")) || matchesLauncher(path, bundle)
}

func installTig() error {
	bundle := bundledTig()
	if bundle == "" {
		return fmt.Errorf("tig missing from Git for Windows")
	}
	if _, err := probe(bundle, "--version"); err != nil {
		return fmt.Errorf("could not run %s", bundle)
	}
	if _, err := exec.LookPath("tig"); err == nil {
		return fmt.Errorf("tig already on PATH")
	}
	path := tigLauncher()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, launcherBody(bundle))
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

func windowsOwner(p packageRef, path string) bool {
	switch p {
	case gitTig:
		return isBundledTig(path, bundledTig())
	case c3Zip:
		return sameFile(path, c3Exe()) && ownedC3()
	}
	return false
}

func ownedC3() bool {
	info, err := os.Lstat(c3Dir())
	if err != nil || !info.IsDir() {
		return false
	}
	data, err := os.ReadFile(filepath.Join(c3Dir(), ".rig-release"))
	return err == nil && stable(string(data))
}

func c3Asset(arch string) string {
	switch arch {
	case "amd64":
		return "c3-windows.zip"
	case "arm64":
		return "c3-windows-aarch64.zip"
	}
	return ""
}

func unpackC3(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	var remaining uint64 = 512 << 20
	for _, item := range z.File {
		name := strings.TrimSuffix(item.Name, "/")
		if !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") || strings.Contains("/"+name+"/", "/../") || (name != "c3" && !strings.HasPrefix(name, "c3/")) {
			return fmt.Errorf("invalid C3 archive entry")
		}
		out := filepath.Join(dir, filepath.FromSlash(name))
		if item.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0700); err != nil {
				return err
			}
			continue
		}
		if !item.Mode().IsRegular() || item.UncompressedSize64 > remaining {
			return fmt.Errorf("invalid C3 archive")
		}
		remaining -= item.UncompressedSize64
		if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
			return err
		}
		in, err := item.Open()
		if err != nil {
			return err
		}
		f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(f, in)
		if err = errors.Join(err, in.Close(), f.Close()); err != nil {
			return err
		}
	}
	for _, file := range []string{"c3c.exe", "lib/std/core/builtin.c3"} {
		if st, err := os.Stat(filepath.Join(dir, "c3", file)); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("C3 archive missing %s", file)
		}
	}
	return nil
}

func downloadC3(tmp, target string, progress progressFunc) (string, error) {
	endpoint := "latest"
	if target != "" {
		if !stable("v" + target) {
			return "", fmt.Errorf("invalid C3 version")
		}
		endpoint = "tags/v" + target
	}
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []struct{ Name, Digest string }
	}
	if !readFeed("https://api.github.com/repos/c3lang/c3c/releases/"+endpoint, &release) || !stable(release.Tag) || target != "" && release.Tag != "v"+target {
		return "", fmt.Errorf("C3 release unavailable")
	}
	name := c3Asset(runtime.GOARCH)
	digest := ""
	for _, asset := range release.Assets {
		if asset.Name == name {
			digest = asset.Digest
		}
	}
	if name == "" || !strings.HasPrefix(digest, "sha256:") {
		return "", fmt.Errorf("verified C3 download unavailable")
	}
	path := filepath.Join(tmp, "c3.zip")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	err = fetch("https://github.com/c3lang/c3c/releases/download/"+release.Tag+"/"+name, io.MultiWriter(f, hash), 128<<20, installTimeout, progress)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if fmt.Sprintf("sha256:%x", hash.Sum(nil)) != digest {
		return "", fmt.Errorf("C3 checksum mismatch")
	}
	if err = unpackC3(path, tmp); err != nil {
		return "", err
	}
	bin := filepath.Join(tmp, "c3", "c3c.exe")
	output, err := probe(bin, "--version")
	if err != nil || "v"+installedVersion("c3", output) != release.Tag {
		return "", fmt.Errorf("could not verify C3 %s", release.Tag)
	}
	return release.Tag, nil
}

func addC3Path() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	args := ps(`$ErrorActionPreference='Stop'
$dir=$env:RIG_C3_DIR
$path=[Environment]::GetEnvironmentVariable('Path','User')
if ($dir -notin ($path -split ';')) {
 [Environment]::SetEnvironmentVariable('Path',("$dir;" + $path),'User')
}`)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "RIG_C3_DIR="+c3Dir())
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("could not add C3 to user PATH: %w", err)
	}
	return nil
}

func installC3(target string, progress progressFunc) error {
	dest := c3Dir()
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tag, err := downloadC3(tmp, target, progress)
	if err != nil {
		return err
	}
	next := filepath.Join(tmp, "c3")
	if err = os.WriteFile(filepath.Join(next, ".rig-release"), []byte(tag), 0600); err != nil {
		return err
	}
	if path, err := exec.LookPath("c3c"); err == nil && !sameFile(path, c3Exe()) {
		return fmt.Errorf("another C3 installation is on PATH: %s", path)
	}
	old := filepath.Join(parent, ".c3-previous")
	if target != "" {
		if !ownedC3() {
			return fmt.Errorf("C3 provider changed")
		}
		if err = os.Rename(dest, old); err != nil {
			return err
		}
	} else if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		return fmt.Errorf("installation path in use: %s", dest)
	}
	if err = os.Rename(next, dest); err != nil {
		if target != "" {
			err = errors.Join(err, os.Rename(old, dest))
		}
		return err
	}
	if err = addC3Path(); err != nil {
		if e := os.Rename(dest, next); e != nil {
			return errors.Join(err, e)
		}
		if target != "" {
			err = errors.Join(err, os.Rename(old, dest))
		}
		return err
	}
	if target != "" {
		return os.RemoveAll(old)
	}
	return nil
}

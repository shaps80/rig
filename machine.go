package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

//go:embed install/install.sh
var bootstrapSH string

//go:embed install/install.ps1
var bootstrapPS string

type Machine struct {
	Label   string
	Windows bool
}

func (m Machine) local() bool { return m.Label == "" }
func (m Machine) name() string {
	if m.local() {
		return "This Machine"
	}
	return m.Label
}
func rex(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rex", append([]string{"--autostart=false", "--timeout=5s"}, args...)...)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if e, ok := err.(*exec.ExitError); ok && len(e.Stderr) > 0 {
		err = fmt.Errorf("%s", strings.TrimSpace(string(e.Stderr)))
	}
	return strings.TrimSpace(string(out)), err
}
func machines() []Machine {
	list := []Machine{{}}
	type host struct {
		Label string
		This  bool `json:"this_machine"`
	}
	var info struct {
		Home  host
		Hosts []struct{ Host host }
	}
	raw, err := rex(4*time.Second, "hosts", "--json")
	if err != nil || json.Unmarshal([]byte(raw), &info) != nil {
		return list
	}
	seen := map[string]bool{}
	add := func(h host) {
		name := strings.ToLower(h.Label)
		if name != "" && !h.This && !seen[name] {
			list = append(list, Machine{Label: h.Label})
			seen[name] = true
		}
	}
	add(info.Home)
	for _, entry := range info.Hosts {
		add(entry.Host)
	}
	return list
}
func (m Machine) run(args ...string) (string, error) {
	call := func(t int, opts ...string) (string, error) {
		return rex(time.Duration(t)*time.Second, append([]string{"-S", m.Label}, opts...)...)
	}
	result, err := call(10, append([]string{"new", "rig-task", "--json", "--shell=none", "--keep-open", "--"}, args...)...)
	if err != nil {
		return "", err
	}
	var session struct {
		ID      string `json:"session_id"`
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if json.Unmarshal([]byte(result), &session) != nil || session.ID == "" {
		return "", fmt.Errorf("invalid Rex session")
	}
	defer call(8, "kill", session.ID)
	if len(session.Windows) == 0 || len(session.Windows[0].Blocks) == 0 {
		return "", fmt.Errorf("no terminal in Rex session")
	}
	id := session.ID
	b := session.Windows[0].Blocks[0]
	_, waitErr := call(200, "wait", "-s", id, "--for", "190s", b)
	output, err := call(10, "capture", "-s", id, "-b", b, "--trim", "--unwrap")
	if err != nil {
		return "", err
	}
	if waitErr != nil {
		return "", fmt.Errorf("%v %s", waitErr, output)
	}
	return output, nil
}
func ps(code string) []string {
	var raw []byte
	for _, c := range utf16.Encode([]rune(code)) {
		raw = append(raw, byte(c), byte(c>>8))
	}
	return []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw)}
}

type missingRig struct{ os, arch string }

func (missingRig) Error() string { return "Rig is not installed." }

func probeResult(probe string) error {
	if probe == "present" {
		return nil
	}
	fields := strings.Fields(strings.ToLower(probe))
	if len(fields) != 3 || fields[0] != "missing" {
		return fmt.Errorf("unrecognized Rex shell response")
	}
	arch := fields[2]
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	}
	return missingRig{fields[1], arch}
}

func (m *Machine) connect(install bool) error {
	if m.local() {
		return nil
	}
	if _, err := rex(7*time.Second, "-S", m.Label, "ls", "--json"); err != nil {
		return err
	}
	probe, err := m.run("/bin/sh", "-c", `case "$(uname)" in Darwin|Linux) if test -x "$HOME/.local/bin/rig"; then echo present; else echo missing "$(uname -s)" "$(uname -m)"; fi;; esac`)
	if err != nil || probe == "" {
		m.Windows = true
		probe, err = m.run(ps(`if(Test-Path "$HOME\.local\bin\rig.exe"){'present'}else{$arch=$env:PROCESSOR_ARCHITEW6432; if(!$arch){$arch=$env:PROCESSOR_ARCHITECTURE}; "missing windows $arch"}`)...)
	}
	if err != nil {
		return err
	}
	err = probeResult(probe)
	if _, missing := err.(missingRig); !missing || !install {
		return err
	}
	if m.Windows {
		_, err = m.run(ps("$ErrorActionPreference='Stop'\n" + bootstrapPS)...)
	} else {
		_, err = m.run("/bin/sh", "-c", bootstrapSH)
	}
	return err
}

type Request struct {
	Command   string
	Save      Selection
	Ownership Selection
	Upgrade   string
}
type Report struct {
	OS, Arch, Version string
	Manifest          Manifest
	Selected          Selection
	Managed           Selection
	Found             map[string]bool
	Release           Release
	Live              bool
	Problem           string
}

func inspect(q Request) (Report, error) {
	r := Report{OS: runtime.GOOS, Arch: runtime.GOARCH, Version: version}
	if q.Upgrade != "" {
		return r, upgrade(q.Upgrade)
	}
	if q.Command != "update self" {
		m, err := loadManifest()
		if err != nil {
			return r, err
		}
		r.Manifest = m
		r.Selected, err = m.choices()
		if err != nil {
			return r, err
		}
		if q.Ownership != nil {
			if q.Command != "tools manage" {
				return r, fmt.Errorf("invalid ownership request")
			}
			m.includeRequired(q.Ownership)
			return r, m.saveChoices(q.Ownership, "managed")
		}
		if q.Save != nil {
			return r, m.saveChoices(q.Save, "selections")
		}
		r.Managed, err = m.managed()
		if err != nil {
			return r, err
		}
		r.Found = map[string]bool{}
		for id, t := range m.Tools {
			if t.Command != "" {
				_, err := exec.LookPath(t.Command)
				r.Found[id] = err == nil
			}
		}
		data := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(data) {
			data = filepath.Join(home(), ".local", "share")
		}
		base := filepath.Join(data, "nvim")
		if r.OS == "windows" {
			base = filepath.Join(os.Getenv("LOCALAPPDATA"), "nvim-data")
		}
		for id, path := range map[string]string{"lazyvim": filepath.Join(base, "lazy", "LazyVim"), "lazy": filepath.Join(base, "lazy", "lazy.nvim"), "omz": filepath.Join(home(), ".oh-my-zsh", "oh-my-zsh.sh")} {
			if _, err := os.Stat(path); err == nil {
				r.Found[id] = true
			}
		}
	}
	r.Release, r.Live = currentRelease(q.Command == "status" || q.Command == "doctor" || strings.HasPrefix(q.Command, "update"))
	return r, nil
}
func encode(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
func decode(s string, v any) error {
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func (m Machine) query(q Request) (Report, error) {
	if m.local() {
		return inspect(q)
	}
	var r Report
	token := encode(q)
	var raw string
	var err error
	if m.Windows {
		raw, err = m.run(ps(`& "$HOME\.local\bin\rig.exe" __worker ` + token)...)
	} else {
		// Rex direct sessions have a minimal PATH. Include common user and package locations.
		raw, err = m.run("/bin/sh", "-c", `export PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$HOME/.swiftly/bin:$PATH"; exec "$HOME/.local/bin/rig" __worker `+token)
	}
	if err != nil {
		return r, err
	}
	_, response, ok := strings.Cut(raw, "RIG1:")
	if !ok {
		return r, fmt.Errorf("invalid Rig response: %.200s", raw)
	}
	if err = decode(strings.Join(strings.Fields(response), ""), &r); err != nil {
		return r, err
	}
	if r.Problem != "" {
		return r, fmt.Errorf("%s", r.Problem)
	}
	return r, nil
}

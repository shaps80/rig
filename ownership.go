package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Keep the provider decision with the checkboxes so a cancelled or failed
// save cannot authorise a different installation.
type management struct {
	Choices  Selection // Verified, managed installations.
	Selected Selection `json:",omitempty"` // Last applied choices, including pending installs.
	Approved map[string]string
}

func (m Manifest) management() (management, error) {
	name := m.Name + "-managed.json"
	s := management{}
	err := readJSON(name, &s)
	if os.IsNotExist(err) {
		return management{Choices: Selection{}}, nil
	}
	if err != nil {
		return s, err
	}
	if s.Choices == nil { // Legacy files contained just the checkboxes.
		if err := readJSON(name, &s.Choices); err != nil {
			return s, err
		}
	}
	if s.Choices == nil {
		return s, fmt.Errorf("invalid management preferences")
	}
	for id := range s.Selected {
		if _, ok := m.Tools[id]; !ok || !m.supported(id, runtime.GOOS) {
			delete(s.Selected, id)
			delete(s.Approved, id)
		}
	}
	for id := range s.Choices {
		if _, ok := m.Tools[id]; !ok || !m.supported(id, runtime.GOOS) {
			delete(s.Choices, id)
			delete(s.Approved, id)
		}
	}
	return s, nil
}

func (m Manifest) saveManagement(s management) error {
	return saveJSON(m.Name+"-managed.json", s)
}

type ownership struct {
	Detail, Problem, Approval string
	Path                      string `json:",omitempty"`
}

func sameFile(a, b string) bool {
	x, e := os.Stat(a)
	y, f := os.Stat(b)
	return e == nil && f == nil && os.SameFile(x, y)
}

func commandPath(name string) string {
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	return path
}

func brewBin() string {
	if p := commandPath("brew"); p != "" {
		return filepath.Dir(p)
	}
	return ""
}

// A launcher can precede the package on PATH. Require the actual formula
// executable to be the next command and verify the forwarded version separately.
func brewOwner(pkg packageRef, name, path string) bool {
	bin := brewBin()
	if bin == "" {
		return false
	}
	file := filepath.Join(filepath.Dir(bin), "opt", pkg.Name, "bin", name)
	if sameFile(path, file) {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [2]byte
	if _, err = f.Read(magic[:]); err != nil || string(magic[:]) != "#!" {
		return false
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		next, err := exec.LookPath(filepath.Join(dir, name))
		if err == nil && !sameFile(next, path) {
			return sameFile(next, file)
		}
	}
	return false
}

func knownPackage(p packageRef, id, path string) bool {
	if p.Manager == "zip" {
		return sameFile(path, portableExe(id)) && ownedPortable(id)
	}
	if p == gitTig || p == c3Zip {
		return windowsOwner(p, path)
	}
	switch p.Manager {
	case "brew":
		return brewOwner(p, binaries[id], path)
	case "apt":
		files, err := probe("dpkg-query", "-L", p.Name)
		if err == nil {
			for _, file := range strings.Split(files, "\n") {
				if filepath.Base(file) == filepath.Base(path) && sameFile(file, path) {
					return true
				}
			}
		}
	case "winget":
		installed, err := wingetExecutable(id, binaries[id])
		return err == nil && sameFile(path, installed)
	}
	return false
}

func systemBrew(id, path string, p packageRef) bool {
	return runtime.GOOS == "darwin" && p.Manager == "brew" && p.Name == id && (id == "git" && path == "/usr/bin/git" || id == "zsh" && path == "/bin/zsh")
}

func beforeOnPath(first, second string) bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == first {
			return true
		}
		if dir == second {
			return false
		}
	}
	return false
}

func displayPath(path string) string {
	if runtime.GOOS != "windows" && strings.HasPrefix(path, home()+"/") {
		return "~" + strings.TrimPrefix(path, home())
	}
	return path
}

func (o ownership) system() bool { return strings.HasPrefix(o.Approval, "system:") }

func (o ownership) message() string {
	if o.Path != "" {
		return o.Problem + " • " + o.Path
	}
	return o.Problem
}

func (o ownership) guidance() string {
	switch o.Problem {
	case "Installation path in use":
		return "Check the installation path before continuing."
	case "Unverified Oh My Zsh checkout":
		return "Check the Git origin and Oh My Zsh files."
	case "Expected the master branch":
		return "Check the active branch before enabling updates."
	case "Git unavailable":
		return "Install Git and try again."
	case "Unknown provider":
		if strings.HasPrefix(o.Path, "/usr/bin/") || strings.HasPrefix(o.Path, "/bin/") {
			return "Keep the system copy and check your PATH."
		}
		return "Uninstall the current version, then re-run '" + paint("32", "rig install") + "'."
	case "No package configured", "No package", "Unsupported package manager":
		return "Choose a supported provider in rig.toml."
	case "Outside Swiftly":
		return "Select a Swiftly toolchain and check your PATH."
	case "Homebrew shadowed":
		return "Put Homebrew first on your PATH."
	case "Homebrew unavailable", "WinGet unavailable", "APT unavailable":
		return "Install " + strings.TrimSuffix(o.Problem, " unavailable") + " and try again."
	default:
		return "Check your PATH and try again."
	}
}

func (r Report) owner(id string) ownership {
	t := r.Manifest.Tools[id]
	if t.Provider == "psgallery" && r.Found[id] {
		return poshGitOwner()
	}
	if t.Provider == "omz" {
		return omzOwner(checkouts()["omz"], r.Found[id])
	}
	if !r.Found[id] {
		p, problem := r.resolve(id)
		if p == c3Zip || p == gitTig || p.Manager == "zip" {
			path := c3Dir()
			if p == gitTig {
				path = tigLauncher()
			} else if p.Manager == "zip" {
				path = portableExe(id)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				return ownership{Problem: "Installation path in use", Path: displayPath(path)}
			}
		}
		return ownership{Detail: "Not installed", Problem: problem}
	}
	if t.Command == "" {
		return ownership{Problem: "No package configured"}
	}
	path, err := executable(id, t.Command)
	if err != nil {
		return ownership{Problem: "Executable unavailable"}
	}
	swiftly := filepath.Join(home(), ".swiftly", "bin", "swiftly")
	if t.Command == binaries[id] && (id == "swiftly" || id == "swift") && sameFile(path, swiftly) && sameFile(commandPath("swiftly"), swiftly) {
		return ownership{Detail: "Swiftly", Approval: "swiftly:" + id}
	}
	if id == "swift" || (id == "swiftly" && t.Providers[r.OS] == "") {
		return ownership{Problem: "Outside Swiftly", Path: displayPath(path)}
	}
	if t.Providers[r.OS] == "" {
		return ownership{Problem: "No package configured", Path: displayPath(path)}
	}
	p, problem := r.resolve(id)
	if problem != "" {
		return ownership{Problem: problem, Path: displayPath(path)}
	}
	if systemBrew(id, path, p) && t.Command == id {
		if _, err := os.Stat(filepath.Join(filepath.Dir(brewBin()), "opt", p.Name, "bin", t.Command)); err == nil {
			return ownership{Problem: "Homebrew shadowed", Path: displayPath(path)}
		}
		if !beforeOnPath(brewBin(), filepath.Dir(path)) {
			return ownership{Problem: "Homebrew must precede " + filepath.Dir(path) + " on PATH"}
		}
		return ownership{Detail: "System → Homebrew • Keep " + path, Approval: "system:" + path + ":" + brewBin()}
	}
	if t.Command == binaries[id] && knownPackage(p, id, path) {
		return ownership{Detail: managerNames[p.Manager]}
	}
	return ownership{Problem: "Unknown provider", Path: displayPath(path)}
}

func (r Report) ownershipInfo() map[string]ownership {
	info := map[string]ownership{}
	for _, id := range r.Manifest.ids() {
		if r.Manifest.supported(id, r.OS) {
			info[id] = r.owner(id)
		}
	}
	return info
}

func (r Report) saveOwnership(choices Selection, shown map[string]ownership) error {
	r.Manifest.includeRequired(choices)
	s := management{Choices: Selection{}, Selected: Selection{}, Approved: map[string]string{}}
	for id := range r.Manifest.Tools {
		s.Selected[id] = choices[id]
	}
	for id, on := range choices {
		if _, ok := r.Manifest.Tools[id]; !ok {
			delete(choices, id)
			continue
		}
		if !on {
			continue
		}
		if !r.Manifest.supported(id, r.OS) {
			return fmt.Errorf("unsupported: %s", id)
		}
		info := r.owner(id)
		if info.Problem != "" {
			return fmt.Errorf("Rig cannot manage %s • %s", r.Manifest.Tools[id].Name, info.message())
		}
		// Only adopt existing tools. Install steps record ownership after verification.
		if r.Found[id] && !info.system() {
			s.Choices[id] = true
		}
		if reviewed, ok := shown[id]; !ok || info != reviewed {
			return fmt.Errorf("%s changed, review again", r.Manifest.Tools[id].Name)
		}
		if info.Approval != "" {
			s.Approved[id] = info.Approval
		}
	}
	return r.Manifest.saveManagement(s)
}

// Resolve through a fresh login shell as well as the worker's inherited PATH.
func verifyShell(id string) error {
	name := binaries[id]
	path, err := exec.LookPath(name)
	if err != nil && runtime.GOOS == "linux" && id == "fd" {
		name = "fdfind"
		path, err = exec.LookPath(name)
	}
	if err != nil {
		return fmt.Errorf("%s missing from PATH", name)
	}
	shell := os.Getenv("SHELL")
	if runtime.GOOS == "windows" || shell == "" {
		return nil
	}
	switch filepath.Base(shell) {
	case "zsh", "bash", "sh", "fish":
	default:
		return nil
	}
	out, err := probe(shell, "-lic", "command -v "+name)
	lines := strings.Split(out, "\n")
	if err != nil || !sameFile(path, strings.TrimSpace(lines[len(lines)-1])) {
		return fmt.Errorf("check shell PATH for %s • expected %s", name, path)
	}
	return nil
}

package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"

	"github.com/pelletier/go-toml/v2"
)

//go:embed rig.toml
var example []byte

type Tool struct {
	Name         string            `toml:"name"`
	Description  string            `toml:"description"`
	Command      string            `toml:"command"`
	Dependencies []string          `toml:"dependencies"`
	Platforms    []string          `toml:"platforms"`
	Providers    map[string]string `toml:"providers"`
	Config       string            `toml:"config"`
}
type Manifest struct {
	Schema int             `toml:"schema"`
	Name   string          `toml:"name"`
	Tools  map[string]Tool `toml:"tools"`
}
type Selection map[string]bool

var identifier = regexp.MustCompile("^[a-z][a-z0-9_-]*$")

func parse(data []byte) (Manifest, error) {
	var m Manifest
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&m); err != nil {
		return m, err
	}
	if m.Schema != 1 || !identifier.MatchString(m.Name) || len(m.Tools) == 0 {
		return m, fmt.Errorf("expected schema 1, environment name and tools")
	}
	seen := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if seen[id] == 1 {
			return fmt.Errorf("dependency cycle at %s", id)
		}
		if seen[id] == 2 {
			return nil
		}
		t, ok := m.Tools[id]
		if !ok {
			return fmt.Errorf("unknown dependency %s", id)
		}
		if !identifier.MatchString(id) || t.Name == "" || t.Description == "" {
			return fmt.Errorf("invalid tool %q", id)
		}
		seen[id] = 1
		for _, dep := range t.Dependencies {
			if err := visit(dep); err != nil {
				return err
			}
		}
		seen[id] = 2
		return nil
	}
	for id := range m.Tools {
		if err := visit(id); err != nil {
			return m, err
		}
	}
	return m, nil
}
func (m Manifest) ids() []string {
	var ids []string
	for id := range m.Tools {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
func (m Manifest) supported(id, platform string) bool {
	t := m.Tools[id]
	ok := len(t.Platforms) == 0
	for _, p := range t.Platforms {
		if p == platform {
			ok = true
		}
	}
	for _, d := range t.Dependencies {
		if !m.supported(d, platform) {
			return false
		}
	}
	return ok
}

// Explicit choices stay separate from the transitive set of required tools.
func (m Manifest) required(s Selection) map[string]string {
	locked := map[string]string{}
	var walk func(string)
	walk = func(id string) {
		for _, dep := range m.Tools[id].Dependencies {
			if locked[dep] == "" {
				locked[dep] = id
				walk(dep)
			}
		}
	}
	for _, id := range m.ids() {
		if s[id] {
			walk(id)
		}
	}
	return locked
}
func (m Manifest) includeRequired(s Selection) {
	for id := range m.required(s) {
		s[id] = true
	}
}

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	return h
}
func stateDir() string {
	root := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(root) {
		root = filepath.Join(home(), ".local", "state")
	}
	return filepath.Join(root, "rig")
}
func loadManifest() (Manifest, error) {
	root := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(root) {
		root = filepath.Join(home(), ".config")
	}
	data, err := os.ReadFile(filepath.Join(root, "rig", "rig.toml"))
	if os.IsNotExist(err) {
		data = example
	} else if err != nil {
		return Manifest{}, err
	}
	return parse(data)
}
func saveJSON(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir := stateDir()
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
func readJSON(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(stateDir(), name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func (m Manifest) choices() (Selection, error) {
	s := Selection{}
	err := readJSON(m.Name+"-selections.json", &s)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("invalid selections")
	}
	for id := range m.Tools {
		if !m.supported(id, runtime.GOOS) {
			s[id] = false
		} else if os.IsNotExist(err) {
			s[id] = true
		}
	}
	return s, nil
}

// Ownership is opt-in. Older selection files contain install preferences only.
func (m Manifest) managed() (Selection, error) {
	managed := Selection{}
	err := readJSON(m.Name+"-managed.json", &managed)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if managed == nil {
		return nil, fmt.Errorf("invalid management preferences")
	}
	for id := range managed {
		if _, ok := m.Tools[id]; !ok || !m.supported(id, runtime.GOOS) {
			delete(managed, id)
		}
	}
	return managed, nil
}

func (m Manifest) saveChoices(choices Selection, kind string) error {
	for id, enabled := range choices {
		if _, ok := m.Tools[id]; ok && enabled && !m.supported(id, runtime.GOOS) {
			return fmt.Errorf("unsupported: %s", id)
		}
	}
	return saveJSON(m.Name+"-"+kind+".json", choices)
}

func (r Report) active() Selection {
	active := Selection{}
	for id, selected := range r.Selected {
		active[id] = selected
	}
	for id, managed := range r.Managed {
		if managed {
			active[id] = true
		}
	}
	return active
}

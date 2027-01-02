package main

import (
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

type ToolVersion struct {
	Bundled   bool `json:",omitempty"`
	Installed string
	Latest    string `json:",omitempty"`
	Checked   time.Time
	Cached    bool `json:",omitempty"`
}

func shortVersion(v string) string {
	if revision.MatchString(v) {
		return v[:8]
	}
	return v
}

func (v ToolVersion) newer() bool {
	if v.Latest == "" || v.Installed == "" {
		return false
	}
	if revision.MatchString(v.Installed) {
		// The compare provider returns a different SHA only for a fast-forward.
		return revision.MatchString(v.Latest) && v.Latest != v.Installed
	}
	a, b := "v"+v.Installed, "v"+v.Latest
	// The reporting machine may be running a different OS from the worker.
	if strings.Contains(a, ".windows.") && strings.Contains(b, ".windows.") {
		a = strings.Replace(a, ".windows.", "-windows.", 1)
		b = strings.Replace(b, ".windows.", "-windows.", 1)
	}
	return semver.IsValid(a) && semver.IsValid(b) && semver.Compare(b, a) > 0
}

var repositories = map[string]string{
	"pwsh": "PowerShell/PowerShell", "omp": "JanDeDobbeleer/oh-my-posh",
	"gh": "cli/cli", "neovim": "neovim/neovim", "rg": "BurntSushi/ripgrep",
	"fd": "sharkdp/fd", "tig": "jonas/tig", "swift": "swiftlang/swift",
	"swiftly": "swiftlang/swiftly", "c3": "c3lang/c3c",
	"lazy": "folke/lazy.nvim", "lazyvim": "LazyVim/LazyVim", "omz": "ohmyzsh/ohmyzsh",
}

var versionClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func readFeed(url string, data any) bool {
	resp, err := versionClient.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(data) == nil
}

func latestTag(repo string) string {
	// Inspect GitHub's redirect without downloading release pages or using API quota.
	resp, err := versionClient.Get("https://github.com/" + repo + "/releases/latest")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	loc, err := resp.Location()
	if err != nil || resp.StatusCode/100 != 3 || loc.Host != "github.com" {
		return ""
	}
	path, ok := strings.CutPrefix(loc.Path, "/"+repo+"/releases/tag/")
	if !ok {
		return ""
	}
	return path
}

func remoteVersion(id, local string) string {
	repo := repositories[id]
	if revision.MatchString(local) {
		branch := map[string]string{"omz": "master", "lazy": "stable", "lazyvim": "stable"}[id]
		if branch == "" {
			return ""
		}
		base := "https://api.github.com/repos/" + repo
		var head struct{ SHA string }
		if !readFeed(base+"/commits/"+branch, &head) || !revision.MatchString(head.SHA) {
			return ""
		}
		if head.SHA == local {
			return local
		}
		// GitHub includes potentially large file diffs on the first page only.
		var result struct{ Status string }
		if !readFeed(base+"/compare/"+local+"..."+head.SHA+"?per_page=1&page=2", &result) {
			return ""
		}
		switch result.Status {
		case "behind", "identical":
			return local
		case "ahead":
			return head.SHA
		}
		return ""
	}
	var v string
	switch {
	case id == "posh-git":
		v = latestPoshGit()
	case id == "rex":
		channel := "stable"
		if strings.Contains(local, "-preview.") {
			channel = "preview"
		}
		if strings.Contains(local, "-snapshot.") {
			channel = "snapshot"
		}
		var feed struct{ Version, Channel string }
		if !readFeed("https://blob.superlogical.com/api/releases/rex/"+channel, &feed) || feed.Channel != channel {
			return ""
		}
		v = feed.Version
	case id == "git" && runtime.GOOS == "windows":
		v = strings.TrimPrefix(latestTag("git-for-windows/git"), "v")
		if v == "" || !strings.Contains(v, ".windows.") || installedVersion(id, v) != v {
			return ""
		}
		return v
	case id == "git" || id == "zsh":
		var feed struct{ Versions struct{ Stable string } }
		if !readFeed("https://formulae.brew.sh/api/formula/"+id+".json", &feed) {
			return ""
		}
		v = feed.Versions.Stable
	case repo != "":
		v = strings.TrimPrefix(latestTag(repo), "v")
		if id == "tig" {
			v = strings.TrimPrefix(v, "tig-")
		}
		if id == "swift" {
			v = strings.TrimSuffix(strings.TrimPrefix(v, "swift-"), "-RELEASE")
		}
	}
	if !semver.IsValid("v"+v) || (id != "rex" && semver.Prerelease("v"+v) != "") {
		return ""
	}
	return v
}

func checkTool(id, local string, old ToolVersion, lookup func(string, string) string) ToolVersion {
	v := ToolVersion{Installed: local}
	if local == "" {
		return v
	}
	if latest := lookup(id, local); latest != "" {
		v.Latest, v.Checked = latest, time.Now()
	} else if old.Installed == local && !old.Checked.IsZero() {
		v.Latest, v.Checked, v.Cached = old.Latest, old.Checked, true
	}
	return v
}

func (r *Report) inspectTools(paths map[string]string, command string) {
	live := command == "status" || command == "update"
	cacheName := r.Manifest.Name + "-versions.json"
	var old map[string]ToolVersion
	if live {
		_ = readJSON(cacheName, &old)
	}
	r.Versions = map[string]ToolVersion{}
	if command == "doctor" {
		r.Diagnostics = &Diagnostics{}
	}
	type result struct {
		id string
		v  ToolVersion
	}
	results := make(chan result)
	slots := make(chan struct{}, 6)
	pending := 0
	for id, t := range r.Manifest.Tools {
		if !r.Found[id] {
			continue
		}
		r.Versions[id] = ToolVersion{}
		if t.Provider != "psgallery" && ((binaries[id] == "" && paths[id] == "") || t.Command != binaries[id]) {
			continue
		}
		pending++
		go func() {
			slots <- struct{}{}
			local := localVersion(id, paths[id])
			v := ToolVersion{Installed: local}
			if r.OS == "windows" && id == "tig" && windowsPackage(id, t) == gitTig && r.owner(id).Problem == "" {
				v.Bundled = true
			} else if live {
				v = checkTool(id, local, old[id], remoteVersion)
			}
			if command == "doctor" && local != "" {
				switch id {
				case "git":
					r.Diagnostics.GitName = gitField("user.name")
					r.Diagnostics.GitEmail = gitField("user.email")
				case "gh":
					r.Diagnostics.GitHub = githubAuth()
				}
			}
			<-slots
			results <- result{id, v}
		}()
	}
	for range pending {
		res := <-results
		r.Versions[res.id] = res.v
	}
	if live {
		// Keep failed checks for later retries, including temporarily absent tools.
		if old == nil {
			old = map[string]ToolVersion{}
		}
		for id, v := range r.Versions {
			if !v.Checked.IsZero() && !v.Cached {
				old[id] = v
			}
		}
		if len(old) > 0 {
			_ = saveJSON(cacheName, old)
		}
	}
}

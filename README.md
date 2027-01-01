# Rig

Manage a developer environment on this machine or another machine connected through Rex.

**Phase 1** installs and updates Rig itself. You can explore detected tools, choose an environment and save selections. Rig doesn't install other tools, modify Git settings, link configuration files or sync changes yet.

## Install Rig

Choose one command. No Go, Git, Homebrew or Rex required. The installers download the latest stable GitHub release for x86-64 or ARM64, verify its SHA-256 checksum and check the executable version.

### macOS and Linux

Run in a terminal with curl and either shasum or sha256sum.

```sh
curl -fsSL https://raw.githubusercontent.com/shaps80/rig/main/install/install.sh | sh
```

### Windows

Run in PowerShell.

```powershell
irm https://raw.githubusercontent.com/shaps80/rig/main/install/install.ps1 | iex
```

Review the [shell](install/install.sh) or [PowerShell](install/install.ps1) installer before running. Both install into `~/.local/bin` and refuse to overwrite an existing executable. If needed, the installer adds the directory to your user PATH for future sessions. Fish users get a command to run. Use the full path printed by the installer in your current terminal if needed.

## Get started

```sh
rig install
```

Choose a machine, then use ↑/↓ to move, Space to toggle tools, Enter to save or Esc to cancel. Supported tools start selected. Required dependencies stay locked until you deselect every parent requiring them. You can keep an unlocked dependency on its own. Deselecting never uninstalls anything.

| Command | What works today |
| --- | --- |
| `rig install` | Review and save tool choices for one machine. Bootstrap Rig there if missing. |
| `rig install --silent` | Save existing choices or initial defaults without prompting. Defaults to local. |
| `rig tools` | List tools, descriptions, platform support and detection results. |
| `rig status` | Check Rig's latest version, new tools and missing dependencies. |
| `rig doctor` | Validate the manifest and check selected dependencies. |
| `rig update` | Review a Rig update and tool selections. |
| `rig update self` | Check and update only the Rig executable, with approval. |
| `rig sync` | Preview the dependency check. No files are synchronized. |
| `rig --version` | Print the installed Rig version. |

Detection uses executable lookup and conventional locations for LazyVim, lazy.nvim and Oh My Zsh. Results reflect the target process's PATH. Full diagnostics, per-tool version checks and package installation come later.

## Connected machines

With Rex running, Rig reads the current labels from `rex hosts --json`. Select a machine interactively or pass its label. Use `local` to bypass discovery. Without a terminal or other machines, the default is **This Machine**.

```sh
rig install "My Laptop"
rig status all
rig tools local
rig update self all
```

Replace `My Laptop` with a connected Rex host. Rig uses temporary Rex sessions for the requested commands. The target downloads its own build over HTTPS and saves its own selections. Only `install` bootstraps a missing Rig. It accepts one target at a time. Other environment commands accept `all` and continue past unreachable machines. Approve updates separately for each target.

## Manifest and state

The binary includes [rig.toml](rig.toml). To try your own, copy it to `~/.config/rig/rig.toml` on the target. The manifest is read on each run. A minimal environment looks like this.

```toml
schema = 1
name = "myenv"

[tools.git]
name = "Git"
description = "Version control"
command = "git"

[tools.tig]
name = "Tig"
description = "Interactive Git browser"
command = "tig"
dependencies = ["git"]
config = "tig"
providers = { darwin = "brew:tig", linux = "apt:tig" }
```

Tool IDs are unique within the manifest. Dependencies reference IDs. Missing IDs and cycles are errors. Use `platforms = ["darwin", "linux", "windows"]` to restrict support. The optional config and provider fields describe future installation behaviour.

Machine-local choices live in `~/.local/state/rig/<name>-selections.json`. New tools in an existing environment await review. Rig respects XDG_CONFIG_HOME and XDG_STATE_HOME. Set RIG_BIN_DIR for an isolated bootstrap without PATH edits. Remote commands expect the standard installation location.

Status and update always try a live release check. Offline results show the last successful check or an unknown version. Other environment commands use a background check at most once a day. Set RIG_NO_UPDATE_CHECK=1 to disable incidental checks or NO_COLOR=1 to disable colour.

## Development

```sh
go test ./...
go vet ./...
go run . tools local
./scripts/build v0.1.0
```

The release script creates six executables and checksums.txt in dist/. Publish them together on a stable GitHub release. Use patch increments during development.

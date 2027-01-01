# Rig

Check installed versions, find updates and manage tool selections across your machines.

## Install Rig

### macOS and Linux

```sh
curl -fsSL https://raw.githubusercontent.com/shaps80/rig/main/install/install.sh | sh
```

### Windows PowerShell

```powershell
irm https://raw.githubusercontent.com/shaps80/rig/main/install/install.ps1 | iex
```

## Get started

Run `rig` for an overview and a live update check, or start by choosing your tools.

```sh
rig install
```

Choose a machine, then use ↑/↓ to move, Space to toggle, Enter to save or Esc to cancel. Rig groups installed and unsupported tools above the list. Shared dependencies appear once. Highlight a dimmed checkbox to see which selections require it.

### Dry run

```sh
rig install --dryrun
```

Save your choices and download missing packages in dependency order. Rig uses Homebrew, APT or WinGet on the selected machine and skips tools that are already installed. It reports missing package managers and tools without a configured package. Downloads leave installed software, configuration files and management preferences unchanged.

Downloads stay in `~/.local/state/rig/dryrun/` on the target. You can delete this directory after the run to reclaim space. Selections are stored separately. Without a terminal, the dry run uses saved choices or the initial defaults.

### Manage existing tools

```sh
rig tools manage
```

Check a tool to select its entire dependency tree. A dimmed checkmark means the tool is required. Deselect every parent that needs it before toggling it independently. Unlocked tools stay checked until you deselect them.

Installation choices and management preferences are saved separately on each machine. Saving preferences leaves installed software unchanged. Use `rig tools` to see which tools are installed and which Rig manages.

| Command | Description |
| --- | --- |
| `rig install` | Review and save tool choices for one machine. Install Rig there if needed. |
| `rig install --dryrun` | Save choices and download missing packages without installing them. |
| `rig tools` | Show installed versions, management status and tool descriptions. |
| `rig tools manage` | Choose which tools Rig manages. |
| `rig status` | Check for Rig and tool updates, new tools and missing dependencies. |
| `rig doctor` | Validate the manifest, check dependencies and inspect Git identity and GitHub sign-in. |
| `rig update` | Update Rig and review tool selections and available releases. |
| `rig update self` | Update only the Rig executable. |
| `rig sync` | Check whether dependencies are ready for sync. |
| `rig --version` | Print the installed Rig version. |

## Version checks

`rig tools` reads installed versions on the selected machine. Rig looks for executables on its PATH and checks the local repositories for LazyVim, lazy.nvim and Oh My Zsh. Untagged checkouts show a short commit ID.

`rig status` checks installed tools against published releases, including tools you manage yourself. Rex follows the installed release channel. Git and Zsh use Homebrew's stable versions on macOS and Linux. Git on Windows uses Git for Windows releases. Your package manager may offer a different version.

Each machine caches successful checks separately. If a source is unreachable, Rig shows the last result for the same installed version or marks the check unavailable. Checking for updates leaves installed tools unchanged.

`rig doctor` shows the global Git author name and email and checks GitHub CLI sign-in for github.com. These details appear in the report and are excluded from the version cache.

## Connected machines

Rig discovers connected machines through Rex. Select a machine interactively or pass its label. Use `local` to bypass discovery. Without a terminal or other machines, the default is **This Machine**.

```sh
rig install "My Laptop"
rig status all
rig tools local
rig update self all
```

Replace `My Laptop` with a connected Rex host. Rig uses temporary Rex sessions for the requested commands. The target downloads its own build over HTTPS and saves its own selections. Only `install` bootstraps a missing Rig. A remote dry run requires Rig on the target. It accepts one target at a time. Other environment commands accept `all` and continue past unreachable machines. Both `rig update` and `rig update self` apply available Rig updates on the selected machines without further confirmation.

## Manifest and state

The binary includes [rig.toml](rig.toml). To try your own, copy it to `~/.config/rig/rig.toml` on the target. The manifest is read on each run. A minimal environment looks like this.

```toml
schema = 1
name = "myenv"

[tools.git]
name = "Git"
description = "Version control"
command = "git"
providers = { darwin = "brew:git", linux = "apt:git", windows = "winget:Git.Git" }

[tools.tig]
name = "Tig"
description = "Interactive Git browser"
command = "tig"
providers = { darwin = "brew:tig", linux = "apt:tig" }
dependencies = ["git"]
```

Tool IDs are unique within the manifest. Dependencies reference IDs. Missing IDs and cycles are errors. Use `platforms = ["darwin", "linux", "windows"]` to restrict support. Version checks use the built-in tool IDs and their standard commands. Rig checks whether custom commands exist without running them.

Rig stores installation choices and management preferences under `~/.local/state/rig/` for each environment. New tools in an existing environment await review. Rig respects XDG_CONFIG_HOME and XDG_STATE_HOME. Set RIG_BIN_DIR for an isolated bootstrap without PATH edits. Remote commands expect the standard installation location.

Status, doctor and update always check for a new Rig release. Other environment commands check for Rig updates in the background at most once a day. Set RIG_NO_UPDATE_CHECK=1 to disable incidental checks or NO_COLOR=1 to disable colour.

## Development

```sh
go test ./...
go vet ./...
go run . tools local
./scripts/build v0.1.0
```

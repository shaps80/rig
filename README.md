# Rig

Discover installed tools, check dependencies and save tool selections for each machine.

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

### Manage existing tools

```sh
rig tools manage
```

Check a tool to select it and its dependencies for management. You can uncheck an installed dependency such as Git to keep it unmanaged. Unchecking a parent leaves its dependencies selected so you can manage them independently. Missing dependencies stay locked while a selected tool needs them.

Installation choices and management preferences are saved separately on each machine. Saving preferences leaves installed software unchanged. Use `rig tools` to see which tools are installed and which Rig manages.

| Command | Description |
| --- | --- |
| `rig install` | Review and save tool choices for one machine. Install Rig there if needed. |
| `rig install --silent` | Save existing choices or initial defaults without prompting. Defaults to local. |
| `rig tools` | List tools, descriptions, platform support and detection results. |
| `rig tools manage` | Choose which tools Rig manages. |
| `rig status` | Check Rig's latest version, new tools and missing dependencies. |
| `rig doctor` | Validate the manifest and check selected dependencies. |
| `rig update` | Review a Rig update and tool selections. |
| `rig update self` | Check and update only the Rig executable, with approval. |
| `rig sync` | Check whether dependencies are ready for sync. |
| `rig --version` | Print the installed Rig version. |

Detection uses executable lookup and conventional locations for LazyVim, lazy.nvim and Oh My Zsh. Results reflect the target process's PATH.

## Connected machines

Rig discovers connected machines through Rex. Select a machine interactively or pass its label. Use `local` to bypass discovery. Without a terminal or other machines, the default is **This Machine**.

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
```

Tool IDs are unique within the manifest. Dependencies reference IDs. Missing IDs and cycles are errors. Use `platforms = ["darwin", "linux", "windows"]` to restrict support.

Rig stores installation choices and management preferences under `~/.local/state/rig/` for each environment. New tools in an existing environment await review. Rig respects XDG_CONFIG_HOME and XDG_STATE_HOME. Set RIG_BIN_DIR for an isolated bootstrap without PATH edits. Remote commands expect the standard installation location.

Status and update always try a live release check. Offline results show the last successful check or an unknown version. Other environment commands use a background check at most once a day. Set RIG_NO_UPDATE_CHECK=1 to disable incidental checks or NO_COLOR=1 to disable colour.

## Development

```sh
go test ./...
go vet ./...
go run . tools local
./scripts/build v0.1.0
```

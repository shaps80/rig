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

Choose a machine, then use ↑/↓ to move and Space to toggle tools. Press Enter to apply your choices or Esc to cancel. Rig installs missing tools and takes over updates for selected installations it recognises. Unchecking a tool stops management and leaves it installed. Highlight a dimmed checkbox to see which tools require it.

Rig uses the target machine’s package manager. Install Homebrew on macOS, WinGet on Windows or APT on Debian and Ubuntu. APT needs administrator access through root or non-interactive sudo. Tools without an available provider start unchecked.

Rig installs dependencies first and verifies each new tool before marking it as managed. If an install fails, dependent tools are skipped and unrelated installs continue. Run `rig install` again to retry missing tools.

The default environment installs Neovim through the platform package manager. Your Neovim configuration handles LazyVim, lazy.nvim and plugins.

### Windows

Rig installs fd and ripgrep from their official releases into `~/.local/bin`. It verifies each ZIP’s SHA-256 digest before extracting the executable. Existing WinGet installations continue to use WinGet.

Rig installs C3 from the official x64 or ARM64 release ZIP, verifies its SHA-256 digest and adds `~/.local/share/rig/c3` to your user PATH. Open a new terminal to use `c3c`. Existing C3 installations from other sources stay unmanaged.

Select Oh My Posh for a custom prompt and posh-git for Git completions. Both use PowerShell 7. Rig installs PowerShell and Oh My Posh through WinGet and installs posh-git for the current user from PowerShell Gallery.

With PowerShell installed, `rig sync` backs up and links the listed `config/powershell` files from your environment into your PowerShell 7 folder under Documents. Modules and other profiles stay local. Open a new PowerShell pane to load the changes.

Selecting tig also selects Git for Windows. Rig uses the bundled tig executable and creates `~/.local/bin/tig.cmd` if needed. Git updates include tig.

### Oh My Zsh

On macOS and Linux, select Oh My Zsh in `rig install` to install it or adopt an existing official Git checkout. Rig checks `$ZSH` when it is an absolute path and otherwise uses `~/.oh-my-zsh`. The installer keeps your login shell and existing `.zshrc`. It creates a starter file only if one is missing.

`rig update` fast-forwards the official `master` branch. Tracked edits, diverging history and conflicting local files stop the update. Your Git remote and custom themes stay in place.

### Manage tools

Check a tool to select its entire dependency tree. A dimmed checkmark means the tool is required. Deselect every parent that needs it before toggling it independently. Unlocked tools stay checked until you deselect them.

Highlight a tool to check its provider. A `[!]` marks a selection Rig cannot manage. Press Enter to jump to the first issue. Clear those choices before applying, or press Esc to cancel. On macOS, choosing Homebrew for system Git or Zsh leaves Apple’s copy in place. Rig uses Swiftly for toolchains already selected through Swiftly.

`rig update` applies managed updates immediately, including when output is redirected. Use `rig status` to check releases first. The package manager’s available version can lag behind upstream. Package managers may also update dependencies.

If Rig cannot identify a provider, it reports the executable path and leaves that installation untouched. Unrelated updates continue. After removing an unmanaged copy yourself, run `rig install` to install the configured package.

Rig remembers your choices on each machine. Run `rig install` again to change them. Use `rig tools` to see which tools are installed and which Rig manages.

| Command | Description |
| --- | --- |
| `rig install` | Install and manage tools on one machine. Install Rig there if needed. |
| `rig tools` | Show installed versions, management status and tool descriptions. |
| `rig status` | Check for Rig and tool updates, new tools and missing dependencies. |
| `rig doctor` | Validate the manifest, check dependencies and inspect Git identity and GitHub sign-in. |
| `rig update` | Update Rig and managed tools. |
| `rig update self` | Update only the Rig executable. |
| `rig sync` | Sync configuration with your environment repository. |
| `rig restore` | Restore a configuration backup on the selected machine. |
| `rig --version` | Print the installed Rig version. |

## Sync configuration

Run `rig sync` and enter the GitHub repository you trust as `owner/repo`, an HTTPS URL or an SSH URL. For private repositories, sign in with `gh auth login` or configure Git access on the target machine first. Rig remembers the repository and its default branch on that machine.

The repository must already contain configuration directories. Rig links directories for installed tools listed in the local manifest. The default mappings are `config/nvim`, `config/tig` and `config/zsh` to the corresponding folders under `~/.config`. Rig respects `XDG_CONFIG_HOME`. On Windows, Neovim defaults to `%LOCALAPPDATA%\nvim`. Creating symbolic links on Windows may require Developer Mode.

The manifest’s top-level `files` list selects individual files under `config/`. It includes settings for btop, cmux, GitHub CLI, Git, htop, Rex and Zed. Rig links each listed file present in the repository, including settings for apps managed outside Rig. Other files in the same directory stay on the machine. If an app saves by replacing a link, the next sync lets you review the edit before pushing it and restoring the link.

If the Zsh configuration includes `.zshenv` and `.zshrc`, Rig also backs up `~/.zshenv` and links it to the synced `zsh/.zshenv`. Set `ZDOTDIR` there to load the other startup files from the same folder. Open a new login shell after syncing or restoring shell settings.

Rig keeps the checkout under `~/.local/state/rigenv`. Edits through the links appear in Git. On the next sync, review the changed paths and choose **Commit and push** or **Skip**. Put machine-specific files and secrets in your repository’s `.gitignore` before syncing. Rig stops on staged changes, divergent history or changes outside the mapped folders. If you skip or sync fails, Rig shows the checkout path.

## Restore configuration

Before replacing configuration, Rig saves a local snapshot in `~/.local/state/rig/backups`. Set `XDG_STATE_HOME` to change the state root. Backups stay on the machine until you delete them.

Run `rig restore`, select a date and press Enter. Restoring replaces the backed-up paths, removes paths that were absent and leaves tool versions alone. It does not create a new backup. A previously linked folder returns as ordinary files containing the saved version. Run `rig sync` to link it again.

## Version checks

`rig tools` reads installed versions on the selected machine. Rig looks for executables on its PATH and checks the local Oh My Zsh repository. Untagged checkouts show a short commit ID.

`rig status` checks installed tools against published releases, including tools you manage yourself. Git and Zsh use Homebrew's stable versions on macOS and Linux. Git on Windows uses Git for Windows releases. Your package manager may offer a different version.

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

Replace `My Laptop` with a connected Rex host. Rig uses temporary Rex sessions for the requested commands. The target downloads its own build over HTTPS and saves its own selections. Only `install` bootstraps a missing Rig. It accepts one target at a time. Other environment commands accept `all` and continue past unreachable machines. Both `rig update` and `rig update self` apply available Rig updates on the selected machines without further confirmation.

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

[tools.zsh]
name = "Zsh"
command = "zsh"
description = "Interactive shell"
platforms = ["darwin", "linux"]
providers = { darwin = "brew:zsh", linux = "apt:zsh" }

[tools.omz]
name = "Oh My Zsh"
description = "Shell plugins and themes"
provider = "omz"
dependencies = ["zsh", "git"]
platforms = ["darwin", "linux"]
```

`provider = "omz"` selects the install and update scripts embedded in Rig for Oh My Zsh.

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

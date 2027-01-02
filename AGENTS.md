## User-facing copy

Write every README, help screen, prompt, diagnostic, installer message and release note as finished product copy. Describe only what users can do in the current release. Keep development phases, testing notes, implementation rationale, discarded alternatives and roadmap commentary out of user-facing text. Include instructions only where the user needs to act. Review the rendered output before publishing.

## CLI conventions

During early development, remove retired commands and their worker handling when changing the CLI. Omit compatibility aliases and migration messages unless explicitly requested.

Use the closest existing command as the reference. Extend shared renderers when a pattern changes and check every caller. Keep command-specific logic focused on the data and actions.

### Reports and messages

- Use `machineHeader` for local and remote reports. Keep the machine name bold, separate platform details with ` • ` (U+2022), and show freshness underneath. Dim live checks and show cached age in green.
- Follow `status` and `doctor` for reports. Pass section content to `showReport` so Rig version, the bold Environment heading and update guidance stay consistent.
- Indent output two spaces. Leave one blank line before and after human-readable command output and between sections. Separate machines with `divider`, dim and capped at 32 columns.
- Use `line`, `icon` and `paint` for status rows. Align icons in an unlabelled first column. Use terminal colours and preserve readable plain text with `NO_COLOR`, redirected output and dumb terminals.
- Reuse `toolState` for labels and symbols. Installed and Managed both get ✓. Disabled, optional and unsupported tools alone never warrant an update prompt.
- Keep confirmations short (`✓ Saved`). Avoid repeating the result or error. Put actionable guidance on its own line after a blank line, with only the command green inside single quotes.
- Follow `help.go` for help screens. Preserve the exact `rig --version` format used by installers and self-updates.

### Interactive menus

- Reuse `menu`, `keyHints` and `checklistFooter`. Default to This Machine in the machine picker. Keep the chevron dim. In single-select lists, use foreground for the active label and dim all other rows. Indent checkboxes with their dependency level.
- Selecting a parent selects its dependencies. Dim locked checkboxes and keep rows navigable so users can inspect why they are required. Prevent toggling until all requiring parents are deselected.
- Keep the footer visible as the list scrolls. Show the description, then state or lock reason, then a blank line before key hints. Use foreground arrows and lowercase key names with dim action labels.

- Reuse the progress display for slow tasks. Use a moving diamond for unknown totals and a fraction from 0 to 1 for measured progress. Keep the action heading short and separate the tool list from progress or completion with one blank line. Skip animation for redirected output.

### Verification

For CLI changes, update relevant output or interaction tests and inspect the rendered result at normal and narrow phone widths. Check plain text, multi-machine spacing, errors and keyboard navigation where applicable. Use temporary state for testing.

## Releases

Publish completed changes as patch releases during 0.1.x unless the user asks to hold a release. Check the latest published version, run the tests and vet, build all targets with `scripts/build`, verify checksums and publish the binaries and checksums together. Verify the published release. Leave real machine installations to the user.

## Development plan

### Phase 1 — Foundation

- Create shaps80/rig as a private repository initially.
- Implement the Go CLI, terminal styling and machine selection.
- Define the rig.toml schema and dependency model.
- Implement machine-local state and caching.

### Phase 2 — Read-only functionality

- rig tools
- rig status
- rig doctor
- Live version checks and offline fallback.
- Rex machine discovery and remote inspection.

### Phase 3 — Environment management

- rig install
- rig update
- rig update self
- rig sync
- rig restore
- Dependency validation, approvals and configuration linking.

#### Neovim and configuration sync

- Keep Neovim as the only editor selection. Install and update the `nvim` executable through the platform package manager.
- Link the environment’s `nvim` configuration through `rig sync`. Let that configuration bootstrap lazy.nvim, LazyVim and plugins when Neovim starts. Keep plugin management out of Rig’s tool list and package operations.
- On first sync, ask for the environment repository as `owner/repo` or a URL. Remember the repository and branch per machine. Use a dedicated checkout under `~/.local/state/rigenv`.
- Check dependencies before replacing configuration. Restrict Git changes to the configuration allowlist and respect ignore rules. Offer to commit and push local changes before pulling. Include the source machine in the commit message. On skip or failure, stop and show the checkout path.

#### Configuration backups and restore

- Before sync replaces configuration, save a timestamped snapshot on the target machine. Preserve the contents behind Rig-managed links so later checkout changes cannot alter the snapshot. Record absent paths so restore can reproduce the previous state. Stop if the backup fails.
- Retain snapshots indefinitely. Back up configuration only. Leave installed tools and versions to `rig update`.
- Use the shared machine picker for `rig restore`, followed by a newest-first single-select list under **Restore backup**. Show only the local date and time in each row. Use Go layout `02 Jan 2006  15:04` with a zero-padded day and two spaces before the 24-hour time. Keep snapshot identifiers separate from display labels.
- Enter restores the selected configuration snapshot. Esc cancels. Restoring does not create another backup.

#### Full-screen interface and automation

- Keep the current CLI and interactive behaviour until the full-screen terminal interface is ready.
- Build a keyboard-driven, full-screen app for managing machines, tools, installs, updates, diagnostics and configuration sync. Reuse the same planning, validation and execution logic across the app and CLI.
- Make CLI commands usable unattended by agents, with explicit inputs, predictable output and exit codes. Keep interactive decisions in the app.
- Defer `rig tools add` and `rig tools remove` until the full-screen workflow is designed. The add form has two fields, an executable command such as `nvim` or `tig` and a picker for the installation provider. Expose equivalent operations through the unattended CLI.

### Phase 4 — Your environment

- Create shaps80/rigenv.
- Migrate existing configurations, preserving Neovim's Git history.
- Cover the portable settings across `~/.config`, including applications outside the installer. Use exact file links for directories shared with credentials or app state. Keep the local manifest and the environment repository’s Git allowlist aligned.
- Keep Zsh startup files under `config/zsh`. Back up and link the single home entry point `~/.zshenv`. Keep history, caches, machine credentials, binaries, Codex data, skills and local share/state directories out of the environment repository.
- Define tool dependencies and installation providers.
- Replace nvim-sync once Rig has proven itself.

### Phase 5 — Distribution

- GitHub Releases and cross-platform builds.
- Bootstrap scripts for macOS, Linux and Windows.
- Public documentation.

I'd keep your current setup fully operational throughout development

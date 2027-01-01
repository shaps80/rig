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
- Dependency validation, approvals and configuration linking.

### Phase 4 — Your environment

- Create shaps80/rigenv.
- Migrate existing configurations, preserving Neovim's Git history.
- Define tool dependencies and installation providers.
- Replace nvim-sync once Rig has proven itself.

### Phase 5 — Distribution

- GitHub Releases and cross-platform builds.
- Bootstrap scripts for macOS, Linux and Windows.
- Public documentation.

I'd keep your current setup fully operational throughout development

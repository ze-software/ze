# Config CLI Command Schema (internal/plugins/config-cli)

Embeds and registers the `ze-config-cli-cmd`, `ze-config-artifact-cmd`, and `ze-config-utilities-cmd` YANG command schema modules for configuration inspection, diff, commit/rollback, detached artifact workspaces, and config utility commands. Does not implement the `ze config` handlers or artifact authority (`internal/component/config/cli`, `internal/component/config/artifact`).

## Primary design document (read first)

- `docs/architecture/config/yang-config-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-schema contracts |
| `ai/doors/config-yang.md` | Config YANG module conventions, schema linking, and compilation gates |
| `ai/doors/system-plugins.md` | Edge-tier command-schema plugin placement and removal-test boundaries |
| `docs/architecture/command-ownership.md` | Where command YANG modules live and what the removal test enforces |
| `docs/architecture/api/commands.md` | Command dispatch keys, pipe operations, and RPC bindings |
| `docs/architecture/storage-backends.md` | Artifact workspace and live config store contracts |
| `ai/digests/config-pipeline.md` | End-to-end configuration loading, commit, and reload flow |
| `ai/rules/config.md` | YANG schema authoring and help text rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Embeds and registers the config CLI, artifact workspace, and config utilities YANG command schema modules |

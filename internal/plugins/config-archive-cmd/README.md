# Config Archive Command Schema (internal/plugins/config-archive-cmd)

Embeds and registers the `ze-config-archive-cmd` YANG command schema module (`request config archive`) for saving snapshots of the running configuration to the config store. Does not implement the archive trigger RPC handler or archive destination writers (`internal/component/config/archive`).

## Primary design document (read first)

- `docs/architecture/config/yang-config-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-schema contracts |
| `ai/doors/config-yang.md` | Config YANG module conventions, compilation, and traps |
| `ai/doors/system-plugins.md` | Edge-tier command-schema plugin placement and removal-test boundaries |
| `docs/architecture/command-ownership.md` | Where command YANG modules live and what the removal test enforces |
| `docs/architecture/api/commands.md` | Command dispatch keys and RPC bindings |
| `docs/guide/config-archive.md` | Operator-facing configuration snapshot and archiving workflows |
| `ai/rules/config.md` | YANG schema authoring and help text rules |
| `ai/rules/plugins.md` | Plugin self-containment obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Embeds and registers the `ze-config-archive-cmd` YANG command schema module for `request config archive` |

# Config YANG Command Schema (internal/plugins/config-yang)

Embeds and registers the `ze-yang-cli-cmd` YANG command schema module (`show yang tree`, completion, and model documentation commands). Does not implement the YANG tree renderer or compiler (`internal/component/config/yang`, `internal/component/config/yang/cli`).

## Primary design document (read first)

- `docs/architecture/config/yang-config-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-schema contracts |
| `ai/doors/config-yang.md` | Config YANG module conventions, compilation, and verification gates |
| `ai/doors/system-plugins.md` | Edge-tier command-schema plugin placement and removal-test boundaries |
| `docs/architecture/command-ownership.md` | Where command YANG modules live and what the removal test enforces |
| `docs/architecture/api/commands.md` | Command dispatch keys and RPC bindings |
| `ai/rules/config.md` | YANG schema authoring and help text rules |
| `ai/rules/plugins.md` | Plugin self-containment obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Embeds and registers the `ze-yang-cli-cmd` YANG command schema module for `show yang` model inspection commands |

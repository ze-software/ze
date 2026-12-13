# Config Schema Command Schema (internal/plugins/config-schema)

Embeds and registers the `ze-schema-cli-cmd` YANG command schema module (`show schema list`, `show schema methods`, and related schema discovery commands). Does not implement the `ze schema` CLI handlers or runtime YANG schema registry (`internal/component/config/schema/cli`, `internal/component/config/yang`).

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
| `yang` | Embeds and registers the `ze-schema-cli-cmd` YANG command schema module for `show schema` discovery commands |

# Config Storage Command Schema (internal/plugins/config-storage)

Embeds and registers the `ze-storage-cli-cmd` YANG command schema module (`show data list`, `show data cat`, `show data check`, and related storage inspection commands). Does not implement the live config store, `zefs` format, or storage CLI handlers (`internal/component/config/storage`).

## Primary design document (read first)

- `docs/architecture/storage-backends.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-schema contracts |
| `ai/doors/config-yang.md` | Config YANG module conventions, storage ownership, and verification gates |
| `ai/doors/system-plugins.md` | Edge-tier command-schema plugin placement and removal-test boundaries |
| `docs/architecture/zefs-format.md` | On-disk `zefs` container format and storage key conventions |
| `docs/architecture/command-ownership.md` | Where command YANG modules live and what the removal test enforces |
| `docs/architecture/api/commands.md` | Command dispatch keys, `| limit` selectors, and RPC bindings |
| `ai/rules/config.md` | YANG schema authoring and help text rules |
| `ai/rules/plugins.md` | Plugin self-containment obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Embeds and registers the `ze-storage-cli-cmd` YANG command schema module for `show data` storage inspection commands |

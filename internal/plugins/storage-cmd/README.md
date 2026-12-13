# Storage Commands (`internal/plugins/storage-cmd`)

Owns the YANG command schema (`ze-storage-cmd.yang`) augmenting `/show` with `show storage smart` (`ze-storage:show-smart`). Does not implement SMART disk polling, sysfs discovery, or the `show storage smart` RPC handler (`internal/component/storage/`).

## Primary design document (read first)

- `docs/architecture/storage/smart-health.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, YANG schema, and single command registry contracts |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership boundaries, and command-contract gates |
| `docs/architecture/command-ownership.md` | Ownership split between command YANG schemas and component handlers |
| `docs/architecture/storage/README.md` | Storage health architecture directory index |
| `docs/architecture/api/commands.md` | Command registry, YANG RPC contracts, and answer shapes |
| `internal/component/storage/README.md` | Companion component owning SMART polling and the `show storage smart` handler |
| `ai/patterns/cli-command.md` | Layout and registration pattern for CLI commands |
| `ai/rules/plugins.md` | Plugin self-containment and command ownership obligations |

## Packages here

- `yang` -- Embeds and registers the compiled `ze-storage-cmd` YANG command schema module.

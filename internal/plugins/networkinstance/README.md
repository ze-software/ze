# Network Instance Plugin (`internal/plugins/networkinstance`)

Owns the `network-instance` system plugin: the YANG schemas for `network { instance <name> { ... } }` and `show network instance`, the config check that judges them, the `ze:reference "network-instance"` source, and the command handler. The names, tables and checks themselves are in `internal/core/networkinstance`, which other packages import. This plugin creates no device, table or rule, and named instances are refused.

## Primary design document (read first)

- `docs/architecture/cli/command-namespacing.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and YANG config transaction contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields and startup stages |
| `docs/architecture/config/yang-config-design.md` | YANG constraints, references, and where a validator runs |
| `docs/architecture/api/commands.md` | Command shapes, `\| limit` keys, and default selectors |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |

## Packages here

- `.` -- `network-instance` plugin registration, config tree validator, reference source, and `show network instance`.
- `yang` -- Embeds and registers `ze-network-instance-conf`, which exports the `network-instance-name` type, and `ze-network-instance-cmd`.

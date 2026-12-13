# System Update Command Plugin (`internal/plugins/update-cmd`)

Owns the system update and firmware CLI/RPC handlers (`cmd`) and YANG schemas (`yang`): `show system update`, `show system update history`, firmware check/install/rollback RPCs, and the standalone and daemon-managed signed release update HTTP server (`serve.go`, `serve_daemon.go`). Does not own the core self-updater state machine, manifest signature verification, or backend implementations (`internal/component/config/system/`, `internal/appliance/`).

## Primary design document (read first)

- `docs/architecture/appliance/self-update.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, single command registry, and user-facing error contracts |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership boundaries, and command-contract gates |
| `docs/architecture/config/system-update.md` | Update backend architecture (`system.UpdateBackend`, version checker vs self-updater) |
| `docs/architecture/api/commands.md` | Builtin RPC registration, answer shapes, and column ordering |
| `docs/architecture/cli/command-verbs.md` | Command verb grammar for `show`, `update`, and `serve` operations |
| `docs/architecture/command-ownership.md` | Command self-containment and removal-test requirements |
| `docs/guide/self-update.md` | Operator workflow for checking, serving, and applying signed updates |
| `ai/patterns/cli-command.md` | Registration pattern for daemon RPCs and YANG command schemas |
| `ai/rules/cli.md` | CLI output data contracts and operator-facing refusals |

## Packages here

- `cmd` -- Registers and implements `show system update`, update history, firmware check/apply RPC handlers, and the standalone/daemon signed update HTTP server.
- `yang` -- Embeds and registers the compiled `ze-update-api`, `ze-update-firmware-cmd`, `ze-update-serve-cmd`, and `ze-update-show-cmd` YANG schema modules.

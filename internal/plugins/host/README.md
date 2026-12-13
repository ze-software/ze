# Host Offline Fallback Plugin (`internal/plugins/host`)

Owns the offline data fallbacks for `show host` (reading host hardware inventory directly from sysfs/procfs with the same lazy hardware tree and pipe semantics as the daemon) and `show host trend` (reporting that live trend history requires the daemon). Does not own the hardware detection library (`internal/component/host/`) or the daemon host RPC handlers and YANG schemas (`internal/plugins/host-cmd/`).

## Primary design document (read first)

- `docs/architecture/host/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and command contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries and command ownership rules |
| `docs/architecture/host/inventory.md` | Shared lazy hardware tree and offline/online `show host` parity |
| `docs/architecture/host/observability.md` | Host trend monitor contract and why `show host trend` requires the daemon |
| `docs/architecture/api/commands.md` | Offline data fallbacks (`MustRegisterOfflineDataFallback`) and pipe routing |
| `docs/architecture/cli/output-and-pipes.md` | Pipe operators (`| cpu`, `| nics`, `| status`, `| summary`, `| json`) |
| `ai/rules/cli.md` | Offline fallback error text and structured output contracts |

## Packages here

- `.` -- Offline data fallbacks for `show host` and `show host trend` (`host.go`, `trend_offline.go`, `register.go`).

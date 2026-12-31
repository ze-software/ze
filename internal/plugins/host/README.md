# Host Offline Fallback Plugin (`internal/plugins/host`)

Owns the offline data fallbacks for `show host` (reading host hardware inventory directly from sysfs/procfs with the same lazy hardware tree and pipe semantics as the daemon), `show system kernel` (the kernel audit), `show host trend` (reporting that live trend history requires the daemon), and `show system kernel log` (reporting that the daemon reads the log). Does not own the hardware detection library (`internal/component/host/`) or the daemon host RPC handlers and YANG schemas (`internal/plugins/host-cmd/`).

## Primary design document (read first)

- `docs/architecture/host/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and command contracts |
| `docs/architecture/host/inventory.md` | Shared lazy hardware tree and offline/online `show host` parity |
| `docs/architecture/host/observability.md` | Host trend monitor contract and why `show host trend` requires the daemon |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Why `show system kernel log` requires the daemon |
| `docs/architecture/api/commands.md` | Offline data fallbacks (`MustRegisterOfflineDataFallback`) and pipe routing |
| `docs/architecture/cli/output-and-pipes.md` | Pipe operators (`| cpu`, `| nics`, `| status`, `| summary`, `| json`) |
| `ai/rules/cli.md` | Offline fallback error text and structured output contracts |

## Packages here

- `.` -- Offline data fallbacks for `show host`, `show host trend`, `show system kernel` and `show system kernel log` (`host.go`, `trend_offline.go`, `kernel_audit.go`, `kernel_log_offline.go`, `register.go`).

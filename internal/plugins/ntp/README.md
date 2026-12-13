# NTP Client Plugin (internal/plugins/ntp)

Implements Ze's lightweight NTP client plugin: queries configured or DHCP-discovered (option 42) NTP servers, steps or slews the system clock and hardware RTC on Linux, persists last-known time in the daemon's managed state store via SDK state RPCs, and exposes `show system ntp` status and `ze doctor` checks. Does not own the DHCP client (`internal/component/iface/`) or daemon state-store backend (`internal/core/statestore/`).

## Primary design document (read first)

`docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, SDK `StateGet`/`StatePut` persistence, and compile-tag (`ze_ntp`) contracts |
| `ai/doors/system-plugins.md` | System-plugin boundaries, NTP sync trap, nil-config guard trap, and smoke checks |
| `docs/architecture/api/process-protocol.md` | Persistent runtime state RPCs and plugin event subscriptions |
| `docs/architecture/api/commands.md` | `show system ntp` command registration and answer shapes |
| `docs/architecture/config/transaction-protocol.md` | Config verify/apply/rollback handling for NTP server changes |
| `docs/architecture/doctor-and-health-checks.md` | Doctor checks and diagnostic codes (`ntp`) |
| `ai/rules/platform-linux.md` | Linux-only clock/RTC calls and non-Linux stubs |
| `ai/rules/plugins.md` | Pure plugin declarations and process-boundary rules |

## Packages here

- `.` -- NTP client plugin registration, sync worker, server/DHCP-option-42 selection, Linux/other clock and RTC adjustment, SDK state persistence, doctor checks, and `show system ntp` handlers.
- `events` -- Event constants for the `"system"` NTP event namespace.
- `yang` -- Embedded compiled YANG command (`ze-ntp-cmd.yang`) and configuration (`ze-ntp-conf.yang`) schemas for NTP.

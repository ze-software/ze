# Sysctl (internal/component/sysctl)

Owns Ze's centralized kernel tunable plugin: three-layer value precedence (`config` > `transient` > `default`), EventBus-based plugin default claims and withdrawal, the call that sets such a default and returns the error (`default_now.go`), platform read/write backends (`/proc/sys` on Linux, `sysctlbyname` on Darwin), managed-key reapplication across propagating kernel tunables, clean-stop restoration of original kernel values, settings that wait for the network interface of their key, kernel values that have two names, `show sysctl`/`set sysctl` and offline `ze sysctl` commands, and the `/proc/sys` doctor check. Does not own the known-keys registry, built-in tunable profiles, conflict table, write-guard registry, or the registry of that call (`internal/core/sysctl`).

## Primary design document (read first)

- `docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and component contracts |
| `docs/architecture/core-design.md` | Section 16 documents sysctl three-layer precedence, propagation, profiles, and write guards |
| `docs/architecture/api/process-protocol.md` | EventBus event wire protocol for `sysctl` default/set/applied messages |
| `docs/architecture/api/commands.md` | YANG command registration and dispatch for `show sysctl` and `set sysctl` |
| `docs/architecture/cli/output-and-pipes.md` | `show sysctl` subject narrowing via `\| limit` pipe filters |
| `docs/architecture/config/transaction-protocol.md` | Stream-based verify, apply, and rollback config transaction semantics |
| `docs/architecture/doctor-and-health-checks.md` | `/proc/sys` readiness probe and diagnostic code registration |
| `docs/guide/configuration.md` | Operator `sysctl { setting ... }` configuration syntax and behavior |
| `features/kernel-tunable-management.md` | Feature contract for three-layer precedence, profiles, and CLI verbs |
| `ai/patterns/registration.md` | Plugin, command, and doctor check registration patterns |
| `ai/rules/platform-linux.md` | Linux-only `/proc/sys` backend and build-tag pairing rules |

## Packages here

- `.` (`internal/component/sysctl`) -- Three-layer sysctl store, plugin lifecycle, EventBus default/transient handlers, platform backends (`backend_linux.go`, `backend_darwin.go`, `backend_other.go`), `show`/`set` command handlers, the worker that gives a new interface its values (`devices.go`, `waiting.go`), the two names of one kernel value (`names.go`), the write to the kernel (`write.go`), the problems that it reports (`problems.go`, with their codes in `register_doctor_codes.go`), and `/proc/sys` doctor check
- `cli` -- Offline `ze sysctl` subcommand for listing, describing, and setting kernel tunables without a running daemon
- `events` -- Leaf event namespace (`sysctl`) and event-type constants (`default`, `set`, `applied`, `show-request`, `clear-source-defaults`) safe for any plugin to import
- `yang` -- Compiled `ze-sysctl-conf.yang` and `ze-sysctl-cmd.yang` schema registrations

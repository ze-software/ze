# Central CLI Verb Packages (internal/component/cmd)

Owns the generic, unowned top-level CLI verb shells and engine-level built-in RPC handlers (`clear`, `delete`, `log`, `metrics`, `monitor`, `set`, `show`, `subscribe`, `update`) along with their YANG command and API schema modules. Must not own or special-case protocol- or plugin-specific subcommands, which live in their owning component or plugin packages and augment these verb roots via YANG.

## Primary design document (read first)

- `docs/architecture/command-ownership.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Registration-over-enumeration and single command registry contracts |
| `ai/doors/commands-cli.md` | Command ownership boundaries, removal-test rules, and CLI verification gates |
| `docs/architecture/api/commands.md` | Dispatch keys, handler answer shapes, pipe support, and help texts |
| `docs/architecture/cli/command-verbs.md` | Operator contract for each top-level CLI verb |
| `docs/architecture/cli/command-namespacing.md` | Keyword path rooting and prohibition of daemon `--flags` |
| `docs/architecture/diagnostics/production-diagnostics.md` | Engine-owned diagnostic show handlers (`triage`, `trace`, `drift`, `watchdog`, `bad-packets`, `reload`) |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Process-level show handlers (`fd`, `goroutines`, `memory-map`, `profile`, `sockets`) |
| `ai/patterns/cli-command.md` | Files and registrations required when adding a command |
| `ai/rules/cli.md` | CLI grammar rules R1–R9, structured `ResponseData`, and output rules |
| `ai/rules/plugins.md` | Self-containment and folder-test requirements |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `clear` | Generic unowned `clear` verb shell; domain-specific clear handlers live in their owning components |
| `clear/yang` | Compiled YANG schema for the generic `clear` command root |
| `delete` | Top-level `delete` verb RPC registration |
| `delete/yang` | Compiled YANG command and API schemas for `delete` |
| `log` | Engine-side `log` command handlers for runtime log level inspection and updates |
| `log/yang` | Compiled YANG command and API schemas for `log` |
| `metrics` | Engine-side `metrics` command handlers for listing and showing registered metrics |
| `metrics/yang` | Compiled YANG command and API schemas for `metrics` |
| `monitor` | Generic unowned `monitor` verb root with no domain handlers |
| `monitor/yang` | Compiled YANG schema for the generic `monitor` command root |
| `set` | Top-level `set` verb RPC registration |
| `set/yang` | Compiled YANG command and API schemas for `set` |
| `show` | Engine-side `show` verb handlers (version, system, audit, reload status/history, triage, trace, drift, watchdog, bad-packets, and procfs/runtime inspection) |
| `show/yang` | Compiled YANG command and API schemas for `show` |
| `subscribe` | Event subscription command RPC handlers |
| `subscribe/yang` | Compiled YANG command and API schemas for `subscribe` |
| `update` | Top-level `update` verb RPC registration for refreshing external datasets |
| `update/yang` | Compiled YANG command and API schemas for `update` |

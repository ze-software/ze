# Host Command Plugin (`internal/plugins/host-cmd`)

Owns the daemon RPC command handlers and YANG command schemas for host operations: `show host`, `show host trend`, `show kernel log`, `set host file-descriptors`, `request host storage grow`, and fleet host sample reporting. Does not own the hardware detector or trend monitor (`internal/component/host/`) or the offline `show host` fallback (`internal/plugins/host/`).

## Primary design document (read first)

- `docs/architecture/host/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and command contracts |
| `ai/doors/system-plugins.md` | Command-only `*-cmd` plugin rules and self-containment gates |
| `docs/architecture/host/inventory.md` | Host hardware tree, FD limits, and storage-grow semantics |
| `docs/architecture/host/observability.md` | Live trend query (`show host trend`) and observability model |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Built-in kernel log inspection (`show kernel log`) |
| `docs/architecture/fleet-config.md` | Fleet host sample payload format (`fleet_samples.go`) |
| `docs/architecture/cli/output-and-pipes.md` | Pipe filtering, tree navigation, and structured envelopes |
| `docs/architecture/command-ownership.md` | Keeping host command YANG and handlers together in `host-cmd` |
| `ai/rules/platform-linux.md` | Linux-only `set_fd`, `show_kernel_log`, and `storage_grow` with `!linux` stubs |

## Packages here

- `cmd` -- Daemon RPC handlers for `show host`, `show host trend`, `show kernel log`, `set` FD limits, `request` storage grow, and fleet sample queries.
- `yang` -- Embedded compiled YANG command schemas (`ze-host-cmd.yang`, `ze-host-request-cmd.yang`, `ze-host-set-cmd.yang`).

# Diagnostics Plugin (`internal/plugins/diag`)

Owns the offline `request wireguard keypair` local-data command and the daemon diagnostic RPC handlers (`show tcp-check`, `show capture`, `show capture-raw`, and `show capture-interface` with PCAP export and `ze_l2tp` conditional capture support) plus their command YANG schema. Does not own ping (`internal/component/ping/`), traceroute (`internal/component/traceroute/`), or shared capture rings (`internal/core/`).

## Primary design document (read first)

- `docs/architecture/diagnostics/production-diagnostics.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries and command ownership rules |
| `docs/architecture/diagnostics/packet-capture.md` | Decoded ring capture, raw byte capture, interface capture, and PCAP output |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Built-in TCP reachability check (`show tcp-check`) and procfs diagnostics |
| `docs/architecture/api/commands.md` | Local-data commands, daemon RPC registration, and pipe filters |
| `docs/architecture/command-ownership.md` | Keeping command YANG and handlers owned by the plugin |
| `docs/architecture/plugin/feature-gates.md` | `ze_l2tp` build-tag partitioning (`capture_l2tp.go` / `capture_l2tp_off.go`) |
| `ai/patterns/cli-command.md` | CLI command registration and output rendering patterns |
| `ai/rules/cli.md` | Command grammar, flags, and pipe filter contracts |

## Packages here

- `.` -- Offline `request wireguard keypair` local-data command and text renderer (`diag.go`, `register.go`).
- `cmd` -- Daemon diagnostic RPC handlers (`ze-diag:show-tcp-check`, `ze-diag:show-capture`, `ze-diag:show-capture-raw`, `ze-diag:show-capture-interface`), PCAP writer, and `ze_l2tp`-gated capture partitions.
- `yang` -- Embedded compiled YANG command schema (`ze-diag-cmd.yang`) for diagnostic commands.

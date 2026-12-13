# DHCP Server Plugin (`internal/plugins/dhcpserver`)

Owns Ze's IPv4 DHCP server plugin (`service dhcp-server`), including pool and shared-segment lease allocation, raw Linux socket I/O, DHCP option encoding (including PXE boot options), neighbor probing, DNS lease publication, doctor checks, and its config YANG schema. Does not own the DHCP client (`internal/plugins/iface/dhcp/`) or TFTP/HTTP PXE image serving (`internal/plugins/tftpserver/`, `internal/plugins/imageserver/`).

## Primary design document (read first)

- `docs/architecture/provisioning/dhcp-server.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier rules, PXE/DHCP external contracts, and gates |
| `docs/architecture/provisioning/pxe-staging.md` | How DHCP boot options coordinate with TFTP and image server PXE staging |
| `docs/architecture/config/transaction-protocol.md` | Five-stage verify, apply, and rollback config transaction semantics |
| `docs/architecture/config/apply-ordering.md` | Startup and reload ordering relative to interfaces |
| `docs/architecture/iface/logical-name-resolution.md` | Resolving configured listen interfaces to kernel devices |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration |
| `docs/features/dns-resolver.md` | Lease publication into the LAN DNS resolver |
| `standards/rfc/short/rfc2131.md` | DHCPv4 protocol requirements and state machine |
| `ai/rules/plugins.md` | Pure plugin declarations (`sdk.RunOrDeclare`) and process-boundary rules |
| `ai/rules/platform-linux.md` | Linux socket code and `!linux` stub conventions |

## Packages here

- `.` -- DHCPv4 server plugin (`dhcp-server`): config parsing and transaction handling, shared-segment/pool lease allocator, option encoding, Linux raw socket listener and neighbor probe, DNS lease publisher, panic guard, and doctor checks.
- `yang` -- Embedded compiled YANG configuration schema (`ze-dhcp-server-conf.yang`) for `service dhcp-server`.

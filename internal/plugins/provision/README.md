# Network Provisioning CLI Plugin (internal/plugins/provision)

Implements the local `ze provision` CLI subcommand that stages PXE/iPXE boot artifacts, resolves the serving interface, and runs temporary DHCP, TFTP, and HTTP image servers to install Ze on remote devices over the network. Does not own the standalone daemon server plugins (`internal/plugins/dhcpserver/`, `internal/plugins/tftpserver/`, `internal/plugins/imageserver/`) or local host install (`internal/plugins/local/`).

## Primary design document (read first)

`docs/architecture/provisioning/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and CLI command surface contracts |
| `ai/doors/system-plugins.md` | System-plugin boundaries and PXE firmware client wire contracts |
| `docs/architecture/provisioning/pxe-staging.md` | Artifact staging layout and iPXE chainload sequence |
| `docs/architecture/provisioning/dhcp-server.md` | DHCP lease and PXE boot option semantics |
| `docs/architecture/provisioning/tftp-server.md` | First-stage TFTP boot file serving |
| `docs/architecture/provisioning/image-server.md` | HTTP image serving and ZeFS database delivery |
| `docs/architecture/cli/plugin-modes.md` | Local CLI plugin mode and subcommand wiring |
| `docs/guide/ze-install.md` | Operator provisioning workflow and examples |
| `ai/rules/cli.md` | CLI grammar, exit codes, and error output |

## Packages here

- `.` -- `ze provision` CLI entry point, interface detection (`iface_linux.go`/`iface_other.go`), artifact resolution, PXE staging, and root command registration.

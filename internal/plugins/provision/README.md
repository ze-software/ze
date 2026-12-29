# Network Provisioning CLI Plugin (internal/plugins/provision)

The local `ze install remote` command resolves the serving interface and
checks the operator's iPXE files before it starts DHCP, TFTP and HTTP.
It reads the target password from standard input and pipes a configuration
with the bcrypt hash to the serving process. The standalone servers live
in `internal/plugins/dhcpserver/`, `internal/plugins/tftpserver/` and
`internal/plugins/imageserver/`. Local host installation lives in `internal/plugins/local/`.
<!-- source: internal/plugins/provision/register.go -- init -->
<!-- source: internal/plugins/provision/main.go -- Run, generateConfig, forkAndServe -->

## Primary design document (read first)

`docs/architecture/provisioning/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and CLI command surface contracts |
| `docs/architecture/provisioning/pxe-staging.md` | Artifact staging layout and iPXE chainload sequence |
| `docs/architecture/provisioning/dhcp-server.md` | DHCP lease and PXE boot option semantics |
| `docs/architecture/provisioning/tftp-server.md` | First-stage TFTP boot file serving |
| `docs/architecture/provisioning/image-server.md` | HTTP image serving and ZeFS database delivery |
| `docs/architecture/cli/plugin-modes.md` | Local CLI plugin mode and subcommand wiring |
| `docs/guide/ze-install.md` | Operator provisioning workflow and examples |
| `ai/rules/cli.md` | CLI grammar, exit codes, and error output |

## Packages here

- `.` owns command registration, interface selection, PXE staging and target password input.

# Image Server Plugin (`internal/plugins/imageserver`)

Owns Ze's HTTP provisioning image server plugin (`service image-server`): serving staged appliance images, boot files, and configuration artifacts over HTTP on configured listen interfaces, config transactions, doctor checks, and its config YANG schema. Does not own DHCP boot options (`internal/plugins/dhcpserver/`) or TFTP boot file serving (`internal/plugins/tftpserver/`).

## Primary design document (read first)

- `docs/architecture/provisioning/image-server.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, `ze_pxe` gating, and multi-valued `listen-interface` trap |
| `docs/architecture/provisioning/pxe-staging.md` | How HTTP image serving integrates with PXE staging and `ze-install` |
| `docs/architecture/provisioning/README.md` | Provisioning service architecture overview across DHCP, TFTP, and image server |
| `docs/architecture/config/transaction-protocol.md` | Five-stage verify, apply, and rollback config transaction semantics |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration |
| `docs/guide/ze-install.md` | Operator installation and provisioning workflow |
| `ai/rules/plugins.md` | Pure plugin declarations (`sdk.RunOrDeclare`) and process-boundary rules |

## Packages here

- `.` -- HTTP image server plugin (`image-server`): config parsing and transaction handling, HTTP handler and listener lifecycle, and doctor code registration.
- `yang` -- Embedded compiled YANG configuration schema (`ze-image-server-conf.yang`) for `service image-server`.

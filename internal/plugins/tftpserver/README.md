# TFTP Server Plugin (`internal/plugins/tftpserver`)

Owns the `ze_pxe`-gated read-only TFTP provisioning server plugin (RFC 1350, RFC 2347/2348/2349 option negotiation, RFC 7440 windowsize): UDP listener socket management, RRQ parsing, path confinement, windowed block sender, config transaction handling, panic guards, doctor checks, and YANG configuration schema. Does not own shared TFTP wire constants/error encoding (`internal/core/tftp`), the DHCP server (`internal/plugins/dhcpserver`), or the HTTP image server (`internal/plugins/imageserver`).

## Primary design document (read first)

- `docs/architecture/provisioning/tftp-server.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_pxe`) contracts |
| `ai/doors/system-plugins.md` | Provisioning firmware contracts, `ze_pxe` gating, and system-plugin traps |
| `docs/architecture/provisioning/README.md` | Index of network provisioning services (DHCP, TFTP, HTTP image, PXE staging) |
| `docs/architecture/provisioning/pxe-staging.md` | Artifact staging and PXE-to-iPXE boot chain using TFTP |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback stream handling (`config_tx.go`) |
| `docs/architecture/diagnostics/crash-capture.md` | Panic-guard isolation for per-transfer handlers |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/architecture/plugin/feature-gates.md` | `ze_pxe` feature-gate rules and import constraints |
| `standards/rfc/short/rfc1350.md` | Core TFTP protocol opcodes, block sequencing, and transfer-ID requirements |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |
| `ai/rules/platform-linux.md` | Linux socket options and non-Linux stubs |

## Packages here

- `.` -- Read-only TFTP server plugin registration, config parsing/transactions, socket binding, RRQ handler, windowed sender, panic guard, and doctor code registration.
- `yang` -- Embeds and registers the compiled `ze-tftp-server-conf` YANG configuration schema module.

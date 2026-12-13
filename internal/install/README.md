# Appliance Disk Installer (`internal/install`)

Implements the busybox-free PID-1 installer initrd and the `ze install disk` workflow: hardware and block-device detection, multi-console fan-out, DHCP networking, raw image writing, persistent-partition growth, and configuration database injection. Appliance image and ISO/ONIE builders live in `internal/appliance/`, and the static installer binary entry point lives in `cmd/ze-installer/`.

## Primary design document (read first)

`docs/architecture/appliance/installer-initrd.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide contracts, compile tags, and `pkg/` vs `internal/` boundaries |
| `docs/architecture/appliance/installer-initrd.md` | PID-1 initrd bootstrap, mount sequence, console fan-out, and block-device ioctls |
| `docs/architecture/appliance/on-device-installer.md` | Persistent partition format and on-device installation flow |
| `docs/architecture/appliance/iso-installer.md` | Bootable ISO installation flow and media discovery |
| `docs/architecture/appliance/onie-installer.md` | ONIE installation contract and hardware integration |
| `docs/architecture/zefs-format.md` | ZeFS configuration database injected onto target disks |
| `ai/rules/platform-linux.md` | Linux-only target binary rules and initrd constraints |
| `ai/rules/go-standards.md` | Ze Go conventions and syscall/error handling |

## Packages here

No root Go package; the installer implementation lives in `disk`:

- `disk` — PID-1 initrd bootstrap, console fan-out, DHCP, block-device ioctls, disk image writing, partition growth, and database injection.

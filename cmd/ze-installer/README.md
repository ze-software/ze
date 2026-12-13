# On-Device Installer Binary (cmd/ze-installer)

Owns the Linux target binary (`ze-installer`, built with `ze_installer`) that runs as PID 1 inside Ze's pure-Go installer initrd to partition disks and install Ze onto target hardware. Does not own the installer implementation (`internal/install/`), installer kernel profiles (`deploy/kernel/installer/`), or appliance image builders (`internal/appliance/`).

## Primary design document (read first)

- `docs/architecture/appliance/on-device-installer.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and host-vs-target binary rules |
| `docs/architecture/appliance/README.md` | Index of appliance installer, image, and kernel design documents |
| `docs/architecture/appliance/installer-initrd.md` | PID-1 installer initrd boot flow and static binary contract |
| `docs/architecture/appliance/iso-installer.md` | Bootable ISO installer packaging and workflow |
| `docs/architecture/appliance/onie-installer.md` | ONIE installer integration and environment contract |
| `docs/architecture/appliance/hardware-models.md` | Supported target hardware profiles and console/storage layout |
| `ai/rules/platform-linux.md` | Linux-only target binary and initrd rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Linux `ze_installer` PID-1 `main` entry point invoking `internal/install` to run the on-device installer |

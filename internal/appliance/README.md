# Appliance Builder & Runtime Tooling (`internal/appliance`)

Builds Ze gokrazy appliance images, ZeFS overlays, installer ISOs, ONIE installers, OTA update bundles, runtime and installer Linux kernels, and the guest side of Ze's docker-host image. The PID-1 on-device disk installer lives in `internal/install/disk/`, appliance binary entry points live under `cmd/ze-installer/`, `cmd/ze-serial-shell/`, and `cmd/ze-docker-host/`, and the gokrazy runtime component lives in `internal/component/gokrazy/`.

## Primary design document (read first)

`docs/architecture/appliance/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide contracts, compile tags (`ze_setup`, `ze_appliance`), and `pkg/` boundaries |
| `docs/architecture/appliance/builder.md` | Image packing, ZeFS config layering, and passphrase-agent signing |
| `docs/architecture/appliance/build-artifacts.md` | XDG artifact cache resolution, downloads, and kernel build cache keys |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Pinned gokrazy instance relocation and stdlib build constraints |
| `docs/architecture/appliance/kernel-profiles.md` | Runtime and installer Linux kernel profiles and cancellation behavior |
| `docs/architecture/appliance/iso-installer.md` | Bootable ISO installer layout and FAT16B image assembly |
| `docs/architecture/appliance/on-device-installer.md` | Persistent partition format and on-device installation flow |
| `docs/architecture/appliance/onie-installer.md` | ONIE NOS installer bundle format and hooks |
| `docs/architecture/appliance/ota-push.md` | Over-the-air update packaging and field-image compatibility |
| `docs/architecture/appliance/self-update.md` | Immutable appliance update boundaries and Linux-only constraints |
| `docs/architecture/appliance/docker-host.md` | Docker-host guest boot sequence, Lima accounts, and `containerd`/`dockerd` supervision |
| `docs/architecture/zefs-format.md` | ZeFS archive layout and runtime state keys |
| `ai/rules/platform-linux.md` | Host-vs-target binary rules, Linux-only constraints, and kernel/initrd changes |
| `ai/rules/go-standards.md` | Ze Go standards and external-command invocation rules |

## Packages here

- `.` (`package appliance`) — Gokrazy image packing, ZeFS assembly, ISO/ONIE/OTA artifact builders, cache management, signing, and appliance deployment helpers.
- `dockerhost` — Guest-side supervisor, account bootstrap, and `containerd`/`dockerd` orchestration for Ze's docker-host image.
- `instance` — Prepares a relocated copy of the checked-in gokrazy instance with pinned toolchain dependencies.
- `kernelbuilder` — Pure-Go builder for Ze runtime and installer Linux kernels with cache-key validation.
- `permformat` — Single declaration of the appliance persistent partition format.

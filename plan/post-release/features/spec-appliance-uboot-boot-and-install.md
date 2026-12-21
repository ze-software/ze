# Spec: appliance-uboot-boot-and-install

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Post-release platform support; first release ships amd64/arm64 UEFI appliances and ISO/PXE installers. Adding U-Boot boot and dual UEFI+U-Boot USB installer media extends platform reach without holding the first release. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-onie-1-hardware-model.md` (amended for `u-boot` firmware mode and optional `dtb`), `plan/post-release/features/spec-onie-1-model-console-and-iso.md` (amended for `usb` firmware check), `plan/post-release/features/spec-onie-2-relative-partitions.md` (implemented on `main`, `bootcode.FindRootArgs` + `gptdisk.Perform`), `plan/post-release/features/spec-onie-6-relative-runtime.md` (implemented on `main`, relative partition runtime) |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Enable Ze to install and boot on appliances shipped with either UEFI or U-Boot firmware, without requiring the operator to request a specific bootloader from the hardware vendor. Deliver both halves as one cohesive design:

1. **Dual UEFI + U-Boot `arm64` appliance boot partition with full A/B OTA and `--testboot` parity:**
   - Add a pure-Go U-Boot legacy script encoder and parser (`internal/core/ubootscr`) that produces deterministic `IH_TYPE_SCRIPT` `boot.scr` images without invoking external `mkimage`.
   - Extend `arm64` kernel-package assembly (`internal/appliance/instance`) to emit `boot.scr`, which loads `/ze-bootargs.env` with `env import -t`, loads `/vmlinuz` into `${kernel_addr_r}`, and invokes `booti` with either the model's `/<dtb>` or U-Boot's `${fdtcontroladdr}`.
   - Extend vendored `gokrazy/tools` `writeCmdline` (via a reviewed patch under `internal/le/vendorpatch`) to write space-padded `/extlinux/extlinux.conf` and `/ze-bootargs.env` alongside `/cmdline.txt` and `/loader/entries/gokrazy.conf`.
   - Extend pinned `gokrazy` runtime `modifyCmdline` (via a reviewed patch under `third_party/gokrazy`) to update `/extlinux/extlinux.conf` and `/ze-bootargs.env` in place when present during A/B slot switches and `--testboot`, skipping cleanly when absent so older field images remain compatible.
   - Extend `internal/core/bootcode` (`FindRootArgs`) and `internal/core/gptdisk` (`Perform`) to locate and re-target the 36-byte boot `PARTUUID` in `/extlinux/extlinux.conf` and `/ze-bootargs.env` when present during in-place reinstalls.
   - Support optional `dtb` selection for boards whose U-Boot does not supply a working Device Tree via `${fdtcontroladdr}`, building and copying kernel `.dtb` outputs when requested.

2. **Dual UEFI + U-Boot raw GPT USB installer (`ze appliance usb <name>`):**
   - Add a new `ze appliance usb <name>` subcommand (mirroring `iso` flags: `--image`, `--output`, `--kernel`, `--initrd`, `--target`, `--reformat`, `--check`, `--keep-staging`) that produces a 2-partition GPT USB image (`.usb.img`) without `xorriso` or `grub-mkstandalone`, building natively on macOS and Linux.
   - Partition 1 (FAT16B, EFI System Partition type GUID and Legacy BIOS Bootable attribute bit 2, mask `0x04`) carries vendored `systemd-boot` (`BOOTX64.EFI` / `BOOTAA64.EFI`), `/loader/loader.conf` (`default ze-install.conf`, `timeout 3`), `/loader/entries/ze-install.conf`, `/extlinux/extlinux.conf`, `/boot.scr` (on `arm64`), `/boot/kernel`, `/boot/initrd.img.gz`, and optional `/<dtb>`.
   - Partition 2 (`ext4`, formatted via `mkfs.ext4` and populated via `debugfs`, already required by `ze appliance build`) carries `/ze-install/manifest.json`, `/ze-install/media-id`, `/ze-install/images/<name>.img.gz`, and its `.sha256` sidecar, avoiding FAT16B's ~128 MiB limit.
   - Extend on-device media discovery (`internal/install/disk`) so `findISOMedia` probes `iso9660` first, then direct `ext4` and `vfat` partitions for `/ze-install/media-id`, before falling back to Ventoy `*.iso` scanning, reusing the existing `runISO` disk judgment, SHA-256 verification, `/perm` growth, and poweroff flow.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide boundaries, registration rules, and compile-tag isolation
  → Constraint: new commands register inside `internal/appliance`; core leaf packages (`ubootscr`, `bootcode`, `gptdisk`) carry no config lifecycle or registry side effects; `internal/appliance` stays behind `ze_setup`.
- [ ] `docs/architecture/appliance/README.md` - build-tag split (`ze_setup` vs `ze_appliance`) and field-image compatibility contract
  → Constraint: changes to the gokrazy boot partition and update protocol MUST remain compatible with field images that lack `/extlinux/extlinux.conf` and `/ze-bootargs.env`.
- [ ] `docs/architecture/appliance/builder.md` - appliance build-host tooling, manifest/sidecar publication, and atomic staging
  → Constraint: `ze appliance usb` publishes its `.usb.img` atomically via staging file + rename and uses `kernelbuilder.HostDriver` in every repair line.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md` - vendored/pinned gokrazy patch discipline, `kernelGlobs`, `writeCmdline` padding, and `internal/thirdparty/fat` limits
  → Decision: gokrazy's packer already copies `boot.scr` and `*.dtb` from the kernel package; `internal/thirdparty/fat` produces FAT16B (~128 MiB ceiling), so compressed image payloads go on Partition 2 (`ext4`), not Partition 1.
  → Constraint: any edit to vendored `gokrazy/tools` or pinned `gokrazy` runtime MUST land as a reviewed patch in `internal/le/vendorpatch/patches/` or `third_party/gokrazy/patches/` with patch tests.
- [ ] `docs/architecture/appliance/iso-installer.md` - ISO 9660 El Torito UEFI-only transport, `ze.media-id` marker, and `--reformat` / `--target` semantics
  → Decision: `ze appliance iso` stays UEFI-only and untouched for optical/Ventoy installs; `ze appliance usb` shares the same `ze.source=iso` / `ze.media-id` / `ze.reformat` / `ze.target` kernel command-line contract.
- [ ] `docs/architecture/appliance/on-device-installer.md` - `ze install disk`, pre-write disk judgment, in-place update, ONIE guard, and `/perm` growth
  → Decision: every Ze installer installs the A/B layout with `metadata_csum`, updates usable existing installs in place without touching `/perm`, and never reformats without informing the operator.
- [ ] `docs/architecture/appliance/installer-initrd.md` - busybox-free PID 1 initrd rules
  → Constraint: `internal/install/disk` executes zero external binaries (`exec.Command` forbidden); direct `ext4`/`vfat` USB payload discovery uses the existing `mountFS` syscall wrapper.
- [ ] `docs/architecture/appliance/ota-push.md` - OTA push sequence, `bootonly`, and `--testboot`
  → Constraint: `--testboot` and A/B slot switching MUST update `/extlinux/extlinux.conf` and `/ze-bootargs.env` in place within their reserved FAT extents alongside `/cmdline.txt` and `/loader/entries/gokrazy.conf`.
- [ ] `docs/architecture/appliance/hardware-models.md` - hardware model schema, 2026-12-21 dual firmware decision, and ET2700 unverified facts
  → Decision: Ze appliance images and installer media support whatever firmware a vendor ships (UEFI or U-Boot), without requiring the operator to ask the supplier for UEFI.
- [ ] `docs/architecture/appliance/kernel-profiles.md` - runtime/installer kernel build rules and `dtbs` output
  → Constraint: kernel builds remain native to the target architecture; `dtbs` are built and copied only for `arm64` when requested.
- [ ] `docs/architecture/appliance/command-provider.md` - offline command provider registration and flag declarations
  → Constraint: `appliance usb` registers in `applianceCommands()` and declares every parsed flag via `registry.RegisterCommandFlags("appliance usb", ...)` in `internal/appliance/register.go`.

**Key insights:**
- Gokrazy's packer already copies `boot.scr` and `*.dtb` from the kernel package onto the FAT16B boot partition (`kernelGlobs`).
- `systemd-bootx64.efi` and `systemd-bootaa64.efi` are already vendored inside `vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1/`, so `ze appliance usb` requires neither `xorriso` nor `grub-mkstandalone`.
- `internal/thirdparty/fat` is FAT16B with 2 KiB clusters (~128 MiB limit), so the USB installer splits cleanly into Partition 1 (FAT16B boot files) and Partition 2 (`ext4` holding `/ze-install/`).
- U-Boot `env import -t` parses `KEY=VALUE` lines, not raw `/cmdline.txt`, so `/ze-bootargs.env` (`bootargs=<cmdline>`) and `/extlinux/extlinux.conf` are written and updated alongside `/cmdline.txt` and `/loader/entries/gokrazy.conf`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `vendor/github.com/gokrazy/tools/internal/packer/write.go` (`writeBoot`, `writeCmdline`, `kernelGlobs`) - copies `boot.scr` and `*.dtb` when present; writes space-padded `/cmdline.txt`, and inside `if p.UseGPTPartuuid` writes space-padded `/loader/entries/gokrazy.conf` (with a trailing newline) and embeds `BOOTX64.EFI` and `BOOTAA64.EFI`. Emits no `/extlinux/extlinux.conf` and no `/ze-bootargs.env`.
- [ ] `vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1/systemd.go` - embeds `systemd-bootx64.efi` and `systemd-bootaa64.efi` via `embed.FS`.
- [ ] `internal/appliance/instance/kernelpkg.go` (`assembleKernelPackage`, `kernelCmdline`) - writes `cmdline.txt`, empty `config.txt`, `vmlinuz`, `lib/modules`, and any `*.dtb`, but emits no `boot.scr`.
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go` (`modifyCmdline`, `modifyCmdlineFile`, `switchRootPartition`, `enableTestboot`, `testbootCmdline`) - rewrites `root=` and `gokrazy.try_boot_inactive=1` in place in `/cmdline.txt` and `/loader/entries/gokrazy.conf` only, returning `nil` early when `/loader/entries/gokrazy.conf` is absent.
- [ ] `internal/core/bootcode/rootarg.go` (`FindRootArgs`, `findFileRootArg`) - locates the 36-byte boot `PARTUUID` in `/cmdline.txt` and `/loader/entries/gokrazy.conf` only.
- [ ] `internal/core/gptdisk/place.go` (`Perform`) - patches boot `PARTUUID` ranges returned by `bootcode.FindRootArgs` during in-place reinstalls.
- [ ] `internal/appliance/cmd_iso.go` (`runIso`, `resolveISOInput`, `stageISO`, `writeGrubConfig`, `runISOBuilder`) - builds a UEFI-only ISO 9660 El Torito image using `grub-mkstandalone` and `xorriso`.
- [ ] `internal/appliance/main.go` (`applianceCommands`) and `internal/appliance/register.go` (`init`) - register `appliance` subcommands and flag declarations for completion and the CLI grammar gate.
- [ ] `internal/install/disk/iso.go` (`findISOMedia`, `tryVentoyISO`, `checkISOContent`) and `internal/install/disk/run.go` (`runISO`) - `findISOMedia` mounts candidate devices as `iso9660` only; `tryVentoyISO` mounts `vfat`/`exfat`/`ext4` only to search for `*.iso` files.
- [ ] `internal/thirdparty/fat/writer.go` (`sectorSize`, `sectorsPerCluster`, `clusterSize`) - produces FAT16B filesystems with 512-byte sectors and 2048-byte clusters (~128 MiB limit).
- [ ] `internal/appliance/kernelbuilder/worker.go` (`RunWorker`, `copyRuntimeOutputs`, `copyInstallerOutputs`) - runs `make ARCH=arm64 Image modules` (without `dtbs`); `copyRuntimeOutputs` already walks `arch/arm64/boot/dts/` for `*.dtb`, whereas `copyInstallerOutputs` copies only `Image`.

**Behavior to preserve:**
- `ze appliance iso` remains UEFI-only and unchanged for optical and Ventoy media.
- `amd64` appliance boot partitions keep their exact existing layout (no `boot.scr` generated for `amd64`).
- Pre-spec field devices running older gokrazy images lacking `/extlinux/extlinux.conf` or `/ze-bootargs.env` continue receiving OTA pushes cleanly (missing optional U-Boot files are skipped, never fatal).
- All installers preserve the A/B + `/perm` (`metadata_csum`) disk layout, in-place update without touching usable `/perm`, ONIE refusal guard, and operator reformat prompt/flag contract.

**Behavior to change:**
- `arm64` appliance images carry `boot.scr`, `/extlinux/extlinux.conf`, and `/ze-bootargs.env` alongside UEFI boot files, all kept synchronized across A/B OTA pushes, `--testboot`, and in-place reinstalls.
- New `ze appliance usb <name>` builds dual UEFI + U-Boot raw 2-partition GPT USB installer images without `xorriso` or GRUB.
- `findISOMedia` recognizes direct `ext4` and `vfat` `/ze-install/` partitions (with matching `media-id`) after `iso9660` and before Ventoy `*.iso` scanning.
- Optional model `dtb` selects the Device Tree file written into `extlinux.conf`, `boot.scr`, and the USB installer boot partition, and builds kernel `dtbs` when needed.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Gokrazy boot partition packer | `vendor/github.com/gokrazy/tools/internal/packer/write.go` (`writeBoot`, `writeCmdline`, `kernelGlobs`) | Copies `boot.scr` and `*.dtb`; writes space-padded `/cmdline.txt` and `/loader/entries/gokrazy.conf` plus `BOOTX64.EFI`/`BOOTAA64.EFI` | extends: reviewed vendor patch adds space-padded `/extlinux/extlinux.conf` and `/ze-bootargs.env` alongside the two existing files |
| Kernel package assembly | `internal/appliance/instance/kernelpkg.go` (`assembleKernelPackage`) | Assembles `vmlinuz`, `cmdline.txt`, `config.txt`, `lib/modules`, `*.dtb`, and `overlays/` | extends: generates pure-Go `boot.scr` for `arm64` via `internal/core/ubootscr` so `kernelGlobs` packs it automatically |
| Gokrazy runtime A/B updater | `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go` (`modifyCmdline`) and `third_party/gokrazy/patches/` | Rewrites `root=` and `gokrazy.try_boot_inactive=1` in place in `/cmdline.txt` and `/loader/entries/gokrazy.conf` | extends: reviewed runtime patch also updates `/extlinux/extlinux.conf` and `/ze-bootargs.env` in place when present, skipping cleanly when absent |
| In-place reinstall boot-ID patcher | `internal/core/bootcode/rootarg.go` (`FindRootArgs`) and `internal/core/gptdisk/place.go` (`Perform`) | Locates and patches `root=PARTUUID=<id>/PARTNROFF=1` in `/cmdline.txt` and `/loader/entries/gokrazy.conf` | extends: locates and patches optional `/extlinux/extlinux.conf` and `/ze-bootargs.env` when present |
| ISO staging, FAT16B writer, and GPT builder | `internal/appliance/cmd_iso.go`, `internal/thirdparty/fat/writer.go`, `internal/core/gptdisk/` | Builds UEFI ISO 9660 with `efiboot.img` FAT16B + `/ze-install/` payload; parses/grows/places GPT tables | extends: `ze appliance usb` reuses `resolveISOInput` helpers, `internal/thirdparty/fat` for Partition 1, vendored `systemd-boot` EFI apps, and `gptdisk` for the 2-partition GPT table; `ze appliance iso` stays intact |
| On-device installer media discovery | `internal/install/disk/iso.go` (`findISOMedia`, `checkISOContent`), `internal/install/disk/run.go` (`runISO`) | Mounts `iso9660` (and Ventoy `vfat`/`exfat`/`ext4` for `*.iso`), verifies `ze-install/media-id` and SHA-256, writes/updates disk, grows `/perm`, powers off | extends: `findISOMedia` checks direct `ext4`/`vfat` partitions for `/ze-install/media-id` after `iso9660` and before Ventoy fallback |
| Hardware model registry | `plan/post-release/features/spec-onie-1-hardware-model.md`, `plan/post-release/features/spec-onie-1-model-console-and-iso.md` | Declares `firmware` (`bios`/`uefi`) and `console` per box | extends (amended in sibling specs): adds `u-boot` firmware mode and optional `dtb` filename |
| Kernel builder | `internal/appliance/kernelbuilder/worker.go` (`RunWorker`, `copyRuntimeOutputs`, `copyInstallerOutputs`) | Compiles `arm64` `Image` + `modules`, copies `*.dtb` only in `copyRuntimeOutputs` | extends: builds `dtbs` on `arm64` when requested and shares a `copyDTBs` helper across both `copyRuntimeOutputs` and `copyInstallerOutputs` so both runtime and installer kernels package model-referenced `.dtb` files |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | `ze appliance usb` registers inside `internal/appliance`; `ubootscr`, `bootcode`, and `gptdisk` are pure core leaf packages with no central plugin or hardware-name switch |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 | "Ze appliance images and installer media support whatever firmware" | agrees | This spec implements both halves: dual UEFI+U-Boot `arm64` appliance images with A/B OTA and `--testboot` parity, plus `ze appliance usb` dual UEFI+U-Boot installer media |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 | "The appliance builder takes the hardware model as an input" | agrees | `ze appliance usb` reads the same hardware model input (`firmware`, `console`, `dtb`, `kernel-profile`, `arch`) as `build` and `iso` |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 | "The n100 model is the one board Thomas uses" | agrees | No code, option, or test in this spec names `n100` or any vendor product name |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 | "The n100 model names `IGC` for its four network ports" | agrees | Untouched; this spec changes no driver declarations of that model |
| `docs/architecture/appliance/hardware-models.md` | Facts | unverified hardware fact for ET2700 U-Boot | "Whether an Asterfusion ET2700-2P2S unit shipped with U-Boot enables `distro_bootcmd`/`bootstd`, `extlinux`, `env import -t`, or `bootefi`, and what load addresses (`kernel_addr_r`, `ramdisk_addr_r`, `fdt_addr_r`, `fdtcontroladdr`) and `.dtb` file it uses, are unknown until observed at the unit's U-Boot prompt." | agrees | Listed under `### Choices for Thomas` as unverified; settled by running `printenv` and `version` on a physical unit at delivery, while standard `u-boot-qemu` proves the generic path in QEMU |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | verified packer fact | "Gokrazy's vendored packer `writeBoot` copies `boot.scr` and `*.dtb` from the kernel package (`kernelGlobs`) onto the FAT16B boot partition, and embeds `systemd-bootx64.efi` and `systemd-bootaa64.efi` from `vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1`." | agrees | Reuses `kernelGlobs` for `boot.scr` and `*.dtb` in appliance images and embeds the vendored `systemd-boot` EFI binaries in USB Partition 1 |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | verified FAT16B writer fact | "`internal/thirdparty/fat` writes FAT16B filesystems with 512-byte sectors and 4 sectors per cluster (2048-byte clusters, bounded to ~128 MiB), which fits a boot partition holding kernel, initrd, EFI loader and U-Boot scripts, but cannot hold a 200+ MiB compressed appliance image in one FAT16B partition." | agrees | Drives the 2-partition USB layout: small FAT16B boot Partition 1 and `ext4` payload Partition 2 |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | verified kernelbuilder fact | "`internal/appliance/kernelbuilder/worker.go` walks `arch/arm64/boot/dts/` for `*.dtb` in `copyRuntimeOutputs` (not in `copyInstallerOutputs`), while `RunWorker` invokes `make ARCH=arm64 Image` (and `modules` for runtime) without a `dtbs` target." | agrees | Justifies adding optional `dtbs` compilation and sharing a `copyDTBs` helper across both `copyRuntimeOutputs` and `copyInstallerOutputs` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | unverified upstream systemd-boot format | "`systemd-boot` 250.5 reads `/loader/loader.conf` (`default <entry>`, `timeout <seconds>`) and `/loader/entries/<entry>.conf` (`title`, `linux`, `initrd`, `options`) from the EFI System Partition to boot a Linux kernel and initrd automatically." | agrees | Listed under `### Choices for Thomas` as unverified; settled by reading pinned `systemd` v250.5 docs and booting `.usb.img` in `./le test qemu installer-usb` under UEFI |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | unverified GPT Legacy BIOS Bootable attribute | "GPT partition attribute bit 2 (`Legacy BIOS Bootable`, mask `0x04`) marks a GPT partition as bootable in U-Boot's EFI partition table reader (`part_get_info_efi` / `distro_bootcmd` / `bootstd`) alongside the EFI System Partition type GUID (`C12A7328-F81F-11D2-BA4B-00A0C93EC93B`)." | agrees | Listed under `### Choices for Thomas` as unverified; settled by reading pinned upstream U-Boot `disk/part_efi.c` and the UEFI GPT partition attributes table, and booting `.usb.img` in `arm64` `u-boot-qemu` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | unverified U-Boot booti and extlinux grammar | "U-Boot's `booti` command boots an `arm64` Linux `Image` via `booti <kernel_addr> <initrd_addr or -> <fdt_addr>` (using `${kernel_addr_r}`, `${ramdisk_addr_r}` or `-`, and `${fdt_addr_r}` or `${fdtcontroladdr}`), and U-Boot's `extlinux` parser (`sysboot` / `bootmeth_extlinux`) accepts `label` blocks with `linux`, `initrd`, optional `fdt`, and `append` directives so placing `fdt` above the final `append` line leaves the kernel command line as the last line." | agrees | Listed under `### Choices for Thomas` as unverified; settled by reading pinned upstream U-Boot `doc/usage/cmd/booti.rst` and `boot/pxe_utils.c`, and booting both the `arm64` appliance image and `.usb.img` in `arm64` `u-boot-qemu` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | unverified ARM PL011 console parsing | "The ARM PL011 driver's `pl011_console_setup` in Linux v7.3 parses `console=ttyAMA<n>,<options>` through `uart_parse_options` and `uart_set_options` (the `serial_core.c` functions verified above), using the same `<speed>[<parity><bits>]` syntax and default `9600n8`." | agrees | Listed under `### Choices for Thomas` as unverified; settled by reading Linux v7.3 `drivers/tty/serial/amba-pl011.c` and booting on physical `arm64` hardware under Gate G-4 |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | unverified upstream U-Boot legacy script format | "U-Boot's legacy script image (`boot.scr`, `IH_TYPE_SCRIPT = 6`) starts with a 64-byte big-endian `legacy_img_hdr` (`IH_MAGIC = 0x27051956`, `IH_OS_LINUX = 5`, `IH_ARCH_ARM64 = 22`, `IH_COMP_NONE = 0`, CRC32 over header with `ih_hcrc = 0`, CRC32 over payload in `ih_dcrc`) followed by an 8-byte multi-image script-size prefix (`uint32_t len`, `uint32_t 0`) ahead of the plain-text script bytes (`ih_size = 8 + len`)." | agrees | Listed under `### Choices for Thomas` as unverified; settled by fetching pinned upstream U-Boot `include/image.h` and `boot/image-board.c` and booting the generated `boot.scr` in `arm64` `u-boot-qemu` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | unverified upstream U-Boot boot flow | "U-Boot's `distro_bootcmd` and `bootstd` (`bootmeth_extlinux`, `bootmeth_script`, `bootmeth_efi`) scan storage partitions for `/extlinux/extlinux.conf`, `/boot.scr`, and `/EFI/BOOT/BOOTAA64.EFI`, exporting `devtype`, `devnum`, `distro_bootpart`, and `prefix` to `boot.scr`, and `env import -t <addr> <size>` parses newline-terminated `KEY=VALUE` lines where `VALUE` may contain spaces and `=` (such as `bootargs=...`)." | agrees | Listed under `### Choices for Thomas` as unverified; settled by reading pinned upstream U-Boot docs and booting/OTA-testing in `arm64` `u-boot-qemu` |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | `ze appliance usb` invokes the exact same `runISO` path, which updates a finished Ze install in place and never touches a usable `/perm` |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums" | agrees | `ze appliance usb` writes the same `metadata_csum`-formatted appliance image unchanged |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | `ze appliance usb` installs the standard A/B + `/perm` layout |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first" | agrees | `ze appliance usb` shares `--reformat` (`accept`/`refuse`/`ask`, default `ask`) and the identical `judgeTargetDisk` path |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order" | agrees | Preserved; `runISO` calls the existing five-step `gptdisk.Grow` unchanged |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image build on the build host" | agrees | Preserved; `ze appliance usb` embeds the build-formatted appliance image unchanged |
| `docs/architecture/appliance/iso-installer.md` | Decisions | `// Design:` page of `cmd_iso.go` | "The ISO boots under UEFI only." | agrees | `ze appliance iso` stays UEFI-only; `ze appliance usb` provides dual UEFI + U-Boot raw GPT USB installer media without modifying `iso` |
| `docs/architecture/appliance/builder.md` | Appliance builder | `// Design:` page of `internal/appliance/cmd_build.go` | "The packer terminates both boot command-line files with a newline after their" | departs | After this change, `writeCmdline` terminates four boot command-line files (`/cmdline.txt`, `/loader/entries/gokrazy.conf`, `/extlinux/extlinux.conf`, `/ze-bootargs.env`) with a newline after 64 bytes of reserved trailing whitespace; see `### Documents departed from` |
| `docs/architecture/appliance/ota-push.md` | Decisions | `// Design:` page of `internal/core/bootcode/bootcode.go` and `internal/appliance/cmd_push.go` | "Stream bounded root, `bootonly`, and MBR boot-code payloads in that order" | departs | The push order stays unchanged, but `bootonly` and in-place placement now rewrite up to four boot command-line files (the two UEFI files plus optional `/extlinux/extlinux.conf` and `/ze-bootargs.env`) instead of two; see `### Documents departed from` |
| `docs/architecture/appliance/docker-host.md` | Design decisions | decision of 2026-12-08 | "The QEMU test guest carries Python and ExaBGP" | agrees | Untouched; no test-guest contents are changed |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 | "The hardware the ONIE installer targets is the Dell S4048-ON" | agrees | Untouched; U-Boot ONIE-in-flash switches remain explicitly outside scope |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | Untouched; appliances continue updating via OTA push or installer media only |
| `docs/architecture/le-tooling.md` | Design decisions | derived from `internal/le/vendorpatch` | "Publish development documentation under" | agrees | Untouched; this spec changes no documentation publication version rules |
| `docs/architecture/le-tooling.md` | Design decisions | derived from `internal/le/vendorpatch` | "Use the feature catalogue for discovery" | agrees | Untouched; this spec changes no website catalogue structure |
| `docs/architecture/le-tooling.md` | Design decisions | derived from `internal/le/vendorpatch` | "Validate rendered examples using the" | agrees | Untouched; this spec changes no website config validation |
| `docs/architecture/le-tooling.md` | Design decisions | derived from `internal/le/vendorpatch` | "For Codex CLI, use the in-process adapter" | agrees | Untouched; this spec changes no Codex hook adapters |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures" | agrees | Untouched; this spec changes no kernel/VPP data-plane config validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a" | agrees | Untouched; this spec changes no daemon start/commit/reload validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a" | agrees | Untouched; this spec changes no VPP firewall verifier or YANG annotations |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane" | agrees | Untouched; this spec introduces no data-plane selector names |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | Untouched; this spec changes no BGP export policy behavior |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | Untouched; this spec changes no BGP policy statement syntax |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | Untouched; this spec changes no built-in BGP engine steps |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | Untouched; this spec changes no export chain next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in" | agrees | Untouched; this spec changes no import/export next-hop validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only" | agrees | Untouched; this spec changes no locally originated route handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | Untouched; this spec changes no implied-filter display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of" | agrees | Untouched; this spec is build-host tooling and boot/installer media, not daemon service startup |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | Untouched; this spec changes no daemon start data-plane exclusion |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | Untouched; this spec changes no essential-service boot behavior |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied" | agrees | Untouched; superseded proposal, and this spec touches no plugin mandatory config |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | Untouched; superseded proposal, and this spec touches no management-only recovery mode |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | Untouched; this spec preserves existing plugin failure handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Untouched; this spec changes no BGP reactor locking |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write" | agrees | Untouched; this spec changes no BGP reactor commands |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | Untouched; this spec changes no BGP peer startup handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | Untouched; this spec changes no BGP neighbor retry logic |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | Untouched; this spec changes no firewall YANG schema |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | Untouched; this spec changes no MPLS/RIB behavior |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and" | agrees | Untouched; this spec changes no authorization profiles |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name" | agrees | Untouched; this spec changes no BGP prefix-list matching |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "When Ze does not believe the host" | agrees | Untouched; this spec adds no VPP host-resource refusal |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device" | agrees | Untouched; this spec changes no `ze init` interface discovery |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit" | agrees | Untouched; this spec changes no `ze init --confirm` prompt |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU," | agrees | Untouched; this spec adds no interface mutation commands or RPCs |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Build-host commands: `ze appliance build <name>` (for `arm64` images) and `ze appliance usb [--check] [options] <name>`.
- On-device installer entry: kernel boots from USB Partition 1 with `ze.source=iso ze.image=<name>.img.gz ze.media-id=<hex> ze.reformat=<mode> [ze.target=/dev/...]`.

### Transformation Path
1. **Appliance image build (`arm64`):** `instance.Prepare` generates `boot.scr` via `ubootscr.Encode` (referencing `/<dtb>` when the model states `dtb`, else `${fdtcontroladdr}`). The patched vendored packer `writeCmdline` writes `/cmdline.txt`, and inside the same `if p.UseGPTPartuuid` block writes `/loader/entries/gokrazy.conf`, `/extlinux/extlinux.conf` (with any `fdt` line above the final `append` line so in-place padding stays on the final line), and `/ze-bootargs.env`, each with 64 bytes of reserved trailing whitespace before its final newline.
2. **Appliance OTA push / `--testboot`:** gokrazy's patched `modifyCmdline` edits `/cmdline.txt`, attempts `/loader/entries/gokrazy.conf` (logging if absent without returning early), and then independently attempts `/extlinux/extlinux.conf` and `/ze-bootargs.env` if present (keeping FAT file extents identical and refusing overflow before write).
3. **In-place reinstall:** `bootcode.FindRootArgs` locates the 36-byte `PARTUUID` in `/cmdline.txt`, `/loader/entries/gokrazy.conf`, and (when present) `/extlinux/extlinux.conf` and `/ze-bootargs.env`; `gptdisk.Perform` patches every located range to the existing run's boot GUID.
4. **USB installer build (`ze appliance usb <name>`):** validates config, model (`firmware` must omit `bios`-only; `uefi` or `u-boot` accepted), image `.sha256`, kernel arch, initrd, and `e2fsprogs` (`mkfs.ext4`, `debugfs`, `e2fsck`). Assembles Partition 1 (FAT16B: vendored `systemd-boot`, `loader.conf`, `entries/ze-install.conf`, `extlinux/extlinux.conf`, `boot.scr` on `arm64`, `/boot/kernel`, `/boot/initrd.img.gz`, optional `/<dtb>`), verifies Partition 1 fits FAT16B, formats and populates Partition 2 (`ext4`: `/ze-install/manifest.json`, `media-id`, `<name>.img.gz`, `.sha256`), writes a 2-partition GPT image via `gptdisk`, and atomically renames into place.
5. **On-device USB install:** firmware boots Partition 1 (UEFI via `BOOTAA64.EFI`/`BOOTX64.EFI`, or U-Boot via `extlinux.conf`/`boot.scr`), starting Ze's installer kernel + initrd. `findISOMedia` probes `iso9660` first, then direct `ext4`/`vfat` partitions for `/ze-install/media-id` matching `ze.media-id`, records the USB whole disk in `sourceDisks` so it cannot be selected as target, and hands off to the existing `runISO` flow (judgment, SHA-256 verification, write/update, `/perm` growth, unmount, poweroff).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Builder ↔ `gokrazy/tools` packer | Prepared kernel package (`boot.scr`, optional `*.dtb`) + vendor patch for `writeCmdline` | No |
| Builder ↔ pinned `gokrazy` runtime | FAT16B boot files updated in place by patched `modifyCmdline` | No |
| `ze appliance usb` ↔ target firmware (UEFI / U-Boot) | 2-partition GPT `.usb.img` with FAT16B Partition 1 and `ext4` Partition 2 | No |
| USB media ↔ `ze install disk` initrd | `/ze-install/media-id`, `manifest.json`, `<name>.img.gz`, and `.sha256` on Partition 2 (`ext4`) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `cmd/`, `vendor/github.com/gokrazy/`, and `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/` for `extlinux`, `ze-bootargs`, `boot.scr`, `FindRootArgs`, and `modifyCmdline`. Positive controls: `vendor/github.com/gokrazy/tools/internal/packer/write.go` (`kernelGlobs` already names `boot.scr`), `internal/core/bootcode/rootarg.go` (`FindRootArgs` called by `internal/core/gptdisk/place.go`), and `third_party/gokrazy/modcache/.../update.go` (`modifyCmdline` called by `switchRootPartition`, `enableTestboot`, and `gokrazy.go`). No existing Ze file writes or reads `/extlinux/extlinux.conf` or `/ze-bootargs.env`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Boot FAT16B `/extlinux/extlinux.conf` and `/ze-bootargs.env` | writer | `vendor/github.com/gokrazy/tools/internal/packer/write.go` `writeCmdline` (via `internal/le/vendorpatch`) | writes `/cmdline.txt` and `/loader/entries/gokrazy.conf` today | extend: also emit space-padded `/extlinux/extlinux.conf` and `/ze-bootargs.env` |
| Boot FAT16B `/extlinux/extlinux.conf` and `/ze-bootargs.env` | writer | `third_party/gokrazy/modcache/.../update.go` `modifyCmdline` (via `third_party/gokrazy/patches/`) | rewrites `/cmdline.txt` and `/loader/entries/gokrazy.conf` in place | extend: update both U-Boot files in place when present; skip absent files so older field images still update |
| Boot FAT16B `/extlinux/extlinux.conf` and `/ze-bootargs.env` | writer | `internal/core/gptdisk/place.go` `Perform` | patches `root=PARTUUID` spans from `bootcode.FindRootArgs` | extend: patch optional U-Boot file spans returned by `FindRootArgs` |
| Boot FAT16B `/extlinux/extlinux.conf` and `/ze-bootargs.env` | reader | `internal/core/bootcode/rootarg.go` `FindRootArgs` | reads `/cmdline.txt` and `/loader/entries/gokrazy.conf` | extend: locate `PARTUUID` in `/extlinux/extlinux.conf` and `/ze-bootargs.env` when present |
| Boot FAT16B `/extlinux/extlinux.conf` and `/ze-bootargs.env` | reader | External: U-Boot firmware (`bootstd`/`distro_bootcmd`, `env import -t`) | external bootloader contract | preserve compatibility with both `extlinux` and `boot.scr` |
| Boot FAT16B `/boot.scr` | writer | `internal/appliance/instance/kernelpkg.go` `assembleKernelPackage` via `internal/core/ubootscr` | packs `kernelGlobs` including `boot.scr` | new writer for `arm64`; omitted for `amd64` |
| Boot FAT16B `/boot.scr` | reader | `internal/core/ubootscr` `Parse` (tests) and external U-Boot firmware (`bootmeth_script` / `source`) | external bootloader contract | new reader/verifier in Go |
| USB installer `.usb.img` | writer | `internal/appliance/cmd_usb.go` | new subcommand reusing `internal/thirdparty/fat`, `gptdisk`, vendored `systemd-boot`, and `e2fsprogs` | new writer; `cmd_iso.go` untouched |
| USB installer `.usb.img` | reader | External: UEFI `systemd-boot` (`BOOTX64.EFI`/`BOOTAA64.EFI`) and U-Boot (`extlinux`/`boot.scr`) on Partition 1 | external firmware contracts | new consumer path for Partition 1 |
| USB installer `.usb.img` | reader | `internal/install/disk/iso.go` `findISOMedia` + `checkISOContent` on Partition 2 (`/ze-install/`) | mounts `iso9660` today; Ventoy mounts `vfat`/`exfat`/`ext4` for `*.iso` | extend: probe direct `ext4`/`vfat` `/ze-install/media-id` after `iso9660` and before Ventoy fallback |

### Integration Points
- `internal/core/ubootscr` — new pure-Go leaf imported by `internal/appliance/instance` and `internal/appliance`.
- `internal/core/bootcode` (`RootArgLocations`) — gains optional byte ranges for `/extlinux/extlinux.conf` and `/ze-bootargs.env` (zero value means absent).
- `internal/core/gptdisk` (`Perform` and new 2-partition GPT writer) — patches present U-Boot ranges and emits Partition 1 + Partition 2 GPT images.
- `internal/appliance` (`applianceCommands`, `register.go`, `doctor_checks.go`, `cmd_usb.go`, `kernelbuilder/worker.go`) — wires `ze appliance usb`, declares its flags, checks `e2fsprogs` prerequisites, and builds/copies `arm64` `dtbs` when requested.
- `internal/install/disk` (`findISOMedia`) — shares `checkISOContent` and `runISO` across `iso9660` CD-ROM, direct `ext4`/`vfat` USB, and Ventoy `*.iso`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | USB installer uses `internal/thirdparty/fat`, `gptdisk`, `e2fsprogs`, and `runISO`; `boot.scr` flows through gokrazy's existing `kernelGlobs` |
| No unintended coupling (components stay isolated) | Yes | `ubootscr` and `bootcode` are core leaf packages with no appliance/daemon imports; `internal/install/disk` adds zero external commands |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses vendored `systemd-boot`, `kernelGlobs`, `modifyCmdline`, `FindRootArgs`, `checkISOContent`, and `runISO` instead of building a second installer or boot updater |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host image generation and boot-time script encoding |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `usb` registers in `applianceCommands()` and `register.go` (`RegisterCommandFlags`) inside `internal/appliance` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/appliance/main.go` and `register.go`: `subcommands()` and `applianceHelpEntries()` derive from `applianceCommands()`; completion derives from `RegisterCommandFlags` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Pure-Go `boot.scr` with 64-byte big-endian `legacy_img_hdr` and 8-byte script-size prefix boots in real `arm64` U-Boot | `docs/architecture/appliance/gokrazy-build-pins.md`, Facts (unverified upstream U-Boot layout) | Script fails CRC or `source` parsing in U-Boot | Reading pinned upstream U-Boot `include/image.h` and `boot/image-board.c`, plus `u-boot-qemu` boot test | unvalidated |
| A-2 | Target U-Boot firmware supports `extlinux` (`sysboot`), `boot.scr` (`distro_bootcmd`/`bootstd` with `devtype`/`devnum`/`distro_bootpart` and `env import -t`), or `bootefi` | `docs/architecture/appliance/gokrazy-build-pins.md`, Facts (unverified upstream U-Boot docs) | A board's U-Boot skips automatic boot and needs board-specific env commands | `u-boot-qemu` proof plus `printenv`/`version` capture on physical hardware | unvalidated |
| A-3 | On `arm64` boards whose U-Boot supplies a valid Device Tree at `${fdtcontroladdr}`, booting without an on-disk `.dtb` works; other boards name `dtb` in their `.model` file | Standard U-Boot `booti` behavior; ET2700 Fact in `docs/architecture/appliance/hardware-models.md` | Kernel hangs early with no hardware description until `dtb` is supplied | `u-boot-qemu` boot test plus physical ET2700 delivery capture | unvalidated |
| A-4 | Vendored `systemd-bootx64.efi` and `systemd-bootaa64.efi` boot Ze's installer kernel + initrd directly from FAT16B Partition 1 via `/loader/entries/ze-install.conf` | `vendor/github.com/gokrazy/tools/third_party/systemd-250.5-1/systemd.go` and existing gokrazy UEFI appliance boot | UEFI firmware fails to auto-select `ze-install.conf` or hangs at menu | `./le test qemu installer-usb` under UEFI firmware | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Vendor U-Boot omits `extlinux` or uses non-default RAM load addresses | Box drops to U-Boot prompt or fails `load` command | Ship `/extlinux/extlinux.conf`, `/boot.scr` + `/ze-bootargs.env`, and `/EFI/BOOT/BOOTAA64.EFI` together; record board-specific `printenv` on delivery |
| R-2 | In-place `modifyCmdlineFile` overflows reserved FAT extent on `--testboot` | `updated boot command line needs N bytes but its reserved FAT extent has M` | Reserve 64 trailing spaces before newline in `/extlinux/extlinux.conf` and `/ze-bootargs.env` (matching `/cmdline.txt` and `gokrazy.conf`); unit-test repeated `--testboot` and slot switches |
| R-3 | Partition 1 FAT16B overflows (~128 MiB ceiling) when large installer kernel + initrd + DTBs are staged | `ze appliance usb` build fails during FAT flush | Pre-check staged Partition 1 byte sum against the FAT16B ceiling before formatting; keep compressed `.img.gz` payload strictly on Partition 2 (`ext4`) |
| R-4 | `systemd-boot` waits indefinitely on menu during unattended USB install | QEMU UEFI install test times out before kernel output | Emit `/loader/loader.conf` with `default ze-install.conf` and `timeout 3` |
| R-5 | Direct `ext4` scan in `findISOMedia` accidentally mounts an unrelated target disk or fails to exclude the USB stick | Target disk list missing or USB stick offered as target | Require exact `/ze-install/manifest.json`, `/ze-install/images/<image>`, and matching `/ze-install/media-id`; mount read-only; add source disk name to `sourceDisks` before `findTargetDisk` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `arm64` appliance U-Boot boot or USB installer fails; `amd64` appliances, `ze appliance iso`, and existing UEFI-only field devices remain untouched |
| How is it reverted? | Revert the spec's commits, removing `internal/core/ubootscr`, `cmd_usb.go`, the two gokrazy patches, and the `findISOMedia` direct-partition branch |
| Who else touches this path? | `spec-onie-1-hardware-model`, `spec-onie-1-model-console-and-iso`, `spec-onie-2-relative-partitions`, and `spec-onie-6-relative-runtime` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ubootscr.Encode` / `ubootscr.Parse` | → | Pure-Go 64-byte legacy header + 8-byte script prefix + CRC32 | `TestUBootScriptRoundTripAndCRC` |
| `ze appliance build` (`arm64`) | → | `assembleKernelPackage` + patched `writeCmdline` emit `boot.scr`, `/extlinux/extlinux.conf`, `/ze-bootargs.env` | `TestArm64ImageContainsUBootFiles` |
| `ze appliance usb <name>` | → | `applianceCommands()` → `runUSB` → GPT + FAT16B P1 + ext4 P2 | `TestApplianceUSBCommandWiring` |
| `findISOMedia` | → | Direct `ext4`/`vfat` `/ze-install/media-id` probe after `iso9660` | `TestFindISOMediaDiscoversExt4USBPartition` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ubootscr.Encode` and `ubootscr.Parse` called with valid and corrupted scripts | `Encode` emits a deterministic 64-byte big-endian `legacy_img_hdr` (`IH_MAGIC=0x27051956`, `IH_OS_LINUX=5`, `IH_ARCH_ARM64=22`, `IH_TYPE_SCRIPT=6`, `IH_COMP_NONE=0`, `ih_time=0`, valid header and data CRC32) plus 8-byte script-size prefix (`uint32 len`, `uint32 0`) and script payload; `Parse` returns the exact script and refuses bad magic, bad header/data CRC, non-script type, or truncated length | None: every malformed header or CRC fails `Parse` |
| AC-2 | `ze appliance build` builds an `arm64` image | The FAT16B boot partition contains `/EFI/BOOT/BOOTAA64.EFI`, `/loader/entries/gokrazy.conf`, `/cmdline.txt`, `/boot.scr`, `/extlinux/extlinux.conf`, and `/ze-bootargs.env`, all naming the exact same `root=PARTUUID=<boot-id>/PARTNROFF=1` and serial console, with 64-byte reserved padding before trailing newline on each text file. Boots to authenticated SSH under both QEMU UEFI and QEMU `u-boot-qemu` | `amd64` images omit `/boot.scr` because U-Boot is not an `amd64` target here |
| AC-3 | Gokrazy runtime `modifyCmdline` runs for A/B slot switch and `--testboot` | Rewrites `root=` and appends `gokrazy.try_boot_inactive=1` in place in `/cmdline.txt`, `/loader/entries/gokrazy.conf`, `/extlinux/extlinux.conf`, and `/ze-bootargs.env` while preserving every FAT extent length; refuses overflow before writing. When the two U-Boot files are absent (legacy field image), succeeds cleanly after updating the two UEFI files. Proven end-to-end by QEMU `u-boot-qemu` OTA push + `--testboot` rollback | Pre-spec field images without U-Boot files keep working with UEFI files only |
| AC-4 | `bootcode.FindRootArgs` and `gptdisk.Perform` run on an `arm64` image with U-Boot files | Both `/extlinux/extlinux.conf` and `/ze-bootargs.env` have their 36-byte boot `PARTUUID` located and patched to the existing run's boot GUID alongside `/cmdline.txt` and `/loader/entries/gokrazy.conf`; a mismatched `PARTUUID` in any present file is refused with `ErrInvalidBootRootArg` | Images without U-Boot files remain valid (zero byte-range means absent) |
| AC-5 | `ze appliance usb <name>` runs on a host without `xorriso` or `grub-mkstandalone` | Produces a valid 2-partition GPT `.usb.img` atomically (with Partition 1 FAT16B holding `systemd-boot`, `loader.conf`, `entries/ze-install.conf`, `extlinux/extlinux.conf`, `boot.scr` on `arm64`, `/boot/kernel`, `/boot/initrd.img.gz`, optional `/<dtb>`, and Partition 2 `ext4` holding `/ze-install/manifest.json`, `media-id`, `<name>.img.gz`, `.sha256`); refuses `bios`-only models and Partition 1 overflow above the FAT16B ceiling | `ze appliance iso` continues requiring `xorriso` and GRUB for optical/Ventoy media |
| AC-6 | The `.usb.img` boots under both QEMU UEFI and QEMU `u-boot-qemu` with a target disk attached | `findISOMedia` discovers `/ze-install/media-id` directly on Partition 2 (`ext4`), excludes the USB stick from `findTargetDisk`, verifies SHA-256, writes the image (or updates in place), grows `/perm`, unmounts, and powers off cleanly; the installed disk then boots to authenticated SSH | Ventoy `*.iso` fallback remains available after direct `iso9660` and `ext4`/`vfat` checks |
| AC-7 | Hardware model specifies `firmware: ["u-boot"]` (or `["uefi", "u-boot"]`) and optional `dtb: "<board>.dtb"` | Model validation accepts `u-boot` and valid `.dtb` filenames; `extlinux.conf`, `boot.scr`, and USB Partition 1 reference and carry `/<board>.dtb`; models without `dtb` use U-Boot's `${fdtcontroladdr}` | Models without `dtb` omit the `fdt` line in `extlinux.conf` and pass `${fdtcontroladdr}` in `boot.scr` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Builds a USB installer image without GRUB or `xorriso` and installs on a UEFI box | `ze appliance usb <name>` → GPT `.usb.img` → `systemd-boot` → `ze-install` initrd → `findISOMedia` (ext4 P2) → `runISO` → installed disk SSH | `./le test qemu installer-usb` (UEFI) |
| 2 | Installs on an `arm64` U-Boot box and pushes an A/B OTA update with `--testboot` | `ze appliance usb <name>` → U-Boot `boot.scr`/`extlinux.conf` → `ze-install` → installed disk boots via U-Boot → `ze appliance push --testboot` → rollback | `./le test qemu installer-usb` (`u-boot-qemu`) + `TestGokrazyModifyCmdlineUpdatesUBootFiles` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestUBootScriptRoundTripAndCRC` | AC-1: deterministic header fields, 8-byte script prefix, CRC32 verification, and corruption refusals | |
| `TestArm64ImageContainsUBootFiles` | AC-2: `assembleKernelPackage` generates `boot.scr` for `arm64` and omits it for `amd64`; patched `writeCmdline` emits space-padded `/extlinux/extlinux.conf` and `/ze-bootargs.env` | |
| `TestGokrazyModifyCmdlineUpdatesUBootFiles` | AC-3: A/B slot switch, repeated `--testboot`, extent-overflow refusal, and legacy-image absence tolerance | |
| `TestBootcodeFindRootArgsIncludesUBootFiles` | AC-4: locates and patches `PARTUUID` in all four files; refuses mismatched `PARTUUID` in either U-Boot file | |
| `TestApplianceUSBCommandWiring` | AC-5: `ze appliance usb` builds 2-partition GPT `.usb.img` without `xorriso`/GRUB, verifies P1 contents and P2 `/ze-install/`, refuses `bios`-only models and missing `.sha256` | |
| `TestUSBPartition1FAT16BCeilingRefusal` | AC-5: refuses staged Partition 1 exceeding FAT16B capacity with clear fix | |
| `TestFindISOMediaDiscoversExt4USBPartition` | AC-6: probes `iso9660`, then direct `ext4`/`vfat` `/ze-install/media-id`, excludes source disk, and keeps Ventoy fallback | |
| `TestModelDTBPropagatesToUBootFiles` | AC-7: optional `dtb` writes `fdt /<dtb>` in `extlinux.conf` and loads `/<dtb>` in `boot.scr`; omitted uses `${fdtcontroladdr}` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `ubootscr` script length | 1 byte to 1 MiB | 1048576 bytes | 0 bytes (empty script refused) | 1048577 bytes |
| USB Partition 1 FAT16B payload | <= FAT16B writer maximum (`internal/thirdparty/fat`, 2 KiB clusters, bounded below 128 MiB) | exact writer capacity | N/A | capacity + 1 byte |
| `dtb` filename | 1..128 chars matching `^[a-zA-Z0-9._-]+\.dtb$` | 128 chars | empty string (when key present) | 129 chars or path separator |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-usb-check` | `test/appliance/appliance-usb-check.ci` | `ze appliance usb --check <name>` reports kernel, initrd, and `e2fsprogs` readiness without requiring `xorriso` or GRUB | |
| `appliance-usb-build` | `test/appliance/appliance-usb-build.ci` | Builds `.usb.img` for an initialized appliance and validates GPT layout + `--reformat` validation | |

### Interop Tests (Scope: protocol)
N-A: no network wire protocol or routing peer; firmware compatibility is proven in QEMU (`./le test qemu installer-usb` under UEFI and `u-boot-qemu` on `arm64`).

## Subsystems changed
- `internal/core/ubootscr` - new pure-Go U-Boot legacy script (`boot.scr`) encoder and parser with CRC32 verification
- `internal/core/bootcode` - extend `FindRootArgs` to locate optional `/extlinux/extlinux.conf` and `/ze-bootargs.env` `PARTUUID` ranges
- `internal/core/gptdisk` - patch optional U-Boot file `PARTUUID` ranges during `Perform`, and provide 2-partition GPT writer for USB installer images
- `internal/appliance` - add `ze appliance usb` command, flag declarations, doctor checks, `arm64` `boot.scr` generation in kernel-package assembly, and optional `dtbs` build/copy
- `internal/install/disk` - extend `findISOMedia` to probe direct `ext4` and `vfat` partitions for `/ze-install/media-id` after `iso9660` and before Ventoy `*.iso` fallback
- `internal/le/vendorpatch` - reviewed patch against vendored `github.com/gokrazy/tools` extending `writeCmdline` to emit space-padded `/extlinux/extlinux.conf` and `/ze-bootargs.env`, plus regression test
- `third_party/gokrazy` - reviewed patch against pinned `github.com/gokrazy/gokrazy` extending `modifyCmdline` to update `/extlinux/extlinux.conf` and `/ze-bootargs.env` in place when present

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Build-host tooling and boot/installer media only; no daemon YANG config |
| YANG validation constraints | N-A | Same reason |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | Yes | `internal/appliance`: `usb` command in `applianceCommands()` and `RegisterCommandFlags("appliance usb", ...)` in `register.go` |
| CLI grammar (keyword before value) | Yes | `ze appliance usb [flags] <name>`, matching `ze appliance iso` |
| Editor autocomplete | N-A | Build-host offline command; shell completion derives from `RegisterCommandFlags` |
| Functional test for new RPC/API | Yes | `test/appliance/appliance-usb-check.ci`, `test/appliance/appliance-usb-build.ci` |
| Pipe completeness | N-A | `ze appliance` offline tooling carries no pipes |
| Env var registration | No | No new environment variable |
| Doctor check for runtime dependencies | Yes | Existing `e2fsprogs` check covers `mkfs.ext4`, `debugfs`, and `e2fsck`; `appliance usb --check` verifies kernel, initrd, and `e2fsprogs` (not GRUB/`xorriso`) |
| Doctor code per problem class | No | Build-host command refusals use `opererr` with fix line; runtime storage growth keeps `doctor-storage-not-grown` |
| Prometheus counters/metrics | N-A | Build-host and boot-time code exports no metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/installation.md` once implemented (post-release note) |
| 2 | Config syntax changed? | No | Model schema amendment tracked in `spec-onie-1-hardware-model.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`ze appliance usb`) |
| 4 | API/RPC added/changed? | No | No daemon RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/appliance.md`, `docs/guide/ze-install.md` (USB installer section) |
| 7 | Wire format changed? | Yes | `docs/architecture/appliance/gokrazy-build-pins.md` (boot partition U-Boot files + USB layout) |
| 8 | Plugin SDK/protocol changed? | No | Untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No IETF RFC; upstream U-Boot contract recorded as Facts in `gokrazy-build-pins.md` |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md` (`./le test qemu installer-usb`) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Post-release |
| 12 | Internal architecture changed? | Yes | `docs/architecture/appliance/hardware-models.md`, `gokrazy-build-pins.md`, `on-device-installer.md`, `ota-push.md`, `builder.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Offline `internal/appliance` command only |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` checked (16 mentioning docs, 8 declared design docs across `internal/appliance`, `internal/install/disk`, `internal/core/bootcode`, `internal/core/gptdisk`, and `internal/le/vendorpatch`); update anchored pages in row 12 when implementing |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ze-install.md`, `docs/guide/appliance.md` |
| 18 | Does a page written only for the website cover this area? | No | Post-release; verify `website/guides/` before release |

## Design presentation

### What changes

Every `arm64` Ze appliance image now carries both UEFI (`BOOTAA64.EFI`, `/loader/entries/gokrazy.conf`) and U-Boot (`/boot.scr`, `/extlinux/extlinux.conf`, `/ze-bootargs.env`) boot files, all kept synchronized across A/B OTA pushes, `--testboot`, and in-place reinstalls. A new `ze appliance usb <name>` command builds a 2-partition GPT USB installer image (`.usb.img`) that boots natively on both UEFI and U-Boot with no `xorriso` or GRUB dependency on the build host, reusing the existing `ze-install` initrd flow.

### Before and after

1. **Installing on a U-Boot `arm64` box:** Before, `ze appliance iso` produced a UEFI-only ISO 9660 image that pure U-Boot cannot boot, and required Linux `grub-efi-arm64-bin` plus `xorriso`. After, `ze appliance usb <name>` writes a raw `.usb.img` on macOS or Linux that boots under both UEFI (`systemd-boot`) and U-Boot (`extlinux.conf` / `boot.scr`) and installs via the exact same `ze install disk` flow.
2. **Updating a U-Boot `arm64` box:** Before, gokrazy's runtime updater and `bootcode.FindRootArgs` touched only `/cmdline.txt` and `/loader/entries/gokrazy.conf`, so a U-Boot box could not switch A/B root slots or use `--testboot`. After, all four files update in place inside their reserved FAT extents, while legacy field images lacking the U-Boot files continue updating cleanly.
3. **Choosing vendor firmware:** Before, operators had to ask hardware vendors to ship UEFI instead of U-Boot. After, hardware models can list `uefi`, `u-boot`, or both (plus an optional `dtb`), and Ze builds images and USB installers that boot on whichever firmware arrives.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Hybrid UEFI/U-Boot `.iso` via `xorriso -append_partition` | Still depends on Linux `grub-efi-arm64-bin` and `xorriso`, duplicates ~35 MiB of kernel+initrd, and relies on overlapping hybrid MBR/GPT tables that some vendor U-Boots mishandle |
| Shell out to external `mkimage` for `boot.scr` | Adds an extra build-host binary when legacy `boot.scr` is a 64-byte big-endian header plus 8-byte script-size prefix and standard CRC32 |
| First-boot-only U-Boot support (skip runtime `modifyCmdline` patch) | Leaves `ze appliance push` and `--testboot` silently broken on U-Boot devices, violating the 2026-12-21 owner decision |
| Single FAT16B USB installer partition | `internal/thirdparty/fat` produces FAT16B (~128 MiB limit), which cannot hold a 200+ MiB compressed appliance image |

### Documents departed from

1. `docs/architecture/appliance/builder.md`, opening paragraph. Before: "The packer terminates both boot command-line files with a newline after their reserved whitespace." After: on `UseGPTPartuuid` images, `writeCmdline` terminates four boot command-line files (`/cmdline.txt`, `/loader/entries/gokrazy.conf`, `/extlinux/extlinux.conf`, `/ze-bootargs.env`) with a newline after 64 bytes of reserved trailing whitespace; `modifyCmdline` consumes that padding on all present files during `--testboot` and slot switches.
2. `docs/architecture/appliance/ota-push.md`, `## Decisions` row "Stream bounded root, `bootonly`, and MBR boot-code payloads in that order". Before: "`bootonly` rewrites both command-line files ... Placement's in-place update ... performs the same boot-ID replacement in `/cmdline.txt` and `/loader/entries/gokrazy.conf`". After: stream order is unchanged, while `bootonly`, `modifyCmdline`, `bootcode.FindRootArgs`, and `gptdisk.Perform` rewrite optional `/extlinux/extlinux.conf` and `/ze-bootargs.env` as well when present (skipping absent files so pre-spec field images remain compatible).

### Choices for Thomas

Unverified Facts cited by this spec (settled during implementation and on physical delivery):
- From `docs/architecture/appliance/hardware-models.md`, Facts: "Whether an Asterfusion ET2700-2P2S unit shipped with U-Boot enables `distro_bootcmd`/`bootstd`, `extlinux`, `env import -t`, or `bootefi`, and what load addresses (`kernel_addr_r`, `ramdisk_addr_r`, `fdt_addr_r`, `fdtcontroladdr`) and `.dtb` file it uses, are unknown until observed at the unit's U-Boot prompt." (Settled by running `printenv` and `version` at the unit's U-Boot serial console.)
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "U-Boot's legacy script image (`boot.scr`, `IH_TYPE_SCRIPT = 6`) starts with a 64-byte big-endian `legacy_img_hdr` (`IH_MAGIC = 0x27051956`, `IH_OS_LINUX = 5`, `IH_ARCH_ARM64 = 22`, `IH_COMP_NONE = 0`, CRC32 over header with `ih_hcrc = 0`, CRC32 over payload in `ih_dcrc`) followed by an 8-byte multi-image script-size prefix (`uint32_t len`, `uint32_t 0`) ahead of the plain-text script bytes (`ih_size = 8 + len`)." (Settled by reading pinned upstream U-Boot `include/image.h` and `boot/image-board.c` and booting `boot.scr` in `arm64` `u-boot-qemu`.)
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "U-Boot's `distro_bootcmd` and `bootstd` (`bootmeth_extlinux`, `bootmeth_script`, `bootmeth_efi`) scan storage partitions for `/extlinux/extlinux.conf`, `/boot.scr`, and `/EFI/BOOT/BOOTAA64.EFI`, exporting `devtype`, `devnum`, `distro_bootpart`, and `prefix` to `boot.scr`, and `env import -t <addr> <size>` parses newline-terminated `KEY=VALUE` lines where `VALUE` may contain spaces and `=` (such as `bootargs=...`)." (Settled by reading pinned upstream U-Boot docs and running the QEMU `arm64` `u-boot-qemu` boot and OTA test.)
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "`systemd-boot` 250.5 reads `/loader/loader.conf` (`default <entry>`, `timeout <seconds>`) and `/loader/entries/<entry>.conf` (`title`, `linux`, `initrd`, `options`) from the EFI System Partition to boot a Linux kernel and initrd automatically." (Settled by reading pinned `systemd` v250.5 `docs/BOOT_LOADER_SPECIFICATION.md` and booting `.usb.img` in `./le test qemu installer-usb` under UEFI.)
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "GPT partition attribute bit 2 (`Legacy BIOS Bootable`, mask `0x04`) marks a GPT partition as bootable in U-Boot's EFI partition table reader (`part_get_info_efi` / `distro_bootcmd` / `bootstd`) alongside the EFI System Partition type GUID (`C12A7328-F81F-11D2-BA4B-00A0C93EC93B`)." (Settled by reading pinned upstream U-Boot `disk/part_efi.c` and the UEFI GPT partition attributes table, and booting `.usb.img` in `arm64` `u-boot-qemu`.)
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "U-Boot's `booti` command boots an `arm64` Linux `Image` via `booti <kernel_addr> <initrd_addr or -> <fdt_addr>` (using `${kernel_addr_r}`, `${ramdisk_addr_r}` or `-`, and `${fdt_addr_r}` or `${fdtcontroladdr}`), and U-Boot's `extlinux` parser (`sysboot` / `bootmeth_extlinux`) accepts `label` blocks with `linux`, `initrd`, optional `fdt`, and `append` directives so placing `fdt` above the final `append` line leaves the kernel command line as the last line." (Settled by reading pinned upstream U-Boot `doc/usage/cmd/booti.rst` and `boot/pxe_utils.c`, and booting both the `arm64` appliance image and `.usb.img` in `arm64` `u-boot-qemu`.)
- From `docs/architecture/appliance/gokrazy-build-pins.md`, Facts: "The ARM PL011 driver's `pl011_console_setup` in Linux v7.3 parses `console=ttyAMA<n>,<options>` through `uart_parse_options` and `uart_set_options` (the `serial_core.c` functions verified above), using the same `<speed>[<parity><bits>]` syntax and default `9600n8`." (Settled by reading Linux v7.3 `drivers/tty/serial/amba-pl011.c` and booting on physical `arm64` hardware under Gate G-4.)

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None open | Approach 1 (dual-boot image + `ze appliance usb` with full A/B OTA and `--testboot`) was chosen by Thomas on 2026-12-21 | Approved in Step 3 |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `internal/core/ubootscr` stub, `ze appliance usb` registration/flags, and failing wiring tests
   - Tests: `TestUBootScriptRoundTripAndCRC`, `TestApplianceUSBCommandWiring`, `TestFindISOMediaDiscoversExt4USBPartition`
   - Verify: entry points exist and fail because encoders/builders are stubs
2. **Phase: Pure-Go `boot.scr` and dual-boot `arm64` appliance image** -- implement `ubootscr.Encode`/`Parse`, verify upstream U-Boot header/docs at a pinned tag, emit `boot.scr` in `assembleKernelPackage` (with optional `dtb`), and add the reviewed `gokrazy/tools` vendor patch for `/extlinux/extlinux.conf` and `/ze-bootargs.env`
   - Tests: `TestUBootScriptRoundTripAndCRC`, `TestArm64ImageContainsUBootFiles`, `TestModelDTBPropagatesToUBootFiles`
   - Verify: tests pass; `arm64` image carries all four boot command-line files plus `boot.scr`
3. **Phase: A/B OTA, `--testboot`, and in-place reinstall parity** -- add reviewed `third_party/gokrazy/patches/` patch extending `modifyCmdline`; extend `bootcode.FindRootArgs` and `gptdisk.Perform` for optional U-Boot files
   - Tests: `TestGokrazyModifyCmdlineUpdatesUBootFiles`, `TestBootcodeFindRootArgsIncludesUBootFiles`
   - Verify: tests pass; legacy field images without U-Boot files continue updating cleanly
4. **Phase: `ze appliance usb` and on-device direct `ext4`/`vfat` discovery** -- implement 2-partition GPT USB image builder (using vendored `systemd-boot`, `internal/thirdparty/fat`, `gptdisk`, and `e2fsprogs`), optional `dtbs` build and shared `copyDTBs` helper across both `copyRuntimeOutputs` and `copyInstallerOutputs` in `kernelbuilder/worker.go`, and direct `ext4`/`vfat` `/ze-install/media-id` probe in `internal/install/disk/iso.go`
   - Tests: `TestApplianceUSBCommandWiring`, `TestUSBPartition1FAT16BCeilingRefusal`, `TestFindISOMediaDiscoversExt4USBPartition`, `appliance-usb-check.ci`, `appliance-usb-build.ci`, `./le test qemu installer-usb` (UEFI + `arm64` `u-boot-qemu`)
   - Verify: USB installer boots and installs cleanly under both UEFI and U-Boot; OTA push + `--testboot` rollback pass under `u-boot-qemu`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 through AC-7 implemented and proven |
| Feature completeness | Install, boot, OTA push, `--testboot`, and in-place reinstall all work for both UEFI and U-Boot |
| Correctness | Every U-Boot file stays within its reserved FAT extent; legacy images without U-Boot files never fail |
| Naming | Flags and JSON keys use kebab-case matching `ze appliance iso` |
| Data flow | Zero external binaries (`exec.Command`) in `internal/install/disk`; zero `xorriso`/`grub` dependency in `ze appliance usb` |
| Operator errors and doctor codes | Missing `e2fsprogs`, Partition 1 overflow, `bios`-only model, and missing `.sha256` return `opererr` with `kernelbuilder.HostDriver` repair |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `internal/core/ubootscr` | `go test -race ./internal/core/ubootscr/...` |
| Patched `gokrazy/tools` + `third_party/gokrazy` | `go test -race ./internal/le/vendorpatch/...` |
| `bootcode` + `gptdisk` U-Boot sync | `go test -race ./internal/core/bootcode/... ./internal/core/gptdisk/...` |
| `ze appliance usb` + `findISOMedia` | `go test -race ./internal/appliance/... ./internal/install/disk/...` + `appliance-usb-check.ci`, `appliance-usb-build.ci` |
| Dual UEFI + U-Boot end-to-end boot/OTA | `./le test qemu installer-usb` (UEFI + `u-boot-qemu`) |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Reject `dtb` values with path separators, `..`, or non-`.dtb` suffix; validate `target`, `media-id`, and `image` names with existing `iso` regexes |
| Integrity verification | `ubootscr.Parse` verifies both header and data CRC32; `ze appliance usb` requires `.sha256` sidecar and verifies image hash before staging |
| Target safety | Direct `ext4`/`vfat` USB partition is mounted read-only and added to `sourceDisks` so the installer can never overwrite the USB medium |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read Current Behavior and upstream U-Boot source |
| Vendor/runtime patch fails upstream reversal | Regenerate patch with clean review stamp against pinned upstream |
| Physical ET2700 U-Boot uses non-standard path/addresses | Record exact `printenv` output in `hardware-models.md` Facts and adjust script |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Dual-boot `arm64` appliance image with both `extlinux.conf` and `boot.scr` + `ze-bootargs.env` | `boot.scr` only; `extlinux.conf` only | Maximizes compatibility across older `distro_bootcmd` and newer `bootstd` U-Boot builds |
| Raw 2-partition GPT USB image (`ze appliance usb`) using vendored `systemd-boot` and `e2fsprogs` | Hybrid ISO via `xorriso -append_partition`; single FAT16B partition | Avoids `xorriso`/GRUB dependency (builds natively on macOS and Linux), avoids hybrid MBR/GPT quirks, and avoids FAT16B's ~128 MiB limit |
| Patch both `gokrazy/tools` and `third_party/gokrazy` runtime for U-Boot cmdline sync | First-boot-only U-Boot | Keeps A/B OTA pushes and `--testboot` working identically on UEFI and U-Boot boxes |

## Known Limitations
- U-Boot ONIE-in-flash whitebox switches (MTD/flash layout, `fw_setenv` return-to-ONIE) remain outside scope of this spec and `spec-onie-0-umbrella.md`.
- Physical hardware verification for any specific vendor U-Boot (including Asterfusion ET2700-2P2S) awaits unit delivery and `printenv` / `version` capture.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

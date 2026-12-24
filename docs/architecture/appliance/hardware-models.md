# Hardware models

The appliance builder takes a hardware model as an input.
`ze-host appliance init --model <model> <name>` writes the model's name into the
appliance config as `image.model`, and a `--config` file can state the field.
The config holds a copy of one fact of the model, its architecture. `init`,
`build`, `iso` and `kernel` compare the copy with the model, and refuse a config
that contradicts it. `iso` and `kernel` take the installer kernel profile from
the model when the config states none. `show` prints the name of the model. No
command puts the model's console, drivers or firmware modes into an image yet.
<!-- source: internal/appliance/config.go -- checkArchAgainstModel, installerKernelProfile -->
<!-- source: internal/appliance/cmd_init.go -- initModel -->

This page holds Thomas's decisions about the model and what was observed of the
hardware a first model describes. The model file and its registry are described
in [kernel-profiles.md](kernel-profiles.md), "The hardware model registry".
`plan/post-release/features/spec-onie-1-shipped-models.md` adds the
description of the file format, the registry and the shipped models.

A hardware model names a box to the builder. It carries the facts that depend
on the hardware (architecture, installer kernel profile, serial console,
firmware mode, the drivers the box needs, and for a switch the ONIE platform
strings its installer accepts), so that an operator names the box and does not
spell those facts out. The firmware modes a model states are the modes the
box's firmware can start a boot program in, legacy BIOS, UEFI, U-Boot or any
combination. `ze appliance iso` requires UEFI, because the ISO starts under
UEFI only, while `ze appliance usb` requires UEFI or U-Boot. The mode a switch's
ONIE booted in is not a model value: the ONIE installer reads it on the
switch. A model may leave the serial console unstated: the
image then keeps the console of the checked-in gokrazy config and the ISO
installer its per-architecture console, as for an appliance with no model.
`generic` is the name of having no model. The first model files planned are
the captured board's (the one N100 board Thomas uses, "Design decisions"),
the Dell S4048-ON's and the Dell S5232F-ON's. The captured board's model
states no console: the kernel command line of the captured board's unit names none and its active console
is `tty0` ("Facts").

What was observed of the two Dell switches is on `onie-installer.md`, "Facts",
because it was read from ONIE's and SONiC's files about them. What the
runtime kernel builds for a model's devices is on `kernel-profiles.md`,
"Facts".

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)". | A builder where the operator of a box that has a model must spell out its per-hardware facts, and a model input that serves the switches and leaves the N100 out. | plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-28 |
| The n100 model is the one board Thomas uses, the one captured in the fixture n100-4x-igc. Its name is a label chosen after its CPU and may change: no code, option, test or page depends on the spelling n100, and renaming the model changes only its own declaration. The board's business product name is not written in the repository. The fixture is `internal/component/host/testdata/n100-4x-igc` (BIOS `BKHD1264NP4LV11R007A`), and the drivers the model names are the board's own. In Thomas's words (voice-transcribed), on 2026-11-28: "yes, use the captured board for n100", and on 2026-11-29: "The N100 is one board we use. It's a name we give it, so that's a short name. We may change the name later, so make sure that if it's an option, it's not tied to that name. We have a product name for it in the business. I may not want to expose it to the repo, so n100 is what I call it now Because it is the CPU used". | Code, a CLI option, a test or a page keyed to the literal name n100 other than the model's own declaration; the product name in the repository; treating any other N100 board as this model; and an n100 model that names no driver, or drivers other than the board's own. | plan/post-release/features/spec-onie-1-hardware-model.md, plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-29 |
| The n100 model names `IGC` for its four network ports, `BLK_DEV_NVME` for its NVMe controller, and `SATA_AHCI` with `BLK_DEV_SD` for the board's own SATA controller, so a SATA disk added to any unit works. The SATA disk on the unit that was read is an extra drive fitted to that unit and is not part of the board. Thomas was asked: the SATA disk on the checked unit is an extra drive, not part of the board; (a) the n100 model keeps naming `SATA_AHCI` and `BLK_DEV_SD` as the board's own SATA controller (the N100 SoC's AHCI controller 8086:54d3, on every unit), so a SATA disk added to any unit works, or (b) drop them as the extra drive's. His answer (voice-transcribed): "a". | An n100 model without `SATA_AHCI` and `BLK_DEV_SD`, and a design that treats the extra SATA disk, its model or its size as part of the board. | plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-29 |
| Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier. In Thomas's words on 2026-12-21: "we should be able to install whatever is provided to us". | Requiring an operator to request UEFI instead of U-Boot from a hardware vendor to install Ze on an arm64 appliance, or shipping an arm64 U-Boot boot path that breaks A/B OTA updates or `--testboot`. | plan/post-release/features/spec-appliance-uboot-boot-and-install.md | 2026-12-21 |

## Facts

The N100 hardware evidence is of two kinds. The fixture
`internal/component/host/testdata/n100-4x-igc` is a `/proc` and `/sys` tree the
host inventory tests read, and each row that names the fixture says what it
holds. Thomas's unit of the captured board, the captured board's unit below,
was read on 2026-11-29, read-only and at his order, and each row that names
the captured board's unit says what that read showed. The unit carries the
fixture's BIOS version; whether the fixture was captured on that same unit was
not read. The Source of a unit row is
`plan/records/captured-board-unit-read-2026-11-29.md`, which holds the values
as the session that ran the read transcribed them; the raw output of the read
was not kept. One row is of a later read, on 2026-12-22, of the N100 unit's
MMC devices and root file system; it does not show that the unit is the one
read on 2026-11-29. Three rows are about the installer: which profile the installer-kernel README gives
a headless box, what it says of the N100's screen, and the firmware mode of
the unit.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The fixture `n100-4x-igc` is a `/proc` and `/sys` tree of one machine with an Intel N100 CPU that ran Ubuntu's 6.8.0-110 kernel, edited for tests: its `proc/cmdline` holds `root=UUID=xxx`. | internal/component/host/testdata/n100-4x-igc/proc/cpuinfo, internal/component/host/testdata/n100-4x-igc/proc/version, internal/component/host/testdata/n100-4x-igc/proc/cmdline, 37108e9d5e | verified: the three files read; commit 37108e9d5e added the tree | 2026-11-28 |
| The fixture's `proc/version` names an amd64 kernel build: the compiler is `x86_64-linux-gnu-gcc-13` and the build host `lcy02-amd64-001`. | internal/component/host/testdata/n100-4x-igc/proc/version | verified: the file read | 2026-11-28 |
| The fixture's BIOS version is `BKHD1264NP4LV11R007A`, and its DMI product name and board name are both `Default string`. | internal/component/host/testdata/n100-4x-igc/sys/class/dmi/id/bios_version, internal/component/host/testdata/n100-4x-igc/sys/class/dmi/id/product_name, internal/component/host/testdata/n100-4x-igc/sys/class/dmi/id/board_name | verified: the three files read | 2026-11-28 |
| The fixture's `sys/class/dmi/id` holds twelve files: `bios_date` is `11/20/2023`, `bios_revision` is `5.26`, `bios_vendor` is `American Megatrends International, LLC.`, `bios_version` is `BKHD1264NP4LV11R007A`, `chassis_type` is `3` and `product_uuid` is `03000200-0400-0500-0006-000700080009`, and `board_name`, `board_vendor`, `chassis_vendor`, `product_name`, `product_version` and `sys_vendor` are each `Default string`. | internal/component/host/testdata/n100-4x-igc/sys/class/dmi/id | verified: the directory listed and each of its twelve files read | 2026-11-29 |
| The fixture holds four network ports on the `igc` driver, `enp1s0` to `enp4s0`, each with PCI ID `8086:125C`. | internal/component/host/testdata/n100-4x-igc/sys/class/net | verified: the `device/uevent` file of each port read | 2026-11-28 |
| The fixture's `sys/class/net` holds seven entries: `docker0`, `lo` and the five `enp` interfaces `enp1s0` to `enp5s0`. | internal/component/host/testdata/n100-4x-igc/sys/class/net | verified: the directory listed | 2026-11-28 |
| The fixture's fifth `enp` interface, `enp5s0`, has no carrier and is the down interface of the NIC test; its `device/uevent` holds two lines where that of `enp1s0` holds six. | internal/component/host/testdata/n100-4x-igc/sys/class/net/enp5s0/device/uevent, internal/component/host/nic_linux_test.go | verified: the two uevent files, the `carrier` file and the test read | 2026-11-28 |
| The fixture's partitions, `nvme0n1p1` and `nvme0n1p2`, are on its NVMe disk `nvme0n1`, model `BKHD NVME-128G`. | internal/component/host/testdata/n100-4x-igc/sys/class/block | verified: the directory listed and the model file read | 2026-11-28 |
| The fixture's second disk, `sda`, has the model `ST1000LM048-2E71` and no partition. | internal/component/host/testdata/n100-4x-igc/sys/class/block/sda/device/model, internal/component/host/testdata/n100-4x-igc/sys/class/block | verified: the model file read and the directory listed | 2026-11-28 |
| The fixture's `sda` is a SATA disk behind an AHCI controller. | internal/component/host/testdata/n100-4x-igc/sys/class/block/sda/device/model, plan/records/captured-board-unit-read-2026-11-29.md | unverified: SATA is read from the disk's model number alone, and the board's SATA controller, read on the captured board's unit on 2026-11-29, is an AHCI controller (the unit row below), but the fixture holds no driver line for the controller `sda` sits behind, and whether the fixture was captured on that unit was not read. `readlink -f /sys/class/block/sda` on the unit the fixture was captured on, which names the PCI device the disk sits behind, settles it | 2026-11-29 |
| The fixture's `proc/cmdline` is `BOOT_IMAGE=/boot/vmlinuz-6.8.0-110-generic root=UUID=xxx ro quiet splash` and holds no `console=` argument. | internal/component/host/testdata/n100-4x-igc/proc/cmdline | verified: the file read | 2026-11-28 |
| The BIOS version of the captured board's unit is `BKHD1264NP4LV11R007A`, the fixture's. | plan/records/captured-board-unit-read-2026-11-29.md | verified: read on the captured board's unit on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed the value, and the raw output was not kept | 2026-11-29 |
| The kernel command line of the captured board's unit holds no `console=` argument, and its active console is `tty0`. | plan/records/captured-board-unit-read-2026-11-29.md | verified: read on the captured board's unit on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed the values, and the raw output was not kept; whether the unit has a serial port was not read | 2026-11-29 |
| The captured board's unit has a SATA controller with PCI ID `8086:54d3` and class `0x010601`, bound to the `ahci` driver. | plan/records/captured-board-unit-read-2026-11-29.md | verified: read on the captured board's unit on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed the values, and the raw output was not kept | 2026-11-29 |
| The captured board's unit has four network ports with PCI ID `8086:125c`, on the `igc` driver. | plan/records/captured-board-unit-read-2026-11-29.md | verified: read on the captured board's unit on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed the values, and the raw output was not kept | 2026-11-29 |
| The captured board's unit has an NVMe controller with PCI ID `126f:2263`. | plan/records/captured-board-unit-read-2026-11-29.md | verified: read on the captured board's unit on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed the value, and the raw output was not kept | 2026-11-29 |
| The captured board's unit has an SD and eMMC host controller with PCI ID `8086:54c4`, on the `sdhci-pci` driver. | plan/records/captured-board-unit-read-2026-11-29.md | verified: read on the captured board's unit on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed the values, and the raw output was not kept; the drivers the captured board's model names ("Design decisions") do not include it, and choice 3 of `plan/post-release/features/spec-onie-1-shipped-models.md` settles that they stay without it | 2026-11-29 |
| On the N100 unit read on 2026-12-22, `/sys/bus/mmc/devices` lists no device, and the root file system is ext4 on `/dev/nvme0n1p2`, a partition of an NVMe disk. | plan/records/n100-unit-mmc-read-2026-12-22.md | verified: Thomas ran `ls -l /sys/bus/mmc/devices; findmnt /` on the N100 unit on 2026-12-22, read-only, and returned the output: `total 0` for the listing, and the source `/dev/nvme0n1p2` with type `ext4` for `/`; the output holds nothing that identifies the unit, so it does not show that this is the captured board's unit read on 2026-11-29, nor whether a driver was bound to an SD and eMMC host when the listing was made; whether the board has a card slot, and whether one was empty, was not read | 2026-12-22 |
| The SATA disk on the captured board's unit is an extra drive fitted to that one unit and is not part of the board. | plan/records/captured-board-unit-read-2026-11-29.md | verified: Thomas's statement on 2026-11-29, held in the record as the session understood it; the D-14 row of "Design decisions" restates it | 2026-11-29 |
| The installer-kernel README gives `hardware` as the profile for a bare-metal PXE or ISO install on a headless box with a serial console, `hardware-kms` as the one for bare metal where a working monitor is needed, and `qemu` as the one for QEMU tests. | deploy/kernel/installer/README.md | verified: the table of the README section "Profiles" read | 2026-11-28 |
| The installer-kernel README says that on Intel Alder Lake-N and Twin Lake iGPUs, the N100 among them, the firmware drops display output at EFI ExitBootServices(): the `hardware` profile boots on serial with a black monitor, and `hardware-kms` is the profile for operators who need monitor output. | deploy/kernel/installer/README.md | verified: the README section "Monitor output on Intel Alder Lake-N and newer" read | 2026-11-28 |
| The captured board's unit boots under UEFI. | plan/records/captured-board-unit-read-2026-11-29.md | verified: `/sys/firmware/efi` is present on the captured board's unit, read on 2026-11-29, read-only, at Thomas's order; the session that ran the read transcribed it, and the raw output was not kept; whether its firmware also offers a legacy BIOS boot was not read | 2026-11-29 |
| The Asterfusion ET2700-2P2S reference platform is specified as a Marvell OCTEON 10 CN103 arm64 box with 8 Neoverse N2 cores, 16 to 48 GB RAM, 2x100G and 2x10G ports on the SoC, and UEFI boot. | plan/private/spec-vpp-edge-0-umbrella.md | unverified: hardware inventory read (`lspci -nnk`, `/proc/cpuinfo`, `/sys/firmware/efi`) on a physical loan ET2700-2P2S unit settles the exact PCI IDs, RAM, ports, and UEFI/serial layout | 2026-12-18 |
| The exact Linux 7.3 arm64 kernel drivers, firmware blobs, and serial console device required to boot Ze's appliance image on an Asterfusion ET2700-2P2S are unknown until observed on a physical loan unit. | plan/private/spec-vpp-edge-0-umbrella.md | unverified: booting Ze's arm64 kernel on a loan ET2700-2P2S unit and recording `dmesg`, `/proc/cmdline`, and loaded drivers settles Gate G-4 | 2026-12-18 |
| Whether an Asterfusion ET2700-2P2S unit shipped with U-Boot enables `distro_bootcmd`/`bootstd`, `extlinux`, `env import -t`, or `bootefi`, and what load addresses (`kernel_addr_r`, `ramdisk_addr_r`, `fdt_addr_r`, `fdtcontroladdr`) and `.dtb` file it uses, are unknown until observed at the unit's U-Boot prompt. | plan/post-release/features/spec-appliance-uboot-boot-and-install.md | unverified: running `printenv` and `version` at the U-Boot serial console of a physical ET2700-2P2S unit settles it | 2026-12-21 |

## Related

- `kernel-profiles.md` for the installer kernel profile a model names and for
  how a driver is built in or loaded
- `builder.md` for the appliance config a model supplies defaults to
- `onie-installer.md` for the two switch models' upstream facts

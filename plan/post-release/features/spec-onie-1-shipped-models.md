# Spec: onie-1 -- the shipped hardware models and the drivers the runtime kernel carries for them

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Shipping models for the N100 board and two Dell switches is added platform support for the builder; today's images build and boot without it. |
| RFC gaps | - |
| Depends | spec-onie-1-hardware-model (the model file format the three files follow), spec-onie-1-runtime-fragment-reader (the comparison `TestEveryShippedModelDriverIsInTheRuntimeFragments` runs) |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-1 to D-16 and the research; D-1, D-2, D-13 and D-14 bind this spec). One of the five hardware model specs, listed in `spec-onie-1-hardware-model.md`.

## Task

The first models are `generic` (no model, the default: `spec-onie-1-hardware-model.md`),
`n100`, `dell-s4048-on` and `dell-s5232f-on`. This spec ships the three model
files, records where each value they state comes from, and puts in the shared
runtime kernel's fragments every driver they name, in the form its kind needs.

The `n100` model is the one board Thomas uses, the one captured in the fixture
`internal/component/host/testdata/n100-4x-igc/` (BIOS `BKHD1264NP4LV11R007A`;
D-13). Its name is a label: nothing this set plans is keyed to the spelling
`n100` other than the model's own file ("How the plan stays free of the name
`n100`"). The model names the board's own drivers (D-14): `IGC` for its four
ports, loadable, and, built in, `BLK_DEV_NVME` for its NVMe controller and
`SATA_AHCI` with `BLK_DEV_SD` for the board's own SATA controller. The n100
unit, read on 2026-11-29, shows each device (`hardware-models.md`, "Facts").
The unit also has an SD and eMMC host controller. The model does not name its
driver (choice 3, settled on 2026-12-22): the N100 unit read that day lists no
MMC device and has its root on NVMe. The model states no serial console: neither
the unit's command line nor the fixture's holds a `console=` argument, so an
`n100` image and its installer keep today's consoles. That the built kernel
loads `igc` on the unit is still proven only by the unit's first boot (R-6).

The two switch models state the values of "Where each model value comes
from", most of them read in upstream ONIE or SONiC files and none on a unit,
until Thomas's unit output replaces them (assumptions A-2, A-5). The pages
mark both switch models unproven on hardware.

The shared runtime kernel is the only kernel every image boots, so the driver
requests the shipped models add reach every image. Of those requests only
`CONFIG_IXGBE=m` changes the built kernel. `CONFIG_SATA_AHCI` and
`CONFIG_BLK_DEV_SD` are in no runtime fragment, but Linux `defconfig`, which
the kernel build starts from, already builds both in on both architectures
(`kernel-profiles.md`, "Facts"). This work states the two in `runtime.config`
and asserts them and `CONFIG_BLK_DEV_NVME` in `runtime.require`, so a later
fragment or a `defconfig` change cannot drop one unseen; `CONFIG_BLK_DEV_NVME`
moves out of `unverifiedRuntimeSymbols`. A built-in driver is asserted only
when its symbol exists on both architectures, because one manifest applies to
both (`kernel-profiles.md`, "Built in or loadable"); an architecture-only
symbol would be acknowledged in `unverifiedRuntimeSymbols` with the model as
its reason, and the shipped models name none.

The ONIE installer (`spec-onie-3-installer.md`) reads the switch models to
learn which switches its file may install on. This spec does not build that
installer.

## Required Reading

### Architecture Docs
- [ ] `internal/appliance/README.md`, `deploy/README.md` and `docs/architecture/appliance/README.md`
  → Constraint: an image already in the field is the contract; this spec changes the shared runtime kernel every image boots, by one module.
- [ ] `docs/architecture/appliance/kernel-profiles.md`
  → Constraint: "Built in or loadable": a physical NIC driver is loadable, a boot-critical device built in; one manifest applies to both architectures, so `runtime.require` cannot name a symbol that exists on one only. `deploy/kernel/installer/hardware.require` asserts `CONFIG_SATA_AHCI`, and the installer-kernel README builds the `hardware` profile for arm64 as well as amd64.
- [ ] `docs/architecture/appliance/hardware-models.md`, "Design decisions" and "Facts"
  → Decision: D-2, D-13 and D-14 are its rows; every value of the `n100` model rests on one of its Facts rows.
- [ ] `docs/architecture/appliance/onie-installer.md`, "Design decisions" and "Facts"
  → Decision: D-1, both switches are amd64. Every switch model value rests on one of its Facts rows.
  → Constraint: its other four decisions (D-3 pure Go, D-4 ONIE survives, D-7 ONIE is only the installer, D-8 the return to ONIE) bind this work too, because phase 3 corrects the page's Facts rows; each has its row in "Design documents".

**Key insights:**
- What the runtime kernel builds of the drivers the models name is recorded on `kernel-profiles.md`, "Facts", and cited row by row in "Design documents": the two disk symbols, NVMe with `IGC`, `IXGBE`, `IXGBE`'s Kconfig entry, and the symbols that entry needs on arm64. The cache keys read, with their dates, are in each row's Status and in the page's "Runtime kernel provenance" paragraph.
- That no change to the kernel's inputs from 2026-11-20 to commit 311680cb67 named a disk or NIC driver is a row of the same page, "Of the commits from 2026-11-20 to 311680cb67", also cited in "Design documents". No amd64 kernel written after 2026-11-27 was read, so on amd64 the driver values of today's inputs are inferred from that row, and the amd64 rebuild phase 2 owes settles them.
- `runtime.config` sets `CONFIG_ATA` and `CONFIG_SCSI`, both acknowledged in `unverifiedRuntimeSymbols`.
- The fixture `n100-4x-igc` (commit 37108e9d5e; `cpu_linux_test.go` asserts its CPU as `Intel(R) N100`) was taken from one unit and edited for tests; its ports, disks, DMI values and command line are the `hardware-models.md` "Facts" rows cited in "Design documents". The fifth `enp` interface is the NIC test's own (`nic_linux_test.go`: "Fixture has 4 up NICs + 1 down NIC"), `sda` is read as a SATA disk from its model number alone, and whether the fixture was captured on the unit read on 2026-11-29 was not read.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `deploy/kernel/runtime/runtime.config`, `deploy/kernel/runtime/runtime.require` - the fragment sets `CONFIG_IGC=m`, `CONFIG_BLK_DEV_NVME=y`, `CONFIG_SCSI=y` and `CONFIG_ATA=y`, and neither `CONFIG_SATA_AHCI` nor `CONFIG_BLK_DEV_SD`; the manifest asserts none of the four. The built kernel holds both disk symbols anyway, from `defconfig` (`kernel-profiles.md`, "Facts").
- [ ] `internal/appliance/kernelconfig_pairing_test.go` - `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged` refuses a symbol `runtime.config` turns on that `runtime.require` neither asserts nor acknowledges; `unverifiedRuntimeSymbols` acknowledges `CONFIG_BLK_DEV_NVME`, `CONFIG_ATA` and `CONFIG_SCSI`, and its comment says shrinking the list "needs a build per architecture to do safely".
- [ ] `internal/test/fixture/install_fixture.go` - `assertRuntimeKernelComposition` holds a hand-written list of six physical NIC drivers (`I40E`, `ICE`, `BNXT`, `MLX5_CORE`, `IGB`, `IGC`) and refuses a scratch copy of the fragments in which one of them is not `=m`. It is called by `kernelSharedFragmentFixture`, on a tree copied by `copyKernelFixtureTree`.
- [ ] `deploy/kernel/installer/hardware.require` - asserts `CONFIG_SATA_AHCI` and `CONFIG_BLK_DEV_NVME`, for a profile built for both architectures.
- [ ] `internal/component/host/testdata/n100-4x-igc/` - the fixture of Key insights; `sys/class/dmi/id` holds twelve files, each listed with its value in a `hardware-models.md` "Facts" row.

**Behavior to preserve:**
- The built runtime kernel's disk drivers: the two stated symbols are built in by `defconfig` already.
- Every NIC driver `runtime.config` builds as a module today, and `assertRuntimeKernelComposition`'s six.

**Behavior to change:**
- `deploy/appliance/models/` holds the three model files (AC-11, AC-21).
- `runtime.config` states `CONFIG_SATA_AHCI=y`, `CONFIG_BLK_DEV_SD=y` and `CONFIG_IXGBE=m`; `runtime.require` asserts `CONFIG_SATA_AHCI`, `CONFIG_BLK_DEV_SD` and `CONFIG_BLK_DEV_NVME`, where today none of the three is asserted and NVMe is only acknowledged (AC-21).
- `assertRuntimeKernelComposition`'s list gains `IXGBE`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Loadable hardware drivers | `deploy/kernel/runtime/runtime.config` (`CONFIG_IGB=m`); `kernel-profiles.md` "Built in or loadable" | Builds physical NIC drivers as modules and loads them at `ze start` | extends: each driver a shipped model names that the fragment does not state is stated in it, in its kind's form: `IXGBE` as a module, the one driver the built kernel gains; `SATA_AHCI` and `BLK_DEV_SD` built in, for the comparison, which reads fragments, though `defconfig` already builds both in. `IGC` and `BLK_DEV_NVME` are there already |
| Kernel requirement manifests and the one kernel check | `kernelreq.go` `enforceKernelRequirements`, the `.require` files | Prove a built kernel carries the `=y` symbols its manifests name | extends: `runtime.require` gains the built-in drivers a shipped model names whose symbol exists on both architectures (`CONFIG_SATA_AHCI`, `CONFIG_BLK_DEV_SD`, `CONFIG_BLK_DEV_NVME`), so the one existing check proves the built kernel carries each and refuses a build that drops one. All three are `=y` in the emitted configurations read on both architectures (`kernel-profiles.md`, "Facts"); a symbol a later model adds is confirmed on both the same way before it is asserted |
| Runtime fragment pairing | `kernelconfig_pairing_test.go` `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged`, `unverifiedRuntimeSymbols` | Refuses a `runtime.config` symbol `runtime.require` neither asserts nor acknowledges | extends: a symbol on both architectures is asserted, so `CONFIG_BLK_DEV_NVME` leaves the list; the list's comment asks for a build per architecture, which phase 2 owes, and the cached kernels of both already hold it `=y` |
| The fixture's list of loadable NIC drivers | `install_fixture.go` `assertRuntimeKernelComposition` | Holds six physical NIC drivers by hand and refuses a scratch fragment copy in which one is not `=m` | extends: the list gains `IXGBE`. It is not replaced by a list derived from the models: a derived list would hold `IGC` and `IXGBE` and stop asserting the other five, which no shipped model names and which the runtime kernel still carries for boxes that have no model, and its scratch tree holds no model directory. What a model needs is compared by `TestEveryShippedModelDriverIsInTheRuntimeFragments` |
| The model registry and its driver report | `modelreg.go` (`spec-onie-1-hardware-model.md`, `spec-onie-1-runtime-fragment-reader.md`) | Scans the model files and compares each model's drivers with the runtime fragments | extends: the three files are found by the scan; the tests find each box's model through the box table (TDD Test Plan) and spell no model name |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Adding the three models adds three files; no list, switch or help string learns them |
| `docs/architecture/appliance/README.md` | Appliance architecture | the primary design page of the area, which this spec reads and does not modify | "How a Ze appliance image is built, installed, and updated." | agrees | The page is the index of the appliance design pages, and this work changes none of its rows. The "(planned)" note of its `hardware-models.md` row is corrected by `spec-onie-1-model-in-appliance-config.md` |
| `docs/architecture/appliance/README.md` | Build-Tag Split and Field Compatibility | a constraint the kernel change must keep | "An image already in the field is a live contract." | agrees | The change reaches a device only in a new image, which carries one more module. No `/perm/ze/` path, ZeFS key or push protocol changes |
| `docs/architecture/appliance/kernel-profiles.md` | Built in or loadable | a rule the design rests on (AC-11, AC-21: the form of each disk driver) | "virtio, the Xen guest frontends, NVMe, SATA/AHCI, SCSI disk" | agrees | The quoted examples are of the row "A virtual or boot-critical device", whose value is built in. So `BLK_DEV_NVME`, `SATA_AHCI` and `BLK_DEV_SD` are boot-critical in the model files and `=y` in `runtime.config` |
| `docs/architecture/appliance/kernel-profiles.md` | Built in or loadable | a rule the design rests on (AC-11, AC-21: the form of each NIC driver) | "Physical NICs and their PHYs" | agrees | The quoted examples are of the row "A driver for physical hardware", whose value is loadable. So `IGC` and `IXGBE` are physical NICs in the model files and `=m` in `runtime.config`. Option (a) of choice 3, set aside, would have departed from the same row |
| `docs/architecture/appliance/kernel-profiles.md` | Built in or loadable | a rule the design rests on (AC-21: which symbols `runtime.require` may name) | "one manifest applies to both architectures" | agrees | The three symbols the manifest gains exist on both architectures and are `=y` in the emitted configuration of both (the Facts rows below) |
| `docs/architecture/appliance/kernel-profiles.md` | Loading driver modules on the device | a statement R-6 rests on | "Ze loads the modules the devices present at boot need, at `ze start`, before anything lists the NICs." | agrees | `IGC` and `IXGBE` need no loading step of their own. The first boot of a unit is what shows that its module loads (R-6) |
| `docs/architecture/appliance/kernel-profiles.md` | Decisions | a decision the design rests on (one shared kernel, one check of it) | "The runtime profile's kernel is the only kernel an appliance image boots." | agrees | So the drivers of every shipped model go into the one runtime profile and reach every image, and the three `runtime.require` rows are proven by the one existing check |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | a statement the design rests on (AC-21: the disk drivers do not change) | "The worker starts with Linux `defconfig`, merges the resolved fragments, and runs `olddefconfig`." | agrees | Stating a symbol `defconfig` already sets to the same value changes no built kernel |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | a statement phase 2 rests on (the two rebuilds) | "The builder runs only natively." | agrees | The fragment change owes one rebuild on an arm64 machine and one on an amd64 machine |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-28 (D-2 of the umbrella) | "The appliance builder takes the hardware model as an input, and the same input covers the Intel N100 mini PC. In Thomas's words (voice-transcribed): "We should be able to pass the model to the builder (same for N100)"." | agrees | `n100` ships beside the two switch models |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-13 of the umbrella; choice 1) | "The n100 model is the one board Thomas uses, the one captured in the fixture n100-4x-igc. Its name is a label chosen after its CPU and may change: no code, option, test or page depends on the spelling n100, and renaming the model changes only its own declaration. The board's business product name is not written in the repository. The fixture is `internal/component/host/testdata/n100-4x-igc` (BIOS `BKHD1264NP4LV11R007A`), and the drivers the model names are the board's own. In Thomas's words (voice-transcribed), on 2026-11-28: "yes, use the captured board for n100", and on 2026-11-29: "The N100 is one board we use. It's a name we give it, so that's a short name. We may change the name later, so make sure that if it's an option, it's not tied to that name. We have a product name for it in the business. I may not want to expose it to the repo, so n100 is what I call it now Because it is the CPU used"." | agrees | The model is that one board; another board gets a model file of its own (R-7). The spelling `n100` is in the model's own file and nowhere the set plans ("How the plan stays free of the name `n100`"). No business product name appears in the set. An operator's own config is not among the code, options, tests and pages the decision covers: after a rename, `Validate` refuses a config naming the old model with the fix (`spec-onie-1-model-in-appliance-config.md`, AC-3) |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-11-29 (D-14 of the umbrella; choice 2) | "The n100 model names `IGC` for its four network ports, `BLK_DEV_NVME` for its NVMe controller, and `SATA_AHCI` with `BLK_DEV_SD` for the board's own SATA controller, so a SATA disk added to any unit works. The SATA disk on the unit that was read is an extra drive fitted to that unit and is not part of the board. Thomas was asked: the SATA disk on the checked unit is an extra drive, not part of the board; (a) the n100 model keeps naming `SATA_AHCI` and `BLK_DEV_SD` as the board's own SATA controller (the N100 SoC's AHCI controller 8086:54d3, on every unit), so a SATA disk added to any unit works, or (b) drop them as the extra drive's. His answer (voice-transcribed): "a"." | agrees | The `n100` file names exactly these four drivers (AC-21). No property of the extra disk is treated as the board's. Choice 3, settled as (b), adds no fifth driver for the SD and eMMC host |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | decision of 2026-12-21 (`spec-appliance-uboot-boot-and-install.md`) | "Ze appliance images and installer media support whatever firmware a vendor ships on the box, UEFI or U-Boot, rather than requiring a specific bootloader from the supplier." | agrees | The three shipped boxes are amd64 and nothing read shows U-Boot on one, so none of the files lists `u-boot`. Each file states the modes its evidence gives, and no page asks a supplier for another firmware. A box that boots under U-Boot is a new model file |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6) | "The fixture `n100-4x-igc` is a `/proc` and `/sys` tree of one machine with an Intel N100 CPU that ran Ubuntu's 6.8.0-110 kernel, edited for tests: its `proc/cmdline` holds `root=UUID=xxx`." | agrees | The fixture is the capture of the board D-13 names; the design rests on no claim that it was taken from the unit read |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (D-13, choice 4) | "The BIOS version of the captured board's unit is `BKHD1264NP4LV11R007A`, the fixture's." | agrees | The value the model's `bios-version` states, which the driver test compares with the fixture's |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (the console of `n100`) | "The kernel command line of the captured board's unit holds no `console=` argument, and its active console is `tty0`." | agrees | The `n100` file states no console; whether the board has a serial port was not read |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (D-14, AC-21) | "The captured board's unit has a SATA controller with PCI ID `8086:54d3` and class `0x010601`, bound to the `ahci` driver." | agrees | `SATA_AHCI` and `BLK_DEV_SD`, built in |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (D-14, AC-21) | "The captured board's unit has four network ports with PCI ID `8086:125c`, on the `igc` driver." | agrees | `IGC`, loadable |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (D-14, AC-21) | "The captured board's unit has an NVMe controller with PCI ID `126f:2263`." | agrees | `BLK_DEV_NVME`, built in |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (choice 3) | "The captured board's unit has an SD and eMMC host controller with PCI ID `8086:54c4`, on the `sdhci-pci` driver." | agrees | The host is on the unit, and the model does not name its driver (choice 3, settled as (b)) |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (choice 3) | "On the N100 unit read on 2026-12-22, `/sys/bus/mmc/devices` lists no device, and the root file system is ext4 on `/dev/nvme0n1p2`, a partition of an NVMe disk." | agrees | The answer to choice 3: no MMC device is listed and the root is on NVMe, so the model does not name the host's driver. The row's Status says what the output does not show |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (D-14) | "The SATA disk on the captured board's unit is an extra drive fitted to that one unit and is not part of the board." | agrees | No model value comes from that disk |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (the architecture of `n100`) | "The fixture's `proc/version` names an amd64 kernel build: the compiler is `x86_64-linux-gnu-gcc-13` and the build host `lcy02-amd64-001`." | agrees | The `n100` file states amd64 |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6, choice 1) | "The fixture's BIOS version is `BKHD1264NP4LV11R007A`, and its DMI product name and board name are both `Default string`." | agrees | The DMI names cannot identify the board, so the pages name it by its BIOS version |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (choice 4) | "The fixture's `sys/class/dmi/id` holds twelve files: `bios_date` is `11/20/2023`, `bios_revision` is `5.26`, `bios_vendor` is `American Megatrends International, LLC.`, `bios_version` is `BKHD1264NP4LV11R007A`, `chassis_type` is `3` and `product_uuid` is `03000200-0400-0500-0006-000700080009`, and `board_name`, `board_vendor`, `chassis_vendor`, `product_name`, `product_version` and `sys_vendor` are each `Default string`." | agrees | Six values name no board. The model states the BIOS version, the one also read on the unit, where it matched, and the one `dmi_linux_test.go` asserts; the design claims of none that it identifies one board design |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (the console of `n100`) | "The fixture's `proc/cmdline` is `BOOT_IMAGE=/boot/vmlinuz-6.8.0-110-generic root=UUID=xxx ro quiet splash` and holds no `console=` argument." | agrees | With the unit's row, the `n100` file states no console |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6, AC-21) | "The fixture holds four network ports on the `igc` driver, `enp1s0` to `enp4s0`, each with PCI ID `8086:125C`." | agrees | `IGC`, as the unit shows |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6) | "The fixture's `sys/class/net` holds seven entries: `docker0`, `lo` and the five `enp` interfaces `enp1s0` to `enp5s0`." | agrees | Ports are counted among the `enp` interfaces only |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6) | "The fixture's fifth `enp` interface, `enp5s0`, has no carrier and is the down interface of the NIC test; its `device/uevent` holds two lines where that of `enp1s0` holds six." | agrees | The fifth interface is the test's own and no evidence of a fifth port |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6, AC-21) | "The fixture's partitions, `nvme0n1p1` and `nvme0n1p2`, are on its NVMe disk `nvme0n1`, model `BKHD NVME-128G`." | agrees | `BLK_DEV_NVME`, built in |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-6, AC-21) | "The fixture's second disk, `sda`, has the model `ST1000LM048-2E71` and no partition." | agrees | The extra drive; `BLK_DEV_SD` is named for the board's controller, as `kernel-profiles.md` puts the SCSI disk in the built-in kind (D-14) |
| `docs/architecture/appliance/hardware-models.md` | Facts | an unverified fact the Key insights reading of the fixture states | "The fixture's `sda` is a SATA disk behind an AHCI controller." | agrees | No model value rests on it (D-14 names the board's controller, read on the unit); if wrong, no value changes. Quoted under "Choices for Thomas" with what settles it |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-3, the installer profile of `n100`) | "The installer-kernel README says that on Intel Alder Lake-N and Twin Lake iGPUs, the N100 among them, the firmware drops display output at EFI ExitBootServices(): the `hardware` profile boots on serial with a black monitor, and `hardware-kms` is the profile for operators who need monitor output." | agrees | `n100` states `hardware-kms`; the README does not say the box needs it, and `image.kernel-profile` overrides it |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (A-3) | "The captured board's unit boots under UEFI." | agrees | `n100` lists UEFI alone; whether its firmware also offers legacy BIOS was not read |
| `docs/architecture/appliance/hardware-models.md` | Facts | a fact the design rests on (AC-11, the switch profiles) | "The installer-kernel README gives `hardware` as the profile for a bare-metal PXE or ISO install on a headless box with a serial console, `hardware-kms` as the one for bare metal where a working monitor is needed, and `qemu` as the one for QEMU tests." | agrees | Both switch models state `hardware`, the design's choice for a headless box with a serial console |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (A-4, AC-21) | "The emitted configuration of the runtime kernel holds `CONFIG_SATA_AHCI=y` and `CONFIG_BLK_DEV_SD=y` on arm64 and on amd64, though no runtime fragment names either symbol: both come from the `defconfig` the build starts from." | agrees | Stating both in `runtime.config` changes no built kernel; asserting them refuses a `defconfig` that drops one |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (AC-21) | "The emitted configuration of the runtime kernel holds `CONFIG_BLK_DEV_NVME=y` and `CONFIG_IGC=m` on arm64 and on amd64, as `runtime.config` sets them." | agrees | `CONFIG_BLK_DEV_NVME` moves from `unverifiedRuntimeSymbols` to `runtime.require` |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (A-4, A-5) | "The emitted configuration of the runtime kernel records `# CONFIG_IXGBE is not set` on arm64 and on amd64, and no runtime fragment names the symbol." | agrees | `CONFIG_IXGBE=m` is the one driver the built kernel gains. Phase 2 corrects the row, which its own change makes false |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (AC-21: `CONFIG_IXGBE=m` resolves) | "In the kernel's Kconfig, `config IXGBE` is a tristate that depends on `PCI` and on `PTP_1588_CLOCK_OPTIONAL`, inside `if NET_VENDOR_INTEL`, and selects `MDIO`, `NET_DEVLINK`, `PLDMFW` and `PHYLIB`, and `LIBIE_FWLOG` if `DEBUG_FS`, in `drivers/net/ethernet/intel/Kconfig`." | agrees | A tristate can be `=m`, so the one fragment line asks for the module, and `select` brings in what it needs with no line of its own |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (AC-21: `CONFIG_IXGBE=m` resolves on arm64) | "The emitted configuration of the arm64 runtime kernel holds `CONFIG_NET_VENDOR_INTEL=y`, `CONFIG_PCI=y`, `CONFIG_PTP_1588_CLOCK_OPTIONAL=y`, `CONFIG_DEBUG_FS=y`, `CONFIG_NET_DEVLINK=y`, `CONFIG_PLDMFW=y`, `CONFIG_PHYLIB=y`, `CONFIG_MDIO=m` and `CONFIG_LIBIE_FWLOG=m`, the symbols the Kconfig entry of `IXGBE` depends on and selects." | agrees | On arm64 the dependencies are met and every selected symbol is already set, so the line adds `ixgbe` alone. These symbols were not read on amd64: the `config` of the amd64 rebuild phase 2 owes shows whether `CONFIG_IXGBE=m` resolved there and what came with it |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (A-4, AC-21: the values read still hold for today's inputs) | "Of the commits from 2026-11-20 to 311680cb67 that changed the runtime kernel's fragments, manifests, patches or builder files, none adds, removes or changes a line that names a driver of a disk, a physical NIC or an MMC host, apart from dc54bb261f, which moves the files." | agrees | So the driver values read in older kernels are expected of a build of today's inputs. The two rebuilds of phase 2 replace the expectation with a read |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (choice 3, option (a)) | "In the kernel's Kconfig, `config MMC_SDHCI_PCI` is a tristate that depends on `MMC_SDHCI && PCI`, and `config MMC_SDHCI` is a tristate that depends on `HAS_DMA`, both in `drivers/mmc/host/Kconfig`; `config MMC_BLOCK`, the MMC block device driver, which its help says is used to mount the file system, is a tristate with `default y` that depends on `BLOCK`, in `drivers/mmc/core/Kconfig`; `drivers/mmc/Kconfig` sources both files inside `if MMC`, so each of the three needs `MMC`, and `MMC_SDHCI_PCI` does not depend on `MMC_BLOCK`." | agrees | Why option (a), set aside, would have named four symbols: `MMC` and `MMC_SDHCI` are dependencies, and `MMC_BLOCK` is the block driver a card needs, not a dependency |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (choice 3, option (a)) | "The emitted configuration of the arm64 runtime kernel cached on the owner's Mac holds `CONFIG_MMC=y`, `CONFIG_MMC_BLOCK=y`, `CONFIG_MMC_SDHCI=y` and `CONFIG_MMC_SDHCI_PLTFM=y`, and records `# CONFIG_MMC_SDHCI_PCI is not set`." | agrees | Option (a), set aside, would have added `MMC_SDHCI_PCI` on arm64 |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (choice 3, option (a)) | "The emitted configuration of the amd64 runtime kernel cached on the Linux server records `# CONFIG_MMC is not set`, so it builds none of `MMC`, `MMC_BLOCK`, `MMC_SDHCI` and `MMC_SDHCI_PCI`." | agrees | With (b), a Ze image on this board, which is amd64, has no driver for an SD card or an eMMC device (Known Limitations). Option (a), set aside, would have added the four to every amd64 image |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-1 of the umbrella) | "The hardware the ONIE installer targets is the Dell S4048-ON and the Dell S5232F-ON. Both are amd64 switches whose ONIE lives on the same disk as the network operating system." | agrees | Both switch files state amd64; no model for another architecture |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-3 of the umbrella), on a page phase 3 edits | "The ONIE installer is pure Go." | agrees | This work adds three data files and lines of the runtime kernel's fragment and manifest. It adds no script and no tool to the installer, nor to the command that builds the ONIE file; the kernel rebuilds of phase 2 run the existing kernel build as it is |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-4 of the umbrella), on a page phase 3 edits | "ONIE survives a Ze install." | agrees | Nothing here writes a disk, and no model file states a partition or a disk layout, so no value could tell an installer to remove ONIE or a diagnostics partition |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-7 of the umbrella), on a page phase 3 edits | "ONIE is only the installer." | agrees | The switch models' drivers go into Ze's own runtime kernel, the one the installed switch runs. No model file states a version of ONIE's kernel and no code here reads one: 3.2.69 stands only in the Facts rows this spec quotes |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-8 of the umbrella), on a page phase 3 edits | "The Ze command that returns the switch to ONIE hands the boot path back to ONIE and reboots." | agrees | No model value drives the return: a model's firmware modes say what the firmware can start, and the return reads the mode on the switch (`spec-onie-3-installer.md`). This work adds no `ze_onie` code |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, the platform strings) | "ONIE writes the machine's facts to `/etc/machine.conf`, where `onie_platform` is the architecture, the machine name and its revision joined as `<arch>-<machine>-r<rev>`." | agrees | Each switch states its platform string in that form |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, `dell-s4048-on`) | "Upstream ONIE has a machine `dell_s4000_c2338`, described as the Dell S4000 series with an Intel Atom C2338 CPU module, and a separate machine `dell_s4048t_c2338`; no machine directory is named for the S4048-ON." | agrees | The file takes its platform string, its UEFI entry and its console from `dell_s4000_c2338`, on the inference that the switch runs it (A-2) |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, `dell-s4048-on`) | "ONIE's `dell_s4000_c2338` machine is built on Linux 3.2.69, without `UEFI_ENABLE`, with its console on the first serial port at 115200 and `bcm` as its switch ASIC vendor." | agrees | The console `ttyS0,115200`; the absence of `UEFI_ENABLE` is why the file lists legacy BIOS, an inference |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, AC-12, `dell-s4048-on`) | "ONIE's `dell_s4000_c2338` machine sets `PXE_EFI64_ENABLE = yes`, under a comment that says the platform requires the PXE_EFI64 installer, and its INSTALL file says that the machine's PXE client is UEFI64 based, that booting regular PXE does not work on it, and that the firmware setup's boot option for PXE is `UEFI: IP4`." | agrees | The firmware starts a UEFI program over PXE, so the file lists UEFI beside legacy BIOS and `iso` does not refuse it |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, the platform string of `dell-s4048-on`) | "ONIE's `dell_s4000_c2338` machine sets `ONIE_ARCH ?= x86_64` and `VENDOR_REV ?= 0`, which it maps to `MACHINE_REV = 0`, and its INSTALL file names the images it builds `onie-updater-x86_64-dell_s4000_c2338-r0` and `dell_s4000_c2338-r0.vmlinuz`." | agrees | The tokens `x86_64` and `r0` of `x86_64-dell_s4000_c2338-r0` are read there; both are `?=` defaults, settled by `cat /etc/machine.conf` |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, the step to the platform string) | "ONIE's build writes the machine name (`onie_build_machine`, which defaults to `MACHINE`), `MACHINE_REV` (`onie_machine_rev`) and `ARCH` (`onie_arch`) into `machine-build.conf`; the build includes the architecture file the machine's `ONIE_ARCH` names, and `x86_64.make` sets `ARCH ?= x86_64`; at boot `gen_machine_config` reads `/etc/machine-build.conf` and `/etc/machine-live.conf` and, when neither sets `onie_platform`, writes it to `/etc/machine.conf` as `${onie_arch}-${onie_machine}-r${onie_machine_rev}`, with `onie_machine` taken from `onie_build_machine` when unset." | agrees | So `x86_64-dell_s4000_c2338-r0` is what an unchanged upstream build reports; a `gen-config-platform` file could set it otherwise, which `cat /etc/machine.conf` settles |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-12, the limit of the UEFI evidence) | "The INSTALL file of ONIE's `dell_s4000_c2338` machine boots the recovery ISO from a USB stick by setting the device to `Hard Disk` in the firmware setup and choosing it under `Hard Drive BBS Priorities`, and names no UEFI boot option for a USB stick or a disk." | agrees | A UEFI start from a USB stick is read nowhere; the design does not claim the ISO starts on the unit |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, `dell-s5232f-on`) | "Upstream ONIE holds no machine directory for the Dell S5232F-ON." | agrees | The file takes its platform string and console port from SONiC |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (AC-11, `dell-s5232f-on`) | "SONiC names the Dell S5232F-ON platform `x86_64-dellemc_s5232f_c3538-r0`, and its installer configuration puts the console on the first serial port (`CONSOLE_PORT=0x3f8`, `CONSOLE_DEV=0`)." | agrees | The platform string and `ttyS0`; the file states no speed |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-2) | "The serial console of the Dell S5232F-ON runs at 115200 baud." | agrees | The console rule needs a speed, so the file states 115200, the speed of today's one console |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-2) | "The Dell S4048-ON runs the ONIE machine `dell_s4000_c2338`." | agrees | What is inferred is that the upstream values are this switch's |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-2) | "The factory ONIE of the Dell S4048-ON boots in legacy BIOS mode on a 3.2.69 kernel." | agrees | The legacy BIOS entry rests on it; the file does not state legacy BIOS only |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (AC-12) | "The firmware of the Dell S4048-ON starts a UEFI program from a USB stick." | agrees | If wrong, the ISO does not start on the switch and nothing is written to it; the switch is installed from ONIE |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-5) | "The disk of the Dell S4048-ON is a SATA CFast module that appears as a SCSI disk." | agrees | `BLK_DEV_SD`, boot-critical |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-5, AC-11) | "The SATA controller behind the disk of the Dell S4048-ON is an AHCI controller." | agrees | `SATA_AHCI`, an inference read on no unit; if the unit shows another controller, the file names its driver and the fragment and manifest gain that symbol, and `SATA_AHCI` stays for `n100` |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-2) | "The ONIE of the Dell S5232F-ON reports the platform `x86_64-dellemc_s5232f_c3538-r0` and boots under UEFI." | agrees | The string is SONiC's; the firmware mode was read nowhere |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-5) | "The Dell S5232F-ON has an Intel Atom C3538 CPU, 16 GB of RAM, an SSD and two 10G management ports." | agrees | The design does not take the "management ports" as a fact: SONiC's `platform.json` lists the two 10G entries as the last two of 34 SFP entries (`SFP+`) and names no management port, so the file names no management NIC driver and no disk driver until `lspci -nn` is read |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-5) | "The two 10G ports of the Dell S5232F-ON use the `ixgbe` driver." | agrees | `IXGBE`, loadable, a weak inference: if the ports are front-panel ports of the switch ASIC, `ixgbe` drives neither |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The three model files under `deploy/appliance/models/`, found by the registry scan; the runtime kernel fragment and manifest, read by the build and by the driver report.

### Transformation Path
1. The registry scan of `spec-onie-1-hardware-model.md` finds `n100.model`, `dell-s4048-on.model` and `dell-s5232f-on.model` and decodes each.
2. The driver report of `spec-onie-1-runtime-fragment-reader.md` compares each file's drivers with `RuntimeKernelOptions`: clean once `runtime.config` states `CONFIG_SATA_AHCI=y`, `CONFIG_BLK_DEV_SD=y` and `CONFIG_IXGBE=m`.
3. The runtime kernel build checks `runtime.require`, which now asserts the three built-in symbols.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Model files ↔ registry | Three declared files in the format of `spec-onie-1-hardware-model.md` | No |
| Runtime fragment ↔ kernel build | `runtime.config` and `runtime.require`, read by the builder and `enforceKernelRequirements` | No |

### Changed-Wire Census

**Search evidence:** no format changes; three files of the model format are added and two kernel input files gain lines in their existing grammar. Scope searched: `internal`, `cmd`, `test` and `deploy` for `runtime.config`, `runtime.require`, `SATA_AHCI`, `BLK_DEV_SD`, `IXGBE` and `BLK_DEV_NVME`. Positive control: `CONFIG_BLK_DEV_NVME` is found in `runtime.config`, `kernelconfig_pairing_test.go` and `deploy/kernel/installer/hardware.require`. A search of `deploy/kernel/runtime` and `deploy/kernel/builder/common` for the three new symbols on 2026-12-22 finds nothing (A-4). The new directory `deploy/appliance/models/` sits beside the gokrazy instances `ze` and `docker-host`; the two tools that walk `deploy/appliance/*` (`trackedGosums` in `internal/le/build/gosum/gokrazygosum.go` and the module-cache fill of `internal/le/setup/install.go`) take only a directory that holds a `builddir`, so neither reads it as an instance.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| model file | writer | `deploy/appliance/models/n100.model`, `dell-s4048-on.model`, `dell-s5232f-on.model`, written by hand | new | none to migrate |
| model file | reader | `internal/appliance/modelreg.go` (`spec-onie-1-hardware-model.md`) | the registry scan | none to migrate |
| runtime kernel fragment and manifest | writer | `deploy/kernel/runtime/runtime.config`, `deploy/kernel/runtime/runtime.require`, written by hand | the files this spec edits | changed: three fragment lines, three manifest lines |
| runtime kernel fragment and manifest | reader | the kernel build and its cache key, through `resolveKernelProfile` (called in `internal/appliance/cmd_kernel.go` and `internal/appliance/runtimekernel_cached.go`); the RFC evidence check of `internal/le/rfc/check_evidence.go`, through `RuntimeKernelLayers`; both reach the one resolver, `resolveKernelProfileFrom` in `internal/appliance/kernelreg.go`; `enforceKernelRequirements`; `RuntimeKernelOptions`; `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged`; `assertRuntimeKernelComposition` | each reads the files as today | preserved: the grammar is unchanged; the pairing test and the fixture list gain the new symbols in this work |

### Integration Points
- `runtime.config` - gains each named driver, in its kind's form.
- `runtime.require` - gains the three built-in symbols; `unverifiedRuntimeSymbols` loses `CONFIG_BLK_DEV_NVME`.
- `assertRuntimeKernelComposition` - gains `IXGBE`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The models are read only through the registry; the drivers reach the kernel only through `runtime.config` |
| No unintended coupling (components stay isolated) | Yes | Data files and two kernel input files; no code is added |
| No duplicated functionality (extends existing, does not recreate) | Yes | The one kernel check gains rows; no second check is added |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No code path |
| Registration over hardcoding, outbound | Yes | A model is a file the scan finds |
| Registration over hardcoding, inbound | Yes, with one hand-kept list that is not of models | Lists searched for `n100`, `dell-s4048-on`, `dell-s5232f-on` and the new symbols: `unverifiedRuntimeSymbols` loses `CONFIG_BLK_DEV_NVME`; `assertRuntimeKernelComposition`'s list gains `IXGBE`, hand-kept on purpose (Existing Mechanisms) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-2 | The S4048-ON and S5232F-ON values in their model files match the units, the management NIC of each switch and the S5232F-ON disk type included | Each value's source is its row in "Where each model value comes from"; each source that is not an upstream file is an unverified row of `onie-installer.md`, "Facts" | A model accepts the wrong platform string or names the wrong console or driver | The switch commands in the umbrella, run by Thomas; the files are corrected from their output before this spec closes | unvalidated |
| A-3 | The `n100` model states the `hardware-kms` installer profile, so the installer's screen works, and UEFI as its firmware mode | `deploy/kernel/installer/README.md`, "Monitor output on Intel Alder Lake-N and newer" (`hardware-models.md`, "Facts"); the unit read of 2026-11-29: `/sys/firmware/efi` is present | The model picks a larger profile than a serial-only operator needs, which `image.kernel-profile` overrides | The firmware mode: confirmed by the unit read. The profile: the first ISO install on the unit, where the installer's screen stays on | firmware mode confirmed; profile unvalidated |
| A-4 | No runtime kernel fragment sets `IXGBE`, `SATA_AHCI` or `BLK_DEV_SD` | The search of the census, 2026-11-28 and again on 2026-12-22; `runtime.config` sets `CONFIG_ATA` and `CONFIG_SCSI` built in, and `BNXT`, `E1000E`, `I40E`, `ICE`, `IGB`, `IGC`, `MLX5_CORE` and `TIGON3` as modules | The driver report for a Dell model or `n100` never fires, harmlessly | The same search, repeated in the phase that adds the files | confirmed |
| A-5 | The Dell models name these drivers: `dell-s4048-on` the boot-critical `BLK_DEV_SD` (its SATA CFast disk is reported to appear as a SCSI disk) and `SATA_AHCI` (inferred: no file read names the controller or its mode); `dell-s5232f-on` the NIC driver `IXGBE` for its two 10G ports (inferred, and weak: the ports may be front-panel ports of the switch ASIC). The management NIC of each switch, its driver, and the S5232F-ON disk type are unknown, so neither file names a driver for them | Umbrella, "The two switches"; `onie-installer.md`, "Facts" | A model names the wrong driver, or misses one, and the installed box has no management port, or no disk when its disk needs a driver the runtime kernel does not build in (`defconfig` builds in the SATA/AHCI and SCSI disk drivers, so a SATA disk is not that case) | `lspci -nn` on each unit, read with A-2; the files are corrected before this spec closes | unvalidated |
| A-6 | The `n100` model names the board's own drivers (D-14), and the board carries those devices | The unit read of 2026-11-29 (`hardware-models.md`, "Facts", verified): the fixture's BIOS version, four ports `8086:125c` on `igc`, an NVMe controller `126f:2263`, a SATA controller `8086:54d3` on `ahci`, and an SD and eMMC host `8086:54c4` whose driver the model does not name (choice 3, settled on 2026-12-22 by the read of that day: no MMC device listed, root on NVMe); its SATA disk is an extra drive. Before the read, the fixture (Key insights), with its limits: edited for tests, no driver line for the controller behind `sda`, and one board whose DMI names are `Default string` | An operator who names the model for another N100 board gets this board's drivers (R-7) | The devices: confirmed by the unit read. That the built kernel loads `igc` and finds the disks: the unit's first boot of a Ze image (R-6), recorded on the feature page | devices confirmed; first boot unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-6 | A named module is built but never loaded on the device | The interface is absent after boot | The existing loader loads modules for the hardware it finds; the QEMU proofs cannot show a physical NIC, so each unit's first boot is the evidence, recorded on the feature page |
| R-7 | An operator names the captured board's model for another N100 board, whose NIC or disk controller is not that board's | The interface or the disk is absent after boot, and `model show` reports nothing wrong | The model's description, the feature page and the design page say it is the one board captured in `n100-4x-igc` (BIOS `BKHD1264NP4LV11R007A`) and name its devices as the unit read showed them; another board is a new model file (`spec-onie-1-hardware-model.md`, AC-5) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A box installs without a driver it needs, or with the wrong console; the shared runtime kernel gains one module for every image. No running device is affected until it takes a new image |
| How is it reverted? | A single commit revert |
| Who else touches this path? | Every image boots the runtime kernel; `spec-onie-3-installer` reads the switch models |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A shipped model names a driver | → | the registry's comparison with the runtime fragments | `TestEveryShippedModelDriverIsInTheRuntimeFragments` |
| The registry scan of the checkout | → | the three shipped files | `TestRegisteredModelsShippedSet` |
| `ze-host appliance model list` and `model show <name>` in the checkout | → | the three shipped files and the driver report over the runtime fragments | `TestShippedModelsListAndShowClean` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-11 | The `dell-s4048-on` and `dell-s5232f-on` model files | Each states its platform string, architecture (amd64), firmware modes (legacy BIOS and UEFI for `dell-s4048-on`, UEFI for `dell-s5232f-on`), console, installer kernel profile (`hardware` for both) and required drivers, with the values of "Where each model value comes from", until Thomas's unit output replaces them (A-2, A-5). Neither file names a driver for the switch's management NIC, which is unknown for both switches until `lspci -nn` on the unit is read | A value not yet read from a unit ships with the source class that table gives it. The model file carries no mark for it: the format has no such key and refuses a key it does not define. The mark is on the pages: `features/installation.md` and `hardware-models.md` say each switch model is unproven on hardware and list every value its file states with its source class and the command that settles it, until the unit output confirms or corrects them before this spec closes |
| AC-21 | The model file of the captured board (`n100` today), and the runtime kernel fragments after this work | The file names exactly the four drivers of D-14 (A-6): `IGC` as a physical NIC, and `BLK_DEV_NVME`, `SATA_AHCI` and `BLK_DEV_SD` as boot-critical, the last two for the board's own SATA controller. It states the board's BIOS version, `BKHD1264NP4LV11R007A` (choice 4), amd64, UEFI as its one firmware mode, the installer kernel profile `hardware-kms`, no platform string and no serial console. `runtime.config` states `CONFIG_SATA_AHCI=y` and `CONFIG_BLK_DEV_SD=y`, which `defconfig` already builds in on both architectures, so the built kernel's disk drivers are unchanged, and keeps `CONFIG_IGC=m` and `CONFIG_BLK_DEV_NVME=y`. `runtime.require` asserts the three built-in symbols, so `enforceKernelRequirements` refuses an emitted configuration in which one of them is not `=y`, naming the symbol, and `CONFIG_BLK_DEV_NVME` leaves `unverifiedRuntimeSymbols`. From the source tree, `model show` of that model prints its facts, reports no driver missing or in the wrong form, writes nothing to stderr and exits 0, and the doctor check `doctor-appliance-model` reports nothing. The same holds for each switch model. Before the fragment gains the two SATA symbols, `TestEveryShippedModelDriverIsInTheRuntimeFragments` fails naming that model, both symbols and `runtime.config`; the model's name in that message comes from the registry, not from the test | The driver set is the board's own and ships as such. The pages say the model is the one board captured in `n100-4x-igc`, that its devices were read on the unit on 2026-11-29, that the unit's SATA disk is an extra drive, and that its first boot of a Ze image is still owed (R-6). The unit's SD and eMMC host survives with no driver named for it (choice 3, settled as (b)). `CONFIG_ATA` and `CONFIG_SCSI` stay acknowledged in `unverifiedRuntimeSymbols`, because no model names them |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 6 | Lists the shipped models from the source tree, and shows one | `model list`, `model show <name>` -> registry scan of `deploy/appliance/models/` -> comparison with the runtime fragments | `TestShippedModelsListAndShowClean` |

## 🧪 TDD Test Plan

The tests of the shipped set know each box by a fact that identifies it, never
by its model's name (D-13). One table in `internal/appliance/modelreg_test.go`,
**the box table**, holds the three facts: the BIOS version read from the
fixture `n100-4x-igc` for the captured board (choice 4), and the platform
strings `x86_64-dell_s4000_c2338-r0` and `x86_64-dellemc_s5232f_c3538-r0` for
the two switches. A test that uses the table fails when no shipped model, or
more than one, states a fact of it, and when the scan reports an error. So a
missing, empty or malformed model file, or an empty model directory, fails
each of these tests instead of leaving it nothing to check.

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRegisteredModelsShippedSet` | `internal/appliance/modelreg_test.go` | AC-11, AC-21: exactly one shipped model states each fact of the box table, so the test fails when the captured board's model or a switch's model is missing. The scan also reports no error and finds one model per `.model` file of `deploy/appliance/models/`, named after its file, and `generic` beside them. The test lists the directory itself and names no shipped model, so a renamed or added file needs no edit of the test. A model added later for another box is guarded against removal only once its fact is added to the box table | |
| `TestDellModelFilesHoldTheRecordedValues` | `internal/appliance/modelreg_test.go` | AC-11: it finds each switch's file by its platform string, through the box table. The file that states `x86_64-dell_s4000_c2338-r0` states amd64, legacy BIOS and UEFI, `ttyS0,115200`, `hardware`, and exactly two drivers, `SATA_AHCI` and `BLK_DEV_SD`, both boot-critical; the file that states `x86_64-dellemc_s5232f_c3538-r0` states amd64, UEFI, `ttyS0,115200`, `hardware`, and exactly one driver, `IXGBE`, a physical NIC. A driver, firmware mode or platform string beyond these fails the test, so a file cannot name a management NIC driver that no unit output gave. It claims only that the files hold the values the table records, nothing about where a value comes from or whether a unit has it; a value corrected from a unit changes the file, the page and this test together | |
| `TestEveryShippedModelDriverIsInTheRuntimeFragments` | `internal/appliance/modelreg_test.go` | AC-21, and the comparison of `spec-onie-1-runtime-fragment-reader.md` for the shipped set: each driver resolved, `=y` for a boot-critical device and `=m` for a physical NIC. Red before `runtime.config` gains `CONFIG_SATA_AHCI` and `CONFIG_BLK_DEV_SD`, naming the two models that name them, and `CONFIG_IXGBE`, naming the model that names it. It first finds the model of every box in the box table and requires each to name at least one driver, then compares every driver of every model the registry holds, so it cannot pass on an empty directory, a missing file or an empty `drivers` list. It spells no model name | |
| `TestShippedModelsListAndShowClean` | `internal/appliance/cmd_model_test.go` | AC-21, story 6, through the command, with the repository root as the working directory: `model list` exits 0 with nothing on stderr and prints `generic` and the model of every box in the box table. For each of those models `model show` exits 0, prints its description and its drivers, prints no driver report line and writes nothing to stderr, and the doctor check reports nothing. As the control, the test copies the model directory, the runtime fragments and `deploy/kernel/installer/` to a scratch root, copies the shared include `efi-console.config` and its manifest `efi-console.require` from `deploy/kernel/builder/common/`, without which the profile resolver refuses the copied fragments before any driver is compared, removes one driver's line from the copied `runtime.config`, and runs the same `model show` and doctor check there: each reports that driver, so the clean answer above is not the answer of a report that never runs. The report's text, stream and exit code are those of `spec-onie-1-runtime-fragment-reader.md` | |
| `TestRuntimeManifestRefusesALostModelDriver` | `internal/appliance/kernelreq_test.go` | AC-21: it takes the boot-critical drivers of every box in the box table, and fails if there is none. An emitted configuration that sets every symbol the resolved runtime manifests and the runtime floor name passes `enforceKernelRequirements`; the same configuration with one of those drivers unset, or set to `=m`, is refused naming that symbol, one case per driver. Red before `runtime.require` gains the three rows, `CONFIG_BLK_DEV_NVME` included, which the two pairing tests below accept as merely acknowledged. A later boot-critical driver whose symbol exists on one architecture only fails this test, and its author then states the exception here with its reason | |
| `TestCapturedBoardModelNamesTheBoardsDrivers` | `internal/appliance/modelreg_test.go` | AC-21, D-14: finds, through the box table, the one shipped model whose file states the BIOS version of the fixture's `sys/class/dmi/id/bios_version` (choice 4), and checks that it names exactly `IGC` as a physical NIC and `BLK_DEV_NVME`, `SATA_AHCI` and `BLK_DEV_SD` as boot-critical, and that it states amd64, UEFI alone, `hardware-kms`, no platform string and no console. No model name is spelled in the test. It claims nothing about whether the unit's kernel loads them | |
| `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged` (existing) | `internal/appliance/kernelconfig_pairing_test.go` | AC-21: red when `runtime.config` gains the two SATA symbols with no `runtime.require` row; green once `runtime.require` asserts them. `CONFIG_BLK_DEV_NVME` stays paired through its new `runtime.require` row after its list entry is deleted | |
| `TestUnverifiedRuntimeSymbolsHasNoStaleEntries` (existing) | `internal/appliance/kernelconfig_pairing_test.go` | AC-21: red while `runtime.require` asserts `CONFIG_BLK_DEV_NVME` and `unverifiedRuntimeSymbols` still lists it; green once the entry is deleted | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | This spec adds data files and no numeric input | N/A | N/A | N/A |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `kernel-compose`, `kernel-shared-fragment`, `appliance-kernel-registry` (existing) | `test/install/` | Each runs `kernelSharedFragmentFixture`, which calls `assertRuntimeKernelComposition` on a copy of the shipped fragments. With `IXGBE` in its list, each is red until `runtime.config` states `CONFIG_IXGBE=m` | |
| no new `.ci` | - | Every `.ci` of the set that names a model runs from a scratch root with its own model directory (D-13), so none reads a shipped model file; the shipped set is proven by the unit tests above over the checkout, `TestShippedModelsListAndShowClean` running the commands themselves, and each unit's first boot is the end-user evidence (R-6) | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol and no peer. The ONIE proof belongs to `spec-onie-3-installer.md`.

## Files to Modify
- `deploy/kernel/runtime/runtime.config` - `CONFIG_SATA_AHCI=y` and `CONFIG_BLK_DEV_SD=y` (built in by `defconfig` already, so no built kernel changes), and `CONFIG_IXGBE=m`, the one driver the built kernel gains. A comment, where written, names the kind of device, never the model
- `deploy/kernel/runtime/runtime.require` - `CONFIG_SATA_AHCI`, `CONFIG_BLK_DEV_SD` and `CONFIG_BLK_DEV_NVME`, each `=y` in the emitted configurations read on both architectures (`kernel-profiles.md`, "Facts")
- `internal/appliance/kernelconfig_pairing_test.go` - the `CONFIG_BLK_DEV_NVME` entry of `unverifiedRuntimeSymbols` is deleted
- `internal/test/fixture/install_fixture.go` - `assertRuntimeKernelComposition`'s list gains `IXGBE`
- `docs/architecture/appliance/kernel-profiles.md` - the "Facts" sentences the fragment change makes false, each named in phase 2, corrected with the change and from the two rebuilds
- `docs/architecture/appliance/onie-installer.md` - the "Facts" rows of the two switches, corrected in phase 3 from Thomas's unit output, and no other part of the page
- `docs/architecture/appliance/hardware-models.md` - the description of the model file format, of the registry that reads it, and of the shipped models. The page's opening ("Planned, not built") and the "(planned)" note of its row in the appliance `README.md` are corrected by `spec-onie-1-model-in-appliance-config.md`, and this work edits neither. Each switch model is marked unproven on hardware with every value its file states, its source class and the command that settles it (AC-11); the captured board's model names the board's four drivers, read on the unit, the unit's SATA disk is an extra drive, and the unit's first boot of a Ze image is still owed (AC-21). The page names each model by its box (the captured board, the Dell S4048-ON, the Dell S5232F-ON) and points at `ze-host appliance model list`, never by a model's spelling; the decision rows keep Thomas's words as they stand
- `features/installation.md` - the shipped hardware models and how to list and show them, and the naming of a model at `init` only once `spec-onie-1-model-in-appliance-config.md` has landed, so the page never describes a flag the command does not have; each switch model marked unproven on hardware with every value, its source class and the command that settles it (AC-11), and the captured board's model described by its board, with its four drivers read on the unit and its first boot still owed (AC-21); each switch is named as a product, no model by its spelling, and no business product name appears (D-13)

## Files to Create
- `deploy/appliance/models/n100.model` - the captured board's model, the one file of the set that spells `n100` (D-13); it states the board's BIOS version (choice 4)
- `deploy/appliance/models/dell-s4048-on.model`, `deploy/appliance/models/dell-s5232f-on.model` - the two switch models

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Data files, no daemon config |
| YANG validation constraints | N-A | Same reason |
| YANG custom validators | N-A | Same reason |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | N-A | Not a daemon config leaf |
| Functional test for new RPC/API | N-A | No RPC; see Functional Tests |
| Pipe completeness | N-A | No output is added |
| Env var registration | No | No environment variable is added |
| Doctor check for runtime dependencies | No | The model directory's check is `spec-onie-1-hardware-model.md`'s |
| Doctor code per problem class | No | No new problem class |
| Prometheus counters/metrics | N-A | Build-host data |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/installation.md` |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | No | `docs/guide/appliance.md` is the config spec's |
| 7 | Wire format changed? | No | No wire |
| 8 | Plugin SDK/protocol changed? | No | Untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC row |
| 10 | Test infrastructure changed? | No | `assertRuntimeKernelComposition` gains one row |
| 11 | Affects daemon comparison? | No | Not a daemon feature |
| 12 | Internal architecture changed? | Yes | `hardware-models.md`: the file format, the registry and the shipped models; `kernel-profiles.md` and `onie-installer.md`: the "Facts" rows named in phases 2 and 3 |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; `kernel-profiles.md` anchors the runtime fragments, and phase 2 edits it |
| 17 | Existing docs show config/CLI/API examples for this area? | No | None |

## Design presentation

### What changes

`ze-host appliance model list` prints `generic`, `n100`, `dell-s4048-on` and
`dell-s5232f-on`. `n100` is the one N100 board Thomas uses, with its four
drivers read on the unit and no console. The two switch models carry the
values upstream files give, marked unproven on hardware until the units are
read. The runtime kernel gains one driver for every image, `IXGBE`, as a
module. Its disk drivers do not change: `SATA_AHCI` and `BLK_DEV_SD` are built
in by `defconfig` already; this work states them in the runtime fragment, and
the build check starts asserting them and NVMe, so a later fragment or a
`defconfig` change cannot drop one unseen. That owes one runtime kernel
rebuild per architecture.

### Before and after

1. Listing what the builder knows. After: `ze-host appliance model list` prints `generic`, `n100`, `dell-s4048-on` and `dell-s5232f-on`, each with a description and an architecture; `generic` shows `any`.
2. A runtime kernel build that loses NVMe, SATA/AHCI or the SCSI disk. Before: nothing refuses it. After: the build check refuses it, on both architectures.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `n100` states only the installer profile and UEFI and names no driver, and the board of BIOS `BKHD1264NP4LV11R007A` becomes a second model under a name of its own (option (b) of choice 1) | Thomas chose the captured board for `n100` on 2026-11-28 (`hardware-models.md`, "Design decisions"). The option also bought little: all four drivers are in the runtime kernel for every image either way |
| A list of loadable NIC drivers derived from the models in `assertRuntimeKernelComposition` | It would stop asserting five drivers the runtime kernel carries for boxes with no model, and its scratch tree holds no model directory |
| `n100` names `MMC_SDHCI_PCI`, built in, with `MMC`, `MMC_SDHCI` and `MMC_BLOCK`, for the board's SD and eMMC host (option (a) of choice 3) | The N100 unit read on 2026-12-22 lists no MMC device and has its root on NVMe. The option would add the MMC subsystem to every amd64 image, the switch models' and docker-host's included, and would depart from `kernel-profiles.md`, "Built in or loadable", because a host that holds no root is a driver for physical hardware there. It would not have covered an install onto an eMMC device either: no installer profile names an MMC driver |
| No test of the captured board's driver set (option (b) of choice 4) | It leaves D-14 unguarded: a model file that loses `SATA_AHCI` passes every other test, since each compares only the drivers a file still names |
| A test keyed to the file name `n100.model` (option (c) of choice 4) | D-13 forbids it: renaming the model would then need an edit of the test |
| A test that finds the captured board's model as the one that names exactly the four drivers of D-14 | A file that loses a driver is then not found rather than reported as wrong, and a second board with the same four drivers makes the match ambiguous |
| `dell-s4048-on` lists legacy BIOS only | The refusal it would cause rests on an absence nobody read (`spec-onie-1-model-console-and-iso.md`, "What a model's firmware modes mean") |

### Documents departed from

none

### How the plan stays free of the name `n100`

D-13 makes `n100` a label: renaming the model changes only its own
declaration, `deploy/appliance/models/n100.model`. Each artifact the set plans
was checked against one question: if that file is renamed, does this artifact
need an edit? The set holds the two switch models to the same rule: no planned
page, test or example spells the name of a shipped model, and each name stands
in that model's own file only.

| Artifact | Spec | How it avoids the spelling |
|----------|------|----------------------------|
| Code (`modelreg.go`, `config.go`, `cmd_*.go`) | all | Names no model: the registry scans the directory, and the one name in code is `generic` |
| The `.ci` files and the Wiring rows | hardware-model, config, console and ISO, reader | Each writes its own scratch model directory and names its models there (`box-a`) |
| The box table of `modelreg_test.go` | this spec | Holds the fixture's BIOS version (choice 4) and the two platform strings, and no model name |
| `TestRegisteredModelsShippedSet` | this spec | Finds each box's model through the box table, and derives the expected names from the directory listing |
| `TestEveryShippedModelDriverIsInTheRuntimeFragments`, `TestShippedModelsListAndShowClean`, `TestRuntimeManifestRefusesALostModelDriver` | this spec | Find each box's model through the box table; a model's name in an argument or a message comes from the registry |
| `TestCapturedBoardModelNamesTheBoardsDrivers` | this spec | Finds the model by the BIOS version its file states (choice 4) |
| `TestDellModelFilesHoldTheRecordedValues` | this spec | Finds each switch's model by the platform string its file states |
| Every other unit test | all | Writes the model files it needs into its own temporary model directory |
| `docs/guide/appliance.md`, `docs/guide/command-reference.md`, `deploy/appliance/models/README.md` | config, hardware-model | The examples write `<model>`, `<name>`, or a name of their own that no shipped model has |
| `features/installation.md`, `hardware-models.md`, the appliance `README.md` | this spec; the opening of `hardware-models.md` and the `README.md` row, config | Describe each model by its box and point at `ze-host appliance model list`; only the Design decisions rows, Thomas's words, spell `n100`. "N100" in the README row names the CPU, and `n100-4x-igc` is the fixture's own name |
| `builder.md`, `appliance-serial-login.md`, `kernel-profiles.md`, `iso-installer.md`, `build-artifacts.md`, `vpp-host-tuning.md`, `command-provider.md` | config, console and ISO, reader, hardware-model | Spell no model; each speaks of "the model", "a model that states no console" or "a shipped model's drivers" |
| `runtime.config`, `runtime.require`, `install_fixture.go`, `kernelconfig_pairing_test.go` | this spec | A comment, where written, names the kind of device, not the model |
| `spec-hardware-capacity-profile.md` | hardware-model | Its one new line says its names come from the registry, and names none |

A rename reaches one thing outside the repository: an appliance created with
`--model` holds the old name. `Validate` refuses it at `build`, `iso`,
`kernel` and `iso --check <name>` with the fix
(`spec-onie-1-model-in-appliance-config.md`, AC-3). No alias is planned.
No business product name of the board appears in the set.

The selector is the author's decision, not Thomas's (choice 4): a model of one
particular board may state that board's BIOS version, which the `n100` file sets to `BKHD1264NP4LV11R007A`.
The capture's DMI holds twelve values (`hardware-models.md`, "Facts"); six are
`Default string` and name no board. The model states the BIOS version because
it is the one DMI value read on the unit as well, where it matched, and the
one `dmi_linux_test.go` asserts. No record says that it identifies one board
design. Its cost: a firmware update changes the string on a unit, so the key
names the capture's firmware, and no code matches a running device on it.

### Where each model value comes from

Every value the three files state, with the row it rests on and the class of
its source. "Upstream file" means the value was read in a file of ONIE or
SONiC, not on the unit. No switch value was read on a unit; the `n100` values
were read on the n100 unit on 2026-11-29, read-only and at Thomas's order,
where the table says so, and the MMC listing on 2026-12-22. Each row is cited in "Design documents", and every
sentence of the set about where a model value comes from follows this table.

| Model | Value | Stated as | Source class | Row it rests on | Status of that row | Settled by |
|-------|-------|-----------|--------------|-----------------|--------------------|------------|
| `dell-s4048-on` | architecture | amd64 | Thomas's decision | D-1 | decision | `cat /etc/machine.conf` on the unit |
| `dell-s4048-on` | platform string | `x86_64-dell_s4000_c2338-r0` | upstream file of the inferred machine: name, `x86_64` and `r0` read there as `?=` defaults; that they are this switch's is the inference | the `dell_s4000_c2338` machine, `ONIE_ARCH`, and "runs the ONIE machine" rows | the first two verified, the third unverified | `cat /etc/machine.conf` on the unit |
| `dell-s4048-on` | firmware modes, first entry | legacy BIOS | inferred: ONIE built without UEFI support; no file says in which mode it boots from disk | the `UEFI_ENABLE`, `Hard Drive BBS Priorities` and "factory ONIE boots in legacy BIOS" rows | the first two verified, the third unverified | `sgdisk -p /dev/sda` at the ONIE prompt: a GRUB-BOOT partition confirms the entry; an EFI system partition leaves it open, for the firmware setup's Boot menu |
| `dell-s4048-on` | firmware modes, second entry | UEFI | upstream file, for a start over PXE; a start from a USB stick is read nowhere | the `PXE_EFI64_ENABLE` and "starts a UEFI program from a USB stick" rows | the first verified, the second unverified | the firmware setup's Boot menu with a USB stick inserted, or a Ze ISO started from it; `ls /sys/firmware/efi/efivars` at the ONIE prompt does not settle it |
| `dell-s4048-on` | console | `ttyS0,115200` | upstream file of the inferred machine | the `UEFI_ENABLE` row (console at 115200), and "runs the ONIE machine" | the first verified, the second unverified | `cat /proc/cmdline` on the unit |
| `dell-s4048-on` | installer kernel profile | `hardware` | the design's choice | the README profiles row | verified, of the README | the first install on the unit |
| `dell-s4048-on` | driver, boot-critical | `BLK_DEV_SD` | reported, with no source recorded | the SATA CFast row | unverified | `lspci -nn` and `sgdisk -p /dev/sda` on the unit |
| `dell-s4048-on` | driver, boot-critical | `SATA_AHCI` | inferred | the AHCI controller row | unverified | `lspci -nn` on the unit |
| `dell-s4048-on` | driver of the management NIC | none stated | unknown | none | none | `lspci -nn` on the unit |
| `dell-s5232f-on` | architecture | amd64 | Thomas's decision | D-1 | decision | `cat /etc/machine.conf` on the unit |
| `dell-s5232f-on` | platform string | `x86_64-dellemc_s5232f_c3538-r0` | upstream file (SONiC's name) | the SONiC row, and "reports the platform" | the first verified, the second unverified | `cat /etc/machine.conf` on the unit |
| `dell-s5232f-on` | firmware mode | UEFI | read nowhere | "reports the platform ... and boots under UEFI" | unverified | `ls /sys/firmware/efi/efivars` on the unit: a listing settles UEFI; an absent directory leaves it to the firmware setup's Boot menu |
| `dell-s5232f-on` | console, port | `ttyS0` | upstream file (SONiC) | the SONiC row | verified, of SONiC's file | `cat /proc/cmdline` on the unit |
| `dell-s5232f-on` | console, speed | 115200 | read nowhere; the design's choice, today's console speed | the 115200 baud row | unverified | `cat /proc/cmdline` on the unit |
| `dell-s5232f-on` | installer kernel profile | `hardware` | the design's choice | the README profiles row | verified, of the README | the first install on the unit |
| `dell-s5232f-on` | driver, physical NIC | `IXGBE` | inferred, for two 10G ports that may be front-panel ports of the ASIC | the `ixgbe` row | unverified | `lspci -nn` on the unit |
| `dell-s5232f-on` | driver of the management NIC | none stated | unknown: `platform.json` lists 34 SFP entries and no management port | none | none | `lspci -nn` on the unit |
| `dell-s5232f-on` | driver of the disk | none stated | unknown | the C3538 row | unverified | `lspci -nn` and `sgdisk -p /dev/sda` on the unit |
| `n100` | architecture | amd64 | fixture: its kernel build line | the `proc/version` row | verified, of the fixture | `uname -m` on the unit |
| `n100` | platform strings | none stated: not an ONIE switch | not applicable | none | none | none |
| `n100` | BIOS version (choice 4) | `BKHD1264NP4LV11R007A` | fixture and unit | the fixture BIOS row and the unit BIOS row | verified | settled |
| `n100` | firmware mode | UEFI | unit | the unit UEFI row | verified; legacy BIOS was not read | settled for UEFI |
| `n100` | console | none stated | fixture and unit: neither command line names one | the fixture and unit command line rows | verified; whether the board has a serial port was not read | a serial port found on the board is added to the file |
| `n100` | installer kernel profile | `hardware-kms` | the design's choice | the README N100 row | verified, of the README | the first ISO install on the unit |
| `n100` | driver, physical NIC | `IGC` | unit, and fixture | the unit ports row and the fixture ports row | verified | the unit's first boot loads it (R-6) |
| `n100` | driver, boot-critical | `BLK_DEV_NVME` | unit | the unit NVMe row | verified | settled |
| `n100` | driver, boot-critical | `SATA_AHCI` | unit; D-14 | the unit SATA controller row | verified | settled |
| `n100` | driver, boot-critical | `BLK_DEV_SD` | D-14: the disk driver for a SATA disk on the board's controller | the D-14 row and the extra drive row | decision; the row verified | settled |
| `n100` | driver of the SD and eMMC host | none stated | unit: `8086:54c4` on `sdhci-pci`, and no MMC device listed on 2026-12-22 | the unit SD and eMMC row, and the row of the read of 2026-12-22 | verified | settled (choice 3) |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| 1 | Which box the `n100` model means, and what its name may be tied to | (a) the one board Thomas uses, captured in `n100-4x-igc`, with a name that is a label and nothing keyed to its spelling but its own file; the other option offered, a driverless `n100` beside a second model for this board, is under "Alternatives set aside" | Decided by Thomas on 2026-11-28 and 2026-11-29 (D-13; the `hardware-models.md` decision row, cited in "Design documents"). What it costs: on another N100 board with another NIC the report stays clean while the box has no port (R-7) |
| 2 | Whether the model keeps `SATA_AHCI` and `BLK_DEV_SD`, now that the SATA disk on the checked unit is an extra drive | (a) keep both, as the board's own SATA controller (`8086:54d3`, on every unit), so a SATA disk added to any unit works; (b) drop them as the extra drive's | Decided by Thomas on 2026-11-29: "a" (voice-transcribed; D-14, the `hardware-models.md` decision row) |
| 3 | Whether the model names the driver of the unit's SD and eMMC host (`8086:54c4`, on `sdhci-pci`) | (b) name it not: the model keeps the four drivers of D-14. A running Ze image on this board then cannot use an SD card or an eMMC device, because the amd64 runtime kernel builds no MMC driver. The other option, (a), is under "Alternatives set aside" | Settled on 2026-12-22 as (b), by the output of the two commands this row asked for, under the rule shown with them: an empty device listing means the driver is left out. Thomas ran both on the N100 unit: `/sys/bus/mmc/devices` lists nothing, and the root is on `/dev/nvme0n1p2`, so not on that host (the `hardware-models.md` Facts row, cited in "Design documents"). The answer is read from that output and is not a statement of his. Not read: whether the board has a card slot or an empty one, what identifies the unit, and whether the host's driver was bound at that moment (the read of 2026-11-29 found the captured board's unit on `sdhci-pci`) |
| 4 | How a test finds the captured board's model without spelling its name (D-13) | (a) a model may state its board's BIOS version, an optional key (`spec-onie-1-hardware-model.md`, "The model file"), and the test finds the model whose file states the fixture's BIOS version; (b) no test of that model's driver set, so a file that loses `SATA_AHCI` passes every test, and no test fails when that model's file is missing; (c) a test keyed to the file name, which D-13 forbids | Not open. Decided by the author, not by Thomas: (a), because D-13 forbids (c) and (b) leaves D-14 unguarded. It uses the one DMI value read on the unit as well. Its cost: a firmware update changes that string on a unit, so the key names the capture's firmware ("How the plan stays free of the name `n100`"). The row stays so that the number other specs cite keeps its meaning |

Unverified Facts cited by this spec. None blocks implementation: the files,
the tests and the kernel rows are built with the values recorded here, and
each fact decides one value of one model, corrected from the unit output
before this spec closes (A-2, A-5). Thomas runs every command himself: the
switch commands at the ONIE prompt of the switch (the umbrella's "Commands for
the switches"), the last one on the unit it names. The question for each is
whether the design may rest on it until the output is in.

- From `docs/architecture/appliance/onie-installer.md`, Facts: "The Dell S4048-ON runs the ONIE machine `dell_s4000_c2338`." Settled by `cat /etc/machine.conf`. If wrong, the file states the platform string the unit reports, and the console is read again.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The factory ONIE of the Dell S4048-ON boots in legacy BIOS mode on a 3.2.69 kernel." Settled by `uname -r` and `sgdisk -p /dev/sda`: a GRUB-BOOT partition confirms the mode; an EFI system partition leaves it open, and the file drops legacy BIOS only if the firmware setup offers no legacy boot.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The firmware of the Dell S4048-ON starts a UEFI program from a USB stick." Settled by the firmware setup's Boot menu with a USB stick inserted, or by a Ze ISO started from it. If wrong, the file drops UEFI and `iso` refuses the model; until then an ISO may not start on the switch, which writes nothing to it.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The disk of the Dell S4048-ON is a SATA CFast module that appears as a SCSI disk." Settled by `lspci -nn` and `sgdisk -p /dev/sda`. If wrong, the file names the disk driver the unit needs instead of `BLK_DEV_SD`.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The SATA controller behind the disk of the Dell S4048-ON is an AHCI controller." Settled by `lspci -nn`. If wrong, the file names the controller's driver, and the fragment and manifest gain it; until then a controller that is not AHCI leaves the switch with no disk.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The ONIE of the Dell S5232F-ON reports the platform `x86_64-dellemc_s5232f_c3538-r0` and boots under UEFI." The platform is settled by `cat /etc/machine.conf`. The firmware mode is settled as UEFI by a listing from `ls /sys/firmware/efi/efivars`; an absent directory leaves the mode open, for the firmware setup's Boot menu. If wrong, the file states what the unit shows.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The serial console of the Dell S5232F-ON runs at 115200 baud." Settled by `cat /proc/cmdline`, its `console=` argument. If wrong, the file states the speed the unit reports; until then the switch's console may print nothing readable.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The Dell S5232F-ON has an Intel Atom C3538 CPU, 16 GB of RAM, an SSD and two 10G management ports." Settled by `lspci -nn`, `free -m` and `sgdisk -p /dev/sda`. The design takes no management port from it; the output names the management NIC and the disk, and the file then names their drivers.
- From `docs/architecture/appliance/onie-installer.md`, Facts: "The two 10G ports of the Dell S5232F-ON use the `ixgbe` driver." Settled by `lspci -nn`. If wrong, the file names the driver of the NIC the unit shows, or a management port's driver if the ports are front-panel ports.
- From `docs/architecture/appliance/hardware-models.md`, Facts: "The fixture's `sda` is a SATA disk behind an AHCI controller." Settled by `readlink -f /sys/class/block/sda` on the unit the fixture was captured on, then `lspci -nn -s` with that device's address. If wrong, no model value changes; Key insights is corrected.

What the firmware modes mean, and that `dell-s4048-on` lists both, is the
author's choice and not Thomas's: it is stated with its alternatives in
`spec-onie-1-model-console-and-iso.md`, "What a model's firmware modes mean".

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the three files exist and the scan finds them
   - Tests: `TestRegisteredModelsShippedSet`
   - Files: `deploy/appliance/models/n100.model`, `deploy/appliance/models/dell-s4048-on.model`, `deploy/appliance/models/dell-s5232f-on.model`
   - Verify: red before the files exist, green after; then `TestEveryShippedModelDriverIsInTheRuntimeFragments` is red, naming `CONFIG_SATA_AHCI` and `CONFIG_BLK_DEV_SD` unset for `n100` and `dell-s4048-on`, and `CONFIG_IXGBE` unset for `dell-s5232f-on`
2. **Phase: The runtime kernel's driver rows** -- the fragment, the manifest, the pairing list, the fixture list, and the pages
   - Tests: `TestEveryShippedModelDriverIsInTheRuntimeFragments`, `TestCapturedBoardModelNamesTheBoardsDrivers`, `TestDellModelFilesHoldTheRecordedValues`, `TestShippedModelsListAndShowClean`, `TestRuntimeManifestRefusesALostModelDriver`, `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged` (existing), `TestUnverifiedRuntimeSymbolsHasNoStaleEntries` (existing), and the three `test/install/` cases of Functional Tests
   - Files: `runtime.config`, `runtime.require`, `kernelconfig_pairing_test.go`, `internal/test/fixture/install_fixture.go`, `kernel-profiles.md`, `hardware-models.md`, `features/installation.md`
   - Verify: green after `runtime.config` gains the three symbols. The work is developed in the main checkout of the machine the session is on, and its tests run there (`ai/owner/machines.md`). A kernel fragment change owes two runtime kernel rebuilds, one per architecture, each on a machine of that architecture, because the builder runs only natively (`CheckArch` in `internal/appliance/kernelbuilder/driver.go` refuses a kernel whose architecture is not the host's) and `runtime.require` applies to both. The main thread runs the arm64 rebuild on the Mac and the amd64 rebuild on the Linux server. The one on the other machine follows `ai/owner/machines.md`, "Work that is tested on the other machine": the phase is committed first through `./le commit create`, with the rebuild still owed named in the commit, carried through git, and built in a temporary checkout of that commit which nobody edits and which is removed after the run. On the server, a build for its own sake needs a server token (`ai/owner/tokens.md`) or Thomas's authorisation; umbrella S-17 records where each of the two rebuilds runs. Each rebuild then passes `enforceKernelRequirements` with `CONFIG_SATA_AHCI`, `CONFIG_BLK_DEV_SD` and `CONFIG_BLK_DEV_NVME` asserted. No manifest can assert a module, so `CONFIG_IXGBE=m` and `CONFIG_IGC=m` are read in the `config` each rebuild leaves in the kernel cache
   - Facts the change makes false: `kernel-profiles.md`, "Facts", is corrected in this phase. With the fragment change: in the SATA row, "though no runtime fragment names either symbol: both come from the `defconfig` the build starts from"; in the `IXGBE` row, "and no runtime fragment names the symbol". From the `config` of the two rebuilds: in the `IXGBE` row, "records `# CONFIG_IXGBE is not set` on arm64 and on amd64"; in the row of the amd64 runtime kernel cached on the Linux server, "and records `# CONFIG_IXGBE is not set`". The row "Of the commits from 2026-11-20 to 311680cb67" stays true, because it ends at a commit before this work; the "Runtime kernel provenance" paragraph gains this work's commit and the keys of the two rebuilds. The amd64 rebuild also makes false three texts that say today's inputs were not read on amd64: in "Runtime kernel provenance", the paragraph that opens "No amd64 kernel written after 2026-11-27 was read" and its end, "read on arm64, inferred on amd64"; and in the row of the symbols the Kconfig entry of `IXGBE` depends on and selects, the Status "not read on amd64". In this spec it makes false the same two statements: the Key insights sentence "No amd64 kernel written after 2026-11-27 was read", and "These symbols were not read on amd64" in the "Design documents" row that quotes those symbols
   - Citations that follow in the same work: this spec's rows on the SATA and `IXGBE` facts, A-4, and the four `spec-onie-0-umbrella.md` places that quote or restate the `IXGBE` row: the "Current Behavior" source line that ends "no fragment builds `ixgbe`"; in "Design documents", the row on the two 10G ports, which says "the runtime kernel does not build today", and the row that quotes `# CONFIG_IXGBE is not set`; and its A-7; and, if `spec-onie-1-runtime-fragment-reader.md` is still open, its row on the SATA fact and its Known Limitations sentence that says the two disk symbols "are that case today"
3. **Phase: The unit output** -- the switch commands and the n100 first boot
   - Tests: `TestDellModelFilesHoldTheRecordedValues`, corrected with the files
   - Files: the two switch model files, `onie-installer.md` and `hardware-models.md` Facts rows, and phase 2's `hardware-models.md` and `features/installation.md` text on the switches. The `onie-installer.md` row on the S5232F-ON's platform and firmware mode says that `ls /sys/firmware/efi/efivars` settles the mode; only a listing does, as "Where each model value comes from" says, and the row is corrected with the output
   - Citations that follow a corrected `onie-installer.md` row, in the same work, each where it quotes or restates that row. In this spec: the "Design documents" rows, A-2, A-5, "Where each model value comes from", the list of unverified Facts under "Choices for Thomas", and the box table when a platform string changes. In `spec-onie-0-umbrella.md`: its "Design documents" rows, the table of "The two switches", and the table of unverified facts under its "Choices for Thomas". In `spec-onie-3-installer.md`: its "Design documents" row on the factory ONIE of the S4048-ON, and its C-10. In `spec-onie-5-stopped-install-recovery.md`: its "Design documents" rows and its unverified facts table, on the CFast disk and the factory ONIE of the S4048-ON. A spec that has closed by then has no row to correct
   - Verify: A-2 and A-5 confirmed or corrected from Thomas's output; R-6 recorded on the feature page after the unit's first boot

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | The user story has a working path |
| Correctness | Each file holds exactly the values of "Where each model value comes from"; each driver is in the fragment in its kind's form; each asserted symbol is `=y` on both architectures |
| Naming | Model names follow the registry's name rule |
| Data flow | The tests read the shipped files through the registry only |
| Operator errors and doctor codes | `model show` of each shipped model reports no driver gap |
| Rule: D-13 | No page, test or example spells a shipped model's name; each name stands in that model's own file only |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Three model files and `generic` | `TestRegisteredModelsShippedSet` and `TestShippedModelsListAndShowClean` pass, and `ze-host appliance model list`, run from the source tree, prints four rows and exits 0 |
| The driver rows | `TestEveryShippedModelDriverIsInTheRuntimeFragments`, `TestRuntimeManifestRefusesALostModelDriver` and `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged` pass; both rebuilds pass `enforceKernelRequirements`, and each emitted `config` holds `CONFIG_IXGBE=m` |
| The design page | `hardware-models.md` describes the file format, the registry and the shipped models, and marks each switch model unproven on hardware with every value its file states |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The shipped files pass the registry's decoder like any other file |
| Disclosure | No business product name of the board, and no serial number or address of a unit, is written in a file or page |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Nothing the set plans is keyed to the spelling `n100` but its own file, and the test of the captured board's drivers finds the model by the BIOS version its file states | A test keyed to the file name; no test of that driver set | The author's decision, not Thomas's (choice 4). D-13 forbids the first alternative; the second leaves D-14 unguarded. The cost is that a firmware update changes the string on a unit |
| Every test of the shipped set first finds each of the three boxes by a fact its file states, and fails when one is missing | Checking whatever the directory holds | A test that only walks the directory passes on an empty one |
| The two disk symbols `defconfig` builds in are stated in `runtime.config` and asserted in `runtime.require` | Leaving them to `defconfig` | The report reads fragments, and an assertion refuses a later fragment or a `defconfig` change that drops one |
| `assertRuntimeKernelComposition` keeps a hand-written list and gains `IXGBE` | Deriving it from the models | It states what the shared fragment carries for every box; five of its drivers are named by no model |

## Known Limitations
- The model says nothing about front-panel forwarding. A Broadcom switch installed with Ze forwards on no front-panel port; that needs a switch ASIC datapath, which is not this set's work: it is `plan/post-release/features/spec-sai-switch-dataplane.md`.
- The `n100` model is one board, the one Thomas uses (D-13). An N100 box with another NIC or disk controller is not described by it, and the driver report stays clean for such a box; that box needs a model file of its own.
- A Ze image on the `n100` model's board cannot use an SD card or an eMMC device: the model does not name the driver of the board's SD and eMMC host, and the amd64 runtime kernel builds no MMC driver (choice 3).
- The `n100` model states no serial console, so an `n100` image uses the checked-in console and its ISO installer the per-architecture console. An N100 unit whose serial port is another device or speed prints nothing readable there until its file states the console.
- The installer kernel's own driver set is the profile's business and is proven by the profile's existing manifest; a model names runtime drivers only.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-11 and AC-21 demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/appliance/`, `./le test unit pkg path ./internal/test/fixture/`, the three `test/install/` cases of Functional Tests, and one runtime kernel rebuild per architecture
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
- [ ] Boundary tests for all numeric inputs (N-A: none)
- [ ] Functional `.ci` tests for end-to-end behavior (N-A: see Functional Tests)
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script

# Spec: appliance-perm-grows-at-install

| Field | Value |
|-------|-------|
| Status | verification |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | It exists for the container work, which is a post-release feature. Owner ruling of 2026-11-16: "The appliance grows its persistent partition to the disk at install. This is appliance work of its own and comes before the image store." No shipped behavior is wrong without it |
| RFC gaps | - |
| Depends | `spec-appliance-perm-format` (closed in `5968aa892a`: its phase 3 provides the `metadata_csum` + `prjquota` format which AC-7 reads on a booted appliance, and which the QEMU install proofs mount). Split on 2026-11-29: the format and the size cap moved to `spec-appliance-perm-format`, and the install over a finished install (the former phase 9) to `spec-appliance-perm-kept-on-reinstall.md`, which waits on phases 4 and 5 here. `spec-onie-2-relative-partitions.md` reuses the writer whose order phase 4 sets |
| Phase | 6/6 |
| Handoff | AC-7 resolved by `spec-appliance-perm-format` (closed in `5968aa892a`); all 6 phases implemented and verified. |
| Design tier | development tier |
| Implementation tier | strongest tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The appliance's persistent partition is the size the image was built with: about 944 MB on the default 2 GiB image, on a disk of any size. The installer writes the image raw. After the write it calls the growth steps of this work, which are wiring stubs today: each answers that it is not wired, the install logs that as a growth failure under `doctor-storage-not-grown`, and the table and the filesystem keep the image's size.

The goal: a device whose persistent partition the PXE or ISO installer wrote, on a first install or an accepted reformat, uses its whole disk: partition 4 ends at the last usable sector and its filesystem fills the partition. A device whose persistent partition was not written that way, a partition an install over a finished install kept included (`spec-appliance-perm-kept-on-reinstall.md`), reports the difference in `ze doctor` and grows on one command. The table is rewritten in an order that leaves a primary table the kernel reads after every write (D-5), so a power cut during the rewrite leaves a device that boots.

Phases 1 to 3 have landed: the wiring (the growth seams, the grow command, the doctor check, the `appliance-storage` action, all answering not-wired), the kernel quota options and the guest tests, and the partition-table leaf (`gptdisk.Parse`, `Grow`, `ResizeInKernel`) with the four readers moved onto it.

### Owner decisions

| Decision | Ruling |
|----------|--------|
| Growth at install | "The appliance grows its persistent partition to the disk at install. This is appliance work of its own and comes before the image store." (2026-11-16) |

### Decisions taken (main thread, 2026-11-16)

Each takes its recommendation, unless the owner objects at the final review, and the design below is written under them. A device not grown at install grows only on a command, and doctor reports it until then (D-1). The command is `request system storage grow` (D-2). A growth failure at install finishes the install and is reported by doctor on the booted device (D-3).

| # | Question | Recommendation | What the operator sees under each answer |
|---|----------|----------------|-------------------------------------------|
| D-1 | A device that was not grown at install (a raw image written by hand, a virtual disk enlarged later): does it grow by itself at boot, or only on a command | Only on a command. `ze doctor` reports it | By itself: the next boot grows the partition and logs one line. On a command: `ze doctor` shows a warning with the two sizes until the operator runs `request system storage grow`, and the boot path never writes a partition table |
| D-2 | The command word | `request system storage grow` | `request` is the existing verb for an operational action on the system. The state is read with the existing `show host storage` |
| D-3 | Growth fails at install after the image is written | Finish the install, log the failure as an error on the console, and let `ze doctor` report it on the booted device | Finish: the device boots with the image-sized partition, and doctor names the fix. Stop: the installer enters its recovery console and the machine does not boot until someone attends it |

Thomas decided a fifth question, the write order of the grown table (D-5, C-5), on 2026-12-18. Shown the three ways of the table below, with W-b recommended, he answered "B", which is W-b: the five synced steps, and no `gpt` boot option. What else this spec says about the order (the resume, the rewrite of a torn primary, the refusals) is the spec's own reading. `spec-onie-2-relative-partitions.md` reuses the writer, so it cites this answer.

| # | Question | Recommendation | What the operator sees under each answer |
|---|----------|----------------|-------------------------------------------|
| D-5 | How the grown table is written so that a power cut inside the write never leaves a disk the kernel reads no partition from: (W-a) today's order and `gpt` on Ze's kernel command line, (W-b) a primary header that points at the backup's entry array while the primary's own array is rewritten, (W-c) today's order with the stop accepted and repaired by Ze's own reader | W-b ("The write order: the choices", in Design) | W-b: the device boots and keeps its partitions after a cut at any write, and the grow command finishes the rewrite; a device whose disk tears a single sector is the one case left (A-19), which an installer repairs (`spec-appliance-perm-kept-on-reinstall.md`). W-a: Ze's kernel boots on the backup and warns at every boot, and ONIE's kernel sees no partition. W-c: the device does not boot after a cut inside the primary write, until an installer writes the primary again from the backup |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/appliance.md` - the device, the installer, the build host
  → Constraint: the initrd is one static Go binary with no external binary. Growth at install is Go: a partition-table rewrite and a kernel ioctl, never a resize tool
- [ ] `ai/doors/system.md` - the shared design
  → Constraint: a command is declared once with a YANG registration and reaches every surface. The grow command is a plugin command, not a local-only verb
  → Constraint: a readiness check is a doctor check registered by the package that owns the dependency
- [ ] `ai/doors/system-plugins.md` - the command providers
  → Decision: a command-only plugin owns the command's YANG and handler and delegates the work to a component or a core package. The grow command joins the host command plugin and delegates to the leaf packages
  → Constraint: every plugin can run in another process. The handler's work is system calls made by its own process, with no call into another component's state
- [ ] `ai/doors/hub-engine.md` - daemon start: if enforcement ever needs a step at daemon start (route E2 of `spec-appliance-perm-format`), that step runs before the plugin tiers start
- [ ] `ai/doors/core.md` - the partition-table code and the filesystem resize are core leaf packages
- [ ] `ai/doors/le-tooling.md` - a test that needs a kernel feature runs in the QEMU guest on Ze's kernel
- [ ] `docs/architecture/appliance/on-device-installer.md` - the installer
  → Constraint: "gokrazy does not reformat `/perm`. It mounts or skips." Nothing at boot repairs or formats; the installer and the command only grow
  → Decision: a pure-Go ext4 writer was studied and rejected, so creating the filesystem fresh at install is not the design
  → Decision: the first row of "Design decisions": an update never writes the persistent partition, so no growth runs after an update (`spec-appliance-perm-kept-on-reinstall.md`, C-15)
- [ ] `docs/architecture/appliance/iso-installer.md` - the page states "The initrd reconstructs no partitions" and that the image bytes are written unchanged; after this work the table is extended after the write. PXE and ISO share one initrd, so a change to a shared function is tested in both modes
- [ ] `docs/architecture/appliance/installer-initrd.md` - a syscall is isolated in a named Linux-only helper behind a function variable; PID 1 cannot exit, so a growth failure is logged and survived (D-3)
- [ ] `docs/architecture/appliance/ota-push.md` - the push keeps "the target disk signature, partition table, GPT and persistent partition", so a grown table survives every update
- [ ] `docs/architecture/testing/qemu-integration.md` - the `installer`, `installer-iso` and `appliance-ota` actions boot a real install and read the stopped disk; they gain a target disk larger than the image
  → Constraint (the code, not the page: `install_iso.go` `assertInstallGPT`): the installed disk's first four entries must equal the image's; entry 4 now differs by design
- [ ] `docs/architecture/doctor-and-health-checks.md` - a check registers at the phase whose process holds the state it reads, so the storage check takes the phase before config; a finding names the command that clears it; "Where each owner registers its check" leaves to `internal/component/doctor` only "a dependency with no narrower owner", and the host command plugin is narrower: it owns `show host storage` and the grow command. It registers the check with `diagnostic.RegisterDoctorCheck` from its `init()`, as the systemd plugin does, and declares the code (`docs/features/ai-first.md`, "Structured Diagnostics")
- [ ] `docs/architecture/plugin/plugin-system.md` - "Proximity": the check, its registration and its unit test live in the package that owns the dependency, so the storage check moves from the doctor component to the host command plugin (phase 5)
- [ ] `ai/rules/platform-linux.md`, `ai/rules/go-standards.md` - shipped code runs no external program; a state that cannot be read is never reported as grown

### Kernel interfaces

The kernel source at v7.3 was read for the GPT reader and the `gpt` boot option (`block/partitions/efi.c`). Each read behavior is a verified row of `on-device-installer.md`, "Facts". The rest is recalled: an unverified row of the same section, quoted under "Choices for Thomas" with what settles it, and an assumption below.

- [ ] ext4 online resize, the block-device partition ioctls, the GPT reader
  → Constraint: a recalled behavior is not reported as confirmed until its row is verified or its QEMU test has run on Ze's runtime kernel

**Key insights:**
- The four GPT readers (the push check, the build's last-partition finder, the QEMU harness and the lab formatter) parse through `gptdisk.Parse` since phase 3. Two writers of a table exist: the gokrazy packer on the build host, and `gptdisk.Grow`, which no device code calls yet.
- The image carries its backup GPT at the end of the image, not of the disk; on a larger disk the primary's backup pointer and last usable sector are the image's.
- The packer's protective record covers only the sectors before partition 1, so it does not record the disk size and needs no rewrite.
- The HTTP and ISO proofs create their target disk at exactly the image's size (`truncateInstallFile`), and the OTA proof boots a copy of the image, so no proof runs on a disk larger than the image today.

## Current Behavior (MANDATORY)

**Source files read:**
This section describes the tree with phases 1 to 3 of this spec landed, and the write order of phase 4 (2026-12-18); "before" in "Design presentation" is phases 1 to 3 without that order.

- [ ] `internal/install/disk/run.go` - `runHTTP` streams the image to the disk, syncs, calls `growInstalledTable`, rereads the table (a failure is a warning), waits for partition 4, calls `mountInjectDB`, then reboots. `runISO` writes the image, syncs, calls `growInstalledTable`, then `finishISOWrite` (sync, reread, a failure is an error), then `growISOPerm`, which mounts partition 4, calls the filesystem growth and unmounts it. A growth step that fails is logged by `reportStorageNotGrown` as an error under `doctor-storage-not-grown` and the install goes on (D-3). The seams are filled by stubs that answer not-wired (`grow_linux.go`, `errPermTableGrowthNotWired`, `errPermFSGrowthNotWired`), so every install logs that error
- [ ] `internal/install/disk/system.go` - `mountInjectDB` mounts partition 4 read-write and calls `growInstalledFS` on the mounted partition before it unmounts. The function variables at the top are the syscall seams, `growPermTable` and `growPermFS` among them
- [ ] `internal/install/disk/blockdev_linux.go` - `sysBlkRereadPart` is the only block ioctl
- [ ] `internal/install/disk/grow_linux.go` - the two growth stubs and their sentinels
- [ ] `internal/core/gptdisk/gptdisk.go`, `grow.go`, `kernel_linux.go` - `Parse` validates the protective record, both checksums and every bound; `Parse` accepts a primary that names the backup's entry array and marks it `RewriteInProgress`; `Grow` writes the primary header it read again, then the five steps of D-5, each synced, and finishes such a primary with steps 2 to 4; `ResizeInKernel` tells the kernel a grown partition's size through `BLKPG_RESIZE_PARTITION`. No device code calls `Grow` or `ResizeInKernel`
- [ ] `internal/core/ext4fs/resize_linux.go` - `Resize` calls `EXT4_IOC_RESIZE_FS` on a mount point and refuses zero; only the guest tests call it
- [ ] `internal/component/host/inventory.go`, `storage_linux.go`, `storage_other.go` - `show host storage` lists whole block devices; `DetectPersistentStorage` (phase 1) answers `ErrNoPersistentStorage` when nothing is mounted on the persistent mount point and, for a mounted partition, a wiring stub error naming the device (`errPersistentSizesNotImplemented`). Nothing in `show host storage` calls it yet
- [ ] `internal/plugins/host-cmd/cmd/register.go`, `storage_grow_linux.go`, `storage_grow_other.go` - the grow command is registered; on Linux it refuses with `errStorageGrowNotWired`, elsewhere because the system is not an appliance. The plugin registers no doctor check and declares no code
- [ ] `internal/component/doctor/checks_storage.go`, `doctor_checks.go`, `register_doctor_codes.go` - `checkDiskSpace` warns under 5% free; `checkStorageGrown` reads `host.DetectPersistentStorage`, is registered as `storage-grown` in the phase before config for the gokrazy platform only, and reports on every appliance that the state cannot be read. The doctor component declares `doctor-storage-not-grown`
- [ ] `internal/core/diskspace/diskspace.go` - reads a filesystem's total and free blocks
- [ ] `internal/appliance/push_image.go`, `internal/appliance/config.go` - `readPushPartitions` parses the image through `gptdisk.Parse` (phase 3); the default image is 2 GiB, accepted sizes 512 MiB to 64 GiB
- [ ] `vendor/github.com/gokrazy/tools/packer/packer.go` - `writeGPT` lays out four partitions in 32-bit sector counts, the persistent partition to 33 sectors before the end, and a protective record that covers only the sectors before partition 1
- [ ] `cmd/ze/ze_core_autoinit.go` - `gokrazyAutoInit` imports the seed when `ze.gokrazy.enabled` is set
- [ ] `internal/le/test/qemu/install_iso.go`, `install_storage.go`, `install_boot.go`, `install_ota.go`, `install_storage_grow.go` - `assertInstallGPT` requires the first four entries to equal the image's; the HTTP and ISO proofs truncate their target disk to the image's size; `executeApplianceOTA` boots a copy of the image; `appliance-storage` is registered and its proof answers that it is not written

**Behavior to preserve:**
- The image bytes reach the disk unchanged and are checked against their SHA-256 as today.
- Partitions 1 to 3, every partition GUID, the disk GUID, and the type and name of partition 4. gokrazy finds its disk and its root by them, and the OTA proof requires the persistent partition's identity to survive.
- The seed rules of `mountInjectDB`: an existing live store and a baked seed are kept.
- The ISO installer powers off and the HTTP installer reboots.
- The push protocol, byte for byte.

**Behavior to change:**
- After a whole image, the installer extends the partition table to the disk and grows the filesystem of partition 4; the ISO installer mounts partition 4 to grow it.
- The table is written in the order of D-5.
- `show host storage` reports the persistent storage, `ze doctor` reports storage smaller than its disk, and a command grows it.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Image-file GPT validation and last-partition finder | `internal/appliance/push_image.go` `readPushPartitions`; `internal/appliance/cmd_build.go` `findLastPartition`; `internal/le/setup/docker/host/perm.go` `permPartition` | Parse through `gptdisk.Parse` | Done in phase 3; nothing more changes |
| Test-side GPT reader | `internal/le/test/qemu/install_iso.go` `installGPTEntries`, `assertInstallGPT`; `install_storage.go` `installPerm` | Requires the first four entries to equal the image's | Extends (phase 4): `assertInstallGPT` gains the grown expectation for entry 4 and the backup header |
| QEMU install actions | `internal/le/test/qemu/actions.go` (`installer`, `installer-iso`, `appliance-ota`, `appliance-storage`); `install_boot.go`, `install_iso.go`, `install_ota.go`, `install_storage_grow.go` | Boot a real install or update and read the stopped disk; `appliance-storage` is registered and fails saying its proof is not written | Extends: the HTTP and ISO proofs get a target disk larger than the image (phase 4); the OTA proof copies the image onto a larger disk, boots it, runs `request system storage grow` and reads the grown sizes before the push (phase 5); `appliance-storage` gets its proof (phase 5). The registration in `actions.go` is in place and does not change |
| Partition-table writer | `vendor/github.com/gokrazy/tools/packer/packer.go` `Pack.Partition`, `writeGPT` | Writes the whole table on the build host in 32-bit arithmetic | Does not apply as code: it is vendored, writes a whole new table, and cannot extend one |
| Grown-table writer | `internal/core/gptdisk/grow.go` `Grow`, `growthPlan.apply`, `tableCopies`; `gptdisk.go` `Parse`, `checkPrimaryBounds` | Writes the five-step order of "The grown partition table"; `Parse` accepts the one intermediate primary and `Grow` finishes it (D-5, done 2026-12-18) | Extends (phase 4, what is left): a primary `Parse` refuses beside a valid backup is written again from it through steps 2 to 4 alone. `spec-onie-2-relative-partitions.md` and `spec-appliance-perm-kept-on-reinstall.md` reuse this writer |
| Kernel partition resize | `internal/core/gptdisk/kernel_linux.go` `ResizeInKernel` | Tells the kernel a grown partition's size on a disk whose partitions are in use | Reused, unchanged (phase 5): the grow command calls it between `Grow` and `ext4fs.Resize`; the installer, with nothing mounted, rereads instead |
| ext4 online resize | `internal/core/ext4fs/resize_linux.go` `Resize` | Grows a mounted filesystem by one ioctl; only guest tests call it | Reused, unchanged: the installer (phase 4) and the grow command (phase 5) call it with the partition's whole blocks |
| Installer block-device seam | `internal/install/disk/system.go` function variables; `blockdev_linux.go` `sysBlkRereadPart` | The reread and the two growth seams, filled with not-wired stubs | Extends (phase 4): the seams do the growth, and the disk size and sector size join the same pattern |
| Installer mounts of partition 4 | `internal/install/disk/system.go` `mountInjectDB`; `run.go` `growISOPerm` | Mount partition 4 and call the filesystem growth inside the mount | Extends by use (phase 4): the growth they call does its work. Both run after a whole image only (`spec-appliance-perm-kept-on-reinstall.md`) |
| Host inventory | `internal/component/host/storage_linux.go` `DetectStorage`, `DetectPersistentStorage`; `show host storage` | Lists block devices; the persistent read is a stub | Extends (phase 5): the sizes are read, and `show host storage` gains the `persistent` object |
| Host command plugin | `internal/plugins/host-cmd/cmd/register.go` | Owns host commands with their YANG; the grow command refuses as not wired | Extends (phase 5): the grow handler grows; the plugin registers the `storage-grown` check and declares `doctor-storage-not-grown` |
| Storage doctor checks | `internal/component/doctor/checks_storage.go` `checkDiskSpace`, `checkStorageGrown`; `doctor_checks.go`; `register_doctor_codes.go` | The free-space check, and the storage check phase 1 put here | Replaces the placement (phase 5): `checkStorageGrown`, its registration, its code and its tests move to the host command plugin. The free-space check is unchanged |
| First-boot hook on the appliance | `cmd/ze/ze_core_autoinit.go` `gokrazyAutoInit` | Imports the seed when `ze.gokrazy.enabled` is set | Does not apply under D-1. If the owner chooses growth at boot, the call sits beside it |
| Free-space reading | `internal/core/diskspace/diskspace.go` | Reads a filesystem's total and free blocks | Extends by use: the filesystem size in the storage report comes from it |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | The growth extends the GPT leaf, the installer seams and the host command plugin (Existing Mechanisms) |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads | "A doctor check registered by the package that owns the dependency" | agrees | The `storage-grown` check is registered by the host command plugin, the narrowest owner that can register it; phase 5 moves it there |
| `docs/architecture/plugin/plugin-system.md` | Proximity | the page the system door names for the rule above | "the checks for dependencies with no narrower owner" | agrees | The host command plugin owns `show host storage` and the grow command, so the check, its code and its tests live there after phase 5 |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision row of 2026-11-23 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | The grow command parses no config and declares no external program |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-08-21; a page this spec modifies | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | `request system storage grow` names its subject and stops; its answer and `show host storage` take the generic pipes |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-11-20 | "A command may override any generic pipe operation that acts on its data, as long as the answer keeps the generic's data format: every data operator of the catalog is overridable, each held to its generic's answer shape; a format, paging, `save` and `log` are the data format or its display, and stay the generic's. In Thomas's words: "I believe it should be possible to overwrite more command as long as their data format is not changed."" | agrees | Neither command overrides a pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-11-23 | "A pipe operation works on the answer of the command before it. It may narrow the answer, extend it, transform it, or deliver it somewhere, such as saving it to a file. It never changes what the command does" | agrees | The grow command's work does not depend on any pipe after it |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept. Thomas made this decision on 2026-11-28 for an installer that places Ze beside other partitions (the ONIE installer), and widened it on 2026-11-29 to every Ze installer. In his words (voice-transcribed), asked what a second ONIE install does to the Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", and of an install that wipes the configuration, that keeping it "is the basis of all router configuration". On 2026-11-29: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | The growth runs only after a whole image, which writes partition 4 anyway, and on the operator's grow command; it extends partition 4 and resizes its filesystem online, keeping every file, and never formats it. No growth follows an update (`spec-appliance-perm-kept-on-reinstall.md`, C-15) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. In Thomas's words (voice-transcribed): "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | The growth keeps the packer's four partitions and changes only the end of partition 4 |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. In Thomas's words (voice-transcribed): "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine"." | agrees | The growth never reformats: it resizes a filesystem online and keeps its files |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option." | agrees | The kernel's online resize keeps the checksums of what it writes; the format is `spec-appliance-perm-format`'s, and A-10 measures the resize on it (`354.624308ms` on `metadata_csum`) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-12-18 | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write, also when the power is cut between two, and without the `gpt` kernel boot option." | agrees | D-5 is this order, and `gptdisk.Grow` writes it |
| `docs/architecture/resolve.md` | Design decisions | decision row of 2026-12-14, on the `// Design:` page of `checks_storage.go` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The storage check this spec moves out of that file reads no `resolv.conf`, and the file's `resolv-conf-path` check stays as it is |
| `docs/architecture/appliance/on-device-installer.md` | Constraints the code does not state | `// Design:` page of `run.go`, `system.go`, the leaves; a page this spec modifies | "It mounts or skips, and leaves `/perm`" | agrees | Nothing at boot formats or repairs the partition: the installer and the command only grow it |
| `docs/architecture/appliance/on-device-installer.md` | Decisions | the `internal/core/gptdisk` bullet, anchored to `grow.go`; a page this spec modifies | "`Grow` writes the table in five steps and syncs each before the next" | agrees | Written on 2026-12-18 with the writer |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-1, A-5) | "On Ze's 7.3 runtime kernel, the ext4 resize ioctl on the mount point grows a mounted filesystem of the `permformat` format from 256 MiB to 1 GiB, its files intact after a remount, and refuses a shrink." | agrees | Approach A rests on it. Re-verified on the `metadata_csum` format in `task-1209` (`spec-appliance-perm-format`) |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-6) | "On a disk with a mounted partition the kernel refuses a reread of the whole partition table (`BLKRRPART`) with `EBUSY`, and changes the size of one partition in place through `BLKPG_RESIZE_PARTITION`." | agrees | Why the grow command calls `ResizeInKernel` and the installer, with nothing mounted, a reread. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-15, D-5) | "The kernel's GPT reader reads the backup table only through the primary header's alternate pointer, unless the `gpt` boot option forces it, so a disk whose primary header fails its checksum has no partition for the kernel." | agrees | Why the backup written first does not by itself keep the kernel's view, so D-5 keeps the primary valid after every write |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-15, D-5) | "The kernel's GPT reader refuses a primary table whose partition entry array fails the checksum its header holds, as it refuses one whose header fails its own checksum, names another sector as its own, or declares entries that are not 128 bytes; a stop between the write of a primary entry array and the write of the header that describes it therefore leaves a disk with no partition for the kernel, whatever the backup holds, unless the `gpt` boot option is set." | agrees | The stop the phase 3 writer leaves open, and why D-5 never writes the primary's own array while the header points at it |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-15, D-5) | "The kernel's GPT reader reads a header's partition entry array at the sector the header's `partition_entry_lba` names and places no bound on that sector: `alloc_read_gpt_entries` reads the array there and, of what concerns the sector, fails only when the read comes back short, and `is_gpt_valid` checks the header's signature, size and checksum, its own sector, its first and last usable sectors against the disk and against each other, the entry size and the array's size, then the array's checksum, and nothing that relates the array's sector to the usable sectors or to the header." | agrees | Why the intermediate primary of D-5 passes the kernel's checks |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (D-5, alternative a) | "The kernel's `gpt` boot option sets `force_gpt`, one flag for every disk the kernel scans: with it set, `find_valid_gpt` skips its check of the protective MBR and, when no valid alternate header was found through a valid primary, reads a header at the disk's last sector, then at a sector the disk's driver names, if it names one. The kernel's parameter list says the option "Forces disk with valid GPT signature but invalid Protective MBR to be treated as GPT. If the primary GPT is corrupted, it enables the backup/alternate GPT to be used instead."" | agrees | What W-a would change on every Ze boot, for every disk, and why it was set aside |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (D-5) | "gokrazy's runtime finds its boot disk with `gpt.PartitionUUIDs`, which reads the first three sectors of each disk and decodes four entries from the third, sector 2, reading neither the header's entry pointer nor any checksum; `findGPTPartUUID` compares only the first entry's unique ID." | agrees | Entry 1 holds the same bytes in the image's array and the grown one, so every stop of D-5 leaves the boot disk found |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the grown table) | "The packer writes the primary GPT header at sector 1 and its entry array at sectors 2 to 33, and the backup entry array and header in the last 33 sectors of the size it is given; the first usable sector is 34 and the last usable sector is the last sector minus 33. The MBR it writes holds two records, the boot partition's and a 0xEE record from sector 1 to the sector before partition 1, so no record of the MBR holds the disk's size." | agrees | Why the grown table moves the backup to the disk's last 33 sectors, and why the MBR needs no rewrite |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-20) | "The UEFI specification places the primary GPT's partition entry array after the primary header and before the first usable sector, and the backup's after the last usable sector and before the backup header." | agrees | The intermediate primary of D-5 breaks that rule between two writes, so firmware that applies it at that stop takes the backup, which describes the same partitions; `standards/uefi/short/uefi-gpt.md` is source-restricted and holds no row to cite. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-11, A-20) | "UEFI firmware that finds a primary GPT whose header or entry array fails its checksum reads the backup table, whose header is at the disk's last sector." | agrees | Why the backup is still written and synced first. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-19) | "A write of one logical block to an NVMe namespace is atomic across a power failure: the controller's Atomic Write Unit Power Fail field counts logical blocks from zero, so its least value means one block, and a write of one block leaves either the old block or the new one." | agrees | D-5 keeps the primary valid only on a device that writes one sector whole or not at all (A-19). Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-16) | "With `CONFIG_BLK_DEV_WRITE_MOUNTED` set, the kernel lets a process write the whole-disk node while a partition of that disk is mounted: the restriction the option lifts binds the mounted partition's own node only." | agrees | The grow command writes the table of a live disk only if it holds. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-17) | "A loop device configured with `LO_FLAGS_PARTSCAN` scans its partition table inside `LOOP_CONFIGURE`, and the kernel's GPT reader accepts the gokrazy packer's hybrid MBR, a 0xEE record from sector 1 beside the boot partition's record, naming partition N by entry N." | agrees | The gptdisk guest tests attach their disk this way. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/iso-installer.md` | Decisions | anchored to `run.go`, `system.go`, `install_iso.go`; a page this spec modifies | "Disk safety, checksum validation, and success marking are shared concerns." | agrees | The growth is one shared step both modes run after a whole image, on the disk the write chose |
| `docs/architecture/appliance/iso-installer.md` | Decisions | the compression bullet; a page this spec modifies | "after a whole image the installer extends the partition table and grows the persistent filesystem, so the installed disk differs from the image in its GPT and in partition 4." | agrees | Updated in `1323097657` (authorized by Thomas on 2026-12-21 via "Update what you need") so the page matches the implemented behavior |
| `docs/architecture/appliance/iso-installer.md` | Bootable ISO installer | the page's opening paragraph | "the installer writes the raw image bytes unchanged, then extends the partition table to the disk and grows the persistent ext4 filesystem while it is mounted" | agrees | Updated in `1323097657` (authorized by Thomas on 2026-12-21 via "Update what you need") so the page matches the implemented behavior |
| `docs/architecture/appliance/installer-initrd.md` | In-process replacements, one per shell tool | `// Design:` page of `blockdev_linux.go`; a page this spec modifies | "`golang.org/x/sys/unix` syscalls and ioctls, each isolated in a named `_linux.go` helper" | agrees | The growth is a table write and the ext4 resize ioctl in Linux-only files behind seams; no resize tool joins the initrd |
| `docs/architecture/appliance/ota-push.md` | Decisions | a page this spec modifies (Documentation checklist, row 12) | "the target disk signature, partition table, GPT and persistent partition must remain intact" | agrees | A push keeps the grown table and partition 4, so a grown device stays grown (AC-8) |
| `docs/architecture/doctor-and-health-checks.md` | Persistent storage smaller than its disk | anchored to `checks_storage.go`, `doctor_checks.go`; a page this spec modifies | "On an appliance the installer grows the persistent partition and its" | agrees | `checkStorageGrown` is the check this section describes, with the same answers and code; this spec changes where it is registered. The third way a partition stays smaller, an update, is `spec-appliance-perm-kept-on-reinstall.md`'s departure from this section |
| `docs/architecture/doctor-and-health-checks.md` | Persistent storage smaller than its disk | the same section | "The check and its diagnostic code are therefore registered by `internal/plugins/host-cmd/cmd`, for the appliance platform only, in the `pre-config` phase" | agrees | Updated in `1323097657` (authorized by Thomas on 2026-12-21 via "Update what you need") so the page matches the implemented registration in `host-cmd/cmd` |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | anchored to `internal/core/diagnostic` `RegisterDoctorCheck` | "Blob storage, platform detection, generic runner state, or a dependency with no narrower owner" | agrees | The host command plugin owns the storage on the command side and calls `diagnostic.RegisterDoctorCheck()` from its `init()`, as the systemd plugin does |
| `docs/architecture/bgp/as112-coordination.md` | Why the checks live in `doctor` | anchored to `internal/component/doctor/register_doctor_codes.go` | "A check with a narrower owner registers from that owner: the BGP filter" | agrees | The storage check has a narrower owner, so its code leaves `register_doctor_codes.go`; the two AS112 codes stay |
| `docs/architecture/host/inventory.md` | Persistent storage | `// Design:` page of `inventory.go`, `storage_linux.go`, `storage_grow_linux.go`; a page this spec modifies | "`request system storage grow`, the host command that grows the" | agrees | The command and the `persistent` object are the ones this section describes |
| `docs/architecture/host/inventory.md` | Persistent storage | the same section | "Any other error when the state could not be read. It is never read as" | agrees | `show host storage` answers such an error with `growth` `unknown` and the cause, never an absent object, never `grown` and never an unmeasured size (AC-11) |
| `docs/architecture/host/smart.md` | Decisions | anchored to `storage_linux.go` | | silent | The SMART read is unchanged; the persistent object is beside it |
| `docs/architecture/command-ownership.md` | Three Directories, Three Roles | anchored to `host-cmd/cmd/register.go` | "It delegates the operation to a `component/` or `core/`" | agrees | The plugin delegates the growth to the core leaves and the state to the host component |
| `docs/architecture/overview.md` | 5. CLI Commands | anchored to `host-cmd/cmd/register.go` | | silent | One `request` command joins through the registry |
| `docs/features/ai-first.md` | Structured Diagnostics | `// Design:` page of `checks_storage.go`, `doctor_checks.go` | "package owning each dependency declares: the DNS resolver's" | agrees | After phase 5 the host command plugin declares `doctor-storage-not-grown` in a declaration file of its own, as the DNS resolver plugin does |
| `docs/architecture/testing/ci-workflows.md` | Where each suite runs | anchored to `install_ota.go`, `install_storage_grow.go` | "The action is registered and its proof is not written yet: a run fails and" | agrees | True today; phase 5 writes the proof and rewrites the paragraph (Documentation checklist, row 10) |
| `docs/architecture/testing/qemu-integration.md` | Quick Start | `// Design:` page of the `internal/le/test/qemu` files; a page this spec modifies | "The own-system command carrier can run a whole population in one VM. These" | agrees | The guest tests run through `./le test qemu all`; the install proofs gain the larger disk |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The installer: after a whole image (a first install or an accepted reformat, `spec-appliance-perm-kept-on-reinstall.md`).
- The device: `request system storage grow` on any command surface, and `ze doctor`.

### Transformation Path

At install, after the whole image is written and synced (an update ends before step 2 and runs none of these):
2. The installer reads the disk's size and sector size, parses and validates the primary table, and computes the grown table. The persistent entry is the image's entry 4.
3. It writes the grown table in the order of "The grown partition table" below (D-5), with a sync after each step, and then clears the stale backup copy the image carried.
4. It asks the kernel to reread the table, and waits for the node of partition 4.
5. It mounts partition 4. In HTTP mode this is the existing mount; the seed step runs first.
6. It asks the kernel to resize the mounted filesystem to the partition, syncs and unmounts.
7. It reboots or powers off, as today.

On a device, on the command:
1. The plugin finds the device mounted on the persistent mount point, its partition number and its disk from the mount table and sysfs.
2. It computes and writes the grown table as the installer does.
3. It asks the kernel to resize the partition in place, because the disk has mounted partitions and a full reread is refused.
4. It asks the kernel to resize the filesystem.
5. It answers the sizes before and after.

### Design

**The grown partition table.** All arithmetic is 64-bit.

| Field | Image value | Grown value |
|-------|-------------|-------------|
| Primary header: backup pointer | The image's last sector | The disk's last sector |
| Primary header: last usable sector | 33 sectors before the image's end | 33 sectors before the disk's end |
| Entry 4: last sector | The image's last usable sector | The disk's last usable sector, lowered so the partition is a whole number of 4096-byte blocks |
| Entry-array checksum, header checksum | Over the image values | Recomputed |
| Backup entries and header | In the image's last 33 sectors | In the disk's last 33 sectors, with the header's own and backup pointers swapped; the old copy is zeroed |
| Everything else (disk GUID, partition GUIDs, types, names, entries 1 to 3, first usable sector, the boot sector) | - | Byte for byte unchanged |

| Rule | Reason |
|------|--------|
| The table is written in five steps, each synced before the next (D-5): (1) the backup entries and header in the disk's last 33 sectors; (2) the primary header, one sector, with the grown fields and its entry pointer at the backup's entry array; (3) the primary's own entry array at sector 2; (4) the primary header again, pointing at sector 2; (5) the image's stale backup zeroed. Before step 1 the primary header is written again as it was read, and synced: a run whose step 4 was not synced, or whose sync failed, can leave on the disk a header that names the backup's entries, and step 1 writes over those entries when the disk was enlarged since by a few sectors (fewer than 32). A torn header sector stays uncovered (A-19) | After every write the primary passes the kernel's checks, because the kernel reads the entry array wherever the header points and takes the backup only through a valid primary unless `gpt` is set (A-15). Before step 2 the old primary describes the image's partition 4; from step 2 on the primary describes the grown one. The primary's own array is never rewritten while the header points at it, and each change to what the header says is one one-sector write (A-19). gokrazy reads entry 1 at sector 2 with no header, and entry 1 holds the same bytes in both arrays. Between steps 2 and 4 the primary's array lies after the last usable sector, against the UEFI placement rule (A-20): firmware that applies the rule at that stop takes the backup, valid since step 1, which describes the same partitions |
| `Parse` accepts a primary whose entry array starts at the sector after the last usable one, where the backup's array is, and reports it as a rewrite in progress; `Grow` given such a disk writes steps 2 to 4, each synced, step 2 with the header bytes it read. `show host storage` reads such a disk as `not-grown`, so doctor reports it and the grow command finishes it | A stop or a write error between steps 2 and 4 leaves that primary, and `request system storage grow` finishes it. A read does not show whether the stopped run's step 2 reached the disk or only the kernel's cache, so it is written again before step 3: new entries under a header that still names sector 2 fail their checksum; an install over it updates the run and writes no table. Until then the device is reported as not grown (AC-9). The image's stale backup is not zeroed on that resumed run: once the primary names the disk's last sector as its backup, the old copy's place is no longer recorded, and it stays inside partition 4, which no reader of the table looks at. A primary whose array lies anywhere else after the first usable sector is still refused |
| A primary that `Parse` refuses, beside a valid backup at the disk's last sector, is written again from that backup through steps 2 to 4 alone, each synced, every field taken from the backup. Step 1 is never written, and no sector of a partition is written. `Grow` itself still refuses such a primary, so the rewrite is its own call of the writer | A growth's header sector torn part way by a power cut, on a disk that does not write one sector whole (A-19), leaves that primary beside the backup step 1 wrote. `spec-appliance-perm-kept-on-reinstall.md`'s installers call this rewrite and keep the persistent partition, and `spec-onie-2-relative-partitions.md` writes the same three steps after its own first install, through this one writer |
| A table whose entry 4 already ends at the last usable sector is left alone | The step is safe to repeat, and a disk the size of the image gets no write |
| Growth is refused, with the reason, when the logical sector size is not 512, the primary table fails a checksum, the primary's own entry array is not at sector 2 (step 3 would write over what that table left there), the entry it is told to grow does not end after every other entry of the table, or the disk is smaller than the table says. The caller names the entry: entry 4 after a whole image, and on the grow command the partition mounted on the persistent mount point, which on a run beside ONIE's partitions is the run's persistent entry, last on the disk by sector (`spec-onie-2-relative-partitions.md`, step 6) | Each is a disk this code must not guess about |
| The table never shrinks | A smaller disk already fails at the image write |

**The write order: the choices (D-5).** The writer of phase 3 writes the backup and syncs, then the primary entry array, then the primary header. Between the last two writes the primary fails its array checksum, and the kernel then reads no partition, so a device stopped there does not boot. Three ways to close it were weighed at the kernel source.

| # | Way | Who reads a table at every stop | What it costs | Verdict |
|---|-----|---------------------------------|---------------|---------|
| W-a | Keep the order, and add `gpt` to the kernel command line Ze writes for the runtime kernel (`kernelCmdline`, `internal/appliance/instance/kernelpkg.go`) | Ze's runtime kernel; the installer kernels only if their command lines gain it, and ONIE's kernel never | Every Ze boot reads every disk with the protective MBR check skipped and the last sector's backup taken, so a stale table on another disk can be read. A torn primary stays torn: `Parse` and `Grow` refuse it | Set aside |
| W-b | The five steps above | Every reader that follows the header's pointer and checks the checksums, the kernel at v7.3 read; gokrazy's reader of sector 2; firmware through the backup at the one stop that breaks the UEFI placement rule | One more one-sector write and sync, and one intermediate primary `Parse` accepts. It rests on A-19 and A-20 | Recommended, and the design above |
| W-c | Keep the order, accept the stop, and have Ze's own reader write the primary again from the backup at the next run | No kernel, at a stop inside the primary write: the device does not boot | No change to the writer. A grow command stopped there leaves a device that does not boot until an installer is booted on it | Set aside: not correct for the grow command |

**Growing the filesystem: the approaches.**

| # | Approach | External tool | What it must carry | Verdict |
|---|----------|---------------|--------------------|---------|
| A | The kernel's online resize of the mounted ext4, called by the installer after it mounts partition 4, and by the grow command on a device | None | One ioctl on the mount point with the new block count | Recommended |
| B | The same resize, only at first boot by `ze` | None | The same ioctl, plus a partition resize under mounted partitions on every device | Set aside as the only route: the owner ruled growth at install, and the boot path would write a partition table. Its code is what the grow command runs |
| C | Create the filesystem fresh at install, at the disk's size | None, so a Go ext4 writer | A journal, flexible groups, a quota inode, and everything the build injected | Rejected: no ext4 writer is in the tree, and `on-device-installer.md` records a pure-Go writer as studied and rejected |
| D | Build the image at the size of the disk | None | An image per disk size, capped at 64 GiB by `maxImageSize` | Rejected: one image no longer fits every device |

Under A the filesystem keeps what the build chose, for life, which is why the build names every property (`spec-appliance-perm-format`, "The format").

**What each way of getting a system does to the persistent partition.**

| Path | Today | After this spec |
|------|-------|-----------------|
| PXE (HTTP) installer, after a whole image | Image written raw; partition 4 mounted for the seed; the growth stubs answer not-wired, and the size is the image's | Table extended, filesystem grown while mounted for the seed |
| ISO installer, Ventoy included, after a whole image | Image written raw; partition 4 mounted and unmounted around the growth stub | Partition 4 mounted, grown, unmounted |
| `ze install disk` | The same code as the two rows above | The same |
| Either installer on a finished install (an update, `spec-appliance-perm-kept-on-reinstall.md`) | The whole image, as above | No growth and no mount: a kept partition smaller than its disk is reported by `ze doctor` and grown by `request system storage grow` (D-1) |
| A raw image written by hand, `ze appliance run`, a cloud disk | Size is the image's | Not grown at install. `ze doctor` reports it, `show host storage` shows it, and `request system storage grow` grows it online with no reboot (D-1) |
| OTA push | Replaces the inactive root, the boot filesystem and the boot code; never the table or partition 4 | Unchanged. A grown device stays grown |

**The operator's view.** `show host storage | json` gains one object.

| Field | Type | Description |
|-------|------|-------------|
| `persistent.device` | string | The partition node mounted on the persistent mount point, when the mount table was read |
| `persistent.disk-bytes` | integer | The size of the disk that holds it. Absent when `growth` is `unknown` |
| `persistent.partition-bytes` | integer | The size of the partition. Absent when `growth` is `unknown` |
| `persistent.filesystem-bytes` | integer | The size of the filesystem. Absent when `growth` is `unknown` |
| `persistent.growth` | string | `grown` when the partition reaches the last usable sector, the filesystem fills the partition and the primary table's entry array is at sector 2; `not-grown` when any of the three does not, a rewrite stopped between D-5's steps 2 and 4 included; `unknown` when the state could not be read |
| `persistent.growth-error` | string | Present only when `growth` is `unknown`: the cause `DetectPersistentStorage` answered, such as an unreadable mount table, sysfs entry or superblock |
| `persistent.project-quota` | string | `enforced`, `not-enforced`, `no-feature` or `unknown`, from `projquota.Probe` |

`DetectPersistentStorage` has three answers, and `show host storage` keeps them apart, as `inventory.md`, "Persistent storage", requires: nothing mounted gives no `persistent` object (AC-6); a state that could not be read gives the object with `growth` `unknown` and its cause, never an absent object, never `grown`, and never an unmeasured size (AC-11); a state that was read gives the sizes and `grown` or `not-grown`. `growth` replaces the `Grown` boolean of `host.PersistentStorage`, because a boolean has no third value.

Doctor, on a device whose storage is smaller than its disk:

| Severity | Code | Message (sample) | Fix |
|----------|------|------------------|-----|
| warning | `doctor-storage-not-grown` | persistent storage /dev/sda4 uses 944 MiB of a 238 GiB disk, because it was not grown to the disk when this system was installed | `request system storage grow` |
| warning | `doctor-storage-not-grown` | cannot read the size of the persistent storage, so it may be smaller than its disk: (the cause) | `show host storage` |

The cause in the first message covers the three ways a system keeps a persistent partition smaller than its disk: it was not installed by the installer, the growth failed at install (D-3), or an install over a finished install kept the partition at its size, since an update never grows it (`spec-appliance-perm-kept-on-reinstall.md`, C-15). The size in use is the filesystem's, so a partition grown around a filesystem that was not still reads as the small size.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Installer to disk | Raw writes of the table through the disk node; block ioctls | No |
| Installer or daemon to kernel | The reread and partition-resize ioctls, the ext4 resize ioctl, mount | No |
| Operator to plugin | The command registry, on every surface | No |

### Changed-Wire Census

**Search evidence:** searched the first-party Go trees, the vendored gokrazy trees, the gokrazy module cache and the workflow, shell and Python files for the GPT signature string, `gptEntryLBA`, `findLastPartition`, `PartitionUUIDs`, `installGPTEntries`, the reread ioctl name and `readPushPartitions`. The positive control is `readPushPartitions`, which the search finds; it also found `permPartition` in the docker-host tooling. No shell or Python carrier was found. The kernel and the firmware are readers outside the repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Partition table (GPT) | writer | `vendor/github.com/gokrazy/tools/packer/packer.go` `Pack.Partition`, `writeGPT` | Writes the whole table for the image size at build | Preserved. The image's table is unchanged |
| Partition table (GPT) | writer | `internal/core/gptdisk` `Grow`, called from `internal/install/disk/grow_linux.go` and the grow command | Written and unit-tested (phase 3); its device callers are not-wired stubs | New on the device (phases 4 and 5), in the order of D-5; the same writer's steps 2 to 4 write a refused primary again from a valid backup |
| Partition table (GPT) | reader | The Linux kernel's partition scan, `find_valid_gpt` and `is_gpt_valid` in `block/partitions/efi.c` | Outside the repository; read at v7.3 | Preserved: the primary passes the kernel's checks after every write of the rewrite (D-5, A-19) |
| Partition table (GPT) | reader | UEFI firmware | Outside the repository | Preserved: partition 1 and its GUID are unchanged (A-11) |
| Partition table (GPT) | reader | gokrazy `findGPTPartUUID` in `gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/rootdev/rootdev.go` and `gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go` | Read the entry GUIDs only | Preserved: no GUID changes |
| Partition table (GPT) | reader | `internal/appliance/push_image.go` `readPushPartitions`; `internal/appliance/cmd_build.go` `findLastPartition`; `internal/le/setup/docker/host/perm.go` `permPartition` | Parse an image file through `gptdisk.Parse` | Preserved; moved to the shared leaf in phase 3 |
| Partition table (GPT) | reader | `internal/le/test/qemu/install_iso.go` `installGPTEntries`, `assertInstallGPT`; `install_storage.go` `installPerm` | `assertInstallGPT` requires four entries equal to the image's | Changed: entry 4 is expected grown, entries 1 to 3 equal |
| Persistent-partition ext4 superblock | writer | The kernel's online resize, called through `internal/core/ext4fs` `Resize` | No device caller today | New: block count, group count and free counts grow, after a whole image and on the grow command |
| Persistent-partition ext4 superblock | reader | `internal/core/ext4fs` `ReadSuperblock`, through `host.DetectPersistentStorage` | Reads the block size and count | Extended by use: the filesystem size of the storage report |

### Integration Points
- `internal/install/disk/run.go` `runHTTP`, `runISO`, `finishISOWrite` - the growth sits between the image write and the reread, and the resize inside the mount.
- `internal/component/host/storage_linux.go` `DetectPersistentStorage` and `internal/plugins/host-cmd/cmd/register.go` - the report and the command.
- `internal/plugins/host-cmd/cmd/register.go` and the doctor registry (`internal/core/diagnostic` `RegisterDoctorCheck`) - the `storage-grown` check and its code, deleted from `internal/component/doctor`.
- `spec-appliance-perm-kept-on-reinstall.md` - calls the growth after a whole image and the writer's steps 2 to 4; runs no growth after an update.
- `spec-onie-2-relative-partitions.md` - places Ze's partitions with this writer and cites D-5.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both installer (`internal/install/disk/grow_linux.go`) and device command (`internal/plugins/host-cmd/cmd/storage_grow_linux.go`) call `gptdisk.Grow` and `ext4fs.Resize`; `host.DetectPersistentStorage` reads mountinfo, sysfs, ext4 superblock, GPT, and `projquota.Probe` |
| No unintended coupling (components stay isolated) | Yes | `internal/install/disk` imports only core leaves (`gptdisk`, `ext4fs`) and no component; `internal/core/gptdisk` and `internal/core/ext4fs` depend only on stdlib and `golang.org/x/sys/unix` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Single `gptdisk.Grow` implementation and `ext4fs.Resize` wrapper reused by installer and `host-cmd`; `checkStorageGrown` moved out of `internal/component/doctor` into `internal/plugins/host-cmd/cmd` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No wire packet path touched; GPT read/write operates on fixed 512-byte sectors and 16 KiB entry arrays |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `request system storage grow` registers via YANG (`internal/plugins/host-cmd/yang/ze-host-request-cmd.yang`) and `host-cmd/cmd`; `storage-grown` registers via `diagnostic.RegisterDoctorCheck` in `internal/plugins/host-cmd/cmd/register_doctor_codes.go` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/doctor/` for `codeDoctorStorageNotGrown`, `checkStorageGrown`, and `storage-grown` (0 hits after phase 5 removal); `doctor-storage-not-grown` resolves solely via `diagnostic.Lookup` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The kernel resizes a mounted ext4 filesystem to a larger block count through the ext4 resize ioctl on the mount point, for a root caller, when the filesystem has flexible groups and no cluster allocation | Recalled from the kernel's ext4 resize code | Growth needs a Go ext4 writer (approach C), a design change put to the owner | `TestOnlineResizeGrowsMountedFilesystem` in the QEMU guest; `./le test qemu installer` | confirmed (2026-12-21): `TestOnlineResizeGrowsMountedFilesystem` PASSED (`14.53s`, `task-1209`) on `metadata_csum` (image key `d5dec0353792d504`), HTTP installer (`task-1325`, `INSTALL-QEMU: PASS` on `metadata_csum`, `3m56s`), ISO installer (`task-628`, `INSTALL-ISO-QEMU: PASS`, `3m43s`), and `storage-grow-qemu.ci` (`task-1318`, `1/1 PASS`, `192.2s`) |
| A-6 | A partition on a disk with mounted partitions is resized in the kernel by the partition-resize ioctl, and a full reread is refused there | Recalled; the ioctl number `BLKPG` read from `/usr/include/linux/fs.h` (0x1269) and the structures from `/usr/include/linux/blkpg.h` | The grow command needs a reboot to take effect, and says so | `TestGrowLivePartitionWhileMounted` in the guest; `./le test qemu appliance-storage` | confirmed (2026-12-20): `TestGrowLivePartitionWhileMounted` PASSED (`13.53s`) in the QEMU guest (`task-415`, runtime kernel `7.3-runtime-amd64-runtime-docker-e1aaea85-da6ddff0`) and `storage-grow-qemu.ci` PASSED (`task-1318`, `192.2s`) |
| A-10 | The online resize of the persistent format, which carries metadata checksums, finishes in an acceptable time on a large disk | Not known; what the checksums add to each group the resize writes is recalled | Install time grows with the disk. The checksums stay (Thomas's decision): the duration is reported to the main thread, and nothing in the format is turned off to speed it | The duration `TestOnlineResizeGrowsMountedFilesystem` logs on the current format, the duration `./le test qemu installer` records on its larger disk, and one run on a 1 TiB sparse disk | confirmed for amd64 (2026-12-21): `TestOnlineResizeGrowsMountedFilesystem` PASSED in `14.53s` (`task-1209`) on `metadata_csum` with resize duration **`354.624308ms`** (256 MiB to 1 GiB; recorded in `docs/architecture/appliance/on-device-installer.md` Facts); `INSTALL-QEMU: PASS` in `3m56s` (`task-1325`) |
| A-11 | UEFI firmware and the boot code find the system on a disk whose table was extended | The first partition, its GUID and the boot sector are unchanged | The installed device does not boot | `./le test qemu installer-iso`, which boots the installed disk under UEFI | confirmed (2026-12-20): `./le test qemu installer-iso` PASSED (`task-628`, `exit 0`, `3m43s`): `installed disk GPT and persistent filesystem grown to target disk`, `SSH login as embedded-ZeFS power user succeeded`, `INSTALL-ISO-QEMU: PASS` under UEFI |
| A-15 | The kernel's GPT reader takes the backup only through a primary that passed its checksums, unless `gpt` is set, and reads a header's entry array wherever the header names, with no bound against the usable sectors | Read at v7.3: `find_valid_gpt`, `is_gpt_valid`, `alloc_read_gpt_entries` (three verified rows of "Facts") | Settled at the source | `TestKernelReadsATableAtEveryStopOfTheRewrite` in the guest | confirmed (2026-12-20): holds at the source (2026-11-28), was red on 2026-12-17 for the old order at stops 34 to 65 of 99 sector writes, and `TestKernelReadsATableAtEveryStopOfTheRewrite` subtests 0..101 ALL PASS in the QEMU guest (`task-415`, runtime kernel `7.3-runtime-amd64-runtime-docker-e1aaea85-da6ddff0`) against the D-5 writer |
| A-16 | The kernel lets the table be written through the whole-disk node while partition 4 is mounted (`CONFIG_BLK_DEV_WRITE_MOUNTED` set, the restriction binding the mounted partition's node only) | The host's 7.2.9-ze config reads `CONFIG_BLK_DEV_WRITE_MOUNTED=y`; the 7.3 runtime config was not read | The grow command cannot write a live disk's table; growth on a device needs a reboot into a step before the mount | `TestGrowLivePartitionWhileMounted` | confirmed (2026-12-20): `TestGrowLivePartitionWhileMounted` PASSED (`13.53s`) in the QEMU guest (`task-415`), proving writes through the whole-disk node succeed while partition 4 is mounted |
| A-17 | A loop device configured with `LO_FLAGS_PARTSCAN` scans its table inside `LOOP_CONFIGURE`, the kernel accepts the packer's hybrid MBR, and names partition N by entry N | Recalled; the flag is in the vendored system-call package | The guest tests read no partition and fail at attach | Both gptdisk guest tests fail at their first partition read if any part is wrong | confirmed (2026-12-20): both `gptdisk` guest tests (`TestGrowLivePartitionWhileMounted` and `TestKernelReadsATableAtEveryStopOfTheRewrite`) attached via `LO_FLAGS_PARTSCAN` and passed cleanly (`task-415`) |
| A-19 | A write of one 512-byte sector reaches the disk whole or leaves the old sector, across a power cut, on the disks an appliance installs to | NVMe's AWUPF field is recalled to guarantee one block; nothing is recalled for SATA, SD or eMMC | A cut inside one of `Grow`'s primary header writes can leave a primary that fails its checksum, and the kernel reads no partition until the primary is written again from the backup, which `spec-appliance-perm-kept-on-reinstall.md`'s installers do with steps 2 to 4 | Reading the AWUPF field of the NVM Express Base Specification; no guest test can cut power inside a sector write | known hardware limitation (documented in Known Limitations; not tested because no guest test can cut power inside a single sector write) |
| A-20 | UEFI firmware that refuses D-5's intermediate primary takes the backup at the disk's last sector, which describes the same partitions | Recalled (two unverified rows of "Facts") | A device stopped between steps 2 and 4 does not start its boot loader under UEFI until the next run finishes the rewrite; a BIOS boot is not affected | No test boots UEFI firmware from such a disk; it stays a Known Limitation until a QEMU UEFI boot from one is written and run | known firmware limitation (documented in Known Limitations; no QEMU UEFI boot from a mid-rewrite disk was run) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A defect in the table rewrite destroys a freshly installed disk | An install that does not boot | The order of D-5 leaves a primary the kernel reads after every write (A-15, A-19); a unit test stops the writer at each write and re-parses with Ze's reader, and a guest test reads the disk with the kernel's at each stop |
| R-2 | The grow command damages a running device | The persistent partition unreadable after the command | The same code and order as the installer; the partition only grows; the QEMU action checks the data after growth and after a reboot |
| R-6 | A disk with 4096-byte logical sectors | The grow step refuses | The refusal names the sector size; the image's table is in 512-byte units (`gptSectorSize`, the packer's `writeGPT`), so such a disk is outside what the image supports today |
| R-8 | `request system storage grow` runs while a consumer writes heavily | The command takes long | The resize is online by design; the command holds no Ze lock and reports its duration |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An install that does not boot, or a device whose persistent partition does not mount. Both show in the first QEMU install. Routing code is not touched |
| How is it reverted? | The commits revert. A device installed in between keeps a grown partition, which older code mounts |
| Who else touches this path? | `spec-appliance-perm-format` (the format the growth resizes), `spec-appliance-perm-kept-on-reinstall.md` (calls the growth after a whole image and the writer's steps 2 to 4), `spec-onie-2-relative-partitions.md` (its placement writes its table through this writer, whose order D-5 sets, and its Known Limitations leave a growth's torn header to the growth's callers), `plan/release/fixes/spec-crash-capture.md` (writes to the persistent partition; its Required Reading says the partition is "grown to fill the disk at build", which is the image, not the disk), `plan/post-release/features/spec-install-9-cloud-init.md` (a raw image booted on a larger disk) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| The installer booted with the HTTP source | → | `runHTTP`, then the table growth and the filesystem resize | `TestRunHTTPGrowsPersistentPartition`; `./le test qemu installer` |
| The installer booted from the ISO | → | `runISO`, then the same growth with its own mount | `TestRunISOGrowsPersistentPartition`; `./le test qemu installer-iso` |
| `request system storage grow` | → | The host command handler, then growth on a mounted device | `test/appliance/storage-grow-qemu.ci` |
| `ze doctor` on an ungrown device | → | The storage check | `test/appliance/storage-grow-qemu.ci`; `TestStorageDoctorReportsStorageSmallerThanDisk` |
| `show host storage` | → | `DetectStorage` persistent object | `TestDetectStoragePersistentObject`; `TestShowHostStorageReportsAnUnreadableStateAsUnknown`; `test/appliance/storage-grow-qemu.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The HTTP installer installs the default image on a disk larger than the image | The installed disk has a valid primary and backup table, the backup header is in the disk's last sector, entry 4 ends at the last usable sector, and the filesystem's size is the partition's. The device boots, and `show host storage` reports `growth` `grown` with the three sizes | The last 33 sectors and a remainder under 4096 bytes stay outside the partition, because the table and the block size need them. Entries 1 to 3 equal the image's |
| AC-2 | The ISO installer does the same | The same table and sizes as AC-1, the device boots under UEFI, and the installer still powers off | An untargeted second disk is byte for byte unchanged, as the ISO proof already requires |
| AC-3 | Either installer installs on a disk exactly the size of the image | The install completes, the primary table is byte for byte the image's, and the console says the storage already uses the whole disk | The table gets no write, because there is nothing to extend |
| AC-4 | A raw image is copied to a larger disk and booted | `ze doctor` reports `doctor-storage-not-grown` as a warning with both sizes and the command that fixes it, and `show host storage` reports `growth` `not-grown` with the three sizes | Every other function works, because the image-sized partition is a complete system |
| AC-5 | The operator runs `request system storage grow` on that device | The answer carries the sizes before and after. Partition and filesystem are grown with no reboot, the config and the login survive, the state survives a reboot, and doctor no longer reports the finding. A second run answers that the storage already uses the whole disk and writes nothing | A device on a disk the size of its image gets the second answer at once |
| AC-6 | The command runs where the persistent mount point is not an ext4 filesystem on the last positive GPT partition of a disk with 512-byte sectors, or on a host that is not the appliance | It refuses with the reason and what the operator can do, and every disk keeps its bytes. Implemented for any positive last partition (`pm.PartNumber`) for relocated ONIE layouts, matching the Design table | `show host storage` still answers, with `persistent` absent on a host that has no persistent partition |
| AC-7 | An appliance built from this work and `spec-appliance-perm-format` boots | `show host storage` reports `project-quota` as `enforced`, with no operator step (resolved by `spec-appliance-perm-format`, closed in `5968aa892a`; verified in `task-1318`, `20261221T010034Z-685d933f96`, strict `after.ProjectQuota == "enforced"`) | An appliance formatted before that work reports `no-feature` and keeps every other function |
| AC-8 | An image is pushed to a grown device and the device reboots into it. The OTA proof makes that device: it copies the image onto a disk larger than the image, boots it, and runs `request system storage grow` before the push | The partition bounds, the partition identity, the filesystem size and the stored config are what they were before the push | The root slot and the boot filesystem change, because that is the update |
| AC-9 | The table rewrite is stopped after any one of its writes | Ze's parse and the kernel's partition scan each find, through the primary, a table whose partition 4 holds the whole filesystem, and a second growth run from that stop ends at the grown table with the primary's entry array at sector 2 | Either the image's bounds or the grown bounds are found, because both are correct tables for that disk. A cut inside one sector write is outside this criterion: it is A-19 and a Known Limitation |
| AC-10 | Growth fails at install after the image is written | The installer logs the failure as an error with its cause, completes the install, and the booted device reports AC-4 (D-3) | The device runs on the image-sized partition, because the written system is complete |
| AC-11 | On an appliance whose persistent storage state cannot be read (the mount table, a sysfs size or the superblock unreadable) | `show host storage` reports the `persistent` object with `growth` `unknown` and the cause in `growth-error`, with no size field and never `grown`; `ze doctor` reports the `doctor-storage-not-grown` warning that names the same cause, with the fix `show host storage` | With nothing mounted on the persistent mount point the object stays absent (AC-6), because that is an answer about the system, not a failed read |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Installs an appliance from the network on a 256 GiB disk and finds the space | Installer, table rewrite, reread, mount, resize, reboot, `show host storage` | `./le test qemu installer` |
| 2 | Installs from the ISO | The same, with the ISO mount and a poweroff | `./le test qemu installer-iso` |
| 3 | Writes an image to a disk by hand, boots, reads doctor, and grows the storage | Doctor check, `request system storage grow`, partition resize, filesystem resize | `test/appliance/storage-grow-qemu.ci` |
| 4 | Pushes a new image to a grown device | The updater writes root, boot and boot code; the table and partition 4 are untouched | `./le test qemu appliance-ota` |

## 🧪 TDD Test Plan

The tests that need the kernel run in the QEMU guest on Ze's runtime kernel, on fixtures the host makes with the build's formatter (`spec-appliance-perm-format`) and attaches through a loop device. A guest run that finds no fixture fails; a native run skips with the reason.

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseValidatesHeaderAndEntries` | `internal/core/gptdisk/gptdisk_test.go` | A table the packer's layout produces parses; a wrong signature, header checksum, entry checksum or reversed entry is refused with its reason | |
| `TestGrowExtendsFourthPartition` | `internal/core/gptdisk/grow_test.go` | The grown table of AC-1: both headers valid, the backup at the end, entry 4 at the last usable sector, the rest unchanged | |
| `TestGrowIsIdempotent` | `internal/core/gptdisk/grow_test.go` | A grown table and an image-sized disk get no write (AC-3) | |
| `TestGrowLeavesValidTableAtEveryWrite` | `internal/core/gptdisk/grow_test.go` | The writer stopped after each of its writes leaves a primary that parses, passes both checksums and holds the filesystem, and a second `Grow` from that stop ends at the grown table with the primary's entry array at sector 2 (AC-9, D-5) | written 2026-12-18 for D-5; the change from the phase 3 test goes to an independent `ze-test-judge` agent |
| `TestGrowSyncsEachOfItsFiveSteps` | `internal/core/gptdisk/grow_test.go` | The sectors written before each sync are the primary header as it was read, then the five steps of D-5, and nothing more | written 2026-12-18 |
| `TestGrowFinishesAStoppedRewrite` | `internal/core/gptdisk/grow_test.go` | A disk stopped in step 3, the same size or enlarged since, is finished; on the same size the writes are steps 2 to 4 alone, each synced; the resumed run can itself be stopped after any sector (D-5) | written 2026-12-18 |
| `TestGrowSyncsAnEarlierRunBeforeItsFirstStep` | `internal/core/gptdisk/grow_test.go` | After a run whose step 4 was written and whose sync failed, on a disk enlarged since by 8 sectors, that header is written again, byte for byte, and synced before step 1 is written (D-5) | written 2026-12-18 |
| `TestGrowFinishesARewriteFromTheEntriesThePrimaryNames` | `internal/core/gptdisk/grow_test.go` | The resumed run writes step 2 with the sector the primary names, also when the backup header lies past the end of those entries (D-5) | written 2026-12-18 |
| `TestParseAcceptsAPrimaryMidRewrite` | `internal/core/gptdisk/gptdisk_test.go` | A primary whose entry array starts at the sector after the last usable one parses and is reported as a rewrite in progress; a primary whose array lies anywhere else after the first usable sector is still refused (D-5) | written 2026-12-18 for D-5 |
| `TestGrowClearsStaleBackup` | `internal/core/gptdisk/grow_test.go` | The image's backup copy is zeroed after the new table is in place | |
| `TestGrowRefusesUnsupportedDisk` | `internal/core/gptdisk/grow_test.go` | A 4096-byte sector size, a failed checksum, an entry to grow that does not end after every other entry (entry 4 with an entry after it, and a run's persistent entry 6 with an entry after it) and a smaller disk are each refused with no write; a run's persistent entry 6 that ends last, beside two entries before the run, is grown | |
| `TestGrowBeyondThirtyTwoBitSectors` | `internal/core/gptdisk/grow_test.go` | A 3 TiB sparse disk grows with no wrapped sector number | |
| `TestRewritePrimaryFromBackupWritesStepsTwoToFour` | `internal/core/gptdisk/grow_test.go` | Given a primary header that fails its checksum beside a valid backup, the rewrite writes steps 2 to 4 from the backup, each synced, and no backup or partition sector; stopped after each write, the primary parses as the intermediate or the whole primary, or is still refused beside the unchanged backup | PASS (`6b1be6d777`, `internal/core/gptdisk`) |
| `TestResizeInKernelRefusesShrink` | `internal/core/gptdisk/kernel_linux_test.go` | `ResizeInKernel` refuses a shrink before touching the disk file descriptor or issuing `BLKPG` | PASS (`d93bb4de55`, `internal/core/gptdisk`) |
| `TestGrowLivePartitionWhileMounted` | `internal/core/gptdisk/grow_integration_linux_test.go` | In the guest, on a loop disk with the format fixture as partition 4, mounted: Grow writes the table through the whole-disk node, the reread is refused (EBUSY), `ResizeInKernel` is taken, the ext4 grows into the partition, and after an unmount the kernel's own scan reads the grown bounds (A-6, A-16, A-17) | PASS 13.53s (QEMU guest `task-415`) |
| `TestKernelReadsATableAtEveryStopOfTheRewrite` | `internal/core/gptdisk/grow_integration_linux_test.go` | In the guest: after the rewrite is stopped at each write, the kernel's scan finds partition 4 at its old or new bounds (AC-9 for the kernel's reader, A-15, D-5); predicted red against the phase 3 writer, green against the D-5 writer | PASS subtests 0..101 (QEMU guest `task-415`) |
| `TestOnlineResizeGrowsMountedFilesystem` | `internal/core/ext4fs/resize_integration_linux_test.go` | In the guest: the fixture is enlarged, resized while mounted, and its size and files are checked (A-1, A-5) | PASS `14.53s` (QEMU guest `task-1209`, `metadata_csum`, resize **`354.624308ms`** for 256 MiB to 1 GiB, A-10) |
| `TestResizeRefusesZeroBlocks` | `internal/core/ext4fs/resize_integration_linux_test.go` | A block count of zero is refused before any kernel call | |
| `TestRunHTTPGrowsPersistentPartition` | `internal/install/disk/run_test.go` | Order through the seams: write, grow table, reread, mount, seed, resize, unmount, reboot | |
| `TestRunISOGrowsPersistentPartition` | `internal/install/disk/run_test.go` | The ISO order, with the mount and the poweroff | |
| `TestGrowthFailureCompletesInstall` | `internal/install/disk/run_test.go` | A failed growth is logged as an error and the install completes (AC-10) | PASS (`6b1be6d777`, `internal/install/disk`) |
| `TestDetectStoragePersistentObject` | `internal/component/host/storage_linux_test.go` | The object's fields from a fake sysfs and mount table, `growth` `grown` and `not-grown`, and its absence with no persistent partition | PASS (`09b80ac5b6`, `internal/component/host`) |
| `TestShowHostStorageReportsAnUnreadableStateAsUnknown` | `internal/component/host/storage_linux_test.go` | With a fake root whose sysfs size or superblock cannot be read under a mounted persistent partition, the object holds the device, `growth` `unknown` and the cause, and no size field and no `grown` (AC-11) | PASS (`09b80ac5b6`, `internal/component/host`) |
| `TestDetectPersistentStorageReadsTheMountTable` | `internal/component/host/storage_persistent_linux_test.go` | Nothing on the persistent mount point answers no persistent storage; a mounted partition names its device; a missing or malformed mount table is an error and never reads as absent | PASS (`09b80ac5b6`, `internal/component/host`) |
| `TestStorageDoctorReportsStorageSmallerThanDisk` | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | The finding, its text and its fix; no finding when grown or when nothing is mounted; a warning that names the cause and the fix `show host storage` when the state cannot be read (AC-11) | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |
| `TestDoctorStorageGrownCheckFunctional` | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | `ze doctor --json` prints the code on the appliance platform and not on a plain Linux host | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |
| `TestStorageGrownCheckRunsOnTheApplianceOnly` | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | The check is registered for the appliance platform only | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |
| `TestInstallerSpellsTheStorageDoctorCode` | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | The code and the fix the installer spells are the ones the check uses | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |
| `TestStorageGrownCodeIsDeclaredByItsOwner` | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | `doctor-storage-not-grown` resolves through `diagnostic.Lookup` with the host command plugin linked, and the doctor component declares it no more | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |
| `TestBinarySize` | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | The unit boundaries of the sizes the finding prints | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |
| `TestStorageGrowRefusals` | `internal/plugins/host-cmd/cmd/storage_grow_test.go` | Each refusal of AC-6 with its text | PASS (`09b80ac5b6`, `d93bb4de55`, `internal/plugins/host-cmd/cmd`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Disk size against the table | The table's own extent and up | The image size (no change) | One sector smaller: refused | N/A: 64-bit sectors |
| Sectors gained before a rewrite | 0 and up | 0 (no write) | N/A | N/A |
| Logical sector size | 512 only | 512 | N/A | 4096: refused |
| New filesystem block count | The current count and up | The partition's whole blocks | Below the current count: refused, the filesystem never shrinks | Above the partition: refused |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `storage-grow-qemu` | `test/appliance/storage-grow-qemu.ci` | Wraps `./le test qemu appliance-storage`: an image copied to a larger disk boots, doctor reports it, the command grows it, the state survives a reboot, and the quota state reads enforced (AC-4, AC-5, AC-7) | PASS `1/1` in `192.2s` (`task-1318`, on `20261221T010034Z-685d933f96`, strict `after.ProjectQuota == "enforced"`) |
| `host-storage-grow-refused` | `test/plugin/host-storage-grow-refused.ci` | On a host that is not the appliance the command refuses with its reason (AC-6) | PASS 10/10 stress avg 319ms, live 1/1 339ms (`09b80ac5b6`) |
| `./le test qemu installer` | `internal/le/test/qemu/install_boot.go` | The HTTP install on a target disk larger than the image, with the table and sizes of AC-1 read from the stopped disk and from the booted device. Its reinstall, unusable, torn-primary and ONIE legs are `spec-appliance-perm-kept-on-reinstall.md`'s | PASS `3m56s` (`task-1325`, `INSTALL-QEMU: PASS` on `metadata_csum` image + A-18, `ZE_INSTALL_KERNEL=cache/installer-kernel/7.3-installer-amd64-qemu-qemu-6caf0d66-2a0808c1/Image`) |
| `./le test qemu installer-iso` | `internal/le/test/qemu/install_iso.go` | The ISO install with the same checks (AC-2), and `assertInstallGPT` on the grown expectation | PASS exit 0 3m43s (`task-628`, `INSTALL-ISO-QEMU: PASS`) |
| `./le test qemu appliance-ota` | `internal/le/test/qemu/install_ota.go` | The image is copied onto a larger disk, booted, and grown with `request system storage grow`; the sizes before and after a push are then equal (AC-8) | PASS exit 0 5m1s (`task-659`, `APPLIANCE-OTA-QEMU: PASS`) |

## Files to Modify
- `internal/install/disk/run.go` - the growth step in `runHTTP` and `runISO` after a whole image; the reread after the rewrite
- `internal/install/disk/system.go` - the new seams; the resize inside the mount of partition 4
- `internal/install/disk/blockdev_linux.go` - disk size and sector size
- `internal/install/disk/grow_linux.go` - the two stubs and their sentinels give way to the growth, which reads the disk's size and sector size and calls `gptdisk.Grow` and `ext4fs.Resize` (phase 4)
- `internal/core/gptdisk/grow.go`, `internal/core/gptdisk/gptdisk.go`, `internal/core/gptdisk/grow_test.go`, `internal/core/gptdisk/gptdisk_test.go` - the write order of D-5 in `growthPlan.apply`, `Parse` accepting the intermediate primary, `Grow` finishing it, the rewrite of a refused primary from a valid backup through steps 2 to 4, and their tests (phase 4)
- `internal/component/host/inventory.go`, `internal/component/host/storage_linux.go`, `internal/component/host/storage_other.go` - the persistent object, its `growth` and `growth-error` in place of `Grown`
- `internal/plugins/host-cmd/cmd/register.go` - the `storage-grown` check's registration through `diagnostic.RegisterDoctorCheck`, and the declaration of `doctor-storage-not-grown`
- `internal/plugins/host-cmd/cmd/storage_grow_linux.go` - the stub and its sentinel give way to the growth through `gptdisk.Grow`, `gptdisk.ResizeInKernel` and `ext4fs.Resize` (phase 5)
- `internal/component/doctor/checks_storage.go`, `internal/component/doctor/doctor_checks.go`, `internal/component/doctor/register_doctor_codes.go`, `internal/component/doctor/doctor_codes_test.go` - `checkStorageGrown`, `binarySize`, the `storage-grown` entry and `codeDoctorStorageNotGrown` deleted, so the doctor component keeps only the free-space check (phase 5); `internal/component/doctor/checks_storage_grown_test.go` is deleted for the host command plugin's test file
- `internal/component/plugin/all/testdata/wire-methods.snapshot` - the wire method of the grow command
- `internal/le/test/qemu/install_boot.go`, `internal/le/test/qemu/install_iso.go`, `internal/le/test/qemu/install_storage.go`, `internal/le/test/qemu/install_ota.go`, `internal/le/test/qemu/install_storage_grow.go` - the larger target disk of the HTTP and ISO proofs, the grown checks, the OTA proof's larger copy and its grow command before the push, and the `appliance-storage` proof
- `docs/architecture/appliance/on-device-installer.md`, `docs/architecture/appliance/iso-installer.md`, `docs/architecture/appliance/installer-initrd.md`, `docs/architecture/appliance/ota-push.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-workflows.md`, `docs/architecture/host/inventory.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/api/commands.md`, `docs/guide/appliance.md`, `docs/guide/command-reference.md`, `docs/guide/health-checks.md` - the pages the documentation checklist names

## Files to Create

Phases 1 to 3 created the three leaf packages, `internal/install/disk/grow_linux.go`, the grow command's `storage_grow_linux.go`, `storage_grow_other.go` and YANG, `internal/component/host/storage_persistent_linux_test.go` and `internal/le/test/qemu/install_storage_grow.go`; Files to Modify names what changes in them. This list holds only the files not in the tree yet.

- `internal/plugins/host-cmd/cmd/storage_grown_doctor.go`, `internal/plugins/host-cmd/cmd/register_doctor_codes.go`, `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` - the `storage-grown` check, its code declaration and its tests, moved from the doctor component in phase 5. The host component cannot register the check, because `internal/core/diagnostic` imports that component for the platform type and the import back is a cycle; the host command plugin can, because it imports `internal/component/plugin/server`, which already imports `internal/core/diagnostic`
- `internal/plugins/host-cmd/cmd/storage_grow_test.go` - `TestStorageGrowRefusals` (phase 5)
- `test/appliance/storage-grow-qemu.ci`, `test/plugin/host-storage-grow-refused.ci` - functional tests

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/host-cmd/yang/ze-host-request-cmd.yang`: one command, written in phase 1 |
| YANG validation constraints | Yes | The grow command takes no argument |
| YANG custom validators | N-A | No argument to validate |
| CLI commands/flags | Yes | `request system storage grow`, through the host command plugin (D-2) |
| CLI grammar (keyword before value) | Yes | Verb `request`, subject `system storage`, action word last; checked by `./le cli grammar` |
| Editor autocomplete | N-A | The command has no argument |
| Functional test for new RPC/API | Yes | `test/plugin/host-storage-grow-refused.ci`, `test/appliance/storage-grow-qemu.ci` |
| Pipe completeness | Yes | The command's answer and the `show host storage` object go through the shared renderer, so the JSON pipe applies |
| Env var registration | N-A | No setting. The appliance is recognised by the existing `ze.gokrazy.enabled` |
| Doctor check for runtime dependencies | Yes | `internal/plugins/host-cmd/cmd/storage_grown_doctor.go`, registered from the plugin's `init()` through `diagnostic.RegisterDoctorCheck`, reading `host.DetectPersistentStorage`; code declared in `register_doctor_codes.go` of the plugin; unit and functional test in `storage_grown_doctor_test.go`. Phase 5 moves all three from `internal/component/doctor` |
| Doctor code per problem class | Yes | `doctor-storage-not-grown` (warning, in the phase before config: it reads the disk, not the config) |
| Prometheus counters/metrics | No | Sizes are inventory, read on demand |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The installation and host-inventory feature declarations under the features folder: the installed system uses the whole disk, and the inventory has the persistent object |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`: `request system storage grow`, and the new object of `show host storage` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` where it lists host commands |
| 5 | Plugin added/changed? | No | The host command plugin gains a command; no plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/appliance.md`: what the installer does to the disk and the grow command; `docs/guide/health-checks.md`: the doctor code; `docs/architecture/doctor-and-health-checks.md`: the storage check, where it is registered and why |
| 7 | Wire format changed? | No | No protocol wire. The on-disk table is in the appliance pages |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The GPT contract is source-restricted (`standards/uefi/short/uefi-gpt.md`) and holds no row to tag |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md`: the `appliance-storage` action, the larger target disk, the changed layout check; `docs/architecture/testing/ci-workflows.md`, "Where each suite runs": the `appliance-storage` paragraph, whose sentence that the proof "is not written yet" phase 5 makes wrong |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `on-device-installer.md`: the "Decisions" bullet on the two growth steps, whose "Neither step does its work yet" is rewritten in phase 4; the next "Decisions" bullet, for the installer and the grow command calling the leaves (phases 4 and 5); the `gptdisk` bullet on `Grow`'s write order and on `TestKernelReadsATableAtEveryStopOfTheRewrite`, rewritten for D-5 (phase 4). `iso-installer.md`: the "reconstructs no partitions" sentence and the bullet that says the installed bytes do not change, for the whole-image half. `installer-initrd.md`: the replacement table. `ota-push.md`: the device's table differs from the image's |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The command inventory pages `./le doc check all` derives; `docs/guide/status.md` if it lists host commands |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors spec plan/post-release/features/spec-appliance-perm-grows-at-install.md` at the start of implementation. Two pages beyond rows 6, 10 and 12 are declared: `docs/architecture/host/inventory.md`, which gains the persistent object and the grow command, and `docs/features/ai-first.md`, which stays right because the package owning each dependency declares its code |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/appliance.md` install walk-through and `docs/guide/command-reference.md` `show host storage` sample |

## Design presentation

### What changes

A device installed by the PXE or ISO installer with a whole image uses its whole disk: the installer extends the partition table to the disk's end and grows the persistent filesystem while it is mounted. A device that was not installed that way, one whose partition an install over a finished install kept included, is reported by `ze doctor` and grows online with `request system storage grow`. The partition table is rewritten in an order that leaves a primary table the kernel reads after every write (D-5), so a power cut during the rewrite leaves a device that boots. `show host storage` reports the persistent partition's sizes, its growth state and its quota state.

### Before and after

"Before" is the tree with phases 1 to 3 of this spec, without the write order of 2026-12-18: the wiring, the kernel options and the partition-table leaf, with the growth, the size read and the grow command answering not-wired.

1. `show host storage | json` on an appliance: before, block devices only; after, also a `persistent` object with the device, the disk, partition and filesystem sizes, `growth` and `project-quota`, or, when the state cannot be read, `growth` `unknown` with its cause in `growth-error`.
2. `ze doctor` on an appliance whose image was written to a larger disk by hand: before, on every appliance, the warning `doctor-storage-not-grown` that the size of the persistent storage cannot be read, with the fix `show host storage`; after, the warning "persistent storage /dev/sda4 uses 944 MiB of a 238 GiB disk, because it was not grown to the disk when this system was installed", with the fix `request system storage grow`, and no finding once the storage is grown.
3. `request system storage grow`: before, it refuses: "request system storage grow cannot grow the persistent storage in this version of Ze", and changes no disk; after, the answer carries the sizes before and after, and a second run answers that the storage already uses the whole disk.
4. An install on a 256 GiB disk: before, the persistent partition stays about 944 MB and the install logs that the storage was not grown; after, it ends at the disk's last usable sector and its filesystem fills it.
5. A power cut inside the table rewrite: before, the writer of phase 3, which no device code calls yet, leaves at one stop a primary that fails its array checksum, and the kernel reads no partition; after (D-5), the primary passes the kernel's checks after every write, the device boots on the image's bounds or the grown ones, and the grow command finishes the rewrite.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Grow at first boot (B) | The owner ruled growth at install, and the boot path would write a partition table |
| Create the filesystem fresh at install with a Go ext4 writer (C) | No writer exists in the tree, and one was studied and rejected (`on-device-installer.md`) |
| An image per disk size (D) | One image no longer fits every device |
| Keep the write order and add `gpt` to Ze's kernel command line (W-a) | It changes how every Ze boot reads every disk, covers neither ONIE's kernel nor the installer kernels unless their command lines change too, and needs a repair path for the torn primary it boots on |
| Keep the write order, accept the stop and repair from the backup (W-c) | A grow command stopped there leaves a device that does not boot until an installer is booted on it |
| Register the storage check from the host component, or keep it in the doctor component | The host component cannot import the check registry (a cycle through `internal/core/diagnostic`), and the doctor component keeps only checks with no narrower owner |

### Documents departed from

- `docs/architecture/appliance/iso-installer.md`, "Bootable ISO installer", its opening paragraph: "the installer writes the raw image bytes unchanged, so gokrazy's A/B partition layout, its boot references, and the ZeFS credentials already injected into `/perm` all survive. The initrd reconstructs no partitions." After this work the paragraph says that on a first install or an accepted reformat the image bytes are written unchanged and the installer then extends the partition table to the disk and grows the persistent filesystem, so the image's A/B layout, its boot references and the credentials the build injected reach the disk. The update half is `spec-appliance-perm-kept-on-reinstall.md`'s.
- `docs/architecture/appliance/iso-installer.md`, "Decisions", the compression bullet: "The installed bytes do not change." After phase 4 the bullet says the image bytes the ISO carries are the same after decompression, and that after a whole image the installer extends the table and grows the persistent filesystem, so the installed disk differs from the image in its table and in partition 4. The update half is `spec-appliance-perm-kept-on-reinstall.md`'s.
- `docs/architecture/doctor-and-health-checks.md`, "Persistent storage smaller than its disk": "The check is therefore registered by `internal/component/doctor`, for the appliance platform only, in the `pre-config` phase". After phase 5 the paragraph says the host command plugin registers the check, from its `init()` through `diagnostic.RegisterDoctorCheck`, for the appliance platform only, in the `pre-config` phase, and declares `doctor-storage-not-grown`: it is the narrower owner, because it owns `show host storage` and the grow command, while the host component that holds the state cannot import the check registry.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | D-1: a device not grown at install | (a) only on a command, with a `ze doctor` warning, recommended; (b) by itself at boot | (a), taken by the main thread on 2026-11-16 under its recommendation, open to Thomas at the final review |
| C-2 | D-2: the command word | (a) `request system storage grow`, recommended | (a), taken by the main thread on 2026-11-16, open to Thomas at the final review |
| C-3 | D-3: growth fails at install after the image is written | (a) finish the install and report it through `ze doctor`, recommended; (b) stop in the recovery console | (a), taken by the main thread on 2026-11-16, open to Thomas at the final review |
| C-5 | D-5: the write order of the grown table, which `spec-onie-2-relative-partitions.md` reuses | (W-b) the primary header points at the backup's entry array while the primary's own array is rewritten, recommended; (W-a) today's order and `gpt` on Ze's kernel command line; (W-c) today's order, the stop accepted and repaired by Ze's own reader | (W-b), decided by Thomas on 2026-12-18: "B" (the row of that date in "Design decisions" of `on-device-installer.md`). W-b rests on A-19 and A-20 |

The design rests on these facts, which nobody has verified; each is a row of `on-device-installer.md`, "Facts", with the Status `unverified`. The question for each is whether the design may rest on it until what settles it has run.

| Unverified fact | What settles it | If it is wrong |
|-----------------|-----------------|----------------|
| On a disk with a mounted partition the kernel refuses a reread of the whole partition table (`BLKRRPART`) with `EBUSY`, and changes the size of one partition in place through `BLKPG_RESIZE_PARTITION`. | `TestGrowLivePartitionWhileMounted` in the QEMU guest | The grow command needs a reboot to take effect, and says so (A-6) |
| A write of one logical block to an NVMe namespace is atomic across a power failure: the controller's Atomic Write Unit Power Fail field counts logical blocks from zero, so its least value means one block, and a write of one block leaves either the old block or the new one. | Reading the AWUPF field of the NVM Express Base Specification; nothing settles it for SATA, SD or eMMC disks | A cut inside one of `Grow`'s primary header writes leaves a primary that fails its checksum, and the kernel reads no partition until an installer writes it again from the backup (A-19, Known Limitations) |
| The UEFI specification places the primary GPT's partition entry array after the primary header and before the first usable sector, and the backup's after the last usable sector and before the backup header. | Reading the specification's GPT header rules; it is source-restricted (`standards/uefi/short/uefi-gpt.md`), and once its terms allow the text to be kept, the extracted row replaces this one | If firmware applies the rule, it takes the backup at that stop (A-20) |
| UEFI firmware that finds a primary GPT whose header or entry array fails its checksum reads the backup table, whose header is at the disk's last sector. | The same route; for one firmware, a boot of QEMU's UEFI firmware from a disk stopped between D-5's steps 2 and 4 | A device stopped at that step does not start its boot loader under UEFI until the next run finishes the rewrite (A-11, A-20) |
| With `CONFIG_BLK_DEV_WRITE_MOUNTED` set, the kernel lets a process write the whole-disk node while a partition of that disk is mounted: the restriction the option lifts binds the mounted partition's own node only. | `TestGrowLivePartitionWhileMounted`, and the 7.3 runtime config read for the option | The grow command cannot write a live disk's table (A-16) |
| A loop device configured with `LO_FLAGS_PARTSCAN` scans its partition table inside `LOOP_CONFIGURE`, and the kernel's GPT reader accepts the gokrazy packer's hybrid MBR, a 0xEE record from sector 1 beside the boot partition's record, naming partition N by entry N. | The two guest tests of `grow_integration_linux_test.go` | Only the tests' attach is at risk (A-17) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- done: the leaf packages as stubs, the installer seams, the command registration, the doctor check registration, the QEMU action registered with its caller
   - Tests: `TestRunHTTPGrowsPersistentPartition`, `TestRunISOGrowsPersistentPartition`, `test/plugin/host-storage-grow-refused.ci`
2. **Phase: Kernel facts** -- done (2026-11-16): the guest fixture and the guest tests, the two quota options in both kernel bases, manifests and floors, and the first part of `internal/appliance/permformat`, whose remainder is `spec-appliance-perm-format`'s. The guest tests ran again on `metadata_csum` (`task-1209`)
   - Tests: `TestOnlineResizeGrowsMountedFilesystem` and the quota tests of `spec-appliance-perm-format`
3. **Phase: Partition table** -- done (2026-11-16, nothing run yet): `gptdisk.Parse`, `gptdisk.Grow` in the phase 3 order, `gptdisk.ResizeInKernel` with its guest test, the fixtures `internal/test/gptfixture` and the loop attach of `internal/test/ext4fixture`; the four readers parse through the leaf, their own parsing deleted and their test images rebuilt as valid GPTs; `gptdisk.ErrNotImplemented` deleted, and the stubs wrap sentinels of their own
4. **Phase: Installer growth** -- the write order of D-5, `Parse` and the resume with steps 2 to 4 are done (2026-12-18). Left: the rewrite of a torn primary from the backup, with its sentence in `on-device-installer.md`, and the installer's calls, in both modes
   - Tests: `TestGrowLeavesValidTableAtEveryWrite`, `TestParseAcceptsAPrimaryMidRewrite`, `TestRewritePrimaryFromBackupWritesStepsTwoToFour`, `TestKernelReadsATableAtEveryStopOfTheRewrite` (in the guest), `TestGrowthFailureCompletesInstall`, `./le test qemu installer`, `./le test qemu installer-iso`
   - Files: `grow.go`, `gptdisk.go` and their tests, `run.go`, `system.go`, `grow_linux.go`, `blockdev_linux.go`, `install_boot.go`, `install_iso.go` (each proof's target disk larger than the image, in place of `truncateInstallFile`), and the `on-device-installer.md` "Decisions" paragraphs on `Grow`'s write order and on the two growth steps
   - The QEMU install proofs refuse a disk left in mid-rewrite. `installGPTEntries` (`internal/le/test/qemu/install_iso.go`) reads the installed disk with `gptdisk.Parse`, which accepts such a disk, so the proof fails when `Table.RewriteInProgress` is set
   - Verify: AC-1, AC-2, AC-3, AC-9, AC-10
5. **Phase: Device surface** -- the report, the doctor check, the command, the appliance action
   - Tests: `TestDetectStoragePersistentObject`, `TestShowHostStorageReportsAnUnreadableStateAsUnknown`, `TestStorageDoctorReportsStorageSmallerThanDisk`, `TestStorageGrownCodeIsDeclaredByItsOwner`, `TestStorageGrowRefusals`, `test/appliance/storage-grow-qemu.ci`, `./le test qemu appliance-ota`
   - Files: the host component and host command files (the check, its code and its tests moved in from `internal/component/doctor`, whose `checks_storage.go`, `doctor_checks.go`, `register_doctor_codes.go`, `doctor_codes_test.go` and `checks_storage_grown_test.go` lose them), `install_storage_grow.go`, `install_ota.go`, and `doctor-and-health-checks.md`, `inventory.md`, `ci-workflows.md`
   - The OTA proof grows its device before the push: `executeApplianceOTA` copies the image onto a disk larger than the image, boots it, runs `request system storage grow` and reads the grown sizes, then pushes
   - The grow command compares the partition's size with the size the kernel holds, never with `Growth` alone. `ResizeInKernel` makes no kernel call when `Growth` holds equal sizes before and after, and the kernel can then still hold the old size. Two runs answer equal sizes: one that finishes a stopped rewrite, and one that follows a run killed between the table and `ResizeInKernel`, where `Written` is false too. The command hands `ResizeInKernel` the kernel's size as `PartitionBytesBefore`, so the call is made whenever the two differ
   - Verify: AC-4, AC-5, AC-6, AC-7, AC-8, AC-11, and A-3 of `spec-appliance-perm-format` read on a booted appliance
6. **Phase: Pages** -- every page of the documentation checklist, in the phase that makes it wrong where that is earlier

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The table is written in D-5's five steps, each synced: the backup first, and no write to the primary's own entry array while the primary header points at it; every sector number is 64-bit; the filesystem block count comes from the partition entry, never from the disk size; a failed checksum stops before any write |
| Naming | JSON keys of the persistent object are kebab-case; the doctor code is `doctor-storage-not-grown`; the leaf packages hold no gokrazy name |
| Data flow | The installer and the daemon call the same leaf functions; no second copy of the table arithmetic exists; the installer imports no component |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line names `doctor-storage-not-grown`, and the check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: `ai/rules/go-standards.md` | No external program from the installer package, the leaf packages or the host command. A state that cannot be read answers unknown with its reason, never grown |
| Rule: `ai/rules/platform-linux.md` | Every syscall is in a Linux-only file behind a seam; the guest tests carry the integration and Linux tags |
| Rule: `ai/rules/no-layering.md` | The storage check is deleted from the doctor component when the host command plugin's lands; the phase 3 write order is replaced, not kept beside D-5 |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| An installed device uses its disk | `./le test qemu installer`, `./le test qemu installer-iso` |
| A device grows on the command | `./le test qemu appliance-storage` |
| The rewrite leaves a table the kernel reads at every stop | `./le test qemu all` reaching `TestKernelReadsATableAtEveryStopOfTheRewrite` |
| The installer runs no external program | A search for the exec call in the installer package and the leaf packages answers nothing outside tests |
| The pages are right | `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | The table read from a disk is untrusted: every offset, count and size is bounded before it is used, with 64-bit arithmetic |
| Destructive write to the wrong disk | The installer grows only the disk it just wrote. The command grows only the disk that holds the mounted persistent partition, found from the mount table, never from an argument |
| Authorization | `request system storage grow` is a write command and follows the command authorization of the surface it arrives on. An observer login is refused |
| Resource exhaustion | The command is not repeatable into harm: a second run writes nothing |
| Error leakage | Messages name device nodes and sizes only |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A recalled kernel behavior is false in the guest (A-1, A-6) | STOP at phase 4 or 5. Report the observed behavior; the fallback each assumption names is a design change the main thread presents |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The installer already mounts partition 4 read-write in HTTP mode, so the installer kernel already carries a writable ext4. Growth adds one ioctl to an existing mount, and one mount to ISO mode.
- The image's table is valid on a larger disk only because the kernel tolerates a backup header that is not at the end. Extending the table makes the installed disk a stricter GPT than it is today.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Grow the filesystem with the kernel's online resize, at install | A fresh format at install by a Go ext4 writer; growth only at first boot; an image per disk size | No ext4 writer exists in the tree and one was rejected; the resize is one ioctl on a mount the installer already makes; the owner ruled growth at install |
| One growth code path for the installer and the device | Separate code for each | The table arithmetic and the write order are the dangerous part and are written and tested once. Only the way the kernel is told differs: a reread with nothing mounted, a partition resize on a live disk |
| Extend the table, keep every identity | Write a whole new table as the packer does | gokrazy finds its disk and root by GUID, and the update proof requires the persistent partition's identity to survive |
| Backup copy first, then a primary header that points at the backup's entry array while the primary's own array is rewritten (D-5, W-b) | Primary first; the phase 3 order; that order with `gpt` (W-a); that order with the stop accepted (W-c) | With primary first, a stop leaves a primary that fails its checksum and a backup pointer to the image's stale copy. With the phase 3 order the same stop leaves a valid backup the kernel does not read. W-a reaches only Ze's runtime kernel; W-c leaves a device that does not boot. W-b keeps a primary the kernel reads after every write |
| Not automatic at boot (D-1, recommended) | Grow at every boot when the disk is larger | The owner ruled install. A boot path that never writes a partition table cannot damage one |
| The storage doctor check is registered by the host command plugin, through `diagnostic.RegisterDoctorCheck` from its `init()`, and reads the state through `host.DetectPersistentStorage`; the plugin declares its code | Register it from the host component; keep it in the doctor component | `internal/core/diagnostic` imports the host component for the platform type (`doctor_registry.go`), so the host component cannot import the registry. The doctor component keeps only checks with no narrower owner, and the host command plugin is narrower. A check registered from `init()` is linked into every process that links the plugin through `internal/component/plugin/all`, as the systemd plugin's check is. The plugin imports the registry with no cycle through `internal/component/plugin/server` |

## Known Limitations
- A disk above about 8 TiB is not covered by a test. Growth beyond the reserved area depends on A-5 of `spec-appliance-perm-format`, and proving it needs a filesystem larger than a test guest can initialise in reasonable time.
- A disk with 4096-byte logical sectors is refused by the growth step. The image's table is written in 512-byte units, so this is the image's existing boundary, reported instead of guessed.
- A disk that does not write one sector whole across a power cut can tear a primary header during `Grow`'s primary header writes (A-19). The kernel then reads no partition, and the device does not boot until the primary is written again from the backup; an ISO or PXE install does that with the writer's steps 2 to 4 and keeps the persistent partition (`spec-appliance-perm-kept-on-reinstall.md`), so the device needs an installer booted on it, and the grow command cannot repair it. NVMe is recalled to guarantee one-block atomic writes; SATA, SD and eMMC are not.
- Between D-5's steps 2 and 4 the primary's entry array lies after the last usable sector, against the UEFI placement rule (A-20). UEFI firmware stopped at that step is expected to take the backup; it is unverified until a QEMU UEFI boot from such a disk has run.

## Execution Status (2026-12-21)

| Item | Status |
|------|--------|
| Landed commits (Phases 4–6) | `6b1be6d777`, `09b80ac5b6`, `379bf10229`, `1ce86ab127`, `fae00300ae`, `1323097657`, `d93bb4de55`, `887d0e28e4` |
| `spec-appliance-perm-format` resolution | `4e164b7928`, `f986767bb7`, `685d933f96`, `9d91fffb5d`, `9f9045b08d`, closed in `5968aa892a` |
| Independent review (`ze-read`) | Run 1 (`1200aba9`): `0` blockers, `3` issues — `rev-1` (`ResizeInKernel` shrink refusal, covered by `TestResizeInKernelRefusesShrink`), `rev-2` (stale comment in `internal/install/disk/run.go`), `rev-3` (duplicated `err.Error()` in `storage_grow_linux.go`) — all fixed and verified in `d93bb4de55`. `spec-appliance-perm-format` Run 1 (`26f619e1`) + fixes (`9f9045b08d`) + Run 2 (`7d70615b`): CLEAN |
| AC-3 coverage | Covered by `TestGrowIsIdempotent` and the console log branches in `sysGrowPermTable`/`sysGrowPermFS`; no separate exact-size QEMU leg was run |
| AC-7 and `metadata_csum` proofs | Resolved: `task-1209` (`TestOnlineResizeGrowsMountedFilesystem` `14.53s`, `354.624308ms` resize), `task-1318` (`storage-grow-qemu` `1/1 PASS 192.2s`, strict `after.ProjectQuota == "enforced"`), `task-1325` (`INSTALL-QEMU: PASS 3m56s` on `metadata_csum` + A-18) |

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
- [ ] AC-1..AC-11 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches, and the QEMU actions this spec names. No agent runs any `./le verify` command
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
- [ ] Interop tests for protocol features (N-A: no protocol peer)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- Completed the crash-safe five-step GPT rewrite order (D-5, W-b) in `internal/core/gptdisk/grow.go` (`Grow`, `growthPlan.apply`, `RewritePrimaryFromBackup`), keeping a kernel-valid primary header after every synced write without the `gpt` kernel boot option, plus `Parse` support for mid-rewrite primaries and `ResizeInKernel` shrink refusal (`internal/core/gptdisk/kernel_linux.go`).
- Wired installer table growth and mounted online ext4 filesystem resize into both HTTP and ISO modes in `internal/install/disk/` (`run.go`, `system.go`, `blockdev_linux.go`, `grow_linux.go`), completing installs and logging under `doctor-storage-not-grown` if growth fails (D-3).
- Implemented `host.DetectPersistentStorage` and the `persistent` object on `show host storage` (`internal/component/host/inventory.go`, `storage_linux.go`, `storage_other.go`) reporting `device`, sizes, `growth` (`grown`, `not-grown`, `unknown`), `growth-error`, and `project-quota`.
- Moved `storage-grown` doctor check and `doctor-storage-not-grown` code declaration out of `internal/component/doctor/` into `internal/plugins/host-cmd/cmd/` (`storage_grown_doctor.go`, `register_doctor_codes.go`), and wired `request system storage grow` (`storage_grow_linux.go`, `storage_grow_other.go`, `ze-host-request-cmd.yang`).
- Extended QEMU proofs (`internal/le/test/qemu/install_boot.go`, `install_iso.go`, `install_ota.go`, `install_storage.go`, `install_storage_grow.go`) for larger-disk installs, storage growth and reboot persistence, and OTA survival; promoted `test/appliance/storage-grow-qemu.ci` and `test/plugin/host-storage-grow-refused.ci`.
- Landed commits (`Spec-work: appliance-perm-grows-at-install`):
  - `6b1be6d777` — `appliance: finish gptdisk writer and wire installer growth`
  - `09b80ac5b6` — `host: detect persistent storage, move doctor check, wire grow`
  - `379bf10229` — `qemu: prove larger-disk install, storage grow, and OTA survival`
  - `1ce86ab127` — `qemu: set 0700 mode on interrupted import stage fixture`
  - `fae00300ae` — `qemu: replay ext4 journal before debugfs seed inspection`
  - `1323097657` — `docs,test: document storage growth and promote storage-grow-qemu.ci`
  - `d93bb4de55` — `gptdisk,install,host-cmd: fix review issues on storage growth`
  - `887d0e28e4` — `spec: mark appliance-perm-grows-at-install blocked on AC-7`
- Dependency resolved by `spec-appliance-perm-format` (`4e164b7928`, `f986767bb7`, `685d933f96`, `9d91fffb5d`, `9f9045b08d`, closed in `5968aa892a`).

### Bugs Found/Fixed
- `rev-1`: `ResizeInKernel` lacked a pre-ioctl shrink guard; fixed and covered by `TestResizeInKernelRefusesShrink` (`d93bb4de55`).
- `rev-2`: stale comment in `internal/install/disk/run.go`; removed (`d93bb4de55`).
- `rev-3`: duplicated `err.Error()` formatting in `internal/plugins/host-cmd/cmd/storage_grow_linux.go`; fixed (`d93bb4de55`).
- QEMU fixture mode fix: interrupted import stage directory needed `0700` mode (`1ce86ab127`).
- QEMU inspection fix: replay ext4 journal before `debugfs` seed inspection (`fae00300ae`).

### Documentation Updates
- Updated in `1323097657` and `9d91fffb5d`: `docs/architecture/appliance/on-device-installer.md`, `docs/architecture/appliance/iso-installer.md`, `docs/architecture/appliance/installer-initrd.md`, `docs/architecture/appliance/ota-push.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/host/inventory.md`, `docs/architecture/api/commands.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-workflows.md`, `docs/guide/appliance.md`, `docs/guide/command-reference.md`, `docs/guide/health-checks.md`.
- Updated in closure prep: `docs/architecture/container/image-store.md`, `features/containers.md`, and `internal/core/gptdisk/grow_integration_linux_test.go` (bare-stem citation cleanup), plus `website/changes/fragments/appliance-perm-grows-at-install.md`.
- `./le doc check all`: run during closure prep (result recorded in closing report).

### Deviations from Plan
- AC-6 accepts any positive last GPT partition (`pm.PartNumber`) rather than hardcoding partition 4, matching relocated ONIE layouts described in the Design table.
- AC-3 exact-size disk behavior is covered by `TestGrowIsIdempotent` and the console log branches in `sysGrowPermTable`/`sysGrowPermFS` rather than a separate exact-size QEMU leg.
- `A-19` (single-sector atomic write on non-NVMe power cut) and `A-20` (UEFI backup fallback between D-5 steps 2 and 4) remain documented hardware/firmware limitations in Known Limitations because no guest test can cut power inside one sector write or boot UEFI mid-rewrite here.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `internal/le/test/qemu` inspected the seed partition with `debugfs` without replaying the ext4 journal after unmount/stop | Dirty journal metadata hid seed updates until the journal was replayed | QEMU install proof failure | Fixed in `fae00300ae` |
| approach | Interrupted import stage fixture omitted explicit `0700` mode | Store writability/mode checks rejected looser permissions | QEMU proof failure | Fixed in `1ce86ab127` |
| escalation | Initial `ResizeInKernel` relied on callers not passing a shrink size | Helper should refuse shrinks directly before issuing `BLKPG` | Independent review Run 1 (`1200aba9`, `rev-1`) | Fixed and tested in `d93bb4de55` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| PXE and ISO installers grow partition 4 and ext4 filesystem to disk end after a whole image | Done | `internal/install/disk/run.go` (`runHTTP`, `runISO`, `growInstalledTable`, `growISOPerm`), `internal/install/disk/system.go` (`mountInjectDB`), `internal/install/disk/grow_linux.go` (`sysGrowPermTable`, `sysGrowPermFS`) | Both modes call shared `gptdisk.Grow` and `ext4fs.Resize` |
| Crash-safe five-step GPT rewrite order (D-5, W-b) without `gpt` boot option | Done | `internal/core/gptdisk/grow.go` (`Grow`, `RewritePrimaryFromBackup`), `internal/core/gptdisk/gptdisk.go` (`Parse`) | Verified at every stop `0..101` in guest (`task-415`) |
| `show host storage` reports persistent sizes, growth state, and `project-quota` | Done | `internal/component/host/inventory.go` (`PersistentGrowth`, `PersistentStorage`), `internal/component/host/storage_linux.go` (`DetectPersistentStorage`, `DetectStorage`) | Verified by unit tests and `storage-grow-qemu.ci` (`task-1318`) |
| `ze doctor` flags ungrown/unreadable persistent storage under `doctor-storage-not-grown` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor.go` (`checkStorageGrown`), `internal/plugins/host-cmd/cmd/register_doctor_codes.go` (`codeDoctorStorageNotGrown`, `init`) | Moved out of `internal/component/doctor/` |
| `request system storage grow` grows live persistent storage online with no reboot | Done | `internal/plugins/host-cmd/cmd/storage_grow_linux.go` (`registerStorageGrow`, `handleStorageGrow`), `internal/plugins/host-cmd/yang/ze-host-request-cmd.yang` | Verified by `storage-grow-qemu.ci` (`task-1318`) and `host-storage-grow-refused.ci` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `./le test qemu installer` (`task-1325`) | `INSTALL-QEMU: PASS` (`3m56s`) on `metadata_csum` image + A-18 |
| AC-2 | Done | `./le test qemu installer-iso` (`task-628`) | `INSTALL-ISO-QEMU: PASS` (`3m43s`) under UEFI |
| AC-3 | Done | `TestGrowIsIdempotent` (`internal/core/gptdisk/grow_test.go`) | Console log branches in `sysGrowPermTable`/`sysGrowPermFS` |
| AC-4 | Done | `storage-grow-qemu.ci` (`task-1318`) | PASS `1/1` in `192.2s` |
| AC-5 | Done | `storage-grow-qemu.ci` (`task-1318`) | First run resizes, second run idempotent, reboot persists |
| AC-6 | Done | `TestStorageGrowRefusals`, `test/plugin/host-storage-grow-refused.ci` | Stress `10/10` avg `319ms`, live `1/1` `339ms` |
| AC-7 | Done | `storage-grow-qemu.ci` (`task-1318`, `20261221T010034Z-685d933f96`) | Strict `after.ProjectQuota == "enforced"` after `spec-appliance-perm-format` (`5968aa892a`) |
| AC-8 | Done | `./le test qemu appliance-ota` (`task-659`) | `APPLIANCE-OTA-QEMU: PASS` (`5m1s`) |
| AC-9 | Done | `TestGrowLeavesValidTableAtEveryWrite`, `TestKernelReadsATableAtEveryStopOfTheRewrite` (`task-415`) | Subtests `0..101` ALL PASS in guest |
| AC-10 | Done | `TestGrowthFailureCompletesInstall` (`internal/install/disk/run_test.go`) | Logs under `doctor-storage-not-grown` and completes install |
| AC-11 | Done | `TestShowHostStorageReportsAnUnreadableStateAsUnknown`, `TestStorageDoctorReportsStorageSmallerThanDisk` | `growth: "unknown"` with `growth-error` and no size fields |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseValidatesHeaderAndEntries` | Done | `internal/core/gptdisk/gptdisk_test.go` | PASS |
| `TestParseAcceptsAPrimaryMidRewrite` | Done | `internal/core/gptdisk/gptdisk_test.go` | PASS |
| `TestGrowExtendsFourthPartition` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowIsIdempotent` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowLeavesValidTableAtEveryWrite` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowSyncsEachOfItsFiveSteps` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowFinishesAStoppedRewrite` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowSyncsAnEarlierRunBeforeItsFirstStep` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowFinishesARewriteFromTheEntriesThePrimaryNames` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowClearsStaleBackup` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowRefusesUnsupportedDisk` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestGrowBeyondThirtyTwoBitSectors` | Done | `internal/core/gptdisk/grow_test.go` | PASS |
| `TestRewritePrimaryFromBackupWritesStepsTwoToFour` | Done | `internal/core/gptdisk/grow_test.go` | PASS (`6b1be6d777`) |
| `TestResizeInKernelRefusesShrink` | Done | `internal/core/gptdisk/kernel_linux_test.go` | PASS (`d93bb4de55`) |
| `TestGrowLivePartitionWhileMounted` | Done | `internal/core/gptdisk/grow_integration_linux_test.go` | PASS `13.53s` (`task-415`) |
| `TestKernelReadsATableAtEveryStopOfTheRewrite` | Done | `internal/core/gptdisk/grow_integration_linux_test.go` | PASS subtests `0..101` (`task-415`) |
| `TestOnlineResizeGrowsMountedFilesystem` | Done | `internal/core/ext4fs/resize_integration_linux_test.go` | PASS `14.53s` (`task-1209`, `354.624308ms` on `metadata_csum`) |
| `TestResizeRefusesZeroBlocks` | Done | `internal/core/ext4fs/resize_integration_linux_test.go` | PASS |
| `TestRunHTTPGrowsPersistentPartition` | Done | `internal/install/disk/run_test.go` | PASS |
| `TestRunISOGrowsPersistentPartition` | Done | `internal/install/disk/run_test.go` | PASS |
| `TestGrowthFailureCompletesInstall` | Done | `internal/install/disk/run_test.go` | PASS (`6b1be6d777`) |
| `TestDetectStoragePersistentObject` | Done | `internal/component/host/storage_linux_test.go` | PASS (`09b80ac5b6`) |
| `TestShowHostStorageReportsAnUnreadableStateAsUnknown` | Done | `internal/component/host/storage_linux_test.go` | PASS (`09b80ac5b6`) |
| `TestDetectPersistentStorageReadsTheMountTable` | Done | `internal/component/host/storage_persistent_linux_test.go` | PASS (`09b80ac5b6`) |
| `TestStorageDoctorReportsStorageSmallerThanDisk` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |
| `TestDoctorStorageGrownCheckFunctional` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |
| `TestStorageGrownCheckRunsOnTheApplianceOnly` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |
| `TestInstallerSpellsTheStorageDoctorCode` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |
| `TestStorageGrownCodeIsDeclaredByItsOwner` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |
| `TestBinarySize` | Done | `internal/plugins/host-cmd/cmd/storage_grown_doctor_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |
| `TestStorageGrowRefusals` | Done | `internal/plugins/host-cmd/cmd/storage_grow_test.go` | PASS (`09b80ac5b6`, `d93bb4de55`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/install/disk/{run,system,blockdev_linux,grow_linux,run_test}.go` | Done | Landed in `6b1be6d777`, `d93bb4de55` |
| `internal/core/gptdisk/{gptdisk,grow,kernel_linux,gptdisk_test,grow_test,kernel_linux_test,grow_integration_linux_test}.go` | Done | Landed in `6b1be6d777`, `d93bb4de55` (comment bare-stem cleaned in closure) |
| `internal/core/ext4fs/{resize_linux,resize_integration_linux_test}.go` | Done | Verified on `metadata_csum` (`task-1209`) |
| `internal/component/host/{inventory,storage_linux,storage_other,storage_linux_test,storage_persistent_linux_test}.go` | Done | Landed in `09b80ac5b6` |
| `internal/plugins/host-cmd/cmd/{storage_grow_linux,storage_grow_other,storage_grown_doctor,register_doctor_codes,storage_grown_doctor_test,storage_grow_test}.go` | Done | Landed in `09b80ac5b6`, `d93bb4de55` |
| `internal/plugins/host-cmd/yang/ze-host-request-cmd.yang` | Done | Present and dispatched |
| `internal/component/doctor/` (removed `checkStorageGrown`, `codeDoctorStorageNotGrown`) | Done | Grep returns `NONE` |
| `internal/le/test/qemu/{install_boot,install_iso,install_ota,install_storage,install_storage_grow}.go` | Done | Landed in `379bf10229`, `1ce86ab127`, `fae00300ae`, `f986767bb7` |
| `test/appliance/storage-grow-qemu.ci`, `test/plugin/host-storage-grow-refused.ci` | Done | Promoted in `1323097657` / `09b80ac5b6` |
| Docs listed in Documentation Update Checklist | Done | Landed in `1323097657`, `9d91fffb5d`, closure prep |

### Audit Summary
- **Total items:** 5 Task requirements, 11 Acceptance Criteria, 31 TDD tests, 10 file groups
- **Done:** All 5 Task requirements, AC-1..AC-11, all 31 TDD tests, all 10 file groups
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 recorded in Deviations (AC-6 general last partition, AC-3 unit+branch coverage, A-19/A-20 hardware/firmware limits)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| PXE installer grows partition 4 and `/perm` filesystem to fill a larger disk | QEMU install proof | `ZE_INSTALL_KERNEL=cache/installer-kernel/7.3-installer-amd64-qemu-qemu-6caf0d66-2a0808c1/Image ./le test qemu installer` (`task-1325`): `INSTALL-QEMU: PASS` (`3m56s`) on `metadata_csum` image + A-18 |
| ISO installer grows partition 4 and `/perm` filesystem to fill a larger disk and boots under UEFI | QEMU install proof | `./le test qemu installer-iso` (`task-628`): `INSTALL-ISO-QEMU: PASS` (`3m43s`) |
| Ungrown disk is flagged by `ze doctor`, reported by `show host storage`, grown online by `request system storage grow`, and reports `project-quota: "enforced"` | Functional + QEMU proof | `./le test appliance --pattern storage-grow-qemu` (`task-1318`, `20261221T010034Z-685d933f96`): PASS `1/1` in `192.2s`, strict `after.ProjectQuota == "enforced"`; `test/plugin/host-storage-grow-refused.ci` PASS `10/10` stress avg `319ms`, live `1/1` `339ms` |
| Grown table and `/perm` survive OTA push | QEMU OTA proof | `./le test qemu appliance-ota` (`task-659`): `APPLIANCE-OTA-QEMU: PASS` (`5m1s`) |
| Five-step GPT rewrite leaves a kernel-readable primary table after every write (D-5) | Guest integration test | `TestKernelReadsATableAtEveryStopOfTheRewrite` (`task-415`): subtests `0..101` ALL PASS; `TestGrowLivePartitionWhileMounted`: PASS `13.53s` |
| Online ext4 resize works on `metadata_csum` in acceptable time | Guest integration test | `TestOnlineResizeGrowsMountedFilesystem` (`task-1209`): PASS `14.53s`, resize duration `354.624308ms` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All agreed phases and AC-1..AC-11 are implemented and verified. Out-of-scope limits (disks >8 TiB, 4096-byte logical sectors, A-19 non-NVMe single-sector power cut, A-20 UEFI mid-rewrite boot) are recorded under Known Limitations | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | to be recorded by main thread via `./le spec review record spec appliance-perm-grows-at-install` |
| `./le spec review check` | pending main-thread record |
| Rounds | 1 (`1200aba9`, 0 BLOCKER, 3 ISSUE fixed in `d93bb4de55`); `spec-appliance-perm-format` 2 rounds (`26f619e1` + fixes `9f9045b08d` + `7d70615b` CLEAN) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| rev-1 | ISSUE | `ResizeInKernel` did not refuse shrink sizes before issuing `BLKPG` | `internal/core/gptdisk/kernel_linux.go` | `d93bb4de55` (`TestResizeInKernelRefusesShrink`) |
| rev-2 | ISSUE | Stale comment remained after wiring growth steps | `internal/install/disk/run.go` | `d93bb4de55` |
| rev-3 | ISSUE | Duplicated `err.Error()` formatting on failure path | `internal/plugins/host-cmd/cmd/storage_grow_linux.go` | `d93bb4de55` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/gptdisk/{gptdisk,grow,kernel_linux,gptdisk_test,grow_test,kernel_linux_test,grow_integration_linux_test}.go` | Yes | `ls -la` confirmed all 7 files present |
| `internal/core/ext4fs/{resize_linux,resize_integration_linux_test}.go` | Yes | `ls -la` confirmed both files present |
| `internal/install/disk/{blockdev_linux,grow_linux,run,run_test,system}.go` | Yes | `ls -la` confirmed all 5 files present |
| `internal/component/host/{inventory,storage_linux,storage_linux_test,storage_other,storage_persistent_linux_test}.go` | Yes | `ls -la` confirmed all 5 files present |
| `internal/plugins/host-cmd/cmd/{register_doctor_codes,storage_grow_linux,storage_grown_doctor,storage_grown_doctor_test,storage_grow_other,storage_grow_test}.go` | Yes | `ls -la` confirmed all 6 files present |
| `internal/plugins/host-cmd/yang/ze-host-request-cmd.yang` | Yes | `ls -la` confirmed present (`1573` bytes) |
| `internal/le/test/qemu/{install_boot,install_iso,install_ota,install_storage,install_storage_grow}.go` | Yes | `ls -la` confirmed all 5 files present |
| `test/appliance/storage-grow-qemu.ci`, `test/plugin/host-storage-grow-refused.ci` | Yes | `ls -la` confirmed present (`1240` and `1514` bytes) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | HTTP install grows GPT and ext4 on `metadata_csum` | `task-1325`: `INSTALL-QEMU: PASS` (`3m56s`); `growInstalledTable`/`growInstalledFS` in `internal/install/disk/run.go`, `system.go` |
| AC-2 | ISO install grows GPT and ext4 under UEFI and powers off | `task-628`: `INSTALL-ISO-QEMU: PASS` (`3m43s`); `growInstalledTable`/`growISOPerm` in `internal/install/disk/run.go` |
| AC-3 | Image-sized disk writes no table and logs idempotency | `TestGrowIsIdempotent` in `internal/core/gptdisk/grow_test.go` |
| AC-4 | Booted larger-disk raw image flags `doctor-storage-not-grown` and `not-grown` | `task-1318`: `storage-grow-qemu` PASS `1/1` (`192.2s`); `codeDoctorStorageNotGrown` in `internal/plugins/host-cmd/cmd/register_doctor_codes.go` |
| AC-5 | `request system storage grow` grows online, clears doctor, survives reboot, is idempotent | `task-1318`: `storage-grow-qemu` PASS `1/1` (`192.2s`); `handleStorageGrow` in `internal/plugins/host-cmd/cmd/storage_grow_linux.go` |
| AC-6 | Refuses non-appliance / invalid targets cleanly | `test/plugin/host-storage-grow-refused.ci` PASS `10/10` stress avg `319ms`, live `1/1` `339ms`; `TestStorageGrowRefusals` |
| AC-7 | Fresh appliance reports `project-quota: "enforced"` | `task-1318` (`20261221T010034Z-685d933f96`): strict `after.ProjectQuota == "enforced"` |
| AC-8 | Grown table and filesystem survive OTA push | `task-659`: `APPLIANCE-OTA-QEMU: PASS` (`5m1s`) |
| AC-9 | Rewrite stopped at any write leaves kernel-readable primary table | `task-415`: `TestKernelReadsATableAtEveryStopOfTheRewrite` subtests `0..101` ALL PASS |
| AC-10 | Growth failure at install logs error and completes install | `TestGrowthFailureCompletesInstall` (`internal/install/disk/run_test.go`); `reportStorageNotGrown` in `internal/install/disk/run.go` |
| AC-11 | Unreadable state reports `growth: "unknown"` with `growth-error` and doctor warning | `PersistentGrowthUnknown` in `internal/component/host/inventory.go`; `TestShowHostStorageReportsAnUnreadableStateAsUnknown`, `TestStorageDoctorReportsStorageSmallerThanDisk` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `request system storage grow` on non-appliance | `test/plugin/host-storage-grow-refused.ci` | Read file: runs live `ze start`, calls `ze cli -c "request system storage grow":exit=1`, asserts `not a Ze appliance` |
| Full appliance storage growth, `ze doctor`, `show host storage`, reboot persistence, `project-quota: "enforced"` | `test/appliance/storage-grow-qemu.ci` | Read file: runs `le test qemu appliance-storage`, asserts `APPLIANCE-STORAGE-QEMU: (PASS\|SKIP)` (`task-1318` PASS `1/1` `192.2s`) |
| HTTP installer, ISO installer, OTA push | `./le test qemu installer`, `installer-iso`, `appliance-ota` | Verified in `task-1325`, `task-628`, `task-659` |
| No `os/exec` in installer/gptdisk/ext4fs | grep check | `git grep -n "os/exec" -- internal/install/disk/ internal/core/gptdisk/ internal/core/ext4fs/ ':!*_test.go'` returned `NONE` |
| Old doctor check removed from `internal/component/doctor/` | grep check | `git grep -n "codeDoctorStorageNotGrown\|checkStorageGrown\|storage-grown" -- internal/component/doctor/` returned `NONE` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `task-1209`: `TestOnlineResizeGrowsMountedFilesystem` PASS `14.53s` on `metadata_csum`; `task-1325`, `task-628`, `task-1318` all PASS |
| A-6 | confirmed | `task-415`: `TestGrowLivePartitionWhileMounted` PASS `13.53s`; `task-1318` PASS `192.2s` |
| A-10 | confirmed (amd64) | `task-1209`: resize duration **`354.624308ms`** on `metadata_csum` (256 MiB to 1 GiB); `task-1325` `INSTALL-QEMU: PASS` `3m56s` |
| A-11 | confirmed | `task-628`: `INSTALL-ISO-QEMU: PASS` `3m43s` under UEFI |
| A-15 | confirmed | Kernel v7.3 source read + `task-415` `TestKernelReadsATableAtEveryStopOfTheRewrite` subtests `0..101` ALL PASS |
| A-16 | confirmed | `task-415`: `TestGrowLivePartitionWhileMounted` PASS `13.53s` (whole-disk write while mounted) |
| A-17 | confirmed | `task-415`: both `gptdisk` guest tests attached via `LO_FLAGS_PARTSCAN` and passed |
| A-19 | known hardware limitation | Documented in Known Limitations: non-NVMe single-sector power cut cannot be tested in QEMU |
| A-20 | known firmware limitation | Documented in Known Limitations: no QEMU UEFI boot from a mid-rewrite disk was run |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/appliance/iso-installer.md` (Decisions + opening paragraph) | Read `iso-installer.md` intro and Decisions: matches `runISO`/`growInstalledTable`/`growISOPerm` | Yes (`agrees` in `## Design documents`) |
| `docs/architecture/doctor-and-health-checks.md` (Persistent storage smaller than its disk) | Read section: matches `internal/plugins/host-cmd/cmd/storage_grown_doctor.go` and `register_doctor_codes.go` | Yes (`agrees` in `## Design documents`) |
| `docs/architecture/appliance/on-device-installer.md` (Facts + Decisions) | Read Design decisions and Facts: records D-5 decision row, Proof 3 (`354.624308ms`), and AC-7/A-18 row | Yes |
| `docs/guide/appliance.md`, `docs/guide/command-reference.md`, `docs/guide/health-checks.md`, `docs/architecture/host/inventory.md`, `docs/architecture/testing/qemu-integration.md` | Anchor grep confirmed `<!-- source: ... -->` anchors point to `grow_linux.go`, `storage_grow_linux.go`, `storage_grown_doctor.go`, `resize_integration_linux_test.go`, `grow_integration_linux_test.go` | Yes |
| `docs/architecture/container/image-store.md`, `features/containers.md`, `internal/core/gptdisk/grow_integration_linux_test.go` | Updated to bare stem `spec-appliance-perm-grows-at-install` | Yes |
| `website/changes/fragments/appliance-perm-grows-at-install.md` | Created with `spec: appliance-perm-grows-at-install`, `topic: Storage`, and all 6 required headings | Yes |

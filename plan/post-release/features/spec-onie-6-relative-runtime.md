# Spec: onie-6 -- The running system finds its partitions relative to its boot partition

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Sharing a disk with other partitions is added platform support; every device installed today owns its whole disk and is unaffected. |
| RFC gaps | - |
| Depends | `spec-appliance-perm-grows-at-install` is closed (`9b6e1bc6eb`) and already landed `gptdisk.Grow(..., partition int)`, `sysGrowPermTable(..., gptdisk.PersistentPartition)`, and `handleStorageGrow(..., pm.PartNumber)`. The runtime patch and the boot code wait on nothing. The other way round: spec-onie-2-relative-partitions measures a run's shift from this spec's `internal/core/bootcode` declaration of the packer's first sector, and spec-onie-7-relocated-proof boots, pushes and grows a relocated device with all of this spec |
| Phase | IMPLEMENT |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decision D-4). One of five children cut from the former onie-2 on 2026-11-29 (`spec-onie-2-relative-partitions.md` names all five). AC, test, risk, assumption and choice ids are the former spec's; Data Flow keeps the former steps 1 to 4.

## Task

Today a Ze appliance can only live at the start of its disk. The image writes its four partitions (boot, root A, root B, persistent) at GPT entries 1 to 4 from sector 8192, and the running system finds them by those numbers: the gokrazy runtime reads only the first four GPT entries of a disk, compares the root identity with the first of them only, and then addresses partitions by adding 2, 3 and 4 to the device path; Ze's installer and its GPT code address the persistent partition as entry 4; and under legacy BIOS the 440 bytes of boot code in the first sector read the kernel from absolute sectors fixed when the image was built.

After this work the running system finds its four partitions by counting from the boot partition, which is identified by the unique ID the kernel command line already carries, wherever that partition sits in the table. A push re-targets the boot code to the device's own offset. Growth does not search: it extends the entry its caller names, and each of its three callers already knows that number from a source of its own. A device that owns its whole disk has its boot partition at entry 1 and a shift of zero, so for every device in the field nothing changes. Laying the run on a shared disk is `spec-onie-2-relative-partitions.md`; booting, pushing and growing a relocated device on QEMU is `spec-onie-7-relocated-proof.md`.

The clauses of AC-6 and AC-16 that a relocated device grows and boots are proven by the growth and push legs of spec-onie-7's proof, so this spec closes once those legs passed.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/appliance.md`
  → Constraint: "An image already in the field is the contract": a device running the previous image must still take a push of the new one and boot it.
  → Constraint: a gokrazy device does not replace its own ze binary; the update path is gokrazy's updater, which Ze patches.
- [ ] `docs/architecture/appliance/ota-push.md`
  → Decision: "Write only the first 440 MBR bytes": the disk signature, partition table and persistent partition stay intact.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md`
  → Constraint: Ze's changes to the pinned gokrazy runtime are diffs under `third_party/gokrazy/patches/`, applied to the module cache, guarded by `TestPinnedGokrazyRuntimeMatchesUpstream`.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Third-party dependencies and licensing"
  → Constraint: a change Ze needs in a third-party module is kept as a diff against the upstream release and is released under that module's licence.

**Key insights:**
- The kernel's own root lookup is already relative: `root=PARTUUID=<boot>/PARTNROFF=1`. Only userland assumes entry numbers.
- `gpt` and `rootdev` are two packages of one module, `github.com/gokrazy/internal`, so one patch file carries both; only `github.com/gokrazy/gokrazy` is checked in and guarded today.
- A relocated install can only exist after this work, so the system running on one always carries the patched runtime.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/rootdev/rootdev.go` - `findGPTPartUUID` keeps only the first GPT entry of each disk; `Partition(n)` is the device path plus n; `ActiveRootPartition` panics unless the root is 2 or 3; `PartitionCmdline` is already relative.
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/gpt/gpt.go` - `readPartitionEntries` decodes exactly four entries from the third sector and reads nothing of the header; `PartitionUUIDs` and `PartitionEntries` are its callers.
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/rootdev/rootdev_test.go`, `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/gpt/gpt_test.go` - both exist upstream (two rows of `gokrazy-build-pins.md`, "Facts").
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/deviceconfig/config.go`, `vendor/github.com/gokrazy/internal/deviceconfig/config.go` - `DefaultBootPartitionStartLBA` is 8192.
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go`, `signed_update.go` - `signed-update.patch` is already applied and routes `/update/mbr` through `signedUpdateVerifier.handleMBR(rootdev.BlockDevice())` in `signed_update.go`, which buffers and verifies `buf` against `v.pending.statement.MBR` before `streamRequestTo` and replies via `writeUpdateDigest`; `/update/root` writes to `rootdev.Partition(inactiveRootPartition)`.
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/gokrazy.go`, `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/eeprom.go`, `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go`, `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/reboot_amd64.go`, `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/status.go` - with `update.go`, the six files of the runtime's root package that call `rootdev`.
- [ ] `vendor/github.com/gokrazy/internal/mbr/mbr.go` - `Configure(vmlinuzLba, cmdlineLba, partuuid)` returns 446 bytes: 440 of boot code ending in the two absolute sector numbers, the disk signature and two zero bytes.
- [ ] `internal/core/gptdisk/grow.go`, `internal/core/gptdisk/kernel_linux.go` - `Grow(disk Disk, geometry Geometry, partition int)` ALREADY takes the 1-based partition entry number from its caller, refuses non-last or out-of-range numbers, sets `Growth.Partition` to the number given, and `ResizeInKernel` hands it to the kernel.
- [ ] `internal/install/disk/run.go`, `internal/install/disk/grow_linux.go` - `sysGrowPermTable` ALREADY passes `gptdisk.PersistentPartition` to `gptdisk.Grow`; only `run.go` lines 159 and 263 still call `partitionPath(disk, 4)` instead of `gptdisk.PersistentPartition`.
- [ ] `internal/plugins/host-cmd/cmd/storage_grow_linux.go`, `internal/component/host/storage_linux.go` - `handleStorageGrow` ALREADY resolves the mounted `/perm` partition via `host.ResolvePersistentMount` and passes `pm.PartNumber` to `gptdisk.Grow`.
- [ ] `internal/appliance/push_image.go`, `internal/appliance/cmd_push.go`, `vendor/github.com/gokrazy/tools/internal/packer/packerupdate.go` - `pushMBRCodeBytes` is 440; `gok update` sends 446.
- [ ] `internal/le/setup/docker/host/perm.go` - `permPartition` takes entry `gptdisk.PersistentPartition` of a lab image.
- [ ] `internal/le/vendorpatch/gokrazy_runtime_patch_test.go`, `third_party/gokrazy/patches/reboot-ack.patch`, `third_party/gokrazy/patches/signed-update.patch`, `third_party/gokrazy/modcache/.gitignore` - the guard compares one module, `github.com/gokrazy/gokrazy`, reversing `signed-update.patch` then `reboot-ack.patch`; the allow-list covers that module only.
- [ ] `deploy/appliance/ze/config.json`, `deploy/appliance/docker-host/config.json` - neither names a device type.

**Behavior to preserve:**
- A device that owns its whole disk boots, mounts its persistent partition, takes a push, switches root slot, test-boots and grows exactly as today.
- `Grow` still refuses a disk whose persistent partition is not the last partition.
- When two disks carry the boot ID, the last one the runtime's walk finds wins, as today (R-3).

**Behavior to change:**
- The runtime reads every entry a GPT header declares and finds the four partitions by counting from the boot partition.
- `Grow` extends the entry its caller names.
- A device whose boot partition is not at the packer's first sector adjusts pushed boot code to its own offset.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Kernel root lookup | the image's command line, `root=PARTUUID=.../PARTNROFF=1` | Finds the root relative to the boot partition | does not apply: already relative; it is the model the rest follows |
| gokrazy `gpt` reader | `gokrazy/internal` `gpt/gpt.go` `readPartitionEntries` | Decodes exactly four entries and reads nothing of the header | extends, by the same patch file as `rootdev`: it reads the header's entry array sector, entry count and entry size and decodes every entry the header declares, 128 on a disk the packer wrote. It answers no entries, as today for a disk it cannot read, for a header without the GPT signature, an entry size other than 128 bytes, or a count of zero or above 128: the two limits `gptdisk.Parse` holds (`entryBytes`, `entryCountMax`), so it reads at most 16384 bytes and reads every table placement accepts. The patched reader declares the two limits again, a copy that cannot be avoided because a third-party module cannot import `internal/core/gptdisk`; as `ai/rules/principles.md` requires, its comment names the source and `TestGokrazyInternalGPTLimitsMatchGptdisk` compares them (AC-34). It reads the array at the sector the header names, as the kernel does, so on the growth writer's intermediate primary it reads the backup's array, which holds the same entries |
| gokrazy `rootdev` | `gokrazy/internal` `rootdev.go` `findGPTPartUUID`, `Partition`, `ActiveRootPartition` | Finds the disk by the first GPT entry and numbers partitions absolutely | extends, by a patch: every entry the patched reader answers is compared and numbers count from the match. The walk still visits every disk and the last match wins (R-3) |
| gokrazy runtime patch route | `third_party/gokrazy/patches/reboot-ack.patch`, `signed-update.patch`; `gokrazy-build-pins.md` "Why a module cache is checked in"; `TestPinnedGokrazyRuntimeMatchesUpstream` | Carries Ze's two diffs to `github.com/gokrazy/gokrazy` (`signed-update.patch` routes `/update/mbr` through `signedUpdateVerifier.handleMBR` in `signed_update.go`), the one module checked in and compared with upstream | extends: the update handler's change is a third diff to that module, `relative-partitions-update.patch`, re-targeting `buf` inside `signed_update.go`'s `handleMBR` after signature verification and before `streamRequestTo` (keeping `writeUpdateDigest` over the received signed `buf`). The `rootdev` change needs `github.com/gokrazy/internal` checked in and guarded the same way, which the page does not allow today (a `departs` row), in `relative-partitions-rootdev.patch`, which carries both the `gpt` and the `rootdev` change. The guard reverses every patch stamped for a module in inverse application order (`relative-partitions-update.patch`, then `signed-update.patch`, then `reboot-ack.patch` for `gokrazy`; `relative-partitions-rootdev.patch` for `internal`) before comparing that module, and its list of test files that exist only through a patch gains `update_test.go` (and `testdata/retarget-vectors.txt`). `TestGokrazyRuntimeRebootPatchApplied` and `TestSignedUpdatePatchApplies` prove the existing patches are applied; each new patch gets a sibling |
| Vendor patch route | `internal/le/vendorpatch/patches/` | Patches the root `vendor/` tree the build host compiles | does not apply to the device runtime, which is built from the module cache; the re-target function Ze's installer uses is Ze's own code |
| The GPT grower | `internal/core/gptdisk` `Grow`, `PersistentPartition`, `Growth.Partition`, `ResizeInKernel` | Already takes the persistent partition's 1-based entry number from its caller, reports it in `Growth.Partition`, and refuses non-last or out-of-range numbers (`spec-appliance-perm-grows-at-install`, `9b6e1bc6eb`) | already landed: only `internal/core/gptdisk/grow_test.go` needs `TestGrowExtendsTheEntryItIsGiven` and `TestGrowRefusesAnEntryThatIsNotLast` covering entry 6 |
| The installer's partition addressing | `internal/install/disk/run.go` `partitionPath(disk, 4)`; `grow_linux.go` `sysGrowPermTable` | `sysGrowPermTable` already passes `gptdisk.PersistentPartition`; `run.go` lines 159 and 263 still pass the literal 4 | extends: both literals in `run.go` become `gptdisk.PersistentPartition`. These modes write a whole image from sector 0, so the run is at entry 1 by construction. An update of a finished install calls no growth and mounts no partition (that spec's C-15) |
| On-device growth command | `internal/plugins/host-cmd/cmd/storage_grow_linux.go` `handleStorageGrow`; `internal/component/host/storage_linux.go` `ResolvePersistentMount` | Already resolves the partition mounted on `/perm` and its `PartNumber` from sysfs and passes `pm.PartNumber` to `gptdisk.Grow` (`spec-appliance-perm-grows-at-install`, `9b6e1bc6eb`) | already landed: no edit needed here |
| OTA push boot code | `internal/appliance/push_image.go` `pushMBRCodeBytes`; gokrazy `update.go` `/update/mbr` | `ze appliance push` sends 440 bytes computed for sector 8192, and the device writes what it receives | extends: the device adds its own shift to the two sector numbers before writing. The shift is the boot partition's first sector minus the packer's first sector. The runtime patch reads `deviceconfig.DefaultBootPartitionStartLBA`, which its module may import; Ze's code may not, so Ze declares the value once in `internal/core/bootcode`, with a comment naming `vendor/github.com/gokrazy/internal/deviceconfig/config.go` `DefaultBootPartitionStartLBA`, and `TestBootcodePackerSectorMatchesDeviceconfig` fails when the two differ (AC-35) |
| Boot code generator | `gokrazy/internal/mbr` `Configure` | Returns 446 bytes built from two sector numbers and a disk signature | extends: one function re-targets existing boot code by an offset, taking and returning the first 440 bytes, never the signature. Ze's code cannot call `Configure`, so the proof that the function agrees with it is a checked-in vector file that a test of the patched runtime module computes with `Configure` (A-2) |
| Push stream from `gok update` | `packerupdate.go` (`target.StreamTo(ctx, "mbr", ...)`), through `./le build gokrazy update` | Sends the image's first 446 bytes | extends: the patched handler handles that payload too (census) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | The runtime change travels the existing patch route, and growth's number extends `Grow` |
| `docs/architecture/appliance/on-device-installer.md` | Decisions | `// Design:` page of `grow.go`, `run.go`, `grow_linux.go` | "`Grow` takes the 1-based partition entry number from its caller (`PersistentPartition`, 4, after a whole image, or the partition mounted on the persistent mount point on a relocated device)" | agrees | `grow.go` and `grow_linux.go` already follow this row on `main`; this spec replaces the two remaining literal `4` calls in `run.go` with `gptdisk.PersistentPartition` and adds entry-6 unit tests in `grow_test.go` |
| `docs/architecture/appliance/iso-installer.md` | Decisions | anchored to `run.go` | "Disk safety, checksum validation, and success marking are shared concerns." | agrees | This spec does not change what the ISO and PXE modes write; the persistent partition is addressed by the named constant, which resolves to the same partition |
| `docs/architecture/doctor-and-health-checks.md` | Persistent storage smaller than its disk | anchored to `run.go` | "On an appliance the installer grows the persistent partition and its filesystem to the disk." | agrees | The installer still grows the persistent partition it writes, after a whole image and after a first install placement lays, each caller passing the entry number of step 4. An update keeps the persistent partition and neither mounts nor grows it (that spec's C-15), so a kept partition not grown at its first install is the state the page names next, reported under `doctor-storage-not-grown` with `request system storage grow` as its fix, which grows the partition mounted on `/perm`. This spec adds no check |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Why a module cache is checked in | anchored to `gokrazy_runtime_patch_test.go`; a page this spec modifies | "The patch guard checks both instance pins, verifies each patch's review stamp and target scope, reverses `signed-update.patch` then `reboot-ack.patch`, and compares the complete maintained runtime source and assets with upstream." | departs | `rootdev` is in `github.com/gokrazy/internal`, which is neither checked in nor compared by the guard, and `github.com/gokrazy/gokrazy` gains a third patch (`relative-partitions-update.patch`). This design checks `github.com/gokrazy/internal` in and widens the guard. See "Documents departed from" |
| `docs/architecture/appliance/ota-push.md` | Decisions | a page this spec modifies | "Write only the first 440 MBR bytes" | agrees | `ze appliance push` still sends exactly 440 bytes and the device writes exactly those 440, re-targeting the two sector numbers inside them; the page gains that sentence and that a relocated device takes only images built from this work on (R-8). `gok update` sends 446; the census says what the handler does with it |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept. Thomas made this decision on 2026-11-28 for an installer that places Ze beside other partitions (the ONIE installer), and widened it on 2026-11-29 to every Ze installer. In his words (voice-transcribed), asked what a second ONIE install does to the Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", and of an install that wipes the configuration, that keeping it "is the basis of all router configuration". On 2026-11-29: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | This spec writes no partition at install: the literals of `run.go` name the same partition, and growth runs only after a whole image or a first install, never after an update. The decision's verdict is `spec-onie-4-update-in-place.md`'s |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. In Thomas's words (voice-transcribed): "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | The patched runtime finds exactly that layout, a boot partition followed by two root slots and the persistent partition, wherever it starts |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. In Thomas's words (voice-transcribed): "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine"." | agrees | This spec reformats nothing and adds no install option; the decision's verdict is spec-onie-4's |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option." | agrees | The runtime mounts the persistent partition through the patched `rootdev` and reads no superblock itself; the kernel's checksum at mount is unchanged by this spec |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write" | agrees | This spec gives `gptdisk.Grow` the number of the entry to grow and leaves its five steps as they are |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image build on the build host (mkfs.ext4, tune2fs, and required e2fsck from internal/appliance/permformat), never formatted on first boot by the device." | agrees | This spec changes no persistent-partition formatter; the runtime locates and mounts the build-formatted partition through the patched `rootdev` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `gpt` patch) | "gokrazy's GPT reader decodes exactly four partition entries from the third 512-byte sector of a disk and reads nothing of the GPT header." | agrees | The patch makes the reader decode every entry the header declares |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `gpt` patch keeps this answer) | "`gpt.PartitionUUIDs` answers no ID for a disk whose read fails." | agrees | The patched reader answers no entries for a header it cannot use, as today for a disk it cannot read |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `rootdev` patch, R-3) | "`rootdev` compares the boot ID with the first GPT entry of each disk only, walks every disk under `/sys/block` without stopping at a match, and keeps the last disk that matched." | agrees | The patch compares every entry and records the index it matched as the base; the last match still wins |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `rootdev` patch) | "`rootdev.Partition` forms a partition's path by appending its number to the root device's path, and the numbers are constants: 1 for boot, 2 and 3 for the two roots, 4 for the persistent partition." | agrees | After the patch partition n of Ze is entry base plus n minus 1, so the constants keep their meaning inside the run (step 2) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `rootdev` patch) | "`rootdev.ActiveRootPartition` panics unless the root partition is 2 or 3." | agrees | The patch judges the position inside the run: the active root is its second or third |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the model the rest follows) | "`rootdev.PartitionCmdline` names a partition relative to the boot partition, as `PARTUUID=<boot id>/PARTNROFF=<number minus one>`." | agrees | Already relative; needs no change |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the update handler patch) | "The pinned runtime's update handler writes what it receives on `/update/mbr` to `rootdev.BlockDevice()`, and what it receives on `/update/root` to `rootdev.Partition` of the inactive root slot." | agrees | The second patch makes the handler add the device's shift to the two sector numbers before it writes; the root stream follows the patched `rootdev` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the persistent partition at boot) | "The pinned runtime mounts the persistent partition from `rootdev.Partition(rootdev.Perm)`." | agrees | With the patched `rootdev` that path is the fourth of Ze's run |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (partition numbers on a shared disk, steps 2 and 4, AC-6) | "The Linux kernel gives a GPT partition the number of its entry's position in the entry array, counting unused entries: entry index i is partition i plus 1. That number ends the partition's device name, is what its `partition` file in sysfs prints, and is what `BLKPG_RESIZE_PARTITION` finds the partition by." | agrees | The patched `rootdev`, the growth command and `ResizeInKernel` all use the entry's position in the table, the number placement and `Grow` use |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the callers of `rootdev`) | "The pinned runtime's `switchToInactiveRoot` mounts the inactive root slot from `rootdev.Partition(rootdev.InactiveRootPartition())`." | agrees | A test-boot on a relocated device mounts the slot of its own run, with no change to that file (AC-5 of spec-onie-7) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the callers of `rootdev`) | "The pinned runtime's `readLastInstalledEepromVersion` opens the boot partition from `rootdev.Partition(rootdev.Boot)`." | agrees | The call follows the patched lookup with no change |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (why one function is patched and not its callers) | "Six Go files of the pinned runtime's root package call `rootdev`: `eeprom.go`, `gokrazy.go`, `mount.go`, `reboot_amd64.go`, `status.go` and `update.go`." | agrees | The patch changes the lookup inside `rootdev`, so all six follow it; `update.go` alone is patched, for the boot code |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (A-5) | "The pinned runtime's kexec reboot mounts the boot partition from `rootdev.Partition(rootdev.Boot)` and loads the kernel and its command line from the files `vmlinuz` and `cmdline.txt` of that partition." | agrees | A reboot by kexec loads the kernel of Ze's own boot partition, with no change to that file |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the census row of `status.go`) | "The pinned runtime's status page derives the persistent partition's unique ID from the ID `rootdev.PARTUUID` answers, the boot partition's: when that ID holds a hyphen, it replaces a final `01` with `04`." | agrees | A run keeps the packer's IDs, so the derivation holds wherever the run sits |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the census row of `mount.go` `findGPTPartUUID`) | "The pinned runtime's `mount.go` has a `findGPTPartUUID` of its own, which serves `deviceForSource`, the lookup of an extra mount whose source is written `PARTUUID=<id>`, and which compares every ID `gpt.PartitionUUIDs` answers for each disk." | agrees | The `gpt` patch changes what it ranges over, with no change to `mount.go` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the same census row) | "Neither of Ze's gokrazy instances declares an extra mount: no file under `deploy/appliance/ze`, `deploy/appliance/docker-host` or `internal/appliance` names the instance config's `MountDevices` field, in any letter case." | agrees | No Ze device runs the lookup of an extra mount |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the kernel's root lookup needs no change) | "The Linux kernel resolves `root=PARTUUID=<id>/PARTNROFF=<n>` by finding the partition whose unique ID matches, whatever its number, and adding n to that partition's number on the same disk." | agrees | The kernel finds the root of a relocated run as of a whole-disk one; only userland needs the patch |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (Before and after item 1, R-12, AC-11) | "When no disk's first GPT entry carries the boot ID of a `root=PARTUUID=<id>/PARTNROFF=<n>` command line, `rootdev`'s `findGPTPartUUID` answers the error `PARTUUID=<id> not found`, the ID in lower case, and `findDev` panics with that error, so `BlockDevice`, `ActiveRootPartition` and `Partition` panic." | agrees | The failure a relocated disk meets today; the patch keeps it for a boot ID no disk carries (AC-11) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `rootdev` test in the patch) | "The upstream tests of `rootdev` set the kernel command line through the package's `cmdlineFile` variable alone (`setCmdline` writes a temporary file and points the variable at it), and none reaches the walk of `/sys/block`: the tests of `BlockDevice`, `ActiveRootPartition`, `InactiveRootPartition` and `Partition` give `root=/dev/...` and `ubd0=/dev/...` lines, their `PARTUUID` cases commented out, and the one `PARTUUID` case, of `PartitionCmdline`, goes through `findRaw`, which reads the command line only." | agrees | No upstream test shows the lookup at another entry, so the patch adds a variable for the two directories the walk reads (`TestRootdevFindsABootIDAtAnyEntry`) |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the `gpt` tests in the patch) | "The upstream test of gokrazy's GPT reader, `TestPartitionUUIDs`, reads the IDs from a disk snapshot checked in beside it, `testdata/snapshot.gpt.bin`." | agrees | A patch carries no binary fixture, so the new tests build their tables in memory, and the upstream test keeps passing |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (A-1) | "The module cache under `third_party/gokrazy/modcache` holds four versions of `github.com/gokrazy/internal`, `v0.0.0-20200407075822-660ad467b7c9`, `v0.0.0-20240629150625-a0f1dee26ef5`, `v0.0.0-20251208203110-3c1aa9087c82` and `v0.0.0-20260625065634-6994f9152c44`, none of them checked in, and the directories of the last two are read-only. The pinned runtime module's `go.mod` requires the last, and every `go.sum` under `deploy/appliance/ze` and `deploy/appliance/docker-host` that names the module names that version alone." | agrees | A-1's basis: the version to patch is the one the runtime requires, and the version each builddir module resolves is still owed |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the shift's constant, A-2, AC-35) | "Ze's own code cannot import a package of `github.com/gokrazy/internal`, and the pinned runtime can. The go command makes code in or below a directory named `internal` importable only by code that shares the import path above it, here `github.com/gokrazy/`. The root `go.mod` requires that module as indirect only, at `v0.0.0-20260625065634-6994f9152c44`, and its packages `deviceconfig` and `mbr` are vendored because the vendored packer imports them; no Go file of the root module outside `vendor/` and `third_party/gokrazy/` imports any package of it. The vendored and the module cache copies of `deviceconfig/config.go`, `mbr/mbr.go` and `mbr/bootloader.img` at that version are byte for byte the same." | agrees | `bootcode` declares the packer's first sector once and `TestBootcodePackerSectorMatchesDeviceconfig` reads the vendored source as text; the proof that the re-target function agrees with `Configure` is a known answer the patched runtime module computes |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the `gpt` patch) | "The GPT header the packer writes declares 128 partition entries of 128 bytes each, and the packer fills four of them." | agrees | The patched reader decodes the 128 entries, the first four as today and 124 unused, which both callers already pass over |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (the `gpt` patch reads these fields) | "A primary GPT header is the second sector of a disk and holds the signature `EFI PART` at byte 0, the disk's own ID at byte 56, the first sector of the partition entry array at byte 72, the number of partition entries at byte 80 and the size of one entry at byte 84." | agrees | The patched reader checks that signature and takes the array's sector, the count and the size from those offsets; placement takes the disk's ID from the same header (spec-onie-2). `gptdisk.go` documents the same layout and `Parse` reads these offsets today. Its contract, `standards/uefi/short/uefi-gpt.md`, is source-restricted and holds no row. Quoted under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the shift, step 3) | "The packer takes its first partition's sector from `deviceconfig.DefaultBootPartitionStartLBA`, which is 8192, unless the instance names a device type." | agrees | A shift is a boot partition's first sector minus that constant, which `bootcode` declares once and the test compares (AC-35) |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the shift, step 3) | "Neither `deploy/appliance/ze/config.json` nor `deploy/appliance/docker-host/config.json` names a device type." | agrees | Both images are built with their boot partition at that constant, so every Ze image's shift is measured from it |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-2) | "`mbr.Configure` returns 446 bytes: 432 bytes of boot loader, the absolute sector numbers of the kernel and of the command line as two little-endian 32-bit values at bytes 432 to 439, the four-byte disk signature, and two zero bytes." | agrees | The re-target function adds the shift to those two values and takes and returns the first 440 bytes only |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the two senders of the `mbr` stream) | "`ze appliance push` sends the first 440 bytes of the image as boot code, and `gok update` sends the first 446." | agrees | The patched handler handles both payloads: of the 446 it passes the re-target function the first 440 |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- At boot: the kernel command line carries the boot partition's unique ID.
- At push: the updater receives boot code computed for a whole-disk layout, 440 bytes from `ze appliance push` and 446 from `gok update`.
- At growth: a caller hands `Grow` a disk, its geometry and the persistent partition's entry number.

### Transformation Path
1. The patched `gpt` reader answers every entry the GPT header of a disk declares. `rootdev` compares each of them, on every disk, with the boot ID and records the entry index it matched as the base. The walk does not stop at a match, so with two disks carrying the ID the last one wins, as today.
2. Partition n of Ze is entry base plus n minus 1; the active root is the second or third of the run. The device path of a partition ends in that entry number, because the kernel numbers a GPT partition by the position of its entry, unused entries counted.
3. The update handler (`signedUpdateVerifier.handleMBR` in `signed_update.go`, after signature verification and before `streamRequestTo`) computes the device's shift, its boot partition's first sector minus the packer's first sector (`deviceconfig.DefaultBootPartitionStartLBA`, 8192), and adds it to the two sector numbers of pushed boot code before writing; on a device whose shift is not zero it writes the first 440 bytes only, whatever the payload's length, so the disk signature and the partition records stay; on a whole-disk device it writes what it was sent, as today. `writeUpdateDigest` still hashes the received signed `buf`. Ze's two instances name no device type, so that constant is the first sector of the boot partition in every image Ze builds. Ze's own code may not import `deviceconfig`, so the shift a judgment answers for a run (spec-onie-2) is measured from `internal/core/bootcode`'s declaration of the same value, whose comment names `vendor/github.com/gokrazy/internal/deviceconfig/config.go` `DefaultBootPartitionStartLBA`; `TestBootcodePackerSectorMatchesDeviceconfig` reads that source and fails when the two differ (AC-35). The re-target function of `bootcode` gives the same 440 bytes the patched handler writes for that device; its caller at install writes them to the first sector of a shared disk (the relocated proof, and the ONIE installer of `spec-onie-3-installer.md`).
4. `Grow` takes the entry number of the persistent partition from its caller and extends that entry, refusing as today when any entry lies after it. `Growth.Partition` reports that number and `ResizeInKernel` hands it to the kernel. The entry number, the number in a partition's `partition` file in sysfs and the number `BLKPG_RESIZE_PARTITION` takes are one number. Each caller has the number from one source of its own, and none searches a table for it. No caller grows after an update of a finished install: an update never writes the persistent partition it keeps, so it neither mounts nor grows it (the first row of `on-device-installer.md`, "Design decisions"; C-15 of `spec-appliance-perm-grows-at-install.md`), and a kept partition smaller than its disk is grown by `request system storage grow`:

   | Caller | Where the number comes from |
   |--------|-----------------------------|
   | The PXE and ISO installer (`sysGrowPermTable`), after a whole image written from sector 0 (a first install, a resumed one or an accepted reformat) | the constant `gptdisk.PersistentPartition`: the run is at entry 1 by construction |
   | The ONIE installer of `spec-onie-3-installer.md` | the persistent entry's number in the plan placement returned (spec-onie-2, step 9) |
   | `request system storage grow` on a running device | the partition mounted on `/perm`, from the mount table (`host.Detector` `persistentDevice`), and that partition's `partition` file in sysfs |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Kernel ↔ runtime | `/proc/cmdline`, the on-disk GPT | No |
| Build host ↔ device | the push protocol's `mbr` stream | No |
| Ze ↔ gokrazy runtime | a patch in `third_party/gokrazy/patches/` | No |

### Changed-Wire Census

**Search evidence:** the wires are the on-disk GPT as the runtime and growth read and write it, the 440 bytes of MBR boot code, and the push protocol's `mbr` stream. Scope searched: `internal/core/gptdisk`, `internal/install/disk`, `internal/appliance`, `internal/le/test/qemu`, `third_party/gokrazy/modcache/github.com/gokrazy` and `vendor/github.com/gokrazy` for `partitionPath(`, `rootdev.`, `mbr.Configure`, `update/mbr` and `pushMBRCodeBytes`; the two checked-in gokrazy modules, the vendored gokrazy code and Ze's tree for `gpt.PartitionUUIDs` and `gpt.PartitionEntries`, which have two callers, `rootdev.go` and gokrazy's `mount.go`; every Go file for `PersistentPartition`, which has one reader outside its package, `internal/le/setup/docker/host/perm.go`. Positive control: `update/mbr` in gokrazy `update.go` (reader, routed to `signedUpdateVerifier.handleMBR` in `signed_update.go`), and the `mbr` stream in `cmd_push.go` and `packerupdate.go` (writers). No shell or Python reader was found; `rg` over `*.sh` and `*.py` for `PARTNROFF` and `sgdisk` is owed as a command of phase 1.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| GPT | writer | `internal/core/gptdisk` `Grow` | `grow.go`: `planGrowth` reads `PersistentPartition` today | changed: grows the entry its caller names; a whole-disk caller passes the constant, so the bytes written there are today's |
| GPT | writer | `internal/install/disk/run.go` `runHTTP`, `runISO`, which write the whole image from sector 0 | `run.go` | preserved: a whole-disk install writes the packer's table, with Ze's run at entry 1 |
| GPT | reader | gokrazy `gpt` `readPartitionEntries`, behind `PartitionUUIDs` and `PartitionEntries` | `gpt/gpt.go` | changed by patch: decodes every entry the header declares, which both callers already pass over when unused |
| GPT | reader | gokrazy `rootdev` `findGPTPartUUID` | `rootdev.go` | changed by patch: compares every entry and counts numbers from the match; the last matching disk still wins |
| GPT | reader | gokrazy `mount.go` `mountfs`, from `rootdev.Partition(rootdev.Perm)` | `mount.go` | changed through the `rootdev` patch, with no change to this file |
| GPT | reader | gokrazy `mount.go` `findGPTPartUUID`, serving `deviceForSource` | `mount.go` | changed indirectly through the `gpt` patch: an extra mount can name an entry above 4, and it logs one line per used entry that does not match. No Ze device declares an extra mount |
| GPT | reader | gokrazy `status.go`, which derives the persistent ID from the boot ID | `status.go` | preserved: a run keeps the packer's IDs |
| GPT | reader | `internal/le/setup/docker/host/perm.go` `permPartition` | `perm.go` | preserved: the lab image is the packer's, so the constant keeps its meaning |
| MBR boot code | writer | gokrazy packer `writeMBR` via `mbr.Configure` | `vendor/github.com/gokrazy/internal/mbr/mbr.go` | preserved |
| MBR boot code | writer | gokrazy `signed_update.go` `handleMBR` (`/update/mbr` handler) | `update.go`, `signed_update.go` | changed by patch: re-targets `buf` by the device's shift after signature verification and before `streamRequestTo`, zero on a whole-disk device |
| MBR boot code | writer | `internal/install/disk/run.go`, whose whole-image write carries the image's first sector | `run.go` | preserved: on a whole-disk install the image's boot code is correct as built |
| MBR boot code | writer | the caller of `bootcode`'s re-target function (new), at install on a shared disk | new | new: 440 bytes only, the same bytes the patched handler would write for that device (R-6) |
| MBR boot code | reader | the BIOS, then the boot code itself | outside the repository | preserved |
| push `mbr` stream | writer | `internal/appliance/cmd_push.go` `StreamTo` | `cmd_push.go` | preserved: the build host still sends whole-disk boot code |
| push `mbr` stream | writer | `gok update` (`packerupdate.go`, through `./le build gokrazy update`) | sends 446 bytes | changed on the device side: on a device whose shift is not zero the handler writes the re-targeted first 440 bytes only |
| push `mbr` stream | reader | gokrazy `update.go` `/update/mbr` | `update.go` | changed by patch as above |

### Integration Points
- `rootdev` is called by six files of the runtime's root package (a cited Facts row); all follow the patched lookup with no edit, and phase 2 reads each call again before the patch is written.
- `gptdisk.Grow` is called by the installer's growth step and by `request system storage grow`, both wired by `spec-appliance-perm-grows-at-install`, and by the ONIE installer of `spec-onie-3-installer.md`; each passes the number from its own source (step 4).
- `internal/core/bootcode` is called by the caller that writes re-targeted boot code at install, and gives spec-onie-2 the packer's first sector.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The runtime's six callers keep calling `rootdev`; only `rootdev` and the `gpt` reader are patched |
| No unintended coupling (components stay isolated) | Yes | `bootcode` imports nothing of `github.com/gokrazy/internal`; `host-cmd` changes one argument of its call into the leaf and crosses no process boundary |
| No duplicated functionality (extends existing, does not recreate) | Yes | The re-target function is proven equal to `mbr.Configure` (`TestRetargetMatchesConfigure`) and to the runtime patch's copy (`TestRetargetAgreesWithTheRuntimePatch`) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No wire encoding path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No command, YANG or plugin is added |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The guard reads patches by their stamps, so a new patch is found by its file, not by a list; the two copied constants are each compared with their source |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Checking in `github.com/gokrazy/internal` under the module cache and adding it to the patch guard is all the route needs to carry a `rootdev` diff, and every builddir module whose program links `rootdev` or `gpt` builds from the one patched version | The design judge read the guard: it names one module, and `git ls-files` holds nothing of `gokrazy/internal`. Read on 2026-11-28: four versions in the module cache; the one to patch is read-only; the runtime's `go.mod` requires it; every builddir `go.sum` naming the module names that version alone (a Facts row). A `go.sum` line is not a resolved version, so this is a reading | The route needs more: the `.gitignore` allow-list; the instance pins, where the builddir `go.mod` files carry no `require` on `gokrazy/internal`, so the guard's pin check must read the module graph; Dependabot exclusions. The read-only directory needs the permission change `gokrazy-build-pins.md` names under "Cache permissions". If a builddir module that links `rootdev` or `gpt` resolves another version, that program runs the unpatched lookup: the patch is not written until its pin is moved, and the guard's pin check covers every such module of both instances | Phase 1 lists, for each builddir module of `deploy/appliance/ze` and `deploy/appliance/docker-host`, the version its module graph resolves and whether it links `rootdev` or `gpt`; a command the main thread runs | confirmed |
| A-2 | The two sector numbers sit at fixed offsets in the 440 bytes of boot code, so adding a shift re-targets the code | Read on 2026-11-28: `mbr.Configure` copies the first 432 bytes of the boot loader, then writes the two numbers as little-endian 32-bit values (`bootloaderParams`) at bytes 432 to 439, then the disk signature and two zero bytes | Re-targeting needs the generator and the file sectors read from the FAT instead | Ze's code cannot import `mbr`, so the proof runs through a checked-in known answer: `TestRetargetVectorsAreWhatConfigureReturns`, in the patched runtime module, proves each vector's input is the first 440 bytes `Configure` returns for its two sectors and its expected code those for the two sectors plus the shift; on a mismatch it prints the lines `Configure` gives, from which the file is written by hand and by no generator. `TestRetargetAgreesWithTheRuntimePatch` proves Ze's copy of the file is that copy, and `TestRetargetMatchesConfigure` compares Ze's function with each vector | confirmed |
| A-5 | gokrazy's kexec reboot reloads the kernel through `rootdev` and so follows the patch | Read on 2026-11-28: `kexecReboot` mounts `rootdev.Partition(rootdev.Boot)` and loads `vmlinuz` and `cmdline.txt` from it (a Facts row) | A reboot by kexec loads from the wrong partition | The function was read; the QEMU proof reboots a relocated device | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The patched lookup changes behaviour on a whole-disk device | The existing installer and push proofs fail | The base is entry 1 there, so every number is the same; the existing QEMU proofs are the regression evidence (AC-1 of spec-onie-7) |
| R-2 | A push writes boot code for sector 8192 onto a relocated BIOS device | The device does not boot after a push | The handler re-targets; AC-4 of spec-onie-7 pushes to a relocated device and boots it |
| R-3 | Two disks each hold a partition with the boot ID (a cloned disk) | The runtime picks a different disk than the firmware booted | Today the last matching disk wins; the patch keeps exactly that. This spec does not resolve the collision; it only avoids changing it |
| R-6 | The re-target logic exists twice, in the patched runtime and in Ze's installer, and drifts | The two give different bytes | Both run over one vector file: Ze's function in `TestRetargetMatchesConfigure`, the runtime's in `TestRetargetVectorsAreWhatConfigureReturns`, which also proves the vectors are `Configure`'s, and `TestRetargetAgreesWithTheRuntimePatch` proves the two copies of the file are the same |
| R-8 | An image built before this work is pushed to a relocated device | The pushed runtime looks for the boot ID in the first entry only and stops the boot | Without a confirmed boot the next reboot returns to the previous slot (AC-5 of spec-onie-7). A device that confirmed is recovered by a reinstall through the system before it on the disk (ONIE). `ota-push.md` gains the sentence that a relocated device takes only images built from this work on. No guide page is edited here: the installer that gives an operator a relocated device is `spec-onie-3-installer.md`'s, whose guide page carries the sentence |
| R-11 | The patched `gpt` reader takes an entry count and size from the header of every attached disk, a USB stick included, where the unpatched one read a fixed 1536 bytes | A crafted header makes the runtime allocate or read without bound at boot | The patch checks the signature and reads the array only for entries of exactly 128 bytes and a count from 1 to 128, the limits `gptdisk.Parse` holds, declared again with their source named and compared by `TestGokrazyInternalGPTLimitsMatchGptdisk` (AC-34): 16384 bytes at most. Outside them it answers no entries; such a disk never matches the boot ID, and placement cannot have put Ze on it, because `Parse` refuses the same tables. `TestPartitionUUIDsRefusesAnUnboundedHeader` proves both limits at their boundaries |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A device does not find its root or persistent partition at boot, or does not boot after a push. This reaches every appliance, whole-disk ones included, because the patched lookup runs on all of them |
| How is it reverted? | A commit revert and a rebuilt image for whole-disk devices; a relocated device cannot take an image built before this work (R-8) and is reinstalled through the system before it; a device already bricked needs the ISO or PXE installer |
| Who else touches this path? | `spec-appliance-perm-grows-at-install` (closed in `9b6e1bc6eb`), `spec-onie-3-installer` (the boot code write, growth), anything editing `third_party/gokrazy/patches/`, and the `docker-host` gokrazy instance, the QEMU test guest, which runs the same patched runtime |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A boot ID at entry 6 of a disk the runtime walks | → | patched `gpt` reader and `rootdev` | `TestRootdevFindsABootIDAtAnyEntry` |
| A push to a relocated device | → | the patched `/update/mbr` handler | `TestPushHandlerWritesAtMost440BytesWhenRelocated`; the push leg of `./le test qemu installer-relocated` (spec-onie-7) |
| Growth of the persistent partition of a relocated device | → | `gptdisk.Grow` given the entry number | `TestGrowExtendsTheEntryItIsGiven`; the growth leg of `./le test qemu installer-relocated` (spec-onie-7) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-6 | `Grow` given the entry number of the persistent partition, on a relocated disk larger than the image (entry 6 after two foreign entries) and on a whole disk (entry 4) | The entry it was given extends to the last usable sector, and `Growth.Partition` reports that number. On the relocated device, `request system storage grow` grows the partition mounted on `/perm` (the growth leg of spec-onie-7) | Foreign partitions survive; a disk where an entry lies after the one given is still refused, because growth could overlap what follows |
| AC-10 | The re-target function given whole-disk boot code and a shift of zero | It returns the same 440 bytes | The identity case survives, which is what keeps whole-disk devices unchanged |
| AC-11 | The kernel command line names a boot ID no disk carries | The runtime reports the ID it looked for and that no partition of any disk has it, as the unpatched lookup does when no first entry carries it: `PARTUUID=<id> not found`, then a panic of `findDev` with that error | No silent fallback survives: guessing a disk would mount another system's data |
| AC-16 | `./le build gokrazy update` (446 bytes) to a relocated BIOS device | The first 440 bytes on disk are the re-targeted boot code; the disk signature and the partition records are unchanged; the device boots | The foreign partitions, the disk signature and the partition table survive, as the push contract requires; the first 440 bytes do not, as today |
| AC-19 | A disk whose GPT header declares six used entries, read by the patched `gpt` reader; a header that declares 128 entries of 128 bytes; and a header with no GPT signature, an entry size of 127 or of 129 bytes, or an entry count of 0 or of 129 | The reader answers all six IDs in entry order, and reads the 128-entry table whole, 16384 bytes; for each of the five bad headers it answers no IDs and reads nothing of the disk past the header | A disk the packer wrote still answers its four IDs first, followed by unused entries, so every whole-disk device matches as today |
| AC-34 | The patched `gpt` reader's two limits, its entry size and its entry count, which it declares again because a third-party module cannot import `internal/core/gptdisk`; and a copy of the patched source whose limit differs from `gptdisk.go`'s, one with a limit missing, and one whose comment names no source | `TestGokrazyInternalGPTLimitsMatchGptdisk` passes on the patched module: the two constants equal `gptdisk.go`'s `entryBytes` and `entryCountMax`, and their comment names that file and those two names. For each altered copy it fails and names the value or the comment it found | The copy is the one `ai/rules/principles.md` allows when it cannot be avoided: it names its source and a check compares them |
| AC-35 | Ze's declaration of the packer's first sector in `internal/core/bootcode`, which Ze declares again because its code cannot import `github.com/gokrazy/internal/deviceconfig`; and a copy of the vendored `deviceconfig/config.go` whose `DefaultBootPartitionStartLBA` differs, one without that declaration, and a Ze declaration whose comment names no source | `TestBootcodePackerSectorMatchesDeviceconfig` passes on the tree: the value `vendor/github.com/gokrazy/internal/deviceconfig/config.go` declares for `DefaultBootPartitionStartLBA`, read from its source text, equals `bootcode`'s constant, and the constant's comment names that file and that name. For each altered copy it fails and names the value or the comment it found | The copy is the one `ai/rules/principles.md` allows when it cannot be avoided: it names its source and a check compares them |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPushHandlerWritesAtMost440BytesWhenRelocated` | `update_test.go` of `github.com/gokrazy/gokrazy`, carried in `relative-partitions-update.patch` | AC-16 | |
| `TestGrowRefusesAnEntryThatIsNotLast` | `internal/core/gptdisk/grow_test.go` | AC-6: given entry 6 of a table whose entry 7 lies after it, and given a number the table does not hold, `Grow` refuses before any write | |
| `TestRetargetIsIdentityAtZeroShift` | `internal/core/bootcode/retarget_test.go` | AC-10 | |
| `TestRetargetMatchesConfigure` | `internal/core/bootcode/retarget_test.go` | A-2: for each vector of `internal/core/bootcode/testdata/retarget-vectors.txt`, the function given the vector's input code and shift returns its expected code. The test imports nothing of `github.com/gokrazy/internal` | |
| `TestRetargetVectorsAreWhatConfigureReturns` | `update_test.go` of `github.com/gokrazy/gokrazy`, carried in `relative-partitions-update.patch`, run by the main thread with `go test` in that module's directory under the module cache, an owed command of phase 3 | A-2, R-6: for each vector of the patch's copy of the vector file, the input code is the first 440 bytes `mbr.Configure` returns for the vector's two sectors, the expected code the first 440 for the two sectors plus the shift, and the runtime's own re-target gives the expected code from the input. On a mismatch it fails and prints the lines `Configure` gives | |
| `TestRetargetAgreesWithTheRuntimePatch` | `internal/le/vendorpatch/gokrazy_retarget_test.go` | R-6: the root module cannot import the runtime module, so both tests read one vector file, and this test proves the runtime patch's copy is byte for byte Ze's | |
| `TestBootcodePackerSectorMatchesDeviceconfig` | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` | AC-35: the value of `DefaultBootPartitionStartLBA`, read from the source text of the vendored `deviceconfig/config.go`, equals `bootcode`'s declaration, read from source with its comment, which names that file and that name; its own cases feed it a copy whose value differs, one without the declaration, and a Ze declaration whose comment names no source, and each fails naming what it found | |
| `TestRootdevFindsABootIDAtAnyEntry` | `rootdev_test.go` of `github.com/gokrazy/internal`, carried in `third_party/gokrazy/patches/relative-partitions-rootdev.patch`, run by the main thread with `go test ./rootdev/ ./gpt/` in that module's directory under the module cache, an owed command of phase 2 | AC-2 of spec-onie-7, AC-11: the boot ID at entry 1, at entry 3 and at entry 6, each with the partition numbers counted from it; an ID no disk carries; and two disks carrying the ID, where the last one walked wins (R-3). The patch adds a variable for the two directories the walk reads, the block-device list and the device nodes, so the test points them at disk images it builds | |
| `TestPartitionUUIDsReadsEveryEntryOfTheHeader` | `gpt_test.go` of `github.com/gokrazy/internal`, in the same patch | AC-19: six used entries answered in order from a table the test builds in memory; upstream's `TestPartitionUUIDs` over its snapshot still passes, with unused entries after the four | |
| `TestPartitionUUIDsRefusesAnUnboundedHeader` | `gpt_test.go` of `github.com/gokrazy/internal`, in the same patch | AC-19, R-11: no signature; an entry size of 127 and of 129 bytes; an entry count of 0 and of 129. Each answers no IDs, and the test's disk records that nothing past the header sector was read. A header of 128 entries of 128 bytes, the last valid one, is read whole | |
| `TestGokrazyRuntimeRelativeUpdatePatchApplied`, `TestGokrazyInternalRelativeRootdevPatchApplied` | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` | Each new patch is applied to the checked-in module, as `TestGokrazyRuntimeRebootPatchApplied` proves for the existing one | |
| `TestGokrazyInternalGPTLimitsMatchGptdisk` | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` | AC-34, R-11: the patched reader's two limits, read from the constant declarations of `gpt/gpt.go` in the checked-in module, equal `gptdisk.go`'s `entryBytes` and `entryCountMax`, read from source because they are unexported; the patched constants' comment names that file and those names. Red before phase 2, because the unpatched `gpt.go` declares neither constant; its own cases feed it a copy whose value differs, one with a constant missing, and one whose comment names no source, and each fails naming what it found | |
| `TestGrowExtendsTheEntryItIsGiven` | `internal/core/gptdisk/grow_test.go` | AC-6, step 4: growth of entry 4 and of entry 6, with `Growth.Partition` reporting the number given; at entry 4 the bytes written equal today's | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| entry number given to `Grow` | 1 to the table's entry count, and a used entry | the last used entry | 0 | entry count plus 1 |
| entry size in a GPT header read by the patched `gpt` reader, in bytes | 128 only | 128 | 127 | 129 |
| entry count in a GPT header read by the patched `gpt` reader | 1 to 128 | 128 | 0 | 129 |
| boot-code shift in sectors | 0 to the largest value that keeps both sector numbers in 32 bits | that value | a negative shift | one sector more |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `installer-relocated` | `internal/le/test/qemu/install_relocated.go`, written by `spec-onie-7-relocated-proof.md` | A relocated image boots under BIOS and UEFI, takes a push, test-boots and grows (AC-6, AC-16) | |
| `qemu-relocated` | `test/install/qemu-relocated.ci`, written by `spec-onie-7-relocated-proof.md` | The `.ci` carrier that runs that proof under `./le test functional installer` | |
| `appliance-ota` | `internal/le/test/qemu/install_ota.go` (`./le test qemu appliance-ota`) | The existing manual push proof on a whole-disk device, the regression evidence for AC-1 of spec-onie-7 | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol with a peer.

## Files to Modify
- `internal/core/gptdisk/grow_test.go` - add `TestGrowExtendsTheEntryItIsGiven` and `TestGrowRefusesAnEntryThatIsNotLast` covering entry 6
- `internal/install/disk/run.go` - the two literal 4s (lines 159 and 263) become `gptdisk.PersistentPartition`
- `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` - the guard compares `github.com/gokrazy/internal` too, reverses every patch stamped for a module in inverse application order (`relative-partitions-update.patch`, then `signed-update.patch`, then `reboot-ack.patch`), lists `update_test.go` and `testdata/retarget-vectors.txt` among the files that exist only through a patch, and gains the two sibling tests, `TestGokrazyInternalGPTLimitsMatchGptdisk` (AC-34) and `TestBootcodePackerSectorMatchesDeviceconfig` (AC-35)
- `third_party/gokrazy/modcache/.gitignore` - the second module is checked in
- `docs/architecture/appliance/gokrazy-build-pins.md` - the second module checked in and guarded, the third `gokrazy` patch and the `internal` patch
- `docs/architecture/appliance/ota-push.md` - the device re-targets the boot code by its shift, and a relocated device takes only images built from this work on (R-8)

## Files to Create
- `third_party/gokrazy/patches/relative-partitions-rootdev.patch` - a diff to `github.com/gokrazy/internal`: the `gpt` reader that decodes every entry the header declares, the `rootdev` lookup that counts from the match, and the tests of both
- `third_party/gokrazy/patches/relative-partitions-update.patch` - the update handler's re-targeting on top of `signed-update.patch` (`signed_update.go` `handleMBR`), a diff to `github.com/gokrazy/gokrazy`, with its tests in `update_test.go` and the copy of the vector file under `testdata/`
- `internal/core/bootcode/bootcode.go` - the package comment and the packer's first sector, 8192, declared once in Ze; its comment names `vendor/github.com/gokrazy/internal/deviceconfig/config.go` `DefaultBootPartitionStartLBA` (AC-35)
- `internal/core/bootcode/retarget.go` - re-targeting 440 bytes of boot code by a sector shift, for Ze's installer
- `internal/core/bootcode/testdata/retarget-vectors.txt` - the known answer of A-2: per vector, the two sector numbers, the shift, the input code and the expected code, written by hand from what `TestRetargetVectorsAreWhatConfigureReturns` prints on a mismatch; `relative-partitions-update.patch` carries a byte-for-byte copy
- `internal/le/vendorpatch/gokrazy_retarget_test.go` - the comparison of Ze's vector file with the runtime patch's

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No config and no RPC |
| YANG validation constraints | N-A | Same |
| YANG custom validators | N-A | Same |
| CLI commands/flags | No | `request system storage grow` keeps its grammar; one argument of its call into the leaf changes |
| CLI grammar (keyword before value) | N-A | No command added |
| Editor autocomplete | N-A | No config |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No command output |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | The same disk, the same kernel interfaces |
| Doctor code per problem class | Yes | The runtime's "boot ID not found" is a boot failure before Ze starts, so no doctor check can report it. Growth keeps `doctor-storage-not-grown` |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/installation.md` changes with `spec-onie-3-installer` |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | No | No operator reaches a relocated device yet; R-8's sentence goes on `ota-push.md` (row 12) |
| 7 | Wire format changed? | No | The GPT and boot code formats are unchanged; where Ze's entries sit is on the appliance pages |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | No | |
| 10 | Test infrastructure changed? | No | The guard is a test of `vendorpatch`; the QEMU proof's pages are spec-onie-7's |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `gokrazy-build-pins.md`, `ota-push.md`, as Files to Modify says (`on-device-installer.md` already reflects `Grow`'s entry-number parameter) |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | |

## Design presentation

### What changes

A Ze appliance no longer needs to be first on its disk. Its four partitions are found by counting from its boot partition, wherever that sits in the partition table, so the same image boots, updates and grows whether it owns the disk or follows another system's partitions. A push re-targets the boot code to the device's own position, and growth is told which partition to extend by its caller, which already knows: the installer that has just written a whole disk, the installer that has just placed the run, or the running device that has the partition mounted. An operator of a device that owns its disk sees no change at all.

### Before and after

1. A disk with two foreign partitions followed by Ze's four. Before: the device does not start, because the runtime reads the first four table entries only, compares its boot ID with the first of them, and stops with "PARTUUID=... not found". After: it boots and `show version` answers.
2. `ze-host appliance push lab` to such a device under legacy BIOS. Before: not reachable. After: the push succeeds and the device boots the new image; the same push to a whole-disk device writes the same bytes as today.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Find each of the four partitions by its own unique ID | Four identities to keep in step with the image, where one identity and a count already describe a run the packer always writes together; the kernel's own root lookup uses the count |
| Have the build host compute boot code for the device's offset at push time | The build host would have to learn each device's layout first; the device knows its own offset and the push stays one payload for every device |
| Have `gptdisk` find Ze's run in a table from the boot ID, and have growth extend the fourth of it | No caller has a boot ID to give and lacks the number; a lookup with no caller is a second way to answer a question each caller already answers |
| Make the patched runtime take the first disk that carries the boot ID and log the other | It changes which disk a whole-disk device with a cloned disk boots from, which no part of this work needs |
| Replace the boot code with a boot loader that reads a filesystem | A second boot path beside the image's own, and it needs GRUB or an equivalent, which the pure-Go ruling excludes |

### Documents departed from

1. `docs/architecture/appliance/gokrazy-build-pins.md`, "Why a module cache is checked in". Before: "The patch guard checks both instance pins, verifies each patch's review stamp and target scope, reverses `signed-update.patch` then `reboot-ack.patch`, and compares the complete maintained runtime source and assets with upstream." After: the module cache also checks in `github.com/gokrazy/internal`, the module that holds `rootdev`, and the guard compares both modules with upstream, after reversing every diff stamped for each: three for the runtime module (`relative-partitions-update.patch`, `signed-update.patch` and `reboot-ack.patch`) and one for the second module (`relative-partitions-rootdev.patch`). What an operator sees: nothing. What a maintainer sees: a second upstream module to review at each gokrazy update and a third patch on `github.com/gokrazy/gokrazy`. Checking that module in also checks in its upstream `go.mod`, a second one under `third_party/gokrazy/modcache/`, which GitHub's dependency graph scans as a manifest, so a Dependabot alert can fire on it for a version the image never builds.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Whether the `rootdev` change is also offered upstream to gokrazy | (a) yes, open a pull request once it is proven here, recommended, since the patch file's own header has a line for it; (b) keep it as Ze's patch only | Not needed to design, build or close this spec. It is put to Thomas when the patch is proven here, and a pull request is opened only on his order |

One cited fact is unverified, a row of `on-device-installer.md`, "Facts", and the design rests on it.

| Unverified fact | Page | What settles it | If it is wrong |
|-----------------|------|-----------------|----------------|
| A primary GPT header is the second sector of a disk and holds the signature `EFI PART` at byte 0, the disk's own ID at byte 56, the first sector of the partition entry array at byte 72, the number of partition entries at byte 80 and the size of one entry at byte 84. | `docs/architecture/appliance/on-device-installer.md` | Reading the GPT Header table of the UEFI specification, which uefi.org refused to this session's fetch, and writing it as rows of the source-restricted `standards/uefi/short/uefi-gpt.md`. The offsets were read in the Linux kernel's `gpt_header` structure at tag v7.3; `gptdisk.go` documents the same layout, and `Parse` reads the same offsets today | The patched `gpt` reader and the mark's disk ID read other offsets; the layout tables of `gptdisk.go` and its `Parse` would be wrong with them, on every device |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- `internal/core/bootcode/bootcode.go` and `retarget.go` exist as stubs and `TestRetargetIsIdentityAtZeroShift` / `TestBootcodePackerSectorMatchesDeviceconfig` are red at them
   - Tests: `TestRetargetIsIdentityAtZeroShift`, `TestBootcodePackerSectorMatchesDeviceconfig`
   - Files: `internal/core/bootcode/bootcode.go`, `internal/core/bootcode/retarget.go`
   - Verify: A-1 is settled by reading the producers (A-2 and A-5 are confirmed): the phase lists, for every builddir module of both instances, the version of `github.com/gokrazy/internal` its module graph resolves and whether it links `rootdev` or `gpt`, and the patch is not written while one that links either resolves another version; the census's owed search of shell and Python files is run
2. **Phase: The runtime patch** -- the `gpt` reader decodes every entry the header declares and `rootdev` counts from the match
   - Tests: `TestPartitionUUIDsReadsEveryEntryOfTheHeader`, `TestPartitionUUIDsRefusesAnUnboundedHeader`, `TestRootdevFindsABootIDAtAnyEntry`, `TestGokrazyInternalRelativeRootdevPatchApplied`, `TestGokrazyInternalGPTLimitsMatchGptdisk`
   - Files: `third_party/gokrazy/patches/relative-partitions-rootdev.patch`, `internal/le/vendorpatch/gokrazy_runtime_patch_test.go`, `third_party/gokrazy/modcache/.gitignore`, `docs/architecture/appliance/gokrazy-build-pins.md`
   - Verify: the existing installer proofs still pass (AC-1 of spec-onie-7)
3. **Phase: Boot code** -- the packer's first sector, re-targeting at push (`signed_update.go` `handleMBR`) and at install
   - Tests: the `TestRetarget*` tests, `TestRetargetVectorsAreWhatConfigureReturns` among them, run with `go test` in the runtime module's directory under the module cache, `TestPushHandlerWritesAtMost440BytesWhenRelocated`, `TestGokrazyRuntimeRelativeUpdatePatchApplied`, `TestBootcodePackerSectorMatchesDeviceconfig`
   - Files: `third_party/gokrazy/patches/relative-partitions-update.patch`, `internal/core/bootcode/bootcode.go`, `internal/core/bootcode/retarget.go`, `internal/core/bootcode/testdata/retarget-vectors.txt`, `internal/le/vendorpatch/gokrazy_retarget_test.go`, `docs/architecture/appliance/ota-push.md`
   - Verify: spec-onie-2 waits on `bootcode.go`'s declaration
4. **Phase: The callers of growth** -- replace the two remaining literal `4` calls in `run.go` and add entry-6 unit tests in `grow_test.go` (`grow.go`, `grow_linux.go`, and `storage_grow_linux.go` already landed in `9b6e1bc6eb`)
   - Tests: `TestGrowExtendsTheEntryItIsGiven`, `TestGrowRefusesAnEntryThatIsNotLast`, `./le test unit pkg path ./internal/core/gptdisk ./internal/install/disk`
   - Files: `internal/install/disk/run.go`, `internal/core/gptdisk/grow_test.go`
   - Verify: `rg` for the literal 4 as a partition number in `internal/install/disk` finds none

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | At base 1 and shift 0 every output equals today's, bit for bit; `Grow` given 4 writes the bytes it writes today |
| Data flow | Each caller of `Grow` takes the entry number from exactly one source (the table of step 4), none derives it by arithmetic or a literal, and no caller grows after an update of a finished install |
| Operator errors and doctor codes | The runtime's failure names the ID it searched for |
| Rule: field contract | A push from the new build host to a device running the previous image, and the reverse, both boot |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The runtime patches | `third_party/gokrazy/patches/relative-partitions-rootdev.patch` and `relative-partitions-update.patch` exist and the pin test passes for both modules |
| Growth's entry number | `TestGrowExtendsTheEntryItIsGiven` passes |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Untrusted table in the runtime | The patched `gpt` reader takes the entry count and size from the header of every attached disk. It checks the signature and reads the entry array only for entries of exactly 128 bytes and a count from 1 to 128, 16384 bytes at most, and answers no entries otherwise (R-11, AC-19) |
| Boot ID collision | Unchanged: with two disks carrying the boot ID the last one walked wins (R-3), and `TestRootdevFindsABootIDAtAnyEntry` holds that |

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
| One identity plus a count | Four identities; renumbering | Matches the kernel's own lookup and what the packer writes |
| The device re-targets pushed boot code | The build host computes it per device | The device knows its offset; the push stays uniform |
| A second gokrazy module is checked in and guarded | Reimplementing `rootdev`'s callers in Ze; forking | The lookup is called by six files of the runtime's root package; one patched function is smaller than six changed callers, and a fork is ruled out by the dependency rules |
| `Grow` is given the entry number | `gptdisk` finds the run from a boot ID | Every caller already has the number; a lookup would have no caller |
| The patched runtime keeps last-match-wins across disks | First match wins, both logged | Nothing changes for a device in the field |

## Known Limitations
- A relocated device takes only images built after this work (R-8).
- Two disks that carry the same boot ID are resolved as today, to the last one found (R-3).
- The pull request to gokrazy upstream, if Thomas chooses it, is not part of closing this spec.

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
- [ ] AC-N all demonstrated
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
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- Checked in and patched `github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44` in `third_party/gokrazy/modcache/.gitignore` and `third_party/gokrazy/patches/relative-partitions-rootdev.patch` (`dd32ddcc44`):
  - `gpt/gpt.go` `readPartitionEntries`: reads the primary GPT header signature (`EFI PART`), entry array LBA, entry count, and entry size; bounds entries to `gptEntryBytes = 128` and `gptEntryCountMax = 128` (16384 bytes max), checks `entryArrayLBA < 2` and `entryArrayLBA > math.MaxInt64/gptSectorSize` before seeking, and returns `nil, nil` on invalid headers.
  - `rootdev/rootdev.go` `findGPTPartUUID`, `findDev`, `ActiveRootPartition`, `Partition`: scans every GPT entry returned by `gpt.PartitionUUIDs(f)`, records 1-based `base`, keeps last-matching-disk-wins (R-3), preserves `PARTUUID=<lower> not found` (AC-11), and numbers `Boot`, `Root2`, `Root3`, and `Perm` relative to `base`.
  - Adds `gpt/gpt_test.go` (`TestPartitionUUIDsReadsEveryEntryOfTheHeader`, `TestPartitionUUIDsRefusesAnUnboundedHeader`) and `rootdev/rootdev_test.go` (`TestRootdevFindsABootIDAtAnyEntry`).
- Added `third_party/gokrazy/patches/relative-partitions-update.patch` (`dd32ddcc44`):
  - `signed_update.go` `handleMBR`, `bootPartitionShift`, `retargetMBRCode`: after signature verification and before `streamRequestTo`, shifts both 32-bit LBA fields (offsets 432 and 436) by `entry.FirstLBA - deviceconfig.DefaultBootPartitionStartLBA` on GPT devices, writes only the first 440 bytes when `shift != 0` (leaving bytes 440..511 unchanged), and keeps `writeUpdateDigest` over the received signed `buf`.
  - Adds `update_test.go` (`TestRetargetVectorsAreWhatConfigureReturns`, `TestPushHandlerWritesAtMost440BytesWhenRelocated`) and `testdata/retarget-vectors.txt`.
- Added pure-Go core leaf `internal/core/bootcode` (`dd32ddcc44`): `CodeBytes = 440`, `PackerBootStartLBA = 8192`, `Retarget(code []byte, shift uint64) ([]byte, error)`, `testdata/retarget-vectors.txt`, and `retarget_test.go` (`TestRetargetIsIdentityAtZeroShift`, `TestRetargetRefusesBadInputs`, `TestRetargetMatchesConfigure`).
- Replaced the two remaining literal `4` calls to `partitionPath(disk, 4)` in `internal/install/disk/run.go` (`runHTTP`, `growISOPerm`) with `gptdisk.PersistentPartition` and added entry-4/entry-6 tests (`TestGrowExtendsTheEntryItIsGiven`, `TestGrowRefusesAnEntryThatIsNotLast`) in `internal/core/gptdisk/grow_test.go` (`dd32ddcc44`).
- Extended `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` (`assertRuntimePatchAppliedAfter`, `TestGokrazyRuntimeRelativeUpdatePatchApplied`, `TestGokrazyInternalRelativeRootdevPatchApplied`, `verifyPinnedGokrazyInternal`, `TestGokrazyInternalGPTLimitsMatchGptdisk`, `TestBootcodePackerSectorMatchesDeviceconfig`) and added `internal/le/vendorpatch/gokrazy_retarget_test.go` (`TestRetargetAgreesWithTheRuntimePatch`) (`dd32ddcc44`).
- Existing `gptdisk.Grow`, `sysGrowPermTable`, and `handleStorageGrow` already accepted the caller-supplied entry number from `spec-appliance-perm-grows-at-install` (`9b6e1bc6eb`).

### Bugs Found/Fixed
- None in `dd32ddcc44`; `TestSignedUpdatePatchApplies` was updated to use `assertRuntimePatchAppliedAfter` so it verifies `signed-update.patch` beneath `relative-partitions-update.patch`.

### Documentation Updates
- `docs/architecture/appliance/gokrazy-build-pins.md` (`dd32ddcc44`, section "Why a module cache is checked in"): updated to describe the three `github.com/gokrazy/gokrazy` patches, the checked-in `github.com/gokrazy/internal` module and its `relative-partitions-rootdev.patch`, reverse-order verification in `TestPinnedGokrazyRuntimeMatchesUpstream`, and the three new consistency tests, with source anchors for `relative-partitions-update.patch`, `relative-partitions-rootdev.patch`, `gokrazy_runtime_patch_test.go`, and `gokrazy_retarget_test.go`.
- `docs/architecture/appliance/ota-push.md` (`dd32ddcc44`, section "Decisions", row "Write only the first 440 MBR bytes"): updated to describe `handleMBR` re-targeting on relocated devices, keeping bytes 440..511 unchanged, hashing the received signed payload, `internal/core/bootcode`, and the R-8 requirement that a relocated device takes only images built from this work on.
- Note: `docs/architecture/appliance/ota-push.md` carries unrelated concurrent uncommitted edits in the working tree (RFC 5280 path rules and refused device certificate text); those hunks are excluded from this closure.
- `./le doc check all` ran on 2026-12-21: all checks covering `gokrazy-build-pins.md`, `ota-push.md`, source anchors, hierarchy, and indexes passed; exit 1 due only to pre-existing unrelated `internal/le/cli/catalog/catalog.go` (`show vpn ipsec dataplane policy` row 509 mismatch).

### Deviations from Plan
- The spec's Task prose says AC-6 and AC-16 relocated-device clauses close once `spec-onie-7-relocated-proof` legs pass. Closure is executed now with the landed runtime/bootcode/growth implementation and unit/whole-disk regression proofs; the relocated QEMU proof legs (`installer-relocated` / `test/install/qemu-relocated.ci`) are explicitly recorded under `## Work Not Done` and owned by `plan/post-release/features/spec-onie-7-relocated-proof.md`.
- Surviving risks carried forward from `## Risks & Assumptions`: R-1 (whole-disk regression; covered by existing `installer` and `installer-iso` QEMU proofs), R-2 (push re-targets BIOS boot code on relocated device; unit-tested here, QEMU leg in `spec-onie-7-relocated-proof.md`), R-3 (two disks with same boot ID keep last-match-wins), R-6 (re-target logic duplicated between `bootcode` and `signed_update.go`, pinned by shared `retarget-vectors.txt`), R-8 (pre-work image pushed to relocated device cannot boot; documented on `ota-push.md`), and R-11 (untrusted GPT header bounded to 128-byte entries and 128 entries, 16384 bytes max, verified against `gptdisk.go`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Runtime reads every GPT entry declared by header (bounded) | Done | `third_party/gokrazy/patches/relative-partitions-rootdev.patch` (`gpt/gpt.go` `readPartitionEntries`) | Bounded to `gptEntryBytes = 128` and `gptEntryCountMax = 128` (16384 bytes max) |
| Runtime finds boot ID at any entry and counts 1..4 from match | Done | `third_party/gokrazy/patches/relative-partitions-rootdev.patch` (`rootdev/rootdev.go` `findGPTPartUUID`, `findDev`, `ActiveRootPartition`, `Partition`) | Keeps last-match-wins (R-3) and `PARTUUID=<lower> not found` (AC-11) |
| Push handler re-targets MBR boot code to device offset | Done | `third_party/gokrazy/patches/relative-partitions-update.patch` (`signed_update.go` `handleMBR`, `bootPartitionShift`, `retargetMBRCode`) | Writes first 440 bytes when `shift != 0`; preserves bytes 440..511 and received payload digest |
| Core `bootcode` leaf declares packer sector and re-targets 440 bytes | Done | `internal/core/bootcode/bootcode.go`, `internal/core/bootcode/retarget.go` | Called by `internal/core/gptdisk/place.go` (`findValidRun`) and `internal/install/disk/judge.go` (`updateFromStream`) |
| Growth extends caller-supplied entry number; no literal 4 in installer code | Done | `internal/core/gptdisk/grow.go` (`Grow`, from `9b6e1bc6eb`), `internal/install/disk/run.go` (`runHTTP`, `growISOPerm`) | `git grep -n 'partitionPath(.*, 4)' internal/install/disk/` hits only test files |
| Relocated QEMU boot/push/grow proof legs | Changed | `plan/post-release/features/spec-onie-7-relocated-proof.md` | Recorded under `## Work Not Done` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-6 | Done (unit); QEMU relocated leg in `spec-onie-7` | `TestGrowExtendsTheEntryItIsGiven`, `TestGrowRefusesAnEntryThatIsNotLast` (`internal/core/gptdisk/grow_test.go`) | Entry 4 and entry 6 grow cleanly; non-last/0/-1/129 refused without modifying disk |
| AC-10 | Done | `TestRetargetIsIdentityAtZeroShift` (`internal/core/bootcode/retarget_test.go`) | Exact 440 bytes returned as a fresh copy |
| AC-11 | Done | `TestRootdevFindsABootIDAtAnyEntry/missing-boot-id` (`rootdev/rootdev_test.go` in `relative-partitions-rootdev.patch`) | Panics with `PARTUUID=<lower> not found` (`ok github.com/gokrazy/internal/rootdev 0.045s`) |
| AC-16 | Done (unit); QEMU relocated leg in `spec-onie-7` | `TestPushHandlerWritesAtMost440BytesWhenRelocated` (`update_test.go` in `relative-partitions-update.patch`) | Covers 446-byte `gok update`, 440-byte `ze push`, and whole-disk unchanged; bytes 440..511 preserved; response digest matches received payload |
| AC-19 | Done | `TestPartitionUUIDsReadsEveryEntryOfTheHeader`, `TestPartitionUUIDsRefusesAnUnboundedHeader` (`gpt/gpt_test.go` in `relative-partitions-rootdev.patch`) | 6 used entries, 128x128 boundary (16384 bytes), relocated array LBA 5, and 5 invalid headers (`ok github.com/gokrazy/internal/gpt 0.009s`) |
| AC-34 | Done | `TestGokrazyInternalGPTLimitsMatchGptdisk` (`internal/le/vendorpatch/gokrazy_runtime_patch_test.go`) | Verifies value equality and source comment; mutation subtests fail on drift/missing/no-source |
| AC-35 | Done | `TestBootcodePackerSectorMatchesDeviceconfig` (`internal/le/vendorpatch/gokrazy_runtime_patch_test.go`) | Verifies value equality and source comment; mutation subtests fail on drift/missing/no-source |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestPushHandlerWritesAtMost440BytesWhenRelocated` | Done | `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update_test.go` | Carried in `relative-partitions-update.patch` |
| `TestGrowRefusesAnEntryThatIsNotLast` | Done | `internal/core/gptdisk/grow_test.go` (`TestGrowRefusesAnEntryThatIsNotLast`) | Passed in `job-unit-pkg-dc796ada.log` |
| `TestRetargetIsIdentityAtZeroShift` | Done | `internal/core/bootcode/retarget_test.go` (`TestRetargetIsIdentityAtZeroShift`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestRetargetMatchesConfigure` | Done | `internal/core/bootcode/retarget_test.go` (`TestRetargetMatchesConfigure`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestRetargetVectorsAreWhatConfigureReturns` | Done | `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update_test.go` | Carried in `relative-partitions-update.patch` |
| `TestRetargetAgreesWithTheRuntimePatch` | Done | `internal/le/vendorpatch/gokrazy_retarget_test.go` (`TestRetargetAgreesWithTheRuntimePatch`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestBootcodePackerSectorMatchesDeviceconfig` | Done | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` (`TestBootcodePackerSectorMatchesDeviceconfig`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestRootdevFindsABootIDAtAnyEntry` | Done | `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/rootdev/rootdev_test.go` | Passed (`ok github.com/gokrazy/internal/rootdev 0.045s`) |
| `TestPartitionUUIDsReadsEveryEntryOfTheHeader` | Done | `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/gpt/gpt_test.go` | Passed (`ok github.com/gokrazy/internal/gpt 0.009s`) |
| `TestPartitionUUIDsRefusesAnUnboundedHeader` | Done | `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/gpt/gpt_test.go` | Passed (`ok github.com/gokrazy/internal/gpt 0.009s`) |
| `TestGokrazyRuntimeRelativeUpdatePatchApplied` | Done | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` (`TestGokrazyRuntimeRelativeUpdatePatchApplied`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestGokrazyInternalRelativeRootdevPatchApplied` | Done | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` (`TestGokrazyInternalRelativeRootdevPatchApplied`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestGokrazyInternalGPTLimitsMatchGptdisk` | Done | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` (`TestGokrazyInternalGPTLimitsMatchGptdisk`) | Passed in `job-unit-pkg-c8dcb55d.log` |
| `TestGrowExtendsTheEntryItIsGiven` | Done | `internal/core/gptdisk/grow_test.go` (`TestGrowExtendsTheEntryItIsGiven`) | Passed in `job-unit-pkg-dc796ada.log` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/gptdisk/grow_test.go` | Done | Committed in `dd32ddcc44` |
| `internal/install/disk/run.go` | Done | Committed in `dd32ddcc44` |
| `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` | Done | Committed in `dd32ddcc44` |
| `third_party/gokrazy/modcache/.gitignore` | Done | Committed in `dd32ddcc44` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Done | Committed in `dd32ddcc44` |
| `docs/architecture/appliance/ota-push.md` | Done | Committed in `dd32ddcc44` |
| `third_party/gokrazy/patches/relative-partitions-rootdev.patch` | Done | Committed in `dd32ddcc44` |
| `third_party/gokrazy/patches/relative-partitions-update.patch` | Done | Committed in `dd32ddcc44` |
| `internal/core/bootcode/bootcode.go` | Done | Committed in `dd32ddcc44` |
| `internal/core/bootcode/retarget.go` | Done | Committed in `dd32ddcc44` |
| `internal/core/bootcode/retarget_test.go` | Done | Committed in `dd32ddcc44` |
| `internal/core/bootcode/testdata/retarget-vectors.txt` | Done | Committed in `dd32ddcc44` |
| `internal/le/vendorpatch/gokrazy_retarget_test.go` | Done | Committed in `dd32ddcc44` |
| `third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/**` | Done | Committed in `dd32ddcc44` (checked-in upstream + `relative-partitions-rootdev.patch`) |
| `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/signed_update.go`, `update_test.go`, `testdata/retarget-vectors.txt` | Done | Committed in `dd32ddcc44` |

### Audit Summary
- **Total items:** 41 (6 Task rows, 7 AC rows, 14 TDD rows, 14+ file groups)
- **Done:** 40 (including AC-6/AC-16 unit coverage)
- **Partial:** 0 (relocated QEMU legs moved to `spec-onie-7-relocated-proof.md` in `## Work Not Done`)
- **Skipped:** 0
- **Changed:** 1 (relocated QEMU proof legs tracked in `spec-onie-7-relocated-proof.md`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Running system finds its four partitions relative to the boot partition at any GPT entry | Unit test + patch guard | `relative-partitions-rootdev.patch` (`gpt/gpt.go`, `rootdev/rootdev.go`), `TestRootdevFindsABootIDAtAnyEntry` (bases 1, 3, 6; last-match-wins; missing ID panic), `TestPartitionUUIDsReadsEveryEntryOfTheHeader`, `TestPartitionUUIDsRefusesAnUnboundedHeader`, and `internal/le/vendorpatch` (`ok github.com/ze-software/ze/internal/le/vendorpatch 6.612s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-c8dcb55d.log`) |
| Push re-targets BIOS MBR boot code to device's own offset without touching bytes 440..511 | Unit test + vector agreement | `relative-partitions-update.patch` (`signed_update.go` `handleMBR`), `internal/core/bootcode/retarget.go`, `TestRetargetIsIdentityAtZeroShift`, `TestRetargetMatchesConfigure`, `TestRetargetAgreesWithTheRuntimePatch` (`ok github.com/ze-software/ze/internal/core/bootcode 1.079s`, `ok github.com/ze-software/ze/internal/le/vendorpatch 6.612s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-c8dcb55d.log`), `TestRetargetVectorsAreWhatConfigureReturns`, `TestPushHandlerWritesAtMost440BytesWhenRelocated` |
| Growth extends the caller-supplied entry number (4 whole disk, 6 relocated) and refuses non-last/out-of-range | Unit test | `TestGrowExtendsTheEntryItIsGiven`, `TestGrowRefusesAnEntryThatIsNotLast` (`ok github.com/ze-software/ze/internal/core/gptdisk 20.416s`, `ok github.com/ze-software/ze/internal/core/ext4fs 1.026s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-dc796ada.log`) |
| Whole-disk devices experience no regression | QEMU functional regression proof | `ZE_INSTALL_KERNEL=.../build/kernel/Image ./le test qemu installer` (`INSTALL-QEMU: PASS`, 5m49s) and `./le test qemu installer-iso` (`INSTALL-ISO-QEMU: PASS`, 4m43s) |
| Relocated device end-to-end QEMU boot, push, testboot, and grow | Functional test (owned by sibling spec) | Not run in this spec; owned by `plan/post-release/features/spec-onie-7-relocated-proof.md` (`installer-relocated` / `test/install/qemu-relocated.ci`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Relocated QEMU boot, push, testboot, and grow proof (`installer-relocated` and `test/install/qemu-relocated.ci`) | Proof harness and relocated `.ci` live in the sibling proof spec, which exercises `spec-onie-2`, `spec-onie-4`, `spec-onie-5`, and `spec-onie-6` together | `plan/post-release/features/spec-onie-7-relocated-proof.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/onie-6-relative-runtime-bcddb813-ca39-4193-9717-7e21b01d499e.md` |
| `./le spec review check` | `review_gate: OK (38 code files, clean, hashes match tmp/review/onie-6-relative-runtime-bcddb813-ca39-4193-9717-7e21b01d499e.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, spec-completeness, go-style (7-question pass) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | Run 1 CLEAN (0 BLOCKER, 0 ISSUE). NOTEs: (1) `signed_update.go` `handleMBR` passes empty `bootPartUUID` (shift 0) if `v.bootPartUUIDFn` is nil, though `newSignedUpdateVerifier()` always initializes it to `rootdev.PARTUUID`. (2) Relocated QEMU proof legs are owned by `spec-onie-7-relocated-proof.md`. (3) Unrelated working-tree reds in `./le doc check all` (`internal/le/cli/catalog/catalog.go` row 509), `./le repo check` (10 unrelated exports), `./le test weakened check` (6 unrelated findings), and `./le spec citation check` (6 unrelated dangling refs). | `dd32ddcc44` | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/bootcode/bootcode.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 1137 Dec 21 12:37` |
| `internal/core/bootcode/retarget.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 1539 Dec 21 12:42` |
| `internal/core/bootcode/retarget_test.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 4320 Dec 21 12:50` |
| `internal/core/bootcode/testdata/retarget-vectors.txt` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 5507 Dec 21 12:45` |
| `internal/le/vendorpatch/gokrazy_retarget_test.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 1270 Dec 21 12:43` |
| `third_party/gokrazy/patches/relative-partitions-rootdev.patch` | Yes | `ls -la`: `-rw-rw-rw- 1 thomas thomas 18460 Dec 21 12:41` |
| `third_party/gokrazy/patches/relative-partitions-update.patch` | Yes | `ls -la`: `-rw-rw-rw- 1 thomas thomas 19548 Dec 21 12:47` |
| `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update_test.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 6850 Dec 21 12:45` |
| `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/testdata/retarget-vectors.txt` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 5507 Dec 21 12:45` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-6 | `Grow` extends given entry (4 or 6) and refuses non-last/out-of-range | `ok github.com/ze-software/ze/internal/core/gptdisk 20.416s` (`job-unit-pkg-dc796ada.log`); `git grep -n 'partitionPath(.*, 4)' internal/install/disk/` hits only test files |
| AC-10 | `Retarget` returns identical 440 bytes (fresh copy) at shift 0 | `ok github.com/ze-software/ze/internal/core/bootcode 1.079s` (`job-unit-pkg-c8dcb55d.log`) |
| AC-11 | Missing boot ID panics with `PARTUUID=<lower> not found` | `rootdev/rootdev.go` returns `fmt.Errorf("PARTUUID=%s not found", uuid)` and `findDev` panics; `TestRootdevFindsABootIDAtAnyEntry/missing-boot-id` in `relative-partitions-rootdev.patch` |
| AC-16 | Relocated push writes re-targeted 440 bytes, preserves bytes 440..511 and digest | `signed_update.go` `handleMBR` + `retargetMBRCode`; `TestPushHandlerWritesAtMost440BytesWhenRelocated` and `TestRetargetVectorsAreWhatConfigureReturns` in `relative-partitions-update.patch` |
| AC-19 | Bounded GPT reader handles 6 used entries, 128x128 max, rejects 5 bad headers | `gpt/gpt.go` checks `"EFI PART"`, `entrySize == 128`, `1 <= entryCount <= 128`, `entryArrayLBA >= 2`, `entryArrayLBA <= math.MaxInt64/512`; `TestPartitionUUIDsReadsEveryEntryOfTheHeader` and `TestPartitionUUIDsRefusesAnUnboundedHeader` in `relative-partitions-rootdev.patch` |
| AC-34 | `gpt.go` limits match `gptdisk.go` and name source in comment | `TestGokrazyInternalGPTLimitsMatchGptdisk` in `internal/le/vendorpatch` (`ok 6.612s`, `job-unit-pkg-c8dcb55d.log`) |
| AC-35 | `bootcode.PackerBootStartLBA` matches `deviceconfig.DefaultBootPartitionStartLBA` and names source in comment | `TestBootcodePackerSectorMatchesDeviceconfig` in `internal/le/vendorpatch` (`ok 6.612s`, `job-unit-pkg-c8dcb55d.log`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Boot ID lookup at any GPT entry (`rootdev` + `gpt` patches) | Patch guard in `internal/le/vendorpatch` (`TestPinnedGokrazyRuntimeMatchesUpstream`); whole-disk QEMU `installer` and `installer-iso` passed; relocated `qemu-relocated.ci` owned by `spec-onie-7-relocated-proof.md` | Yes (unit + whole-disk regression; relocated QEMU in `spec-onie-7`) |
| Push handler MBR re-targeting (`signed_update.go` `handleMBR`) | `TestGokrazyRuntimeRelativeUpdatePatchApplied`, `TestRetargetAgreesWithTheRuntimePatch`, `TestPushHandlerWritesAtMost440BytesWhenRelocated`; relocated `qemu-relocated.ci` owned by `spec-onie-7-relocated-proof.md` | Yes (unit + patch guard; relocated QEMU in `spec-onie-7`) |
| `bootcode.PackerBootStartLBA` and `bootcode.Retarget` | Called by `internal/core/gptdisk/place.go` (`findValidRun`) and `internal/install/disk/judge.go` (`updateFromStream`) (`git grep -n "bootcode\.Retarget\|bootcode\.PackerBootStartLBA"`) | Yes |
| Growth by caller-supplied entry number (`gptdisk.Grow`) | `internal/install/disk/run.go` (`runHTTP`, `growISOPerm`) pass `gptdisk.PersistentPartition`; `TestGrowExtendsTheEntryItIsGiven` passed (`job-unit-pkg-dc796ada.log`) | Yes |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44` is checked in and verified by `verifyPinnedGokrazyInternal` in `TestPinnedGokrazyRuntimeMatchesUpstream` (`ok 6.612s`, `job-unit-pkg-c8dcb55d.log`) against `runtime/go.mod` |
| A-2 | confirmed | `mbr.Configure` writes kernel and cmdline LBAs at offsets 432 and 436; `internal/core/bootcode/testdata/retarget-vectors.txt` matches the runtime patch's copy byte-for-byte (`TestRetargetAgreesWithTheRuntimePatch`) and `TestRetargetMatchesConfigure` passed (`ok 1.079s`, `job-unit-pkg-c8dcb55d.log`) |
| A-5 | confirmed | `kexecReboot` in `reboot_amd64.go` mounts `rootdev.Partition(rootdev.Boot)` and loads `vmlinuz`/`cmdline.txt` from it, following the patched `rootdev` lookup |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/appliance/gokrazy-build-pins.md` ("Why a module cache is checked in", departed row) | Updated in `dd32ddcc44` to document the 3 `gokrazy` patches, checked-in `github.com/gokrazy/internal` + `relative-partitions-rootdev.patch`, reverse-order verification, and 3 consistency tests; source anchors resolve | Yes |
| `docs/architecture/appliance/ota-push.md` ("Decisions", "Write only the first 440 MBR bytes", R-8) | Updated in `dd32ddcc44` to document `handleMBR` re-targeting, keeping bytes 440..511 and received payload digest, `internal/core/bootcode`, and R-8 | Yes |
| Categories 1-11, 13-15, 17 (No) | `git grep -n "source: .*bootcode\|source: .*gokrazy_runtime_patch_test\|source: .*gokrazy_retarget_test\|source: .*grow_test\|source: .*internal/install/disk/run\.go" docs/` returned only `gokrazy-build-pins.md`, `iso-installer.md`, `on-device-installer.md`, `doctor-and-health-checks.md`, `docs/guide/appliance.md`, and `docs/guide/ze-install.md` (all consistent); no CLI, config, YANG, RPC, plugin, RFC, or doctor check changed | Yes |
| Security Review Checklist: R-11 bounded GPT header | `gpt/gpt.go` `readPartitionEntries` checks `"EFI PART"`, `entrySize == 128`, `1 <= entryCount <= 128` (16384 bytes max), `entryArrayLBA >= 2`, and `entryArrayLBA <= math.MaxInt64/gptSectorSize` before seeking | Yes |
| Security Review Checklist: R-3 boot ID collision | `rootdev/rootdev.go` `findGPTPartUUID` breaks only the inner entry loop and continues walking all disks so last matching disk wins | Yes |
| Journal sweep (`git status --porcelain plan/journal/`) | Empty output (no uncommitted journal rows) | Yes |

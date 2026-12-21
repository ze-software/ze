# Spec: onie-2 -- Placement lays Ze's run after a disk's existing partitions

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Sharing a disk with other partitions is added platform support; every device installed today owns its whole disk and is unaffected. |
| RFC gaps | LINUX-EXT4-DISK-LAYOUT-Checksums-1, LINUX-EXT4-DISK-LAYOUT-Checksums-2, LINUX-EXT4-DISK-LAYOUT-Super-10, LINUX-EXT4-DISK-LAYOUT-Super-12, LINUX-EXT4-DISK-LAYOUT-Super-16 |
| Depends | `spec-appliance-perm-grows-at-install` phases 4 and 5 (landed and closed on `main`: `permformat` carries `metadata_csum`, `injectZeFS` uses `permformat`, `ext4fs.Superblock` exposes `MetadataCsumFeature`, `gptdisk` `Grow` writes in five synced steps via `tableCopies`, and `Parse` accepts `Table.RewriteInProgress`). This spec adds to `ext4fs.ReadSuperblock` only the check of the checksum type and the checksum, and its known answer is a superblock of that format (Files to Create). Placement writes its table through `tableCopies` (Data Flow step 7). `spec-onie-6-relative-runtime` (landed in `dd32ddcc44`): `internal/core/bootcode` exists with `PackerBootStartLBA = 8192`, from which the judgment measures a run's shift (step 6). The other way round: `spec-onie-4-update-in-place` and `spec-onie-5-stopped-install-recovery` extend this spec's placement, `spec-onie-7-relocated-proof` proves it on QEMU, and `spec-appliance-perm-kept-on-reinstall` calls this spec's judgment, copy and mark builder with `spec-onie-4`'s operations. Order: this spec, `spec-onie-4`, then `spec-appliance-perm-kept-on-reinstall`; `spec-onie-5` and `spec-onie-7` follow `spec-onie-4` |
| Phase | IMPLEMENT |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decision D-4: ONIE must survive a Ze install).

This spec is one of five cut from the former onie-2 on 2026-11-29, one subject each: this one, placement's operations and a first install; `spec-onie-4-update-in-place`, a disk that already holds a Ze run (the update, the persistent partition's judgment, the reformat); `spec-onie-5-stopped-install-recovery.md`, a first install stopped at any write; `spec-onie-6-relative-runtime`, the gokrazy runtime, the boot code and growth's entry number; `spec-onie-7-relocated-proof.md`, the QEMU proof. AC, test, risk, assumption and choice ids are those of the former spec, and Data Flow keeps its step numbers 5 to 10: steps 1 to 4 are spec-onie-6's, step 8 is spec-onie-4's, and the parts of steps 5, 7 and 8 that recover a stopped install are spec-onie-5's.

## Task

A Ze appliance must be able to live on a disk that already holds other partitions in front of it. On an ONIE switch the first GPT entries and the first sectors belong to ONIE and to the vendor's diagnostics, and Thomas ruled that both survive a Ze install (D-4). Their partitions are never rewritten; the 440 bytes of boot code in the first sector are the one shared thing, and who owns them is `spec-onie-3-installer.md`'s subject.

This spec provides the one function that lays an image's four partitions (boot, root A, root B, persistent) as a run of four consecutive GPT entries after the existing entries of a disk. It contains no ONIE code and knows no installer: every Ze installer, ISO, PXE and ONIE, installs this layout and updates a finished install in place (two rows of `on-device-installer.md`, "Design decisions", of 2026-11-29). The ONIE installer calls the placing operation and the copy. The ISO and PXE installers call, in `spec-appliance-perm-kept-on-reinstall`, the judgment of the disk, made before any byte of the image is read, the copy of an update plan, fed by the image as a stream read once, in order, and the builder of the in-progress mark, for the whole image they write on a disk with no finished install; wiring them is that spec's work.

Placement is six operations of `gptdisk` ("Placement's operations"). This spec writes the contract of all six, the judgment of what a disk's table holds, and the first install: on a disk with no Ze it appends the four partitions after the highest used entry and sector; on a disk where ONIE's uninstall left Ze's boot partition alone, it drops that entry, whatever its size, and lays the run from its first sector at its entry number. A first install writes an in-progress mark into the one sector that will hold the persistent partition's ext4 superblock before it writes the table, and the copy writes the image's superblock sector last, so a superblock there that carries `metadata_csum` and passes its checksum (Thomas's decision on `on-device-installer.md`) means every other part of the copy reached the disk. This spec adds that checksum check to `ext4fs.ReadSuperblock`, and refuses an image whose persistent superblock does not prove itself whole and an image whose boot partition lacks the packer's root argument.

A disk that already holds a run, and what happens to its persistent partition, is `spec-onie-4-update-in-place`. A first install stopped at any write and run again is `spec-onie-5-stopped-install-recovery.md`. A disk where a gokrazy ID sits outside a whole run that is last on the disk by sector, and is not such a lone boot partition, is refused before any write: appending there would leave two partitions with one ID.

The clause of AC-25 that the device boots is proven by the uninstalled leg of `spec-onie-7-relocated-proof.md`, so this spec closes once that leg passed.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `internal/core/README.md`, `internal/appliance/README.md`
  → Constraint: a core package is a library with no config lifecycle and no registry side effect, and imports nothing upward.
- [ ] `docs/architecture/appliance/on-device-installer.md`
  → Constraint: `internal/core/gptdisk` is the one reader of a GPT, and `Grow`'s writer (`tableCopies`) is its one table writer, writing in five synced steps: the backup, a primary header that points at the backup's entry array, the primary's own entry array at sector 2, a primary header that points at sector 2, then the stale backup zeroed.
  → Decision: every Ze installer installs the A/B layout and updates a finished install in place; the persistent partition carries `metadata_csum` ("Design decisions", rows of 2026-11-28 and 2026-11-29).
- [ ] `docs/architecture/appliance/onie-installer.md`, "Design decisions" and "Facts"
  → Decision: ONIE survives a Ze install (D-4).
- [ ] `standards/linux/short/linux-ext4-disk-layout.md`, `standards/onie/short/onie-nos-interface.md`
  → Constraint: the superblock's place, magic number, feature bit, checksum type and checksum; a NOS must not remove or modify a diagnostics partition or ONIE-BOOT.

**Key insights:**
- The judgment reads only the disk; the placing operation adds only what needs the image, so a caller that judges a disk and then places on it gets one answer from both.
- A completed install is read from the disk, never from the caller: the mark is something only placement writes, and the last write replaces it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/gptdisk/gptdisk.go`, `grow.go` - `Table` keeps the header sector as read, which holds the disk's own ID, and exposes neither that ID nor an entry's name. `Parse` reads the primary only, through `parseAt`, which validates a header at any sector, accepts the one intermediate primary pointing at the backup's entry array (`Table.RewriteInProgress`), and refuses entries that are not 128 bytes (`entryBytes`), a count of zero or above 128 (`entryCountMax`). `grow.go` already implements the five-step synced writer via `tableCopies` (`copiesOf`, `writeBackup`, `writePrimary`, `writePrimaryEntries`, `writePrimaryHeader`, `clearStaleBackup`, and `RewritePrimaryFromBackup`), called by `growthPlan.apply`. `ErrInvalidTable` and `ErrUnsupportedDisk` are sentinels answered wrapped with `%w`; the package has no error type that carries values.
- [ ] `internal/core/ext4fs/superblock.go` - `ReadSuperblock` reads 1024 bytes at offset 1024, tests the magic number at byte 56 (`magicOffset`) first and answers `ErrNotExt4` without it, and already exposes `MetadataCsumFeature` (`ROCompatMetadataCsum = 0x0400`), `GDTCsumFeature`, `MountOpts`, `ProjectQuotaInum`, `ReservedGDTBlocks`, `JournalInum`, `DescSize`, `InodeSize`, `InodesCount`, `BlocksPerGroup`, `InodesPerGroup`, `FeatureCompat`, `FeatureIncompat`, and `FeatureROCompat`; it reads neither `s_checksum` nor `s_checksum_type`, so a superblock that carries `metadata_csum` is answered whatever its checksum holds.
- [ ] `internal/core/bootcode/bootcode.go` - already landed (`spec-onie-6-relative-runtime`, `dd32ddcc44`), declaring `CodeBytes = 440` and `PackerBootStartLBA = 8192`.
- [ ] `internal/thirdparty/fat/reader.go` - Ze's copy of gokrazy's FAT16 package; `Reader.Extents` answers where a file lies in a filesystem whose files are not fragmented, as the packer lays them.
- [ ] `vendor/github.com/gokrazy/tools/internal/packer/write.go`, `vendor/github.com/gokrazy/tools/packer/packer.go` - `writeCmdline` writes `root=PARTUUID=<boot ID>/PARTNROFF=1` into `/cmdline.txt` and the `options` line of `/loader/entries/gokrazy.conf`; the header declares 128 entries of 128 bytes, four used.
- [ ] `internal/appliance/diskverify.go` - `extractPartition` and `writePartition` read and write a whole partition of an image file by path; one caller, `injectZeFS`.
- [ ] `internal/core/opererr/opererr.go` - `Wrap` keeps a cause, so `errors.As` reaches a typed error under an operator error; placement calls neither `New` nor `Wrap`.
- [ ] `internal/test/gptfixture`, `internal/test/ext4fixture` - the packer's four-entry layout; `PermFormat` and its accessors, Linux-only and present only in a guest run.

**Behavior to preserve:**
- The image the builder writes is unchanged: entries 1 to 4 from sector 8192.
- `ReadSuperblock` answers a superblock without `metadata_csum` as today, so `projquota` keeps reading filesystems formatted before the feature.

**Behavior to change:**
- `gptdisk` judges a disk's table and lays an image's run after existing entries, or over a lone boot partition an uninstall left.
- `ReadSuperblock` refuses a superblock with `metadata_csum` whose checksum type or checksum is wrong.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The GPT reader and grower | `internal/core/gptdisk` `Parse`, `parseAt`, `Table`, `tableCopies`, `copiesOf`, `clearStaleBackup`, `growthPlan.apply`, `writeSectors` | Reads a primary table (accepting `RewriteInProgress`) and grows entry N in five synced steps through `tableCopies` | extends: placement writes its table through `tableCopies` (and `clearStaleBackup`), extended and not copied, so the package keeps one table writer (`ai/rules/no-layering.md`). Placement's append writes all five steps; the other two calls are `spec-onie-5`'s. `tableCopies.header` and `writeSectors` are reused as they are. The judgment reads the backup with `parseAt` at the disk's last sector, where that writer puts it. `Table` exposes the disk's ID and `Entry` keeps the name `Parse` reads. Nothing looks a run up from a boot ID: no caller needs it |
| The ext4 superblock reader | `internal/core/ext4fs` `ReadSuperblock`, `ErrNotExt4`, `Superblock` | Reads the superblock, tests the magic number, answers block size, block count, inode geometry, feature sets (including `MetadataCsumFeature` and `GDTCsumFeature`), mount options, and quota inode; reads no checksum | extends: when `metadata_csum` (`ROCompatMetadataCsum`, bit 0x400 of the field at 0x64) is set, `ReadSuperblock` checks, right after the magic number and the feature field and before it uses or judges any other field, that the checksum type at 0x175 is 1, crc32c, and that the checksum at 0x3FC equals the crc32c the kernel computes over bytes 0 to 0x3FB, seeded with all ones. When either differs it answers a new sentinel wrapped with the two values, and no superblock. A superblock without the feature is answered as today; placement, not `ext4fs`, requires the feature. No field and no formatter is added here |
| The GPT leaf's errors | `gptdisk` `ErrInvalidTable`, `ErrUnsupportedDisk` | Sentinels tested with `errors.Is` | extends: a call with no reformat answer or no boot partition type is refused before any read with a new sentinel, wrapped with the missing input; a sector size other than 512 answers `ErrUnsupportedDisk` wrapped with the size, as `Grow` does. The typed refusal of a persistent partition and the other sentinels are spec-onie-4's |
| The build-side partition copy | `internal/appliance/diskverify.go` `extractPartition`, `writePartition` | Reads and writes a whole partition of an image file by path, on the build host | does not apply: a core leaf cannot import the build-host package; they hold every partition in memory, where the copy holds only the boot partition and streams the rest; and they have no order and no sync, which are the content of the copy. `on-device-installer.md` says build-time and on-device writing are different mechanisms |
| Ze's FAT reader | `internal/thirdparty/fat` `Reader.Extents` | Answers where a file lies in a FAT filesystem | extends by use: `internal/core/bootcode` `rootarg.go` finds the two command-line files with it, so no dependency is added. `dockerLabImageBoot` (`internal/le/test/qemu`) reads the same argument for QEMU and is not reused: shipped code never imports le |
| GPT test fixture | `internal/test/gptfixture` `Appliance` | Writes the packer's four-entry layout | extends: gains a layout with foreign entries before Ze's run |
| ext4 test fixtures | `internal/test/ext4fixture` `Make`, `PermFormat` | Formats three 256 MiB filesystems of the persistent format (with `metadata_csum`), present only in a guest run | extends by use: the known answer of `TestReadSuperblockVerifiesTheChecksum` is the 1024 bytes at byte 1024 of `PermFormat`, made by `Make` and checked in (Files to Create), because a host unit test cannot read the fixture. The `TestPlace*` images are `gptfixture` layouts whose persistent partition holds that superblock at byte 1024 and zeros elsewhere. No fixture maker is added |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | Placement extends `gptdisk`, the existing GPT leaf, and its writer; the superblock check extends `ext4fs` |
| `docs/architecture/appliance/on-device-installer.md` | Decisions | `// Design:` page of `gptdisk.go`, `grow.go`, `gptfixture.go`; a page this spec modifies | "`internal/core/gptdisk` is the one reader of a GPT" | agrees | Placement reads every table through `Parse` and `parseAt` and writes through `Grow`'s one writer; the page gains placement's six operations, the mark's field table and the lone boot partition. Growth's entry number, the page's `departs` row, is spec-onie-6's |
| `docs/architecture/testing/qemu-integration.md` | Writing Integration Tests | anchored to `gptfixture.go` | "The integration tests of `internal/core/gptdisk` need the fixture as the persistent partition of a partitioned disk" | agrees | The fixture's new layout puts foreign entries before Ze's run; the guest tests that attach such a disk are spec-onie-5's, and this spec's tests are host unit tests over the layout |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept. Thomas made this decision on 2026-11-28 for an installer that places Ze beside other partitions (the ONIE installer), and widened it on 2026-11-29 to every Ze installer. In his words (voice-transcribed), asked what a second ONIE install does to the Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", and of an install that wipes the configuration, that keeping it "is the basis of all router configuration". On 2026-11-29: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | This spec writes the persistent partition only where no install completed: on a disk with no run, and over a lone boot partition that holds no configuration. It removes no entry but that lone boot partition's and takes no input that says whether an earlier install completed. The update of a finished install and its full verdict are `spec-onie-4-update-in-place`'s |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. In Thomas's words (voice-transcribed): "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | Placement lays only that layout: the image's four partitions, in the packer's order and of the image's sizes. It takes no input that chooses another layout, serves any installer, and places nothing on another distribution's root filesystem |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. In Thomas's words (voice-transcribed): "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine"." | agrees | The placing operation takes the answer as an input of every call, one value of two, and refuses a call without one before any read (step 5); the judgment takes none. A first install reformats nothing an operator configured. What the answer does to a persistent partition that cannot be used is `spec-onie-4-update-in-place`'s, with its full verdict |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option." | agrees | `ReadSuperblock` checks the checksum type and the checksum of a superblock with the feature, and placement reads a superblock as whole only with the feature and a matching checksum, never by its magic number alone. It refuses an image whose persistent superblock lacks the feature or fails its checksum for every plan that writes the persistent partition (step 5), and the copy writes the sector that holds the magic number last, after the sector that holds the checksum (step 9). No witness sector is written. The formatters are phase 4 of `spec-appliance-perm-grows-at-install`'s; every tear of the last write is judged in `spec-onie-5-stopped-install-recovery.md` |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write" | agrees | Placement writes its table through `Grow`'s writer (`tableCopies`), all five steps for the append of a first install, so it has no order of its own and needs no `gpt` boot option |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image build on the build host (mkfs.ext4, tune2fs, and required e2fsck from internal/appliance/permformat), never formatted on first boot by the device. Subsequent install and update detection, growth, and ze doctor operate on that build-formatted partition. Thomas approved option (a) on 2026-12-20: "(Recommended) Format /perm at image build (implement spec-appliance-perm-format.md as designed, then close spec-appliance-perm-grows-at-install.md)"." | agrees | Placement writes the build-formatted persistent partition from the image and refuses any image whose persistent superblock lacks `metadata_csum` or fails its checksum; no on-device formatter is added |
| `docs/architecture/appliance/onie-installer.md` | Design decisions | decision of 2026-11-28 (D-4 of the umbrella, this set's parent decision) | "ONIE survives a Ze install. Ze installs beside ONIE and the vendor's diagnostics partition, and a Ze command boots the switch back into ONIE." | agrees | Placement appends Ze's four partitions after the existing entries, by number and by sector, and removes and changes no entry but a lone Ze boot partition's, so ONIE's entries and a diagnostics partition's stay byte for byte. ONIE's own EFI system partition, of the same type as Ze's boot partition, is never taken for a lone boot partition: ONIE-BOOT starts at the sector after its last and holds the entry number after its own (step 6). The finished table is a standard GPT that any reader reads (AC-2 of spec-onie-7). The verdict leans on two unverified rows quoted under "Choices for Thomas": that ONIE keeps working beside that layout, and that under legacy BIOS the boot code in the first sector decides which system starts, which placement never writes. The stops of the table write are `spec-onie-5-stopped-install-recovery.md`'s; the command that boots back into ONIE is `spec-onie-3-installer.md`'s |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (what lies in front of Ze's run) | "On a BIOS machine with a GPT disk, ONIE's own installer creates GRUB-BOOT as partition 1 (2 MiB) and ONIE-BOOT as partition 2 (128 MiB)." | agrees | Ze's run starts at entry 3 or later there, so nothing may assume entries 1 to 4 or sector 8192 |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (what lies in front of Ze's run) | "On a UEFI machine, ONIE's own installer creates the EFI system partition as partition 1 (256 MiB, from sector 2048) and ONIE-BOOT as partition 2 (128 MiB)." | agrees | The same under UEFI; Ze's boot partition is then a second system partition that is not the first entry |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (renumbering the table, set aside) | "ONIE's design specification says an ONIE compliant NOS must not remove or modify a diagnostics partition: on a GPT disk, one whose GPT partition name ends in `-DIAG`, whose GPT `system partition` attribute bit (bit 0) is set, and whose file system label is that same name; on an MSDOS disk, one whose file system label ends in `-DIAG`." | agrees | Placement changes no entry that exists, whatever its name, attribute bits or label, so it reads none of the three. Placement writes no MSDOS table: a disk without a GPT is refused (AC-9, spec-onie-5) |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | a contract obligation the design rests on (a diagnostics partition) | "[ONIE-NOS-INTERFACE-x-2] [MUST NOT] An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements. (§x; x86_nos_interface.rst, GPT Partition Table and MSDOS Partition Table; x86_uefi.rst, HDOS Disk Partitioning)" | agrees | Placement removes and changes no entry but a lone Ze boot partition's, which carries gokrazy's prefix, and writes only inside free sectors it validated, a run it recognised as Ze's, or that lone boot partition. The function that appends entries carries the comment `// ONIE-NOS-INTERFACE: "An ONIE compliant NOS must *not* remove or modify partitions that meet the above requirements."`; `TestPlaceAfterForeignPartitions` carries `RFC requirement: ONIE-NOS-INTERFACE-x-2 positive` and `TestPlaceRefusesWithoutRoom` `negative`. The row is a gap owned by `spec-onie-3-installer.md`; this spec owns the placement half (Files to Modify) |
| `standards/onie/short/onie-nos-interface.md` | Compliance Checklist | a contract obligation the D-4 row rests on (ONIE-BOOT is never written) | "[ONIE-NOS-INTERFACE-x-4] [MUST] ONIE **owns** everything in ``/dev/sda2``. As long as the NOS installer leaves ``/dev/sda2`` intact, we are good. (§x; x86_boot_loader.rst, Initial ONIE Install)" | agrees | ONIE-BOOT is entry 2 of the disk ONIE lays out and carries no gokrazy prefix, so it is foreign to every test of step 6 and no write of placement lands in it. `TestPlaceAfterForeignPartitions` lays ONIE-BOOT with its type GUID as entry 2, asserts its entry and sectors byte for byte, and carries `RFC requirement: ONIE-NOS-INTERFACE-x-4 positive`; `TestPlaceRefusesWithoutRoom` carries it `negative`. The claim names the placement only; the gap half stays `spec-onie-3-installer.md`'s |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the foreign entries of the tests) | "ONIE recognizes GRUB-BOOT by the GPT type GUID 21686148-6449-6E6F-744E-656564454649 and its EFI system partition by C12A7328-F81F-11D2-BA4B-00A0C93EC93B, and formats ONIE-BOOT as ext4 (`onie_boot_fs_type="ext4"`)." | agrees | The tests' foreign entries carry these types |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the ONIE-BOOT entry of `TestPlaceAfterForeignPartitions`) | "The ONIE-BOOT partition carries the GPT type GUID 7412F7D5-A156-4B13-81DC-867174929325 and the label `ONIE-BOOT`, and ONIE mounts it on `/mnt/onie-boot`. ONIE's own installer writes that label in two places: as the GPT partition name of the entry (`sgdisk --change-name`, in `create_gpt_partition`), and as the volume label of the ext4 filesystem it makes on the partition (`mkfs.$onie_boot_fs_type -Fq -L $onie_boot_label`, in `install_image`). An MSDOS disk has no partition name, so there the label is the filesystem's alone." | agrees | The test's ONIE-BOOT entry carries that type and name, so the x-4 tag tests the entry as ONIE writes it |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the boot partition type, an input placement writes; `spec-onie-3-installer.md` C-24) | "systemd's Boot Loader Specification at v250 identifies the Extended Boot Loader partition by the GPT type GUID BC13C2FF-59E6-4262-A352-B275FD6F7172, and says that a boot loader entry may reference only kernels and EFI programs that reside on the same file system as the entry." | agrees | The boot entry's type is an input of the placing operation, EFI System or Extended Boot Loader, so either answer of C-24 needs no change here, and the lone boot partition test matches both types |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the lone boot partition, AC-25) | "ONIE's uninstall first takes the boot path back (its boot entry first under UEFI, its GRUB reinstalled under BIOS), then overwrites and deletes every partition of ONIE's disk except, on x86-64, those whose GPT type is EFI System, GRUB-BOOT or ONIE-BOOT, and a partition named `-DIAG` whose attribute bit 0 is set." | agrees | After an uninstall the disk holds ONIE's partitions, a diagnostics partition if one exists, and every EFI System typed partition; placement takes that disk |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (the lone boot partition, AC-25) | "The boot partition of an appliance image carries the EFI System type GUID, so ONIE's uninstall keeps it and deletes the image's two root slots and its persistent partition." | agrees | That is the lone boot partition placement recognises and drops. An Extended Boot Loader typed boot partition is not kept by the uninstall; the test matches it anyway, so either answer of C-24 needs no change |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact the design rests on (ONIE's EFI system partition is never a lone boot partition) | "On a UEFI machine, ONIE's own installer starts ONIE-BOOT at the first sector after the EFI system partition: `onie_boot_start` is `uefi_esp_start` plus `uefi_esp_size`." | agrees | ONIE's EFI system partition is followed by ONIE-BOOT by sector and by entry number, so it is never last by sector and never has the three numbers after it unused |
| `docs/architecture/appliance/onie-installer.md` | Facts | a fact named by risk R-15, on which the design does not rest | "ONIE's EFI system partition holds a default loader under `EFI/BOOT`, so a boot entry of another system that names the default loader path is not one ONIE's uninstall deletes." | agrees | Whether Ze's firmware boot entry outlives an uninstall. Placement drops the lone boot partition and lays a run with the image's IDs either way; the firmware entry is `spec-onie-3-installer.md`'s. Unverified, quoted under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the D-4 row leans on (the layout placement leaves beside ONIE) | "ONIE keeps working when a NOS leaves GRUB-BOOT, ONIE-BOOT and the EFI system partition in place and adds its own partitions after them." | agrees | Placement leaves exactly that layout (steps 7 and 10). No step, AC or test of placement changes with it; if it is wrong no placement that keeps ONIE's partitions keeps ONIE working. Quoted under "Choices for Thomas" |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the D-4 row leans on (which system starts on a BIOS switch) | "Under legacy BIOS the firmware runs the boot code in the first sector of the boot disk, so whichever of ONIE's and Ze's boot code sits in those 440 bytes is the system that starts, with no menu between the two." | agrees | Placement never writes the first sector: the copy answers the image's boot code for its caller to re-target and write last (step 9). So while placement runs the first sector holds ONIE's code. Quoted under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (placement) | "The packer lays its four partitions one after another from the first partition's sector: boot (100 MiB), root A and root B (500 MiB each), then the persistent partition, which takes the rest of the disk." | agrees | Placement lays the same four, in the same order and of the image's sizes, after the highest used sector; the built image is unchanged |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (how a run is recognised, step 6; R-7) | "The packer gives every partition of an image a unique ID made of the fixed prefix `60c24cc1-f3f9-427a-8199`, then the FNV-32a hash of the image's hostname as eight hexadecimal digits, two zeros, and the partition number as two hexadecimal digits." | agrees | A run is four consecutive entries whose IDs carry that prefix, share one host part and end in 01 to 04. Every disk installed from one image carries the same four IDs, which is why the mark names the disk by the disk's own ID and carries no partition ID (step 7) |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the root argument an image must hold, step 5) | "The packer writes the image's root as the argument `root=PARTUUID=<the boot partition's unique ID>/PARTNROFF=1`, in `/cmdline.txt` and in the `options` line of `/loader/entries/gokrazy.conf`, both in the boot filesystem, and writes that ID in no other file of the image." | agrees | Placement refuses an image whose boot filesystem does not hold exactly one such argument in each file (AC-24); the two byte ranges it finds are where spec-onie-4's update writes the run's boot ID |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the FAT reader row) | "gokrazy's own FAT package, `github.com/gokrazy/internal/fat`, is what the pinned runtime's `modifyCmdline` reads the boot filesystem with and what the packer's `writeMBR` reads the image's boot filesystem with: each calls `fat.NewReader`." | agrees | `internal/core/bootcode` finds the two command-line files the way both gokrazy functions do, through Ze's copy of that package |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (build-time `metadata_csum` format) | "The format `permformat` declares for the persistent partition carries `metadata_csum` (never `uninit_bg`): the feature list it gives `mkfs.ext4` starts with `none` and names `metadata_csum`, and `VerifySuperblock` refuses `RO_COMPAT_GDT_CSUM` beside `RO_COMPAT_METADATA_CSUM`." | agrees | Freshly built images already carry `metadata_csum` (with `uninit_bg` refused); this spec adds checksum verification to `ReadSuperblock` and edits no formatter |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (all three formatters use `permformat`) | "All three places in Ze's Go code that format a persistent partition derive their arguments from `permformat.FormatArgs` and `permformat.QuotaStepArgs`: `injectZeFS`, `formatPerm`, and `ext4fixture.Make`. Neither image formatter passes `^metadata_csum` or skips an existing superblock." | agrees | Every formatter already produces `metadata_csum` images, so placement's requirement on the image's persistent superblock accepts freshly built images without changing any formatter |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the checksum `ext4fs` computes) | "The Linux kernel computes the checksum of an ext4 superblock with `crc32c`, seeded with all ones, over the bytes of the superblock that come before `s_checksum`; `metadata_csum` is the read-only compatible feature bit 0x0400. At mount it refuses a superblock whose stored checksum differs from the one it computes, with `EFSBADCRC` and the message "invalid superblock checksum", and one whose checksum type is not crc32c, with `EINVAL`." | agrees | `ReadSuperblock` computes the same checksum over the same bytes and refuses what the kernel refuses; its known-answer test reads a superblock `mkfs.ext4` wrote, so a difference in how the checksum is finished shows there |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the kernels the checksum needs) | "The kernel's `config EXT4_FS` selects `CRC16` and `CRC32`. `deploy/kernel/runtime/kernel.config` and `deploy/kernel/installer/kernel.config` each set `CONFIG_EXT4_FS=y`, and the `kernel.require` beside each names `CONFIG_EXT4_FS`. The emitted configuration of the arm64 runtime kernel holds `CONFIG_EXT4_FS=y` and `CONFIG_CRC32=y`." | agrees | The runtime kernel mounts a filesystem with `metadata_csum`; `ext4fs` computes the checksum in Go, so placement needs no kernel |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact the design rests on (the kernels the checksum needs, on amd64) | "The emitted configuration of the amd64 runtime kernel cached on the Linux server holds `CONFIG_BLK_DEV_LOOP=y`, `CONFIG_BLK_DEV_NVME=y`, `CONFIG_BLK_DEV_SD=y`, `CONFIG_SATA_AHCI=y`, `CONFIG_IGC=m`, `CONFIG_EXT4_FS=y`, `CONFIG_QUOTA=y`, `CONFIG_QFMT_V2=y`, `CONFIG_QUOTACTL=y` and `CONFIG_CRC32=y`, and records `# CONFIG_IXGBE is not set`." | agrees | The amd64 runtime kernel the two Dell switches boot builds in ext4 and `CONFIG_CRC32` |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the kernels the checksum needs) | "At v7.3 ext4 computes its metadata checksums with the kernel's CRC library, not the crypto API: `ext4_chksum` returns `crc32c(crc, address, length)`. `CONFIG_CRC32` builds that library: its help names the functions of `<linux/crc32.h>` and `<linux/crc32c.h>`, and the library's Makefile builds `crc32.o` under that option. `config EXT4_FS` selects `CRC32` and no crypto option, so a kernel with `CONFIG_EXT4_FS` set needs no other option for ext4's checksums." | agrees | Neither this set nor `spec-appliance-perm-grows-at-install` adds a kernel option for the checksum |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (where the mark lies, step 7) | "[LINUX-EXT4-DISK-LAYOUT-Layout-1] [MUST] The superblock will start at offset 1024 bytes, whichever block that happens to be (usually 0). (§Layout)" | agrees | Byte 1024 is the first byte of the partition's third sector, the one the mark occupies and the last write replaces. Placement's read of that sector carries `// LINUX-EXT4-DISK-LAYOUT Section Layout: "The superblock will start at offset 1024 bytes, whichever block that happens to be (usually 0)."`; `TestPlaceMarkIsNeverASuperblock` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Layout-1` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (a mark is never a superblock, step 7) | "[LINUX-EXT4-DISK-LAYOUT-Super-6] [MUST] 0x38 - __le16 - s_magic - Magic signature, 0xEF53 (§Super Block)" | agrees | Offset 0x38 is bytes 56 and 57 of the third sector; both marks hold zeros there, so neither is read as a superblock. `TestPlaceMarkIsNeverASuperblock` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-6` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (how the fields are read) | "[LINUX-EXT4-DISK-LAYOUT-High-1] [MUST] All fields in ext4 are written to disk in little-endian order. (§High Level Design)" | agrees | `ReadSuperblock` reads `s_checksum` under `// LINUX-EXT4-DISK-LAYOUT Section High Level Design: "All fields in ext4 are written to disk in little-endian order."`; `TestReadSuperblockVerifiesTheChecksum` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-High-1` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (the superblock's two sectors, step 9) | "[LINUX-EXT4-DISK-LAYOUT-Super-19] [MUST] Total size of the superblock is 1024 bytes. (§Super Block)" | agrees | The superblock is the partition's third and fourth sectors: the last write is the third, and the fourth is copied and synced before it. `TestPlaceSyncsBeforeTheLastCopy` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-19` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (where the checksum lies) | "[LINUX-EXT4-DISK-LAYOUT-Super-12] [MUST] 0x3FC - __le32 - s_checksum - Superblock checksum. (§Super Block)" | agrees | The checksum lies in the fourth sector, written and synced before the last write. `ReadSuperblock` reads it under `// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x3FC - __le32 - s_checksum - Superblock checksum."`; `TestReadSuperblockVerifiesTheChecksum` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-12` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (what the checksum covers) | "[LINUX-EXT4-DISK-LAYOUT-Checksums-2] [MUST] Superblock - __le32 - The entire superblock up to the checksum field. (§Checksums)" | agrees | `ReadSuperblock` computes over bytes 0 to 0x3FB under `// LINUX-EXT4-DISK-LAYOUT Section Checksums: "Superblock - __le32 - The entire superblock up to the checksum field."`; `TestReadSuperblockVerifiesTheChecksum` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Checksums-2`, as `TestPlaceJudgesAPartlyWrittenSuperblockSector` of spec-onie-5 does |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (the feature that makes a checksum exist) | "[LINUX-EXT4-DISK-LAYOUT-Super-16] [MUST] 0x400 - This filesystem supports metadata checksumming. (§Super Block)" | agrees | Placement refuses an image whose persistent superblock lacks the bit for every plan that writes the persistent partition, under `// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x400 - This filesystem supports metadata checksumming."`; `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16`, as spec-onie-4's refusal test does |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (the checksum algorithm) | "[LINUX-EXT4-DISK-LAYOUT-Checksums-1] [MUST] The desired checksum algorithm is indicated in the superblock, though as of October 2012 the only supported algorithm is crc32c. (§Checksums)" | agrees | `ReadSuperblock` computes crc32c with the standard library's Castagnoli table under `// LINUX-EXT4-DISK-LAYOUT Section Checksums: "The desired checksum algorithm is indicated in the superblock, though as of October 2012 the only supported algorithm is crc32c."`; `TestReadSuperblockVerifiesTheChecksum` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Checksums-1` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (the checksum type) | "[LINUX-EXT4-DISK-LAYOUT-Super-10] [MUST] 0x175 - __u8 - s_checksum_type - Metadata checksum algorithm type. The only valid value is 1 (crc32c). (§Super Block)" | agrees | `ReadSuperblock` refuses a superblock with the feature whose byte 0x175 is not 1, under `// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x175 - __u8 - s_checksum_type - Metadata checksum algorithm type. The only valid value is 1 (crc32c)."`; the boundary test holds 0, 1 and 2, and `TestReadSuperblockVerifiesTheChecksum` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-10` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The judgment: a caller hands `gptdisk` a disk and its geometry (size and logical sector size, the `Geometry` `Grow` takes), and no image.
- The placing operation: a disk, its geometry, an image as a reader at any offset, the operator's reformat answer and the boot partition's type. The answer is one of two values, refuse or accept, on every call; it has no zero value placement reads as either, and it decides only what happens to a persistent partition that cannot be used (spec-onie-4). The boot type is EFI System or Extended Boot Loader, on every call, with no zero value; placement writes it only into the boot entry a first install lays (step 7), so whichever answer C-24 of `spec-onie-3-installer.md` takes, the ONIE installer passes that type and nothing here changes. The words of a refusal, the option that carries the answer and its fix are the caller's.
- The copy: a plan, the disk as a writer, and the image as a reader read once, in order.

### Transformation Path
Steps 1 to 4 are the runtime's, in `spec-onie-6-relative-runtime`.

5. What steps 5, 6 and 8 read of the disk is the judgment, which reads no byte of the image, writes nothing and can be called alone. Placing runs the judgment first and acts on it. Placement first refuses, before any read or write, a call that carries no reformat answer or no boot type, with the new sentinel wrapped with the missing input, and a geometry whose logical sector size is not 512 bytes, with `ErrUnsupportedDisk` wrapped with the size, as `Grow` does: the image's table, the sectors placement computes and the one-sector mark are counted in 512-byte sectors. It reads the disk's table with `Parse` and the geometry's size. `Parse` accepts the intermediate primary the growth writer's second step leaves and reports it via `Table.RewriteInProgress`; placement reads its run through it like any primary. When `Parse` refuses the primary, the judgment reads the backup with `parseAt` at the disk's last sector; what placement does with a primary it finds intermediate or refused, and every refusal of such a table, is `spec-onie-5-stopped-install-recovery.md`'s. Placement reads and writes the disk through the reader and writer it was given, never through the kernel's partitions. When the plan writes the image's persistent partition, which every plan does but an update's, placement refuses an image whose fourth partition holds no ext4 superblock that proves itself whole (`ext4fs.ReadSuperblock`): one without `metadata_csum`, and one `ReadSuperblock` refuses for its checksum type or checksum (owner decision of 2026-11-28). The last write of an install of such an image could not be told whole from torn. An update writes no byte of the image's persistent partition, so there that superblock is not judged: the copy meets it in the stream only after the roots are written. It also refuses an image whose boot partition does not hold the root argument where the packer writes it: the function of `internal/core/bootcode` `rootarg.go` must find `/cmdline.txt` and `/loader/entries/gokrazy.conf` in the boot filesystem (`fat.Reader.Extents`), and in each exactly one argument `root=PARTUUID=<ID>/PARTNROFF=1` whose ID is the unique ID of the image's first partition; it answers the byte range of the ID in each file. An image without it could be installed once and never updated, so it is refused at the first install too.
6. It looks for an existing Ze run, judged on two axes stated here once. By entry number: four consecutive entries whose unique IDs share the packer's fixed prefix, share one host part and end in 01 to 04. By sector: last on the disk, the four in ascending order, and no used entry outside them ending at or after the first sector of the run's first partition, whatever its number. Sectors are what `Grow` judges by (`planGrowth`), and this test is at least as strict, so a run placement accepts is one growth can extend. With no run, it looks for the one other state a Ze partition may be found in, the boot partition ONIE's uninstall leaves (two rows of `onie-installer.md`, "Facts"). A lone boot partition is one entry that meets all of: its unique ID carries gokrazy's prefix and ends in 01; its type is EFI System (C12A7328-F81F-11D2-BA4B-00A0C93EC93B), the packer's, or Extended Boot Loader (BC13C2FF-59E6-4262-A352-B275FD6F7172); no other entry carries gokrazy's prefix or one of the image's four IDs; it is last on the disk by sector; and the three entry numbers after its own exist in the entry array and are unused. Its size is no condition. Its ID may be the image's own. ONIE's EFI system partition has the same type and is never taken for it (Design documents, the D-4 row). If an entry outside a whole run, other than a lone boot partition, carries gokrazy's prefix or one of the image's IDs, placement refuses before writing and names the entry; an entry that meets the first three conditions of a lone boot partition and fails the last two is refused the same way, saying which condition failed. A run found is placed by step 8, `spec-onie-4-update-in-place`.
7. No run: a first install. On a disk with no Ze partition the four lie by entry number after the highest used entry and by sector after the highest used sector. On a disk with a lone boot partition, placement drops that entry and lays the run at its number and the three after it, from its first sector, in the space it and the free space after it leave, to the disk's last usable sector; when that space is smaller than the image's four partitions it refuses before writing and gives the space's first and last sectors, its size in sectors and the size needed. The run laid is the one a disk with no Ze receives, with the image's own IDs and no replacement. The dropped entry's ID is not kept; a firmware boot entry that named it is `spec-onie-3-installer.md`'s (R-15). Placement refuses, before the mark, a primary whose entry array does not start at sector 2 (AC-9, spec-onie-5). It writes a first install's in-progress mark (the field table below) into the superblock sector of the persistent partition to come, the partition's third sector, which is free space or a sector of the lone boot partition being dropped, and syncs; a superblock an earlier system left there is gone before it could be read as a completed install. It then appends the entries through `Grow`'s writer in its five synced steps: (1) the backup entry array and header at the disk's last 33 sectors; (2) the primary header with its entry pointer at the backup's array; (3) the primary's own entry array at sector 2; (4) the primary header pointing at sector 2; (5) the zeroing of a backup copy the found table placed elsewhere. So the backup header lies at the disk's last sector, and the free space validated ends at the last usable sector that write leaves. The four entries carry the image's IDs, names and types, except that the boot entry carries the type the caller gave (`gptdisk.Entry` gains the name field). What a stop at each of these writes leaves, and how the next placement resumes, is `spec-onie-5-stopped-install-recovery.md`'s. The plan lists what to copy, in order: boot, root A, root B, the persistent partition without its superblock sector, and last that one sector, which replaces the mark.

   The superblock is two 512-byte sectors of the partition: the third holds the magic number at byte 56, the feature bits at 0x64 and the checksum type at 0x175; the fourth holds `s_checksum` at byte 0x3FC of the superblock. The checksum covers bytes 0 to 0x3FB, both sectors. So a whole last write leaves a superblock whose checksum matches, and a superblock is read as a completed install only with the magic number, `metadata_csum`, crc32c and a matching checksum.

   There are two in-progress marks, each one whole sector laid out the same way: a first install's, written here, and a reformat's, which an accepted reformat writes first (spec-onie-4):

   | Field | Offset in the sector | Size in bytes | Content |
   |-------|----------------------|---------------|---------|
   | Text | 0 | 32 | ASCII, then zero bytes to the field's end: `ze-first-install-in-progress-v1` and one zero byte for a first install's mark; `ze-reformat-in-progress-v1` and six zero bytes for a reformat's. Nothing but Ze's placement writes either |
   | Disk ID | 32 | 16 | the disk's own ID from the primary GPT header, in the order the disk stores it |
   | First sector | 48 | 8 | the persistent partition's first sector, little-endian 64-bit |
   | Rest | 56 | 456 | zero. Bytes 56 and 57 are where ext4 keeps its magic number (`magicOffset`), so a mark is never read as a superblock |

   Placement recognizes a mark only whole: the sector must equal, byte for byte, the sector the mark builder answers, with one of the two texts, for the disk ID of the header it parsed and the first sector of the run's fourth entry. Both values come from the disk's own table, never from the caller or the image, so a mark copied from another disk or left for another position does not match. Nothing writes either value once a run exists. The mark carries no partition ID, because every disk installed from one image has the same four.
8. A run exists: `spec-onie-4-update-in-place`, step 8.
9. The plan carries the record of what placement found and does to the persistent partition (spec-onie-4); the record of what the placing call wrote of the table, one of four: nothing, the append of a first install, the primary written again from the backup, or an intermediate primary finished (the last two spec-onie-5's), so its caller knows when the table on disk is newer than the one the kernel read; the copy list; the reformat's mark as the list's first write on an accepted reformat; the replacements when a run exists (spec-onie-4); the persistent entry's number, for growth (spec-onie-6, step 4); and the one function that performs the list. That function reads the image once, in order, from its first byte to its end, whatever the plan, so it serves the ONIE installer, which holds the image in a file, and the ISO and PXE installers, which receive it as a stream. It copies each range as the stream reaches it, holds the superblock sector, which the stream reaches before the rest of the persistent partition, until that rest is on the disk, writes a replacement's bytes in place of the image's where a range holds one, syncs before the last copy, so the superblock never reaches the disk before the data it describes, and syncs again before it reports success. The sector after the last copy, which holds the checksum, is among the ranges synced before it, so the last write is the only one a stop can leave unfinished in the superblock. No caller orders the writes itself.
10. Placement removes or changes one entry only, a lone Ze boot partition's, which the run laid from its first sector replaces. It writes the table in three cases only, each through the growth writer's steps: the append of a first install, all five steps; and the rewrite of a torn primary and the finish of an intermediate one that append left (spec-onie-5). The operator's reformat answer never makes it write a table.

### Placement's operations

Placement is six operations of `gptdisk` and one type, so each installer calls the parts it needs and one function judges every disk. `spec-appliance-perm-kept-on-reinstall` calls the judgment, the judgment of a persistent partition at a given entry (its C-13), the update plan, the copy and the mark builder; the ONIE installer of `spec-onie-3-installer.md` calls the placing operation and the copy. The second and fourth operations are designed in `spec-onie-4-update-in-place`.

| Operation | Inputs | What it reads | What it writes | What it answers |
|-----------|--------|---------------|----------------|-----------------|
| Judge the disk | the disk as a reader, its geometry | the primary table; the backup at the disk's last sector when `Parse` refuses the primary; a run's persistent superblock sector, through the next operation. No byte of any image | nothing | the judgment below; or, before any read, `ErrUnsupportedDisk` wrapped with a sector size other than 512; or the error of a read of the table's sectors |
| Judge a persistent partition at a given entry | the disk, its geometry, a parsed table of that disk, an entry number | that entry's superblock sector (spec-onie-4) | nothing | the persistent row of spec-onie-4's step 8 for that partition; the one function that judges a persistent superblock |
| Place an image | the disk as a reader and writer, its geometry, the image as a reader at any offset, the reformat answer, the boot type | the judgment, called first; the image's table, its boot filesystem and, when the plan writes the persistent partition, its persistent superblock (step 5) | on a first install, the mark and the table (step 7); beside one of this disk's marks, the recovery writes of spec-onie-5; nothing in any other case | a plan, which records what the call wrote of the table (step 9); or a refusal |
| Plan the update of a judged disk | a judgment | nothing | nothing | the update plan for a usable run, or a refusal (spec-onie-4) |
| Perform a plan | the plan, the disk as a writer, the image as a reader read once, in order | the whole image, to its end | the plan's list, in the order below | success after the last sync, or the first error; and the image's first 440 bytes, its boot code, held from the head, for the caller to re-target by the run's shift and write once its own checksum of the stream matched. It never writes the disk's first sector |
| Build the in-progress mark | which mark, a first install's or a reformat's; a disk ID; a persistent partition's first sector | nothing | nothing | the 512-byte sector of step 7's field table and the sector it belongs at, the partition's third. Every mark placement writes and recognizes is this answer, so a whole-image write that writes it from the image's own header and fourth entry leaves a mark the judgment recognizes |

The reformat answer is a type of `gptdisk` with two values, refuse and accept. Its zero value is neither: the placing operation refuses it before any read (step 5). Placement never parses a spelling. The option that carries it, its spelling and the reading of an absent value are declared once, in `internal/core/installarg`, by `spec-appliance-perm-kept-on-reinstall` (its C-7 and C-8 are decided: `installarg` parses `accept | refuse | ask` and resolves `ask` before passing `gptdisk`'s two-value reformat answer `refuse | accept`); `installarg` imports `gptdisk`, not the reverse. Only the placing operation takes the answer.

The judgment is one value:

| Field | Type | Description |
|-------|------|-------------|
| Copy | one of: primary, intermediate primary, backup, none | the table copy read: the primary when `Parse` accepts it; the intermediate primary, which `Parse` reports; the backup at the disk's last sector when `Parse` refuses the primary and the backup is valid; none when both are refused |
| Primary fault | error | when `Parse` refused the primary, its refusal (`ErrInvalidTable` wrapped with the fault) |
| Backup fault | error | when the copy is none, `parseAt`'s refusal of the backup. A failed read of a table sector is never a fault: the judgment answers that read's error, so a disk that could not be read is never taken for one without a table |
| Table | the parsed table | of the copy read, absent for none: the disk's ID and every entry with its number, sectors, unique ID, type and name |
| Layout | one of: no Ze entry, lone boot partition, run, Ze entry outside a whole run | by step 6's tests on the disk alone. Step 6's one condition that needs the image, that no entry outside a run or beside a lone boot partition carries one of the image's IDs, is the placing operation's |
| Entry | entry number, and the condition that failed | for a lone boot partition, its number; for a Ze entry outside a whole run, its number and the condition of step 6 it fails |
| Run | four entries, a boot ID, a persistent entry number, a shift | for a run: its four entries, its boot ID, the persistent entry's number, and the shift, its boot partition's first sector minus `bootcode.PackerBootStartLBA` (`8192`, `internal/core/bootcode`), by which a caller re-targets boot code |
| Persistent | the row of spec-onie-4's step 8 | for a run: what its persistent partition holds |

The placing operation acts on the judgment as steps 5 to 10 say and adds only what needs the image: the sizes of step 8, the root argument and the persistent superblock of step 5, the refusal of an entry outside a whole run that carries one of the image's IDs, and whether the space a lone boot partition leaves holds the image's four partitions. It adds no rule about the disk.

The copy reads the image once, in order, and writes in this order:

1. The image's first 34 sectors, its boot sector and primary table, held. It parses the image's table from them with `Parse`, over a reader of the held sectors alone, with the image's size taken from the header's alternate LBA plus one, since a stream carries no size. It refuses, before its first write: a header or entry array it cannot read from those sectors; partitions not in the order boot, root A, root B, persistent, ascending; a table other than the one a placing plan was built from; and, for an update plan, a boot or root size that is not the run's (spec-onie-4).
2. The boot partition, held whole in memory (A-8), and its root argument found with `rootarg.go`. A boot filesystem without it is refused before the first write. Steps 1 and 2 hold all the copy refuses for, so a plan that already wrote a first install's mark and table is never left part copied by them.
3. For an accepted reformat, the reformat's mark, written and synced (spec-onie-4).
4. The boot partition, with the replacements in place where the plan carries them; then root A and root B, as they arrive.
5. The persistent partition, when the plan lists it: all of it as it arrives but its third sector, which is held; otherwise read and dropped.
6. The rest of the image, read to its end and dropped, so a caller that hashes the stream hashes the whole image.
7. A sync. When the plan lists the persistent partition, the held superblock sector, then a second sync. Then the held 440 bytes are answered.

Gaps between partitions are read and dropped. On an update this is the order `spec-appliance-perm-kept-on-reinstall` gives (its F-a).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Installer ↔ `gptdisk` | Go calls into a core leaf: the judgment, the placing operation, the copy, the mark builder | No |
| `gptdisk` ↔ disk | the reader and writer the caller gives, never the kernel's partitions | No |

### Changed-Wire Census

**Search evidence:** the wires are the on-disk GPT, the boot command line's `root=` argument in the image, the ext4 superblock of the persistent partition and the in-progress mark. `ReadSuperblock(` was searched over `internal`, `cmd` and `pkg`, tests left out: six callers outside `ext4fs`: `internal/appliance/diskverify.go`, `internal/component/host/storage_linux.go`, `internal/core/projquota/quota_linux.go`, `internal/install/disk/grow_linux.go`, `internal/le/setup/docker/host/perm.go`, and `internal/le/test/qemu/install_iso.go`. `PARTNROFF` and `root=PARTUUID` were searched in `internal`, `cmd` and `pkg`, `.Root()` and `GPTPARTUUID(` in `vendor/github.com/gokrazy`: the packer's `writeCmdline` is the one writer, and `dockerLabImageBoot` the one reader in Ze's code. `gptdisk.Parse(` over `internal`, `cmd` and `pkg`, tests left out: five callers: `internal/appliance/cmd_build.go`, `internal/appliance/push_image.go`, `internal/component/host/storage_linux.go` (already looks up `pm.PartNumber`), `internal/le/setup/docker/host/perm.go`, and `internal/le/test/qemu/install_iso.go`. Positive control: `writeCmdline` in `vendor/github.com/gokrazy/tools/internal/packer/write.go`. `git grep -n 'PARTNROFF\|sgdisk' -- '*.sh' '*.py'` returned no hits during `spec-onie-6-relative-runtime`. The runtime's and the push's wires are spec-onie-6's census; the stops of a table write are spec-onie-5's.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| GPT | writer | gokrazy packer `writeGPT` (build host) | `vendor/github.com/gokrazy/tools/packer/packer.go` | preserved: the image is unchanged |
| GPT | writer | placement's append of a first install (new), through `tableCopies` | `grow.go` | new: four entries after the existing ones, in five synced steps; it removes no entry and changes none that exists |
| GPT | writer | placement laying a run over a lone boot partition (new) | new | new: the lone entry dropped and the four written at its number and the three after it, from its first sector; refused when the space is too small |
| GPT | writer | ONIE's uninstall | outside the repository; two rows of `onie-installer.md`, "Facts" | relied on: it keeps Ze's EFI System typed boot partition and deletes the rest of Ze's run |
| GPT | reader | `gptdisk` `Parse` and its callers outside the package (build search, push image check, host storage check, lab formatter, QEMU harness) | the five callers above | preserved for whole-disk images; on-device `storage_linux.go` already uses `pm.PartNumber` (A-4 confirmed) |
| GPT | reader | the judgment's recognition of a run and a lone boot partition (new) | new | new: step 6's tests |
| boot command line | writer | gokrazy packer `writeCmdline` | `write.go` | preserved |
| boot command line | reader | `internal/core/bootcode` `rootarg.go` (new), over the image's boot filesystem | new | new: answers the byte range of the ID in each file, or refuses an image without the argument |
| boot command line | reader | `internal/le/test/qemu/dockerlab_command.go` `dockerLabImageBoot` | `dockerlab_command.go` | preserved: it reads an image the packer wrote |
| ext4 superblock | writer | `internal/appliance/cmd_build.go` `injectZeFS` | `cmd_build.go`, derives from `permformat` (`metadata_csum`) | preserved: already formats from `permformat` with `metadata_csum`, so freshly built superblocks carry a valid checksum |
| ext4 superblock | writer | the copy (new) | new | new: the image's bytes, unchanged; only the order is fixed, the third sector last |
| ext4 superblock | reader | `ext4fs.ReadSuperblock` itself | `superblock.go` | changed: a superblock with `metadata_csum` is answered only when its checksum type is crc32c and its checksum matches; one without it as today |
| ext4 superblock | reader | placement, on the image's fourth partition (new call) | new | new: an image without a superblock that proves itself whole is refused for every plan that writes the persistent partition |
| ext4 superblock | reader | `internal/core/projquota` `probeRefusedState` | `quota_linux.go` | preserved in kind: a read that meets a superblock the kernel is writing can now fail the checksum, answered as every read error, the unknown state with the reason (R-14) |
| ext4 superblock | reader | the Linux kernel at mount | outside the repository; a row of `on-device-installer.md`, "Facts" | changed with the format, not by this code: the kernel refuses a superblock whose checksum differs (Known Limitations of spec-onie-4) |
| in-progress mark | writer | placement, a first install's mark before the table (new) | new; step 7's field table | new: one sector, in free space the persistent partition is about to take; no image holds one, and the install's last write replaces it |
| in-progress mark | reader | the judgment, comparing a run's superblock sector with the mark builder's answer (new) | new | new: only a whole match for this disk's ID and this first sector counts; what each mark decides is spec-onie-4's and spec-onie-5's |

### Integration Points
- `internal/core/bootcode` `rootarg.go` is called by placement and the copy for the root argument; spec-onie-4 builds an update's replacements from its answer.
- `ext4fs.ReadSuperblock` is called by placement on the image's fourth partition and by the persistent judgment of spec-onie-4.
- The ONIE installer of `spec-onie-3-installer.md` calls the placing operation and the copy, and passes the reformat answer and the boot type on every call; the ISO and PXE installers of `spec-appliance-perm-kept-on-reinstall` call the judgment, the copy and the mark builder. Placement holds none of their rules.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Tables are read through `Parse` and `parseAt` and written through `Grow`'s one writer; every superblock is read through `ReadSuperblock` |
| No unintended coupling (components stay isolated) | Yes | `gptdisk` imports two core leaves; `installarg` imports `gptdisk`, not the reverse; placement holds no installer code, command or option spelling |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: `Parse` and the writer, `ReadSuperblock`, Ze's FAT package; one judgment and one copy serve three installers |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No wire encoding path is touched; the copy holds only the first 34 sectors, the boot partition and one sector |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No command, YANG, plugin or shared field is added; the types live in the `gptdisk` leaf |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The reformat answer's spelling is declared once in `installarg`; the layouts and marks are values of `gptdisk` read through the judgment's fields, never matched by name elsewhere |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-4 | Every caller of `gptdisk` on the build host only ever sees whole-disk images | `git grep -n 'gptdisk.Parse('` lists build-host callers (`cmd_build.go`, `push_image.go`, `perm.go`, `install_iso.go`); on-device `internal/component/host/storage_linux.go` already looks up `pm.PartNumber` | A build-host caller needs the relative lookup too | Every caller read against `main` | confirmed |
| A-8 | An installer that performs a plan can hold the image's boot partition whole in memory while the copy replaces the root argument | `spec-appliance-perm-grows-at-install.md` A-21 for the ISO and PXE installers; nothing was read of the memory ONIE's environment leaves free on the S4048-ON or the S5232F-ON | The installer ends when the runtime cannot allocate the partition, at copy step 2, before the copy's first write, so the disk stays as the placing operation left it, which the next placement resumes | `free` at the ONIE prompt of each unit, or the ONIE virtual machine proof of `spec-onie-3-installer.md` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-4 | Placement or growth overwrites a foreign partition | A hash of the foreign partitions changes | Placement changes no entry that exists but a lone Ze boot partition's; it writes a run's partitions only for a run recognised by its ID prefix and by being last by sector (step 6); its one write outside a partition, the mark, lands in a sector it just validated as free. Every proof hashes the foreign partitions before and after |
| R-14 | `ReadSuperblock` now checks the checksum, and `projquota` reads the superblock of a mounted filesystem, so a read that meets a superblock the kernel is writing through `ext4_commit_super` can fail the checksum | The quota state of a mounted persistent partition reads unknown once, with a checksum reason | That caller already answers every read error with the unknown state and the reason; it reads only after the kernel refused its quota query, and the next query reads again. No caller reads a mounted superblock to decide a write |
| R-15 | A disk holds a Ze boot partition an uninstall left, and the UEFI firmware still holds Ze's boot entry for it; whether it survives rests on the unverified row on `EFI/BOOT` | A second boot entry for one partition, or one that names stale contents | Placement drops the lone entry and lays a run with the image's IDs either way, so a surviving firmware entry names a partition that no longer exists; replacing Ze's firmware entry is `spec-onie-3-installer.md`'s, which never adds a second |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A first install on a shared disk writes over a foreign partition, or leaves a run the runtime cannot boot. A whole-disk device is unaffected: no installer calls placement there until `spec-appliance-perm-kept-on-reinstall` |
| How is it reverted? | A commit revert; no device in the field holds a placed run |
| Who else touches this path? | `spec-appliance-perm-kept-on-reinstall`, `spec-onie-3-installer`, and the other four children of this set |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| The placement function on a disk with two foreign partitions | → | `gptdisk` placement | `TestPlaceAfterForeignPartitions` |
| A placement on a disk where only the boot partition of an earlier run is left, as ONIE's uninstall leaves it | → | `gptdisk` placement, the lone boot partition | `TestPlaceTakesABootPartitionAnUninstallLeft`; the uninstalled leg of `./le test qemu installer-relocated` (spec-onie-7) |
| A judgment of a disk with no image, and the mark a whole-image write writes, as `spec-appliance-perm-kept-on-reinstall` calls them | → | `gptdisk` judgment, mark builder | `TestJudgeReadsOnlyTheDisk`; `TestMarkBuilderIsTheMarkPlacementWrites` |
| An image's persistent superblock read by placement | → | `ext4fs.ReadSuperblock` with the checksum check | `TestReadSuperblockVerifiesTheChecksum`; `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-7 | Placement on a disk without room for the image's four partitions | Placement refuses before writing anything and names the space needed and the space free | The disk survives unchanged |
| AC-15 | Placement on a disk where an entry outside a whole last run carries gokrazy's ID prefix or one of the image's IDs (for example ONIE, an earlier Ze, then another partition) | Placement refuses before writing anything and names the entry | The disk survives unchanged |
| AC-17 | Placement with an image whose fourth partition holds no ext4 superblock, one without `metadata_csum`, or one whose checksum type or checksum is wrong, on a disk whose plan writes the persistent partition: no Ze partition, a lone boot partition, a stopped first install, a reformat the operator accepted; and the same images on a disk whose run's persistent partition can be used | Where the plan writes the persistent partition, placement refuses before writing anything and says the image's persistent partition holds no ext4 filesystem, or one without metadata checksums, or one whose superblock fails its checksum. On the disk whose partition can be used, the plan is an update (spec-onie-4), which writes no byte of the image's persistent partition, and the image's superblock does not refuse it | Where refused, the disk survives unchanged; on the update, AC-8's survivors |
| AC-22 | Placement given a geometry whose logical sector size is not 512 bytes (4096, for example), on a disk that would otherwise take the image | Placement refuses before any read or write of the disk, with `ErrUnsupportedDisk` wrapped with the sector size it was given and the 512 bytes the appliance's table is written in, as `Grow` does. `errors.Is` finds `ErrUnsupportedDisk` in the error | The disk survives unchanged: no mark, no table and no partition is written |
| AC-24 | Placement with an image whose boot partition is not a FAT filesystem that holds `/cmdline.txt` and `/loader/entries/gokrazy.conf`, or where either file does not hold exactly one `root=PARTUUID=<the image's boot ID>/PARTNROFF=1` argument | Placement refuses before writing anything and names the file and what it lacks, on a disk with a run and on a disk without one | The disk survives unchanged |
| AC-25 | Placement on a disk whose only partition carrying gokrazy's ID prefix is the boot partition ONIE's uninstall leaves: one entry of the EFI System or the Extended Boot Loader type whose ID ends in 01, last on the disk by sector, with the three entry numbers after its own unused; of the image's boot size, smaller and larger; with an image built under its hostname and with one built under another | A first install laid over that entry, whatever its size: the entry is dropped, and four entries with the image's own IDs, names and types, the boot entry carrying the boot type given, are written at its number and the three after it, from its first sector; the in-progress mark is on the disk before the table write; the plan lists all four partitions, the superblock sector last, with no replacement, and the boot partition written names the image's boot ID. Once performed, the device boots (the uninstalled leg of spec-onie-7). When the space from its first sector to the disk's last usable sector is smaller than the image's four partitions, placement refuses before writing, and the refusal gives that space's first and last sectors, its size in sectors and the size in sectors the image needs. When something lies after it by sector, one of the three entry numbers is in use or absent, or its type is neither of the two, placement refuses before writing and names the entry and the condition | Foreign partitions and ONIE's EFI system partition, which placement never takes for a lone boot partition because ONIE-BOOT follows it by sector and holds the entry number after its own (step 6), survive byte for byte. The lone entry and its contents do not: they are Ze's boot files, which hold no configuration, and the uninstall already removed the partitions that held one |
| AC-29 | The judgment of each disk of AC-7 to AC-28, and of a disk with a sector size other than 512, given no image | It reads only the disk, writes nothing, and answers the copy read, the faults, the layout, the entry, the run with its boot ID, persistent entry number and shift, and the persistent partition's kind, or refuses the sector size before any read. The placing operation on the same disk acts on that judgment and on the image alone ("Placement's operations") | The disk survives byte for byte |
| AC-31 | The mark builder, given which mark (a first install's or a reformat's), a disk ID and a persistent partition's first sector | It answers the sector placement writes for those values and the sector it belongs at, the partition's third; the two marks for the same values differ only in their text field; a whole image written with the first install's mark from the image's own header and fourth entry is judged as this disk's first-install mark, and a run whose superblock sector holds the reformat's mark for its own disk ID and first sector is judged as the interrupted-reformat kind | The builder writes nothing |
| AC-32 | A first install given each boot partition type, EFI System and Extended Boot Loader; a call given none; an update, a resume and an accepted reformat given either | The boot entry the first install writes carries the type given, and the three others the image's types. A call with no type is refused before any read, with the sentinel of the leaf's errors row wrapped with the missing input. The update, the resume and the reformat write no table, so the run's boot entry keeps the type it has | With no type, the disk survives unchanged; on the update, AC-8's survivors |

## 🧪 TDD Test Plan

### Unit Tests

Each test row that names a tag carries one `RFC requirement: <id> positive` or `negative` line per id in its comment, with the claim its body checks, and each added tag owes the discrimination record `./le rfc record` takes (`ai/rules/rfc-compliance.md`), an owed command of the phase that adds the test. The enforcing code carries the comment its Design documents row names (`ai/rules/rfc-conformance.md`). `standards/uefi/short/uefi-gpt.md` is source-restricted and holds no row, so no test carries a UEFI tag.

| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPlaceAfterForeignPartitions` | `internal/core/gptdisk/place_test.go` | AC-2's layout (spec-onie-7): four entries appended, IDs kept, foreign entries untouched: GRUB-BOOT as entry 1, ONIE-BOOT as entry 2 with type GUID 7412F7D5-A156-4B13-81DC-867174929325 and the name `ONIE-BOOT`, and `ACME-DIAG` with attribute bit 0 set; after the plan is performed, the ONIE-BOOT and diagnostics entries and their sectors are asserted byte for byte. Tags: `RFC requirement: ONIE-NOS-INTERFACE-x-2 positive` (the diagnostics partition is neither removed nor modified by placement) and `RFC requirement: ONIE-NOS-INTERFACE-x-4 positive` (the ONIE-BOOT entry and sectors are left intact by placement) | |
| `TestPlaceRefusesWithoutRoom` | `internal/core/gptdisk/place_test.go` | AC-7: on the same foreign entries with free space one sector short of the image's four partitions, placement refuses before any write, naming the space needed and free; the test's disk records no write, and the ONIE-BOOT and diagnostics entries and sectors are asserted byte for byte. Tags: `RFC requirement: ONIE-NOS-INTERFACE-x-2 negative` (no room beside a diagnostics partition refuses rather than remove or modify it) and `RFC requirement: ONIE-NOS-INTERFACE-x-4 negative` (no room beside ONIE-BOOT refuses rather than write into it) | |
| `TestPlaceRefusesAnImageWithoutARootArgument` | `internal/core/gptdisk/place_test.go` | AC-24: a boot partition that is not FAT, one without each of the two files in turn, a file with no `root=` argument, with two, and with one that names another ID, are each refused before any write, on a disk with a run and on one without | |
| `TestRootArgumentIsFoundInBothFiles` | `internal/core/bootcode/rootarg_test.go` | Step 5: on a boot filesystem the test writes with the `Writer` of `internal/thirdparty/fat`, laid out as the packer lays it, the function answers the byte range of the ID in each file, and the bytes there are the ID the test wrote | |
| `TestReadSuperblockVerifiesTheChecksum` | `internal/core/ext4fs/superblock_test.go` | The ext4 reader row: the superblock of `ext4fixture.PermFormat`, which `mkfs.ext4` and `tune2fs` wrote with `metadata_csum`, kept as a fixture with the command that made it, is answered with the feature reported; the test computes nothing of the expected checksum itself, so the reader is proven against the formatter. The same superblock with one byte below 0x3FC changed, with the stored checksum changed, and with a checksum type of 0 or 2 is answered with the checksum refusal and no superblock. A superblock without the feature is answered as today, whatever its last four bytes hold. Tags, one `RFC requirement:` line each: `LINUX-EXT4-DISK-LAYOUT-Checksums-1`, `LINUX-EXT4-DISK-LAYOUT-Checksums-2`, `LINUX-EXT4-DISK-LAYOUT-Super-10`, `LINUX-EXT4-DISK-LAYOUT-Super-12`, `LINUX-EXT4-DISK-LAYOUT-High-1` | |
| `TestPlaceTakesABootPartitionAnUninstallLeft` | `internal/core/gptdisk/place_test.go` | AC-25: ONIE's two entries and then a lone Ze boot partition of the image's boot size, with an image of the same hostname and with one of another: the lone entry is dropped and four entries with the image's IDs, names and types are written at its number and the three after it, from its first sector; the mark is on the disk, synced, before the table write; the plan lists all four partitions with the superblock sector last and no replacement; stopped at each of its writes, the next placement takes the same route before the table write and resumes after it | |
| `TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits` | `internal/core/gptdisk/place_test.go` | AC-25: lone boot partitions smaller and larger than the image's, of the EFI System and of the Extended Boot Loader type, are each dropped and the run laid from their first sector; a space exactly the size of the image's four partitions is taken, and one sector smaller is refused before any write with the space's first and last sectors, its size and the size needed as values of the refusal. A lone boot partition with a partition after it by sector; one whose next entry number is in use; one that is the last entry the array holds, or the second or third last; and one of neither type are each refused before any write, naming the entry and the condition. An EFI system partition whose ID lacks gokrazy's prefix is never taken for one, and neither is ONIE's EFI system partition with ONIE-BOOT after it, whatever its ID | |
| `TestPlaceWritesTheBootTypeItIsGiven` | `internal/core/gptdisk/place_test.go` | AC-32: a first install given each type writes that type GUID into the boot entry and the image's types into the three others; a call with no boot type is refused before any read, with the sentinel wrapped with the missing input; an update, a resume and an accepted reformat given either type write no table, so the run's boot entry keeps its type byte for byte | |
| `TestPlaceSyncsBeforeTheLastCopy` | `internal/core/gptdisk/place_test.go` | Step 9: the copy syncs after the other ranges and before the superblock sector; that last copy is one sector, the partition's third, and a second sync follows it. The partition's fourth sector, which holds `s_checksum`, is written before the first of the two syncs. Tag: `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-19` | |
| `TestPlaceMarkIsNeverASuperblock` | `internal/core/gptdisk/place_test.go` | Step 7: `ext4fs.ReadSuperblock` answers `ErrNotExt4` for a partition whose superblock sector is either mark, for any disk ID and first sector, read at byte 1024 of the partition. Tags: `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Layout-1`, `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-6` | |
| `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` | `internal/core/gptdisk/place_test.go` | AC-17: an image whose fourth partition holds no ext4 superblock, one without `metadata_csum`, and one whose checksum does not match are each refused before the disk is written, on a disk with no Ze partition, on a lone boot partition, on a stopped first install and with the accepting answer on a run whose persistent partition cannot be used; on a run whose persistent partition can be used the same images give the update plan, whose copy writes the boot partition and the two roots and no byte of the image's persistent partition. Tag: `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16` | |
| `TestPlaceRefusesASectorSizeOtherThan512` | `internal/core/gptdisk/place_test.go` | AC-22: geometries of 4096-, 511-, 513- and zero-byte sectors are each refused with `ErrUnsupportedDisk` before the disk is read or written; the same disk with 512-byte sectors is placed | |
| `TestJudgeReadsOnlyTheDisk` | `internal/core/gptdisk/place_test.go` | AC-29: for each disk the `TestPlace*` tests of this set build, the judgment reads no byte of any image and writes no byte of the disk, the test's disk recording every write; each field holds what the test built: the copy read, the faults, the layout, the entry and its failed condition, the run's entries, boot ID, persistent entry number and shift, and the persistent kind with its cause. A 4096-byte sector size is refused before any read | |
| `TestPlaceActsOnTheJudgment` | `internal/core/gptdisk/place_test.go` | AC-29: on the same disks, every refusal and plan of the placing operation follows from the judgment of that disk and the image alone; a disk judged, then placed on, gives the judgment the placing operation took | |
| `TestMarkBuilderIsTheMarkPlacementWrites` | `internal/core/gptdisk/place_test.go` | AC-31: for several disk IDs and first sectors, the builder's first-install sector equals byte for byte the mark placement writes on a first install, its reformat sector the mark the copy writes on an accepted reformat, the two differing only in the text field, and the sector it names is the partition's third; a whole image written with the first install's mark from the image's own disk ID and fourth entry is judged as this disk's first-install mark, and a run holding the reformat's mark as the interrupted-reformat kind | |
| `TestPlaceRecognisesOnlyAWholeZeRun` | `internal/core/gptdisk/place_test.go` | R-7 (spec-onie-4): four entries with the prefix, one host part, 01 to 04 in order and last by sector make a run; anything less is foreign | |
| `TestPlaceRefusesAGokrazyIDOutsideTheLastRun` | `internal/core/gptdisk/place_test.go` | AC-15 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| base entry of the run | 1 to (entry count minus 3) | entry count minus 3 | 0 | entry count minus 2 |
| logical sector size in the geometry given to placement | 512 only | 512 | 511 | 513 |
| reformat answer given to the placing operation, a type of two values | refuse or accept | accept | the zero value, no answer: refused before any read | none: the type holds no third value |
| checksum type of a superblock with `metadata_csum`, read by `ext4fs.ReadSuperblock` | 1 only | 1 | 0 | 2 |
| entry number of a lone boot partition | 1 to (entry count minus 3) | entry count minus 3 | 0 | entry count minus 2 |
| sectors from a lone boot partition's first sector to the last usable sector | the image's four partitions' size in sectors and above | that size | that size minus 1 | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `installer-relocated` | `internal/le/test/qemu/install_relocated.go`, written by `spec-onie-7-relocated-proof.md` | Its uninstalled leg places an image over the boot partition an uninstall left and boots the result (AC-25); freshly built images carry `metadata_csum` | |
| `qemu-relocated` | `test/install/qemu-relocated.ci`, written by `spec-onie-7-relocated-proof.md` | The `.ci` carrier that runs that proof under `./le test functional installer` | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol with a peer. The proof against ONIE itself belongs to `spec-onie-3-installer.md`.

## Files to Modify
- `internal/core/gptdisk/gptdisk.go` - `Entry` keeps the partition name; `Table` exposes the disk's ID; `parseAt`'s comment names placement as its caller outside the tests
- `internal/core/gptdisk/grow.go` - reuse the existing five-step synced `tableCopies` writer (`copiesOf`, `writeBackup`, `writePrimary`, `writePrimaryEntries`, `writePrimaryHeader`, `clearStaleBackup`) so `Grow` and placement's append share one writer; `tableCopies.header` and `writeSectors` are reused unchanged
- `internal/core/ext4fs/superblock.go` - `ReadSuperblock` checks the checksum type and the checksum of a superblock with `metadata_csum`, right after the magic number and the feature field, and answers a new sentinel when either is wrong; the package and layout comments name the two offsets
- `internal/test/gptfixture/gptfixture.go` - a layout with foreign entries before Ze's run
- `docs/architecture/appliance/on-device-installer.md` - placement's six operations, the judgment the three installers share, the mark's field table, the first install, the lone boot partition an ONIE uninstall leaves, and the superblock read as whole only with `metadata_csum` and a matching checksum
- `standards/linux/short/linux-ext4-disk-layout.md` - in the commit that lands the tagged tests, remove the `{gap}` annotations of all five rows (`Checksums-1`, `Checksums-2`, `Super-10`, `Super-12`, and `Super-16`), each of which already names only `spec-onie-2-relative-partitions.md`. A tag on a `{gap}` row is refused as stale (`docs/contributing/rfc-conformance-gates.md`), so tags and removals land together. Checkboxes stay `[ ]`. High-1, Layout-1, Super-6, Super-8 and Super-19 carry no annotation and gain only tags. These five ids are the `RFC gaps`
- `standards/onie/short/onie-nos-interface.md` - when `TestPlaceAfterForeignPartitions` (positive) and `TestPlaceRefusesWithoutRoom` (negative) land, each `{gap}` of x-2 and x-4 becomes the clause-scoped form ("Clause-scoped evidence" of the gates page). x-2: `{partial: tested "remove or modify partitions that meet the above requirements"; gap "An ONIE compliant NOS"; <producer> removes and modifies no foreign entry and no foreign sector; no ONIE installer exists in Ze to place a run on a switch and make the NOS's other writes, which plan/post-release/features/spec-onie-3-installer.md owns}`. x-4: `{partial: tested "leaves ``/dev/sda2`` intact"; gap "the NOS installer"; <producer> writes no entry and no sector of ONIE-BOOT; the installer's own writes on a switch are plan/post-release/features/spec-onie-3-installer.md's}`. `<producer>` is the path of `place.go`, two colons and the placing operation's function name; `./le rfc check` judges both forms. The two ids are not in `RFC gaps`

## Files to Create
- `internal/core/gptdisk/place.go` - placement's six operations and the reformat answer's type; this spec writes the judgment, the placing operation for a disk with no run and over a lone boot partition, the copy and the mark builder, and spec-onie-4 and spec-onie-5 add their rows
- `internal/core/bootcode/rootarg.go` - the root argument of a boot filesystem: where the boot ID lies in the two files, and the refusal of a boot filesystem that does not hold it in the packer's form
- `internal/core/ext4fs/testdata/superblock-metadata-csum.bin` - the 1024 bytes at byte 1024 of `ext4fixture.PermFormat`, made by `./le test qemu guest-binaries`; the known answer of `TestReadSuperblockVerifiesTheChecksum` and the persistent superblock of every `TestPlace*` image; the test names the command that made it

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No config and no RPC |
| YANG validation constraints | N-A | Same |
| YANG custom validators | N-A | Same |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No config |
| Functional test for new RPC/API | N-A | No RPC; the QEMU proof is spec-onie-7's |
| Pipe completeness | N-A | No command output |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | Placement's refusals are returned to the installer, whose codes `spec-onie-3-installer` and `spec-appliance-perm-kept-on-reinstall` own |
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
| 6 | Has a user guide page? | No | No operator reaches placement until `spec-onie-3-installer` |
| 7 | Wire format changed? | Yes | The in-progress mark is new and no protocol encoding, so `docs/architecture/wire/` gains nothing; `on-device-installer.md` gains its field table (row 12) |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/linux/short/linux-ext4-disk-layout.md` and `standards/onie/short/onie-nos-interface.md`, as Files to Modify says |
| 10 | Test infrastructure changed? | No | The fixture layout is a test helper; the proof's pages are spec-onie-7's |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `on-device-installer.md`: placement's operations, the judgment, the mark, the first install, the lone boot partition |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; `on-device-installer.md` carries them |
| 17 | Existing docs show config/CLI/API examples for this area? | No | |

## Design presentation

### What changes

A Ze appliance no longer needs to be first on its disk. One function of `gptdisk` judges what a disk's table holds and lays an image's four partitions after the partitions already there, by entry number and by sector, without touching ONIE's or a diagnostics partition's entries. Before a first install creates the partitions it writes a mark of its own into the sector that will hold the persistent partition's superblock, and it writes the real superblock there last; the persistent format carries ext4 metadata checksums, as Thomas decided, so a superblock proves itself whole. An image whose persistent superblock does not prove itself whole, or whose boot partition lacks the packer's root argument, is refused before any write. ONIE's uninstall leaves Ze's boot partition behind; the next install drops that entry, whatever its size, and lays the four partitions from its first sector, refusing only when the space is too small and saying how large it is and what is needed. The ISO, PXE and ONIE installers share the one judgment and the one copy, which reads the image once, as a stream.

### Before and after

1. A disk with two foreign partitions and an image. Before: no function lays Ze beside them. After: placement appends Ze's four partitions after them, and the two foreign partitions are unchanged byte for byte.
2. A disk with no room. After: placement refuses before writing, with the space needed and the space free.
3. A switch whose Ze was removed with ONIE's uninstall, then installed again. Before: not reachable. After: the boot partition's entry the uninstall left is dropped, the four partitions are laid with the image's own IDs from that partition's first sector, at its entry number and the three after it, whatever its size, and the device boots. When that space is too small, placement refuses before writing and names the space's sectors and size and the size needed.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Renumber the table so Ze holds entries 1 to 4 and the earlier partitions move to later entries at the same sectors | It needs no runtime patch, but it rewrites the entries of another system's partitions: Thomas ruled that ONIE survives (D-4), and ONIE's specification says a NOS must not modify a `-DIAG` partition, whose entry and number would change |
| Put the boot partition's unique ID in the mark | Every disk installed from one image has the same one, so it would not tell a mark written for this disk from one copied from another. The disk's own ID and the partition's first sector identify the place, and nothing rewrites them |
| Read the superblock by its magic number alone | It reads a torn sector as a finished install. Thomas decided the format carries metadata checksums instead (`on-device-installer.md`, "Design decisions") |
| Keep the format and write a witness sector holding a digest of the image's superblock sector | Thomas chose the checksum, the recommended option. It also adds a second on-disk value and two writes a power cut can stop |
| Refuse a disk that holds a lone Ze boot partition, and tell the operator to delete it | ONIE's uninstall, the operator's way to remove Ze, keeps that partition, so every reinstall would need a deletion by hand; the partition holds only Ze's boot files |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-2 | How placement knows that the superblock sector the last write of a first install left is whole (the former R-13) | (a) the persistent format carries `metadata_csum`, and a superblock is a finished install only when its checksum matches, recommended; (c) keep the format and write a witness sector | Decided and applied: Thomas answered "yes" (voice-transcribed), read as (a); the decision is a row of `on-device-installer.md`, "Design decisions". `permformat` already carries `metadata_csum`; this spec edits no formatter |

Three cited facts are unverified, rows of `onie-installer.md`, "Facts". The design does not rest on the third; the D-4 verdict leans on the first two.

| Unverified fact | Page | What settles it | If it is wrong |
|-----------------|------|-----------------|----------------|
| ONIE keeps working when a NOS leaves GRUB-BOOT, ONIE-BOOT and the EFI system partition in place and adds its own partitions after them. | `docs/architecture/appliance/onie-installer.md` | The ONIE virtual machine proof of `spec-onie-3-installer.md`: install Ze beside ONIE, boot back into ONIE, run its install and its uninstall | No placement that keeps ONIE's partitions keeps ONIE working, and D-4 needs another layout, which `spec-onie-0-umbrella.md` would reopen with Thomas. Placement does the same either way |
| Under legacy BIOS the firmware runs the boot code in the first sector of the boot disk, so whichever of ONIE's and Ze's boot code sits in those 440 bytes is the system that starts, with no menu between the two. | `docs/architecture/appliance/onie-installer.md` | The BIOS leg of the ONIE virtual machine proof of `spec-onie-3-installer.md` | Which system starts on a BIOS switch while placement runs is not known. Placement never writes the first sector either way; the boot switch is `spec-onie-3-installer.md`'s |
| ONIE's EFI system partition holds a default loader under `EFI/BOOT`, so a boot entry of another system that names the default loader path is not one ONIE's uninstall deletes. | `docs/architecture/appliance/onie-installer.md` | `ls /boot/efi/EFI/BOOT` at the ONIE prompt of a UEFI unit, or the uninstall leg of the ONIE virtual machine proof | ONIE's uninstall deletes Ze's firmware boot entry, and a reinstall needs a new one, which `spec-onie-3-installer.md` writes in any case (R-15) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- `place.go` exists as a stub and `TestPlaceAfterForeignPartitions` is red at it
   - Tests: `TestPlaceAfterForeignPartitions`
   - Files: `place.go` (stub)
   - Verify: A-4 is confirmed (every `gptdisk.Parse` caller read against `main`) and the shell/Python search for `PARTNROFF`/`sgdisk` ran clean during `spec-onie-6`
2. **Phase: Placement of a first install** -- the judgment, the placing operation on a disk with no run and over a lone boot partition, the copy, the mark builder, the superblock checksum
   - Tests: every test of the Unit Tests table
   - Files: `place.go`, `rootarg.go`, `gptdisk.go`, `grow.go`, `superblock.go` and its fixture, `gptfixture.go`, `on-device-installer.md`, the two `standards/rfc/short/` summaries
   - Verify: `./le rfc record` for each added tag and `./le rfc check` are owed commands

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | A lone boot partition is dropped only when every condition of step 6 holds; the mark is compared with values read from the disk's own table |
| Naming | "run" is used for Ze's four consecutive entries in code, tests and pages alike |
| Data flow | The judgment reads no image and writes nothing; the placing operation adds no rule about the disk to it; placement writes the table only through the growth writer's steps; no branch reads a superblock as whole without `metadata_csum` and a matching checksum; the copy reads the image once, in order, and refuses only before its first write |
| Operator errors and doctor codes | Placement's refusals carry their values (space needed and free, the entry and the condition, the file and what it lacks); placement builds no operator message |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Placement of a first install | the tests of the Unit Tests table pass |
| The superblock checksum | `TestReadSuperblockVerifiesTheChecksum` passes |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Placement trusts nothing in an existing table beyond what `Parse` checks (checksums, bounds, overlaps) |
| Data destruction | No write lands in a sector a foreign entry owns; no entry is removed but a lone Ze boot partition's; the mark lands only in free space or the dropped boot partition |
| Bytes read from an image | The root argument's ranges must lie wholly inside the file the FAT reader answered and inside the boot partition, or the image is refused before any write (AC-24) |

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
| Whether an install completed is read from the disk: the persistent partition's superblock, written last, in the sector that held the in-progress mark until then | The caller states it; a marker file or a GPT attribute bit; a sector of zeros read as "not completed" | A caller's word can be wrong and costs a configuration when it is. The mark is a sector that exists only while a first install runs, in the place the superblock takes, and needs no file and no change to an entry another system could read. Zeros are an absence |
| The mark names the disk's ID and the persistent partition's first sector | The boot partition's unique ID; the text alone | A partition ID is the same on every disk installed from one image; both values are read from the disk's table at the check |
| A superblock is whole only with `metadata_csum` and a matching checksum | The magic number alone; a witness sector | Owner decision of 2026-11-28. `ext4fs` keeps answering a superblock without the feature for its other callers |
| A lone Ze boot partition an uninstall left is dropped and a first install laid from its first sector | Refuse it; keep the entry and append three IDs under its host part | ONIE's uninstall keeps it, so a refusal could not name the uninstall as its fix; keeping the entry would refuse every image of another boot size |
| Placement removes no entry but a lone Ze boot partition's | Remove and re-append a run that never completed | The entries of a stopped install are already where the next attempt puts them |
| Placement lives in `gptdisk`, not in the ONIE installer | Placement in the installer | It is provable without ONIE, and `gptdisk` is the one GPT reader and writer |
| Placement is six operations: a judgment of the disk alone, a judgment of a persistent partition at a given entry, the placing operation, the update plan, one copy fed by the image read once in order, and the mark builder | One call that reads disk and image at any offset; a second judgment and copy in the ISO and PXE installers | `spec-appliance-perm-kept-on-reinstall` judges before any image byte arrives and receives the image as a stream; one judgment keeps "can be used" one rule and one copy keeps one write order (`ai/rules/no-layering.md`). The cost is the boot partition held in memory |
| The reformat answer is a type of `gptdisk`, whose spelling `internal/core/installarg` declares and parses into it | Placement parses the option itself; `installarg` declares the type and `gptdisk` imports it | Placement knows no installer; `installarg` is written after this spec, so the type it parses into exists here first |

## Known Limitations
- Ze's run must be the last partitions on the disk by sector, whatever the entry numbers of the others, so the persistent partition can grow. Placement refuses a disk where a gokrazy ID sits outside a whole last run (AC-15).
- Placement refuses a disk whose logical sector size is not 512 bytes, as growth does (AC-22).
- Placement writes no persistent partition from an image built before `metadata_csum` landed in `permformat`, whose persistent filesystem lacks `metadata_csum`: a first install, a resumed one and an accepted reformat of such an image are refused; an update in place takes it (AC-17). Freshly built images on `main` already carry `metadata_csum`.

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
- Landed in `ee4fcab19f` (`Spec-work: onie-2-relative-partitions`), with `internal/core/gptdisk/place.go` subsequently extended on `main` by `b8df879f2f` (`onie-4`), `8fcec2a722` (`perm-kept`), and `2d4c71c3e3` (`onie-4` closure):
  - `internal/core/ext4fs/superblock.go` (`ReadSuperblock`, `verifySuperblockChecksum`, `ErrInvalidChecksum`, `crc32cTable`): checks `s_checksum_type` (`0x175`, must be `1`) and little-endian `s_checksum` (`0x3FC`, crc32c over bytes `0..0x3FB` seeded with all ones) whenever `ROCompatMetadataCsum` (`0x400`) is set, before reading or judging any other field; superblocks without `metadata_csum` remain readable unchanged. Added fixture `internal/core/ext4fs/testdata/superblock-metadata-csum.bin` and `TestReadSuperblockVerifiesTheChecksum`.
  - `internal/core/bootcode/rootarg.go` (`FormatGPTPartUUID`, `FindRootArgs`, `ErrInvalidBootRootArg`, `ByteRange`, `RootArgLocations`): validates FAT16B header and locates the exact 36-byte boot partition GUID in `/cmdline.txt` and the `options` line of `/loader/entries/gokrazy.conf` via `internal/thirdparty/fat`, failing closed if either file is missing, holds 0 or >1 `root=` tokens, names a wrong ID, or produces out-of-bounds extents. Added `TestRootArgumentIsFoundInBothFiles`.
  - `internal/core/gptdisk/gptdisk.go` and `grow.go`: `Entry` retains raw UTF-16LE `Name` (plus `Attributes`, `NameString`); `Table` exposes `DiskGUID` and `EntryCount`; `parseAt` comment notes placement (`Judge`) as caller; `grow.go` exports/shares `tableCopies` and `clearStaleBackupRange` so `Grow` and placement share one five-step synced writer.
  - `internal/core/gptdisk/place.go`: implements placement's six operations (`Judge`, `JudgePersistent`, `Place`, `UpdatePlan`, `Perform`, `BuildMark`), `ReformatAnswer`, `BootPartitionType`, `NoRoomError`, `PersistentUnusableError`, and sentinels. Validates inputs and 512-byte sector size before any read; classifies `LayoutNoZe`, `LayoutLoneBoot`, `LayoutRun`, and `LayoutZeOutsideRun`; writes and syncs `MarkFirstInstall` before the five-step synced table append; validates image persistent superblock (`metadata_csum` + checksum) whenever writing the persistent partition; streams the image once in order in `Perform`, buffering boot whole, replacing `root=PARTUUID` with `plan.BootGUID`, syncing after root/perm/checksum-sector writes before writing the superblock's third sector (`s_magic`) last and syncing again, never writing sector 0, and returning the 440-byte MBR boot code.
  - `internal/test/gptfixture/gptfixture.go`: adds `WithForeign`, `ONIEBIOS`, `ONIEUEFI`, `DiagPartition`, `GokrazyGUID`, `TypeGRUBBoot`, `TypeONIEBoot`, `TypeExtendedBootLoader`, and `Attributes`/`Name` fields.
- Closure cleanups in Commit A:
  - `internal/le/doc/wiring/allowlist.go`: removed `{Path: "internal/core/bootcode/bootcode.go", Name: "PackerBootStartLBA"}: true` and its comment (now called by `internal/core/gptdisk/place.go`, `findValidRun`).
  - `internal/le/doc/check/retired_selector.go`: removed `"plan/post-release/features/spec-onie-2-relative-partitions.md": true` from `selectorDecisionCopies`.
  - Repointed citers to bare stem `spec-onie-2-relative-partitions`: `plan/handover/onie-design-2026-11-29.md` and `plan/post-release/features/spec-onie-5-stopped-install-recovery.md` (remaining citers `spec-appliance-uboot-boot-and-install.md`, `spec-onie-0-umbrella.md`, and `spec-onie-7-relocated-proof.md` are listed for the main thread due to pre-tool hook read requirements).

### Bugs Found/Fixed
- `code-1` (from `onie-4` Review Gate Run 1, resolved in `2d4c71c3e3`): removed dead `BootReplacement`/`Plan.BootReplacements` in `internal/core/gptdisk/place.go`; verified by `./le test unit pkg path ./internal/core/gptdisk` (exit 0, 1 package ok, `63.9s`, test time `32.042s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-bed1860f.log`).
- No product bugs found during `onie-2` closure Review Gate Run 1 (0 BLOCKER, 0 ISSUE).

### Documentation Updates
- `docs/architecture/appliance/on-device-installer.md`: updated in `ee4fcab19f` (and `b8df879f2f`/`2d4c71c3e3`) with placement's six operations, shared `Judge`, `BuildMark` field table, first install and lone boot partition rules, `metadata_csum` checksum verification, and `<!-- source: ... -->` / `<!-- test: ... -->` anchors for `place.go`, `rootarg.go`, `superblock.go`, `place_test.go`, and `rootarg_test.go`.
- `standards/linux/short/linux-ext4-disk-layout.md`: updated in `ee4fcab19f` removing `{gap}` annotations on `Checksums-1`, `Checksums-2`, `Super-10`, `Super-12`, and `Super-16` (checkboxes stay `[ ]`).
- `standards/onie/short/onie-nos-interface.md`: updated in `ee4fcab19f` converting `ONIE-NOS-INTERFACE-x-2` and `ONIE-NOS-INTERFACE-x-4` to clause-scoped `{partial: ...}` annotations citing `internal/core/gptdisk/place.go::Place` and `plan/post-release/features/spec-onie-3-installer.md`.
- `./le doc check all`: exit 1 due solely to pre-existing unrelated issues (`internal/le/cli/catalog/catalog.go`, "the shipping wiki catalog producer and the live command catalog disagree"; 7 stale source anchors for `internal/component/cmd/show/diagnostics.go`; and stale `ai/rules/CORE.md` warning). Zero issues in any `onie-2` file.

### Deviations from Plan
- `spec-onie-2`'s Task stated closure waits for the uninstalled leg of `spec-onie-7-relocated-proof.md`. That proof (`installer-relocated` / `test/install/qemu-relocated.ci`) is explicitly homed in `Work Not Done` → `plan/post-release/features/spec-onie-7-relocated-proof.md`, while live whole-disk reinstall proofs (`INSTALL-QEMU: PASS`, `INSTALL-ISO-QEMU: PASS`) already exercise `Judge`, `Place`/`UpdatePlan`, `Perform`, `BuildMark`, and `ext4fs.ReadSuperblock`.
- `internal/core/gptdisk/place.go` also contains the `onie-4` (`UpdatePlan`, `JudgePersistent`, `placeOnExistingRun`) and `perm-kept` (`gptdisk.go` `ScanGPTEntries`, `ReadMBRRecords`) additions landed after `ee4fcab19f`; all were reviewed as HEAD stands.

### Risks & observations
- **R-4 (surviving):** Placement or growth overwrites a foreign partition. Mitigated by modifying no existing entry except a lone Ze boot partition, validating free space/last-by-sector before writing, and asserting foreign entries/sectors byte-for-byte in `TestPlaceAfterForeignPartitions` and `TestPlaceRefusesWithoutRoom`.
- **R-14 (surviving):** `ext4fs.ReadSuperblock` now verifies checksums, so `projquota`'s read of a mounted superblock concurrent with `ext4_commit_super` can fail the checksum once and report unknown state with the checksum reason until the next query. No write decision reads a mounted superblock.
- **R-15 (surviving):** A UEFI firmware boot entry naming a dropped lone Ze boot partition may survive ONIE's uninstall (unverified `EFI/BOOT` fact). Placement drops the lone entry and lays the image's IDs either way; replacing Ze's firmware entry belongs to `spec-onie-3-installer.md`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Six `gptdisk` operations (`Judge`, `JudgePersistent`, `Place`, `UpdatePlan`, `Perform`, `BuildMark`) | Done | `internal/core/gptdisk/place.go` | Shared judgment, placement, update, single-pass copy, mark builder |
| Append four consecutive Ze entries after existing foreign entries without touching them | Done | `internal/core/gptdisk/place.go` (`placeFirstInstall`, `firstInstallOrigin`) | Uses `tableCopies` five-step synced writer from `grow.go` |
| Drop a lone Ze boot partition left by ONIE's uninstall and lay run from its entry/first sector | Done | `internal/core/gptdisk/place.go` (`checkLoneBootConditions`, `firstInstallOrigin`) | Refuses if space too small or any condition fails; boot clause homed in `spec-onie-7-relocated-proof.md` |
| Refuse gokrazy ID outside a whole last run before any write | Done | `internal/core/gptdisk/place.go` (`classifyLayout`, `findValidRun`, `checkNoDuplicateImageGUIDs`) | Returns `ErrForeignZePartition` |
| Write and sync first-install mark before table; write image superblock sector last after sync | Done | `internal/core/gptdisk/place.go` (`placeFirstInstall`, `Perform`, `BuildMark`) | Verified in `TestPlaceTakesABootPartitionAnUninstallLeft` and `TestPlaceSyncsBeforeTheLastCopy` |
| Verify ext4 `metadata_csum` checksum type and CRC32C in `ReadSuperblock` | Done | `internal/core/ext4fs/superblock.go` (`ReadSuperblock`, `verifySuperblockChecksum`) | Refuses bad type/checksum with `ErrInvalidChecksum`; non-`metadata_csum` unchanged |
| Refuse image without packer's `root=PARTUUID=.../PARTNROFF=1` in both boot files | Done | `internal/core/bootcode/rootarg.go` (`FindRootArgs`), `internal/core/gptdisk/place.go` (`validateImageBootRootArgs`, `Perform`) | Returns `ErrInvalidBootRootArg` before any write |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-7 | Done | `TestPlaceRefusesWithoutRoom` | Refuses one sector short with `*NoRoomError` (`FreeFirstLBA`, `FreeLastLBA`, `FreeSectors`, `NeededSectors`) and 0 writes |
| AC-15 | Done | `TestPlaceRefusesAGokrazyIDOutsideTheLastRun`, `TestPlaceRecognisesOnlyAWholeZeRun` | Refuses with `ErrForeignZePartition` and 0 writes |
| AC-17 | Done | `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` | Refuses no-ext4 / no-`metadata_csum` / bad-checksum when writing `/perm`; accepts on update |
| AC-22 | Done | `TestPlaceRefusesASectorSizeOtherThan512` | Refuses 0, 511, 513, 4096 with `ErrUnsupportedDisk` before any read or write |
| AC-24 | Done | `TestPlaceRefusesAnImageWithoutARootArgument`, `TestRootArgumentIsFoundInBothFiles` | Refuses non-FAT, missing file, 0/2 `root=`, wrong ID before any write |
| AC-25 | Done | `TestPlaceTakesABootPartitionAnUninstallLeft`, `TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits` | Host unit proofs complete; relocated QEMU boot leg homed in `spec-onie-7-relocated-proof.md` |
| AC-29 | Done | `TestJudgeReadsOnlyTheDisk`, `TestPlaceActsOnTheJudgment` | `Judge` performs 0 writes, refuses 4096 before read, returns copy/layout/run/shift/persistent |
| AC-31 | Done | `TestMarkBuilderIsTheMarkPlacementWrites`, `TestPlaceMarkIsNeverASuperblock` | Both marks differ only in text field, target sector 2, never read as ext4 superblock |
| AC-32 | Done | `TestPlaceWritesTheBootTypeItIsGiven` | Both boot types written on first install; unspecified refused before read; updates keep existing type |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestPlaceAfterForeignPartitions` | Done | `internal/core/gptdisk/place_test.go` | Tagged `ONIE-NOS-INTERFACE-x-2/x-4 positive` |
| `TestPlaceRefusesWithoutRoom` | Done | `internal/core/gptdisk/place_test.go` | Tagged `ONIE-NOS-INTERFACE-x-2/x-4 negative` |
| `TestPlaceRefusesAnImageWithoutARootArgument` | Done | `internal/core/gptdisk/place_test.go` | AC-24 on no-Ze and with-run disks |
| `TestRootArgumentIsFoundInBothFiles` | Done | `internal/core/bootcode/rootarg_test.go` | Exact byte ranges + 10 refusal cases |
| `TestReadSuperblockVerifiesTheChecksum` | Done | `internal/core/ext4fs/superblock_test.go` | Uses real `superblock-metadata-csum.bin` fixture; tagged `Checksums-1/2`, `Super-10/12`, `High-1` |
| `TestPlaceTakesABootPartitionAnUninstallLeft` | Done | `internal/core/gptdisk/place_test.go` | Same & different hostnames, mark sync ordering, resume |
| `TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits` | Done | `internal/core/gptdisk/place_test.go` | Smaller, larger, exact fit, 1 sector short, ONIE ESP, entry boundary 125/126, bad type |
| `TestPlaceWritesTheBootTypeItIsGiven` | Done | `internal/core/gptdisk/place_test.go` | Both types, unspecified boot/reformat refused before read, update preserves type |
| `TestPlaceSyncsBeforeTheLastCopy` | Done | `internal/core/gptdisk/place_test.go` | Tagged `LINUX-EXT4-DISK-LAYOUT-Super-19` |
| `TestPlaceMarkIsNeverASuperblock` | Done | `internal/core/gptdisk/place_test.go` | Tagged `LINUX-EXT4-DISK-LAYOUT-Layout-1`, `Super-6` |
| `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` | Done | `internal/core/gptdisk/place_test.go` | Tagged `LINUX-EXT4-DISK-LAYOUT-Super-16` |
| `TestPlaceRefusesASectorSizeOtherThan512` | Done | `internal/core/gptdisk/place_test.go` | 0, 511, 513, 4096 |
| `TestJudgeReadsOnlyTheDisk` | Done | `internal/core/gptdisk/place_test.go` | No writes, shift verified, 4096 refused before read |
| `TestPlaceActsOnTheJudgment` | Done | `internal/core/gptdisk/place_test.go` | `LayoutNoZe` -> `PersistentActionFirstInstall` (see Review Gate NOTE 5) |
| `TestMarkBuilderIsTheMarkPlacementWrites` | Done | `internal/core/gptdisk/place_test.go` | Byte-for-byte match for both marks |
| `TestPlaceRecognisesOnlyAWholeZeRun` | Done | `internal/core/gptdisk/place_test.go` | Incomplete run and mixed host rejected |
| `TestPlaceRefusesAGokrazyIDOutsideTheLastRun` | Done | `internal/core/gptdisk/place_test.go` | AC-15 |
| `installer-relocated` / `qemu-relocated` | Changed | `plan/post-release/features/spec-onie-7-relocated-proof.md` | Owned by `spec-onie-7-relocated-proof.md` (see Work Not Done) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/gptdisk/gptdisk.go` | Done | Landed in `ee4fcab19f` |
| `internal/core/gptdisk/grow.go` | Done | Landed in `ee4fcab19f` |
| `internal/core/gptdisk/place.go` | Done | Landed in `ee4fcab19f`; extended by `b8df879f2f`, `8fcec2a722`, `2d4c71c3e3` |
| `internal/core/gptdisk/place_test.go` | Done | Landed in `ee4fcab19f`; extended by `b8df879f2f`, `8fcec2a722`, `2d4c71c3e3` |
| `internal/core/bootcode/rootarg.go` | Done | Landed in `ee4fcab19f` |
| `internal/core/bootcode/rootarg_test.go` | Done | Landed in `ee4fcab19f` |
| `internal/core/ext4fs/superblock.go` | Done | Landed in `ee4fcab19f` |
| `internal/core/ext4fs/superblock_test.go` | Done | Landed in `ee4fcab19f` |
| `internal/core/ext4fs/testdata/superblock-metadata-csum.bin` | Done | Landed in `ee4fcab19f` (1024 bytes) |
| `internal/test/gptfixture/gptfixture.go` | Done | Landed in `ee4fcab19f` |
| `docs/architecture/appliance/on-device-installer.md` | Done | Landed in `ee4fcab19f`; extended by `b8df879f2f`, `8fcec2a722`, `2d4c71c3e3` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Done | Landed in `ee4fcab19f` |
| `standards/onie/short/onie-nos-interface.md` | Done | Landed in `ee4fcab19f` |
| `internal/le/doc/wiring/allowlist.go` | Done | Commit A cleanup: removes `PackerBootStartLBA` allowlist entry |
| `internal/le/doc/check/retired_selector.go` | Done | Commit A cleanup: removes closed spec entry from `selectorDecisionCopies` |

### Audit Summary
- **Total items:** 34 (7 requirements, 9 ACs, 18 test rows; files audited above)
- **Done:** 33
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`installer-relocated` / `qemu-relocated` homed in `spec-onie-7-relocated-proof.md`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Lay Ze's four partitions after existing foreign partitions without modifying them | unit test + live QEMU | `TestPlaceAfterForeignPartitions`, `TestPlaceRefusesWithoutRoom` (main-thread `./le test unit pkg path ./internal/core/gptdisk path ./internal/core/ext4fs`, exit 0, `25.3s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-dc796ada.log`); live whole-disk reinstall proofs `INSTALL-QEMU: PASS` (`5m49s`), `INSTALL-ISO-QEMU: PASS` (`4m43s`) |
| Handle a lone Ze boot partition left by ONIE's uninstall | unit test | `TestPlaceTakesABootPartitionAnUninstallLeft`, `TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits` (relocated boot proof homed in `spec-onie-7-relocated-proof.md`) |
| Verify ext4 `metadata_csum` superblock checksum before trusting completed install | unit test | `TestReadSuperblockVerifiesTheChecksum` against real `superblock-metadata-csum.bin` fixture and `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` (`./le test unit pkg path ./internal/core/gptdisk path ./internal/core/ext4fs`, exit 0) |
| Refuse images lacking packer's `root=PARTUUID=.../PARTNROFF=1` and support single-pass streaming copy | unit test + live QEMU | `TestRootArgumentIsFoundInBothFiles`, `TestPlaceRefusesAnImageWithoutARootArgument`, `TestCopyReadsTheImageOnceInOrder`, `TestPlaceSyncsBeforeTheLastCopy`; `./le test unit pkg path ./internal/core/bootcode path ./internal/le/vendorpatch` (exit 0, `10.3s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-c8dcb55d.log`); `INSTALL-QEMU: PASS`, `INSTALL-ISO-QEMU: PASS` |
| Shared disk judgment and mark builder independent of image | unit test | `TestJudgeReadsOnlyTheDisk`, `TestPlaceActsOnTheJudgment`, `TestMarkBuilderIsTheMarkPlacementWrites`, `TestPlaceMarkIsNeverASuperblock` (`./le test unit pkg path ./internal/core/gptdisk`, exit 0, `63.9s`, log `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-bed1860f.log`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| `installer-relocated` / `test/install/qemu-relocated.ci` relocated QEMU proof (including the uninstalled-boot-partition boot clause of AC-25) | Relocated QEMU proof is scoped as its own spec after `onie-2` and `onie-4` land | `plan/post-release/features/spec-onie-7-relocated-proof.md` |
| ONIE-switch free-memory validation for `A-8` (holding boot partition in memory under ONIE) | `A-8` is confirmed for ISO/PXE callers via `INSTALL-QEMU: PASS` / `INSTALL-ISO-QEMU: PASS`; no ONIE switch environment exists until `onie-3` | `plan/post-release/features/spec-onie-3-installer.md` |
| Non-`standards/rfc/` discrimination records (`LINUX-EXT4-DISK-LAYOUT-Checksums-1`, `Checksums-2`, `Super-6`, `Super-10`, `Super-12`, `Super-16`, `Super-19`, `Layout-1`, `High-1`, and `ONIE-NOS-INTERFACE-x-2`/`x-4`) | Non-RFC publisher standards folder migration and record tooling are owned separately | `plan/post-release/engineering/spec-standards-folder-rfc-move.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | recorded by `./le spec review record spec plan/post-release/features/spec-onie-2-relative-partitions.md verdict CLEAN rounds 1` immediately after this edit (hash-pinned over Commit A files) |
| `./le spec review check` | run immediately after `review record` (see closure handback report) |
| Rounds | 1 (CLEAN: 0 BLOCKER, 0 ISSUE, 7 NOTEs) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, spec-completeness (`/ze-review-spec`), Go style 7-question pass (`docs/contributing/ze-go-style.md`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | — | Run 1 CLEAN (0 BLOCKER, 0 ISSUE) | — | — |

### Run 1 NOTEs (non-blocking)
- `NOTE-1`: `internal/core/bootcode/rootarg.go`, `cutOptionsPrefix` — checks `unicode.IsSpace(rune(line[len("options")]))` while `tokenSpans` checks `isASCIISpace`; a Latin-1 `0xA0`/`0x85` byte would match the prefix and still fail closed as missing `root=`.
- `NOTE-2`: `internal/core/gptdisk/place.go`, `classifyLayout` — uses a compound `&&` guard (`len(zeEntries) == 1 && gokrazyPart(zeEntries[0].GUID) == 1`).
- `NOTE-3`: `internal/core/gptdisk/place.go`, `Perform` — `permSize < sbStartOff+SectorBytes` check sits after writing boot/roots/reformat mark; unreachable from `Place` (which validates >=2048 bytes via `ext4fs.ReadSuperblock`) or `UpdatePlan` (`WritePersistent: false`).
- `NOTE-4`: `internal/core/gptdisk/place_test.go`, `TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits` — asserts `FreeFirstLBA`, `FreeSectors`, and `NeededSectors` on `*NoRoomError` (not `FreeLastLBA`, though `NoRoomError.Error()` prints it).
- `NOTE-5`: `internal/core/gptdisk/place_test.go`, `TestPlaceActsOnTheJudgment` — exercises only the `LayoutNoZe` path directly; sibling `TestPlace*` tests cover the other layouts.
- `NOTE-6`: `internal/test/gptfixture/gptfixture.go` — duplicates `TypeEFISystem`, `TypeExtendedBootLoader`, and `TypeONIEBoot` intentionally to avoid an import cycle with `internal/core/gptdisk`.
- `NOTE-7`: Light checks report pre-existing unrelated findings only: `./le repo check` (21 issues), `./le test weakened check` (35 weakened, 0 deleted), `./le doc check all` (1 catalog drift, 7 stale `diagnostics.go` anchors, stale `CORE.md` warning), `./le spec citation check` (6 dangling refs). None touch `onie-2` files.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/ext4fs/testdata/superblock-metadata-csum.bin` | Yes | `ls -la`: `1024 Dec 21 14:42` |
| `internal/core/bootcode/rootarg.go` | Yes | `ls -la`: `9512 Dec 21 15:01` |
| `internal/core/bootcode/rootarg_test.go` | Yes | `ls -la`: `4986 Dec 21 14:44` |
| `internal/core/ext4fs/superblock.go` | Yes | `ls -la`: `13859 Dec 21 16:06` |
| `internal/core/ext4fs/superblock_test.go` | Yes | `ls -la`: `15974 Dec 21 17:05` |
| `internal/core/gptdisk/gptdisk.go` | Yes | `ls -la`: `23778 Dec 21 16:44` |
| `internal/core/gptdisk/grow.go` | Yes | `ls -la`: `17382 Dec 21 14:43` |
| `internal/core/gptdisk/place.go` | Yes | `ls -la`: `36417 Dec 21 20:10` |
| `internal/core/gptdisk/place_test.go` | Yes | `ls -la`: `82936 Dec 21 16:45` |
| `internal/test/gptfixture/gptfixture.go` | Yes | `ls -la`: `13033 Dec 21 16:06` |
| `docs/architecture/appliance/on-device-installer.md` | Yes | `ls -la`: `79614 Dec 21 17:05` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Yes | `ls -la`: `14129 Dec 21 17:05` |
| `standards/onie/short/onie-nos-interface.md` | Yes | `ls -la`: `23572 Dec 21 17:05` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-7 | Refuses without room before writing | `TestPlaceRefusesWithoutRoom` (`place_test.go`) passed in `./le test unit pkg path ./internal/core/gptdisk` (`job-unit-pkg-bed1860f.log`) |
| AC-15 | Refuses gokrazy ID outside whole last run | `TestPlaceRefusesAGokrazyIDOutsideTheLastRun`, `TestPlaceRecognisesOnlyAWholeZeRun` passed (`job-unit-pkg-bed1860f.log`) |
| AC-17 | Refuses invalid/no-csum image perm when writing perm; accepts on update | `TestPlaceRefusesAnImageWithoutAPersistentFilesystem` passed (`job-unit-pkg-bed1860f.log`) |
| AC-22 | Refuses non-512 sector size before read/write | `TestPlaceRefusesASectorSizeOtherThan512` passed (`job-unit-pkg-bed1860f.log`) |
| AC-24 | Refuses image lacking packer `root=PARTUUID` | `TestPlaceRefusesAnImageWithoutARootArgument`, `TestRootArgumentIsFoundInBothFiles` passed (`job-unit-pkg-bed1860f.log`, `job-unit-pkg-c8dcb55d.log`) |
| AC-25 | Drops lone boot partition of any size, lays run from its start | `TestPlaceTakesABootPartitionAnUninstallLeft`, `TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits` passed (`job-unit-pkg-bed1860f.log`); boot leg owned by `spec-onie-7-relocated-proof.md` |
| AC-29 | `Judge` reads only disk, writes nothing; `Place` acts on judgment | `TestJudgeReadsOnlyTheDisk`, `TestPlaceActsOnTheJudgment` passed (`job-unit-pkg-bed1860f.log`) |
| AC-31 | `BuildMark` matches written marks; differs only in text field | `TestMarkBuilderIsTheMarkPlacementWrites`, `TestPlaceMarkIsNeverASuperblock` passed (`job-unit-pkg-bed1860f.log`) |
| AC-32 | Boot type written on first install; unspecified refused before read; updates unchanged | `TestPlaceWritesTheBootTypeItIsGiven` passed (`job-unit-pkg-bed1860f.log`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `gptdisk.Place` / `Perform` / `Judge` / `BuildMark` / `ext4fs.ReadSuperblock` / `bootcode.FindRootArgs` | `test/install/qemu-installer.ci` (via `./le test qemu installer`), `./le test qemu installer-iso` | `INSTALL-QEMU: PASS` (`5m49s`), `INSTALL-ISO-QEMU: PASS` (`4m43s`); `PackerBootStartLBA` wired directly in `place.go`, `findValidRun` (allowlist entry removed) |
| Relocated shared-disk install & lone-boot boot leg | `test/install/qemu-relocated.ci` (planned) | Homed in `Work Not Done` → `plan/post-release/features/spec-onie-7-relocated-proof.md` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-4 | confirmed | Every `gptdisk.Parse` caller checked against `main`: build-host callers (`cmd_build.go`, `push_image.go`, `perm.go`, `install_iso.go`) see whole-disk images; on-device `internal/component/host/storage_linux.go` already uses `pm.PartNumber` |
| A-8 | confirmed | Confirmed for ISO/PXE callers via `appliance-perm-kept-on-reinstall`'s `A-21` live QEMU proofs (`INSTALL-QEMU: PASS` in `5m49s`, `INSTALL-ISO-QEMU: PASS` in `4m43s`); ONIE-switch free-memory validation homed in `Work Not Done` → `plan/post-release/features/spec-onie-3-installer.md` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/appliance/on-device-installer.md` placement, mark table, `ReadSuperblock`, `FindRootArgs` anchors | Verified against `place.go`, `rootarg.go`, `superblock.go`, `place_test.go`, `rootarg_test.go`; `./le doc check all` reported 0 issues on `onie-2` files | Yes |
| `standards/linux/short/linux-ext4-disk-layout.md` `{gap}` removals (`Checksums-1/2`, `Super-10/12/16`) | Verified directly: no `{gap}` on those 5 rows; checkboxes `[ ]`; tags present in `superblock_test.go` and `place_test.go` | Yes |
| `standards/onie/short/onie-nos-interface.md` clause-scoped `{partial}` (`x-2`, `x-4`) | Verified directly: both cite `internal/core/gptdisk/place.go::Place` and `plan/post-release/features/spec-onie-3-installer.md` | Yes |
| `internal/le/doc/wiring/allowlist.go` & `retired_selector.go` | Removed `PackerBootStartLBA` (now called in `place.go`, `findValidRun`) and `spec-onie-2-relative-partitions.md` | Yes |
| Non-applicable categories (YANG/config/CLI/API/SDK/metrics/doctor/comparison/feature card) | No config, YANG, CLI, RPC, plugin, metric, or operator-visible surface added; `features/installation.md` updates with `spec-onie-3-installer` | Yes (No) |

# Spec: onie-4 -- Placement updates a Ze run in place and judges its persistent partition

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Sharing a disk with other partitions is added platform support; every device installed today owns its whole disk and is unaffected. |
| RFC gaps | - |
| Depends | `spec-onie-2-relative-partitions` is implemented on `main` (`ee4fcab19f`): the judgment, the placing operation, the copy, the mark builder and the `ext4fs.ReadSuperblock` checksum check this spec's rows extend. The other way round: `spec-appliance-perm-kept-on-reinstall` calls this spec's judgment of a persistent partition at a given entry and its update plan; `spec-onie-5-stopped-install-recovery` resumes the reformat this spec plans; `spec-onie-7-relocated-proof` proves the update and the reformat on QEMU |
| Phase | IMPLEMENT |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decisions D-4 and D-6). One of five children cut from the former onie-2 on 2026-11-29 (`spec-onie-2-relative-partitions.md` names all five). AC, test, risk and choice ids are the former spec's; Data Flow step 8 keeps its number.

## Task

On a disk that already holds a Ze run, placement updates that run in place: boot and the two root slots are rewritten from the new image, and the persistent partition, which holds the configuration, the keys and the identity, is not written (owner decision D-6 of the umbrella: a reinstall is an update, as a push is). The partition table is not written either: the run keeps its partition IDs, and the command line of the new boot partition is made to name them, which is what a push does on the device today.

Whether the persistent partition can be used is decided by what is on the disk, never by what the caller says, and it is recognized by a mark that is present, never by something that is absent. A superblock there that carries `metadata_csum` and passes its checksum is a finished install. This disk's first-install mark is a first install that stopped, which `spec-onie-5-stopped-install-recovery.md` resumes. Anything else is a persistent partition that cannot be used, and it may be a configured system: a sector of zeros, a damaged filesystem, one that is not ext4, a superblock without the checksum feature or one that fails its checksum, a mark written for another disk or another position, or a sector that cannot be read. Placement never reformats it without the operator's answer (`on-device-installer.md`, "Design decisions", the row on reformatting), which every call carries in the same shape. When the answer refuses, placement refuses before any write, with a typed error that says what it found, on which disk and at which entry. When it accepts, placement itself writes nothing: it returns a plan that says what it found and that the partition is to be reformatted, so its caller tells the operator before any byte of it is written; the plan writes a reformat's in-progress mark first, whose text differs from a first install's, so a reformat stopped part way is resumed only by a call whose answer accepts again. A partition that can be used is kept whatever the answer, and the plan says so. The words the operator reads, and the option that carries the answer, are the caller's: the ONIE installer (`spec-onie-3-installer.md`) wraps the refusal into an operator error whose fix names that option.

An earlier run is recognised by the partition IDs gokrazy's packer writes, so another gokrazy system that sat last on the same disk, with a persistent filesystem that carries the checksum feature, would be taken for an earlier Ze and updated the same way; without the feature its persistent partition cannot be used.

This spec also writes the two operations `spec-appliance-perm-kept-on-reinstall` calls beside spec-onie-2's: the judgment of a persistent partition at a given entry, which is the one rule of a persistent superblock, and the update plan of a judged disk, performed by spec-onie-2's copy from the image as a stream.

The clauses of AC-8, AC-23 and AC-28 that the device boots are proven by the update and reformat legs of `spec-onie-7-relocated-proof.md`, so this spec closes once those legs passed.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `internal/core/README.md`, `internal/appliance/README.md`
  → Constraint: "An image already in the field is the contract".
- [ ] `docs/architecture/appliance/on-device-installer.md`, "Design decisions"
  → Decision: a finished install is updated and its usable persistent partition kept; a partition that cannot be used is reformatted only on the operator's acceptance, given through one option the install command always takes (rows of 2026-11-29).
- [ ] `docs/architecture/appliance/ota-push.md`, "Decisions"
  → Constraint: a push's `bootonly` rewrites both command-line files with the running device's root identity.

**Key insights:**
- "Can be used" is one function, the judgment of a persistent partition at a given entry, so the three installers read it one way.
- An update writes no table and no byte of the persistent partition.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go` - `/update/bootonly` writes the boot filesystem it receives, then `switchRootPartition` replaces the `root=` argument of `/cmdline.txt` and `/loader/entries/gokrazy.conf` in place (`modifyCmdline`) with the one `rootdev.PartitionCmdline` answers. A pushed image's own partition IDs therefore never reach the device.
- [ ] `internal/core/ext4fs/superblock.go` - `ReadSuperblock`, with the checksum check spec-onie-2 adds; `ErrNotExt4` without the magic number.
- [ ] `internal/test/ext4fixture/fixture_linux.go` - `Mount` mounts a copy of a fixture in a guest test.
- [ ] `internal/core/opererr/opererr.go` - `Wrap` keeps a cause, so `errors.As` reaches a typed error under an operator error.

**Behavior to preserve:**
- A device that owns its whole disk takes a push and keeps its partition IDs exactly as today.

**Behavior to change:**
- Placement updates a run in place, keeps a usable persistent partition, and reformats one that cannot be used only when the operator's answer accepts it.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The push's rewrite of the boot command line | gokrazy `update.go` `/update/bootonly`, `switchRootPartition`, `modifyCmdline`; `ota-push.md` "Decisions" | After a pushed boot filesystem is written, replaces the `root=` argument of the two files so that it names the running device's boot ID | extends, by doing at install what the push does on the device: an update, a resumed install and an accepted reformat write no table, keep the run's IDs and put the run's boot ID in the `root=` argument of the two files of the boot partition they write. This runs before the installed system boots, so it cannot be the runtime's handler: the copy writes the ranges spec-onie-2's `rootarg.go` found |
| Placement's judgment and copy | `spec-onie-2-relative-partitions.md`, "Placement's operations" | The judgment reads a disk's table and layout; the copy performs a plan from the image read once, in order | extends: this spec fills the judgment's Persistent field, the placing operation's rows for a run, and adds the update plan and the judgment of a persistent partition at a given entry |
| The GPT leaf's errors | `gptdisk` `ErrInvalidTable`, `ErrUnsupportedDisk` | Sentinels tested with `errors.Is` | extends: the refusal of a persistent partition that cannot be used, when the answer refuses, is a new error type of the package, because its caller needs what was found, the disk and the entry as values; `errors.As` reaches it through any wrap. The update plan of a judgment that is not a usable run is refused with a sentinel wrapped with what the judgment found, and the judgment of a persistent partition at an entry the table does not hold, or at an unused entry, with another, wrapped with the number |
| The ext4 superblock reader | `internal/core/ext4fs` `ReadSuperblock` | With spec-onie-2's check, answers a superblock with `metadata_csum` only when its checksum matches | extends by use: it is the first of the two reads of step 8 |
| ext4 test fixtures | `internal/test/ext4fixture` `Mount` | Mounts a copy of a fixture in a guest run | extends by use: `TestReadSuperblockAfterTheKernelMountedIt` mounts `PermFormat`, unmounts it and reads its superblock |
| Operator errors | `internal/core/opererr` `Wrap` | Builds the message an operator reads | does not apply here: placement calls neither `New` nor `Wrap`; its caller that faces the operator does |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | The update follows the push's own rewrite of the command line, and the persistent judgment reads through `ext4fs` |
| `docs/architecture/appliance/on-device-installer.md` | Decisions | a page this spec modifies | "`internal/core/gptdisk` is the one reader of a GPT" | agrees | The persistent judgment reads the table placement's judgment parsed; the page gains the update, the six rows, the kinds and the reformat |
| `docs/architecture/appliance/ota-push.md` | Decisions | a page this spec modifies | "Stream bounded root, `bootonly`, and MBR boot-code payloads in that order" | agrees | The row's reason is that `bootonly` rewrites both command-line files with the running device's root identity. Placement's update does the same to the boot partition it writes, with the run's boot ID, and the page gains that sentence |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept. Thomas made this decision on 2026-11-28 for an installer that places Ze beside other partitions (the ONIE installer), and widened it on 2026-11-29 to every Ze installer. In his words (voice-transcribed), asked what a second ONIE install does to the Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", and of an install that wipes the configuration, that keeping it "is the basis of all router configuration". On 2026-11-29: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | Placement keeps this decision for whichever installer calls it: it knows no installer, and a run at entry 1 of a whole disk is a run like any other. The ISO and PXE installers keep it through the same judgment, so the three read "can be used" from one function. A finished install is read from the disk: a persistent superblock with `metadata_csum` and a matching checksum, because a first install writes the sector holding the magic number last (spec-onie-2, step 9). For such a run placement writes no table and lists boot and the two roots, never the persistent partition, so no caller can write it (AC-8); the new boot partition names the run's boot ID (AC-23). It offers no wipe of a usable persistent partition: the answer is read only for a partition that cannot be used (AC-28). The persistent partition is written without that answer only where placement can show no install completed: a disk with no run, and this disk's first-install mark (spec-onie-5, AC-14). An absence proves nothing, so a partition with neither a whole superblock nor that mark, a sector of zeros included, cannot be used and is refused unless the answer accepts (AC-20, AC-28). An image of another size is refused (AC-13). `permformat` with `metadata_csum` is already landed on `main` (phases 4 and 5 of the closed `spec-appliance-perm-grows-at-install.md`), so images built today carry `metadata_csum`; any pre-change lab device formatted without it lacks `metadata_csum`, and the row on metadata checksums (D-9) forbids reading it as a finished install. Under decided C-3 (a) such a partition cannot be used, so the refusing answer refuses the install and the accepting answer reformats it. The pre-release rule of `ai/META-DECISIONS.md` settles that meeting: "No release, version, tag or user consumes `main`", and "The code that converts one format change is written only once Ze has a stable release." No released device carries the earlier format, so (a) loses no user's configuration; converting it in place, C-3 (c), is the conversion code that rule defers, read here for the partition that holds the configuration. A lab unit formatted before `permformat` landed is reinstalled with the accepting answer after the installer told the operator what it found. The reading holds while no image built without `metadata_csum` is released: this set is post-release (umbrella D-16), and if a release ships such an image, keeping the configuration of the devices it installed becomes owed work, not a choice |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. In Thomas's words (voice-transcribed): "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | An update keeps the run's A/B layout as it is and rewrites only its boot and root slots |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. In Thomas's words (voice-transcribed): "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine"." | agrees | The placing operation takes the answer on every call, one value of two, the same whatever the disk holds; the judgment and the update plan take none, because a usable partition is kept whatever the answer. "Can be used" is read once, in step 8: a superblock with `metadata_csum` and a matching checksum. A usable partition is kept and the plan says so. One that cannot be used is refused, with the kind found, when the answer refuses; when it accepts, placement writes nothing itself and returns a plan that says what was found and that the partition is to be reformatted, so the caller tells the operator before the plan's first write, the reformat's mark (AC-28). That mark differs from a first install's, so the acceptance stays on the disk: a reformat stopped after it is resumed only on an accepting answer, and a refusing answer is refused under a kind of its own. An install ONIE starts by itself carries the answer recorded when its file was built, under the recommended (a) of `spec-onie-3-installer.md`'s C-19, so its rerun is not left stuck. The option's spelling is declared once, in `internal/core/installarg`, by `spec-appliance-perm-kept-on-reinstall` (its C-7 and C-8, decided by Thomas on 2026-12-21 as `accept | refuse | ask`, with `gptdisk`'s `ReformatAnswer` keeping two values `ReformatRefuse | ReformatAccept`); how the operator gives it is the installer's (umbrella D-10). A filesystem without the feature counts as one that cannot be used; bringing it up in place is C-3 (c), which the pre-release rule defers (the D-6 row above) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option." | agrees | Step 8 reads a superblock as a finished install only with the feature, crc32c and a matching checksum; one without the feature is a refusal of its own kind. The reader's check and the image's check are spec-onie-2's |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write" | agrees | An update writes no partition table and grows nothing, so no stop of it falls inside a table write |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image build on the build host (mkfs.ext4, tune2fs, and required e2fsck from internal/appliance/permformat), never formatted on first boot by the device. Subsequent install and update detection, growth, and ze doctor operate on that build-formatted partition. Thomas approved option (a) on 2026-12-20: "(Recommended) Format /perm at image build (implement spec-appliance-perm-format.md as designed, then close spec-appliance-perm-grows-at-install.md)"." | agrees | Aligns with C-3(a): images already carry the `permformat` ext4 filesystem with `metadata_csum` built on the host; placement updates boot and root slots while keeping a usable `/perm`, and reformats an unusable one from the image's `/perm` only on operator acceptance. |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the existing mechanism an update follows) | "The pinned runtime's `/update/bootonly` handler writes the boot filesystem it receives to `rootdev.Partition(rootdev.Boot)`, then replaces the `root=` argument of `/cmdline.txt` and of `/loader/entries/gokrazy.conf` on that partition, in place, with `root=` and what `rootdev.PartitionCmdline` answers for the active root; it refuses a replacement longer than the file and pads a shorter one with spaces." | agrees | An update does at install what this handler does at push. Placement always writes root A as the root to boot, because it writes both slots from the image, so it replaces the ID and keeps the image's `PARTNROFF=1` |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (the census row of `switchRootPartition`) | "In the pinned runtime's `update.go`, `switchRootPartition` has two callers: `nonConcurrentSwitchHandler`, which `initUpdate` registers for `/update/switch` with the inactive root slot, and the `/update/bootonly` handler, which passes `rootdev.ActiveRootPartition()`." | agrees | Both go through `rootdev.PartitionCmdline`, which is relative already, so neither is changed |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (an update reads a superblock the device's kernel wrote again, AC-8; comparing the sector with an image's, set aside) | "At a read-write mount the Linux kernel writes the superblock of an ext4 filesystem again: `__ext4_fill_super` calls `ext4_setup_super`, which adds one to `s_mnt_count`, sets `s_mtime` and calls `ext4_commit_super`; that function sets `s_wtime` and `s_kbytes_written` through `ext4_update_super`, then, on a filesystem with `metadata_csum`, sets `s_checksum` to the checksum of the superblock as it now stands (`ext4_superblock_csum_set`), and only then writes the superblock. Every write of the superblock through `ext4_commit_super` recomputes the checksum the same way." | agrees | A completed install's superblock may be one the kernel wrote at the device's first read-write mount, which no longer equals the image's, and its checksum matches what it holds: placement reads it as a finished install by its checksum, never by comparing it with an image. `TestReadSuperblockAfterTheKernelMountedIt` reads such a superblock |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (the repair Known Limitations names) | "`e2fsck -b <superblock>` checks a filesystem from a backup superblock in place of the primary one, and, when the filesystem is not opened read-only, updates the primary superblock when the check completes." | agrees | Known Limitations names it as the repair of a persistent partition whose primary superblock fails its checksum; which system on a switch carries `e2fsck` has not been read |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract obligation (the feature that makes a checksum exist) | "[LINUX-EXT4-DISK-LAYOUT-Super-16] [MUST] 0x400 - This filesystem supports metadata checksumming. (§Super Block)" | agrees | A run's superblock without bit 0x400 is the kind superblock without checksum, never an update. `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark` carries `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16`; `spec-onie-2` already removed its `{gap}` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The placing operation of spec-onie-2, on a disk whose judgment's layout is a run (step 6 of that spec).
- The judgment of a persistent partition at a given entry: a disk, its geometry, a parsed table of that disk and an entry number.
- The update plan: a judgment.

### Transformation Path
8. A run exists. The image's boot and root partitions must have the sizes of the run's; if not, placement refuses before writing and names both sizes. Placement reads the superblock of the run's persistent partition with `ext4fs.ReadSuperblock`. When the answer is `ErrNotExt4`, it reads the superblock sector a second time, itself, to compare it with the two marks (spec-onie-2, step 7). The six rows cover every answer of the two reads:

   | What the run's persistent partition holds | What placement does |
   |-------------------------------------------|---------------------|
   | A superblock that proves itself whole: `ReadSuperblock` answers one with `metadata_csum`, which it answers only when the checksum type is crc32c and the checksum matches | Usable: an update, whatever the answer. The plan lists boot, root A and root B only and records the persistent partition as found usable and kept. It is not in the plan, so no caller can write it, and its entry keeps its extent, grown or not |
   | A superblock without `metadata_csum` | Cannot be used; the answer decides (below). Placement's own install always leaves the feature, so this is not a superblock it wrote, unless a stop inside its last write left it (spec-onie-5); it is never an update |
   | `ErrNotExt4`, and a sector equal to this disk's first-install mark | A first install stopped before its last write, resumed whatever the answer: `spec-onie-5-stopped-install-recovery.md` |
   | `ErrNotExt4`, and a sector equal to this disk's reformat mark | A reformat the operator accepted stopped before its last write; cannot be used, under the kind interrupted reformat. With the accepting answer the reformat is resumed: the plan is the accept row's below, and it records the partition as reformatted at the operator's acceptance. With the refusing answer placement refuses before any write, and the caller's message says the partition was being reformatted and cannot be used, its fix line giving the accepting answer. It is never read as the third row |
   | `ErrNotExt4`, and any other content: only zeros, either mark for another disk or first sector, either mark with a byte after its text that is not zero, any other bytes | Cannot be used; the answer decides. Zeros are what an erased sector reads as, so they say nothing about whether an install completed; the partition may be a completed install whose superblock was damaged, or a filesystem that is not ext4, and D-6 forbids writing over either on placement's own judgment |
   | Any other answer of `ReadSuperblock` (sectors it cannot read, a magic number followed by a superblock it cannot use, a checksum type or checksum that is wrong), or `ErrNotExt4` followed by a failure of placement's own read | Cannot be used; the answer decides. The refusal keeps that error as its cause, and a sector it could not read or whose checksum failed is never taken for a mark, for zeros or for other content |

   The first five rows cannot overlap: both marks hold zeros where ext4 keeps its magic number, the marks differ in their text, and the first two rows differ by the feature bit. The second, fourth, fifth and sixth rows are the partitions that cannot be used, and only they read the answer:

   | Reformat answer | What placement does with a persistent partition that cannot be used |
   |-----------------|----------------------------------------------------------------------|
   | refuse | It refuses before any write, with the typed error below |
   | accept | It writes nothing itself. It returns a plan whose record says the partition is to be reformatted and carries the kind found, so the caller tells the operator before the plan's first write. The plan lists the reformat's mark written into the superblock sector and synced, then all four partitions, the superblock sector last. The image's persistent partition must fit the run's entry, or placement refuses before writing. No table is written. A stop after the mark is on the disk leaves this disk's reformat mark, which the next placement takes by the fourth row, so no call reformats on an answer that refuses. An install ONIE starts by itself gives the answer recorded when its file was built (`spec-onie-3-installer.md`, C-19 (a)) |
   | none given | Refused before any read (spec-onie-2, step 5) |

   The plan always carries one record of what placement found and did to the persistent partition, which its caller reports to the operator: kept; written by a first install (spec-onie-2); written by a resumed first install (spec-onie-5); or reformatted at the operator's acceptance, with the kind found, interrupted reformat when the call resumed one.

   The refusals are one typed error of `gptdisk`, the same type for every refusing row. It is not an operator error: it carries what placement found, as values.

   | Field | Type | Description |
   |-------|------|-------------|
   | Disk | 16-byte disk ID | the disk's ID from the primary GPT header, in the order the disk stores it. Placement holds the disk with no path; the caller adds the device path it opened |
   | Entry | entry number | the entry number of the run's persistent partition |
   | Found | one of the six kinds below | what the superblock sector holds |
   | Cause | error | for the unreadable kind only: the error `ReadSuperblock` answered when it is not `ErrNotExt4`, its checksum refusal included, or the error of placement's second read. The type's unwrap answers it |

   | Kind | The sector holds |
   |------|------------------|
   | Zeros | 512 zero bytes |
   | Foreign mark | either mark's text, a disk ID, a first sector and 456 zero bytes, where the disk ID is not this disk's or the first sector is not this partition's |
   | Interrupted reformat | this disk's reformat mark, whole |
   | Other content | any other bytes without the ext4 magic number: a superblock whose magic number was destroyed, either mark's text with a byte that is not zero in its rest, anything else |
   | Superblock without checksum | an ext4 superblock `ReadSuperblock` answers, whose feature set lacks `metadata_csum` |
   | Unreadable | `ReadSuperblock` answered an error other than `ErrNotExt4` (a read that failed, a superblock it cannot use, a wrong checksum type or checksum), or answered `ErrNotExt4` and the second read failed |

   The error's own text is one line that states the kind, the disk ID and the entry number; it is evidence, not the message the operator reads. A caller reaches the type with `errors.As` through any wrap. Placement holds no install command and no option name. The message and its fix are the caller's (`ai/rules/user-facing-errors.md`): the ONIE installer wraps the typed error with `opererr.Wrap`. Its first line names the disk by the device path, the partition by its entry number, and what the superblock sector holds; its second line says the partition may hold the configuration of a finished install, which an install never writes over without the operator's acceptance, and that the command below reformats it and erases what it holds; its last line is the same install command with the option that accepts the reformat. For the interrupted-reformat kind the first line says the partition was being reformatted, after an earlier acceptance, and cannot be used until that reformat finishes. The typed error stays the cause, so the operator error is built once, by the caller.

   In the update row, the resume row and an accepted reformat, placement writes no table, except the recovery writes of spec-onie-5 beside one of this disk's marks: the four entries keep their sectors, their unique IDs and their names. The image's boot partition names the image's own boot ID in its two command-line files, which differs from the run's when the images were built under different hostnames (the packer derives it from the hostname, `NewPackForHost`; a Facts row cited in spec-onie-2). So the plan carries two replacements for the boot partition in all three cases: for each file, the byte range of the ID inside its `root=` argument, found by spec-onie-2's `rootarg.go`, and the run's boot ID in the packer's text form, 36 characters of lower-case hexadecimal, the length of the ID it replaces. This is what `/update/bootonly` does after a push, done before the installed system boots. When the two IDs are equal, a replacement holds the image's own bytes.

   The update plan, the fourth operation, answers for a judgment of a run read from the primary or the intermediate primary whose persistent partition can be used: the run's boot partition and two roots as the ranges to write, the run's boot ID for the two replacements, the persistent partition recorded as kept and its entry number. Every other judgment is refused with the sentinel of the errors row, naming what was found, so no judgment the placing operation refuses or reformats becomes an update here. A usable run read from the backup beside a torn primary is refused too; its repair is the caller's (Known Limitations of spec-onie-5). The copy of spec-onie-2 performs it, refusing before its first write a head whose boot or root sizes are not the run's (AC-13).

   The judgment of a persistent partition at a given entry, the second operation, reads that entry's superblock sector with `ReadSuperblock`, and a second time when the first read answers `ErrNotExt4`, and answers this step's row for it: usable, this disk's first-install mark, or one of the six kinds with its cause, the marks compared with the mark builder's answer for the table's disk ID and that entry's first sector. It reads no byte of any image and no other sector. Before any read it refuses a sector size other than 512 with `ErrUnsupportedDisk`, and an entry number the table does not hold or an unused entry with the sentinel wrapped with the number. The judgment of the disk calls it for a run's persistent partition, and a caller that judges another Ze entry, such as phase 9 on a Ze entry outside a whole run (its C-13), calls it too, so no second superblock rule exists.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `gptdisk` ↔ its caller | the typed refusal, reached with `errors.As`; the plan's record of the persistent partition | No |

### Changed-Wire Census

**Search evidence:** the wires are the boot command line's `root=` argument, the ext4 superblock of a run's persistent partition, the in-progress mark and the GPT of a disk that holds a run. `modifyCmdline(` and `switchRootPartition(` were searched in the runtime's `update.go`; `PARTNROFF` in `internal`, `cmd` and `pkg` finds no writer in Ze's code. Positive control: `/update/bootonly` in `update.go`. The image's argument and the first install's mark are spec-onie-2's census rows.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| boot command line | writer | gokrazy `update.go` `switchRootPartition`, from `/update/bootonly` and `nonConcurrentSwitchHandler` | `update.go`, through `modifyCmdline`; `enableTestboot` leaves `root=` as it finds it | preserved: `PartitionCmdline` is relative already |
| boot command line | writer | the copy with the plan's replacements (new) | new | new: on an update, a resumed install and an accepted reformat, both files carry the run's boot ID, each keeping its length |
| boot command line | reader | the boot code and kernel under BIOS, systemd-boot and the kernel under UEFI, then `rootdev` through `/proc/cmdline` | outside the repository; `rootdev.go` | preserved: the argument keeps the packer's form and names an ID the disk carries |
| ext4 superblock | writer | the Linux kernel at a read-write mount, through `ext4_commit_super` | a row of `on-device-installer.md`, "Facts" | relied on: it recomputes the checksum before each write, so a mounted install's superblock still proves itself whole |
| ext4 superblock | reader | the judgment of a persistent partition (new) | new | new: only a superblock with `metadata_csum` and a matching checksum is usable; its absence decides nothing by itself |
| in-progress mark | writer | the copy, the reformat's mark as an accepted reformat's first write (new) | new | new: one sector in the superblock sector of a partition that cannot be used, which the operator accepted to reformat |
| in-progress mark | reader | the persistent judgment's comparison with the reformat mark (new) | new | new: this disk's reformat mark resumes with the accepting answer and is refused as an interrupted reformat with the refusing one |
| GPT | writer | placement on a disk that holds a run (update, accepted reformat) | new | preserved: no table is written, so the entries keep their sectors, IDs and names |
| GPT | reader | the judgment of spec-onie-2, which reads the run | `spec-onie-2-relative-partitions.md` | preserved by this spec |

### Integration Points
- The ONIE installer of `spec-onie-3-installer.md` reaches the typed refusal with `errors.As`, wraps it with `opererr.Wrap`, passes the reformat answer parsed through `internal/core/installarg`, and reports the plan's record before it performs the plan. That spec owes the message, the report and their tests; `gptdisk` does not import `opererr`.
- The ISO and PXE installers of `spec-appliance-perm-kept-on-reinstall` call the update plan and its copy on a run whose persistent partition can be used, call the judgment of a persistent partition at a given entry on a Ze entry outside a whole run, and map the judgment and the answer to their own action. Placement holds none of their rules.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every superblock is read through `ReadSuperblock`; every plan is performed by spec-onie-2's one copy |
| No unintended coupling (components stay isolated) | Yes | `gptdisk` holds no installer code and imports no `opererr`; the caller builds the operator error |
| No duplicated functionality (extends existing, does not recreate) | Yes | The update follows `/update/bootonly`'s rewrite; one function judges every persistent superblock |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No wire encoding path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No command, YANG or plugin; the types live in the `gptdisk` leaf |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The kinds and marks are values of `gptdisk`, read through `errors.As` and the judgment's fields, never matched by name; the answer's spelling is `installarg`'s alone |

## Risks & Assumptions

### Assumptions
This spec rests on no assumption of its own: the kernel's rewrite of the superblock at a mount is a Facts row, proven in the guest by `TestReadSuperblockAfterTheKernelMountedIt`, and A-8, on holding the boot partition in memory, is spec-onie-2's.

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-7 | A foreign partition is mistaken for an earlier Ze run | Another system's boot and root partitions are rewritten | The prefix is the one gokrazy's packer gives every image, so a match means a gokrazy system, which on a Ze switch is an earlier Ze. All four IDs must match in order, share one host part and be last by sector (spec-onie-2, step 6). Another gokrazy system whose persistent filesystem carries `metadata_csum` and a matching checksum is updated as an earlier Ze is, its persistent partition kept; without the feature it cannot be used, and its data is lost only on the operator's acceptance. Which features another gokrazy system's filesystem carries was not read, and neither result depends on it. A gokrazy ID anywhere else is refused (AC-15) |
| R-9 | The primary superblock of a completed install's persistent partition is destroyed, and an install that took "no superblock" for "never completed" would write the partition from the image | The configuration is gone after a reinstall | "Never completed" is read from one thing only, this disk's first-install mark, which a completed install replaced with its last write. A destroyed superblock leaves whatever destroyed it, zeros included, which is a partition that cannot be used: refused (AC-20), or written only when the operator, told what was found, accepts (AC-28). No accident writes the mark's text, this disk's ID, this partition's first sector and zeros after them |
| R-12 | An update, or a stopped first install run again, uses an image built under another hostname, so the image's command line names a boot ID no partition of the disk carries | The kernel finds no root, or the runtime stops with "PARTUUID=... not found" | The run keeps its IDs, and the boot partition is written with the run's boot ID in both files, as a push does (AC-23). The mark names the disk's ID and first sector, which nothing rewrites, so a resumed install still finds it (AC-21, spec-onie-5). `TestPlaceUpdateNamesTheRunsBootID` proves the update; the update leg of spec-onie-7 boots an image built under another hostname |
| R-17 | The operator accepts a reformat by habit, or a script gives the accepting answer on every machine, and a persistent partition that held a configuration is reformatted | A switch's configuration is gone after a reinstall | The row on reformatting makes the answer the operator's, the same on every machine, so a script that always accepts is the operator's choice. Placement never reformats a usable partition (AC-28), and its plan says what was found before any of it is overwritten. A filesystem formatted before `metadata_csum` cannot be used; only a lab unit holds one, and bringing it up in place is C-3 (c), owed once a release has shipped an image built before `permformat` landed (`spec-appliance-perm-grows-at-install.md`, closed) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A reinstall writes over a configured persistent partition, or refuses one that can be used |
| How is it reverted? | A commit revert; no device in the field holds a placed run |
| Who else touches this path? | `spec-onie-3-installer` (the operator error, the answer), `spec-appliance-perm-kept-on-reinstall` (the update plan and persistent judgment), and the other children of this set |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A second placement on a disk that holds a completed Ze install | → | `gptdisk` placement, the update in place | `TestPlaceUpdatesARunInPlace`; the update leg of `./le test qemu installer-relocated` (spec-onie-7) |
| A placement on a disk whose run's persistent partition cannot be used, with each reformat answer | → | `gptdisk` placement, the reformat answer, the plan's record | `TestPlaceReformatsOnlyWithTheOperatorsAnswer`; the reformat leg of `./le test qemu installer-relocated` (spec-onie-7) |
| The judgment of a persistent partition at a given entry, then the update plan and its copy from the image as a stream, as the ISO and PXE installers of phase 9 call them | → | `gptdisk` persistent judgment, update plan, spec-onie-2's copy | `TestJudgePersistentAtAGivenEntry`; `TestUpdatePlanOnlyForAUsableRun`; `TestCopyReadsTheImageOnceInOrder` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-8 | Placement on a disk that holds a Ze run whose persistent partition holds an ext4 superblock with `metadata_csum` and a matching checksum, whether as the image wrote it or as the kernel left it after the device mounted it read-write (it writes the superblock again at that mount and recomputes the checksum), with an image whose boot and root partitions have the same sizes, and either reformat answer | No table is written: the four entries keep their sectors and their unique IDs; the plan lists boot, root A and root B and does not list the persistent partition; once the plan is performed, the device boots the new image and reads back a file written to the persistent partition before the update (the update leg of spec-onie-7). The same holds when an earlier update of that disk was stopped part way | Foreign partitions, the partition table and the persistent partition survive byte for byte, because a reinstall is an update (D-6). The earlier boot and root contents do not, because the new image replaces them |
| AC-13 | The same disk, with an image whose boot or root partition size differs from the run's; or a run whose persistent partition is to be written (AC-14, AC-28) and is smaller than the image's | Placement refuses before writing anything and names the two sizes and the partition | The disk survives unchanged, the earlier Ze included |
| AC-20 | Placement on a disk that holds a Ze run whose persistent partition holds no ext4 superblock and whose superblock sector is not this disk's in-progress mark: a sector of zeros, a superblock whose magic number was destroyed, a mark carrying another disk's ID or another first sector, a mark followed by a byte that is not zero; or an ext4 superblock without `metadata_csum`; or a superblock with it whose checksum type or checksum is wrong, a torn last write of a first install included (spec-onie-5); or whose superblock cannot be read, by `ReadSuperblock` or by placement's own second read; in each case with the reformat answer that refuses | Placement refuses before writing anything, with the typed error of step 8: it carries the disk's ID, the persistent partition's entry number and the kind step 8 assigns to what the sector holds (zeros; a foreign mark; other content, for the destroyed magic number and the mark followed by a byte that is not zero; a superblock without checksum; unreadable, with the error `ReadSuperblock` answered, its checksum refusal included, or the error of the second read, as its cause). `errors.As` finds it in the error placement answers. Placement builds no operator message for it; its caller does | The disk survives unchanged, the persistent partition included, because it may be a configured system (D-6) |
| AC-23 | Placement on a disk that holds a Ze run, completed or stopped, with an image built under another hostname, so that its four partition IDs differ from the run's | In the boot partition the plan writes, the `root=` argument of `/cmdline.txt` and of `/loader/entries/gokrazy.conf` names the run's boot ID in place of the image's; each file has the length it has in the image, and every other byte of the partition is the image's. Once the plan is performed, the device boots (the update leg of spec-onie-7), and its persistent partition has the unique ID it had before. With an image built under the run's own hostname the boot partition written equals the image's, byte for byte | The partition table survives byte for byte, primary and backup, as it does across `appliance push`. The image's own partition IDs do not reach the disk |
| AC-28 | A run whose persistent partition cannot be used (each kind of step 8), placed with the answer that accepts a reformat; the same disk with the answer that refuses; a call with no answer; a run whose persistent partition can be used, placed with the accepting answer; and an accepted reformat stopped after its mark reached the disk, placed again with the refusing answer and with the accepting one | With acceptance: placement writes nothing before it returns, and its plan records the persistent partition as to be reformatted with the kind found, lists the reformat's mark first and then all four partitions, the superblock sector last; once performed the device boots and the sector holds the image's superblock (the reformat leg of spec-onie-7). With refusal: AC-20. With no answer: a refusal before any read. A usable partition is kept and recorded as kept, whatever the answer, as AC-8. The stopped reformat, its superblock sector holding this disk's reformat mark: with the refusing answer, placement refuses before any write with the typed error of the interrupted-reformat kind, and never reads that mark as a first install's; with the accepting answer, it resumes the reformat as a new acceptance plans it and records the partition as reformatted at the operator's acceptance, the kind found being interrupted reformat | With refusal, the disk survives unchanged, the stopped reformat's included. With acceptance, the partition table, foreign partitions and the run's entries survive; the persistent partition's contents do not, because the operator accepted their loss after being told what was found |
| AC-30 | The update plan of each judgment of AC-29, then its copy from the image as a stream read once, in order | Only a run read from the primary or the intermediate primary whose persistent partition can be used gives the plan; every other judgment is refused, naming what was found. The copy reads the whole image once, writes the boot partition with the run's boot ID, root A and root B, syncs, and answers the image's first 440 bytes; it refuses, before its first write, a head whose sizes or partition order differ and a boot partition without the root argument. The plan of the placing operation is performed by the same copy | The table, the persistent partition, the first sector and foreign partitions survive byte for byte |
| AC-33 | The judgment of a persistent partition at a given entry, for an entry whose superblock sector holds each content of step 8's rows, for an entry that is not a run's (entry 4 of a Ze layout outside a whole run), for an entry number the table does not hold or that is unused, and for a sector size other than 512 | For each content it answers the persistent row the judgment of the disk answers for a run's persistent partition holding the same sector, the cause included for the unreadable kind; it reads only that superblock sector, twice when the first read answers `ErrNotExt4`; the two refusals are answered before any read | The disk survives byte for byte |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPlaceUpdatesARunInPlace` | `internal/core/gptdisk/place_test.go` | AC-8: no byte of the primary or backup table changes, three ranges listed, the persistent entry's extent and bytes unchanged, the persistent entry's number reported; and the same result when a first update was stopped after any one of its copies | |
| `TestPlaceUpdateNamesTheRunsBootID` | `internal/core/gptdisk/place_test.go` | AC-23, R-12: with an image of other partition IDs, the boot partition on the disk after the plan is performed equals the image's except the two ID ranges, which hold the run's boot ID; both files keep their length; the table is unchanged. With an image of the run's own IDs the boot partition equals the image's | |
| `TestPlaceRefusesAnUpdateOfAnotherSize` | `internal/core/gptdisk/place_test.go` | AC-13, both conditions | |
| `TestReadSuperblockAfterTheKernelMountedIt` | `internal/core/ext4fs/superblock_integration_linux_test.go` | AC-8, in the guest, the Facts row of `on-device-installer.md` on the kernel's write of the superblock at a read-write mount: `ext4fixture.PermFormat`, carrying `metadata_csum`, is mounted read-write with `ext4fixture.Mount` and unmounted; its superblock now differs from the one `Make` wrote in the mount count and is answered by `ReadSuperblock` with the feature reported, so the kernel's recomputed checksum passes the reader's check | |
| `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark` | `internal/core/gptdisk/place_test.go` | AC-20, R-9: sectors the test builds byte by byte, each refused before any write, with the kind step 8 assigns: only zeros (zeros); a superblock with its magic number destroyed (other content); the mark with another disk ID (foreign mark); the mark with another first sector (foreign mark); the mark with one byte after it that is not zero (other content); the same three for the reformat's mark (foreign mark, foreign mark, other content); a whole ext4 superblock without `metadata_csum` (superblock without checksum). Tag: `RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16` | |
| `TestPlaceRefusalCarriesWhatItFound` | `internal/core/gptdisk/place_test.go` | AC-20, AC-28: for one sector of each of the six kinds, interrupted reformat included, `errors.As` finds the typed refusal in the error placement answers, and again once that error is wrapped by `fmt.Errorf` with `%w`; the refusal holds that kind, the disk ID of the primary header, and the entry number of the run's persistent partition; for the unreadable kind `errors.Is` finds the read error the test injected, and for the other five kinds the cause is empty | |
| `TestPlaceRefusesAnUnreadablePersistentPartition` | `internal/core/gptdisk/place_test.go` | AC-20, step 8, last row: a read error on the run's persistent partition, a magic number followed by a superblock `ReadSuperblock` cannot use, a superblock with `metadata_csum` whose stored checksum does not match, and a disk that answers `ReadSuperblock`'s read with a sector without the magic number and then fails placement's second read of that sector, are each a refusal of the unreadable kind whose cause is that error, never read as the mark, and nothing is written | |
| `TestJudgePersistentAtAGivenEntry` | `internal/core/gptdisk/place_test.go` | AC-33: on the disks of `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark`, `TestPlaceRefusesAnUnreadablePersistentPartition` and `TestPlaceReformatsOnlyWithTheOperatorsAnswer`, and on a disk whose Ze entries are not a whole run (one root slot missing) with each of those sectors at entry 4, the operation given the entry answers the same persistent row, and the same cause for the unreadable kind, as the judgment of the disk answers for the run holding that sector; the test's disk records the reads and no write, and only the entry's superblock sector is read; entry number 0, an entry number one above the table's count, an unused entry and a 4096-byte sector size are refused before any read, and the table's last entry, used, is judged | |
| `TestUpdatePlanOnlyForAUsableRun` | `internal/core/gptdisk/place_test.go` | AC-30: a judgment of a run whose persistent partition can be used, read from the primary and from the intermediate primary, gives the update plan, recording the partition as kept and naming its entry; a judgment of each other layout and persistent kind, and of a usable run read from the backup beside a torn primary, is refused, naming what was found | |
| `TestCopyReadsTheImageOnceInOrder` | `internal/core/gptdisk/place_test.go` | AC-30: the copy, given the image as a reader that fails any read out of order and counts its bytes, reads every byte once, to the end, for an update plan, for a first install's plan and for an accepted reformat's; on the update it writes the boot partition with the run's boot ID, root A and root B, and no byte of the table, of the persistent partition or of the first sector, syncs, and answers the image's first 440 bytes | |
| `TestCopyRefusesBeforeItsFirstWrite` | `internal/core/gptdisk/place_test.go` | AC-30: a head whose boot or root sizes are not the run's, a head whose partitions do not lie boot, root A, root B, persistent, ascending, a head other than the table the plan was built from, and a boot partition without the root argument are each refused with no write by the copy; for an accepted reformat, the mark is not written | |
| `TestPlaceReformatsOnlyWithTheOperatorsAnswer` | `internal/core/gptdisk/place_test.go` | AC-28: for one sector of each kind that cannot be used, the accepting answer gives a plan that records the reformat and the kind found, lists the mark first and the superblock sector last, and placement itself wrote no byte; the refusing answer gives the typed refusal and no write; a call with no answer is refused before the disk is read; a usable partition is kept and recorded as kept under both answers; an accepted reformat stopped after its mark, placed again with the refusing answer, is refused with the interrupted-reformat kind and no write, and is never read as a first install's mark; placed again with the accepting answer, it is resumed, the plan recording the partition as reformatted at the operator's acceptance with the kind interrupted reformat; a first install's mark is resumed under both answers | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| entry number given to the judgment of a persistent partition | 1 to the table's entry count, and a used entry | the table's entry count, used | 0 | entry count plus 1 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `installer-relocated` | `internal/le/test/qemu/install_relocated.go`, written by `spec-onie-7-relocated-proof.md` | Its update leg places a newer image built under another hostname on an installed disk, boots from the IDs the disk had and reads back a file written before the update (AC-8, AC-23); its reformat leg zeroes the superblock sector, sees the refusing answer refused and the disk unchanged, then the accepting answer reformat the partition and the device boot (AC-28) | |
| `qemu-relocated` | `test/install/qemu-relocated.ci`, written by `spec-onie-7-relocated-proof.md` | The `.ci` carrier that runs that proof under `./le test functional installer` | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol with a peer.

## Files to Modify
- `internal/core/gptdisk/place.go` - created by `spec-onie-2` (`ee4fcab19f`); this spec verifies/completes the rows of step 8 for a run, the typed refusal and its kinds, the reformat's plan, the update's replacements, the update plan, and the judgment of a persistent partition at a given entry
- `internal/core/gptdisk/place_test.go` - created by `spec-onie-2` (`ee4fcab19f`); this spec adds any missing update/reformat/persistent-judgment tests from the Unit Tests table
- `docs/architecture/appliance/on-device-installer.md` - the update in place, the six rows, the kinds and the typed refusal, the reformat on the accepting answer after the caller told the operator, the update plan and the judgment of a persistent partition at a given entry, as the rows of "Design decisions" of 2026-11-29 require them
- `docs/architecture/appliance/ota-push.md` - an update at install replaces the boot ID in the two command-line files as `bootonly` does

## Files to Create
- `internal/core/ext4fs/superblock_integration_linux_test.go` - `TestReadSuperblockAfterTheKernelMountedIt`, a guest test over `ext4fixture.Mount`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No config and no RPC |
| YANG validation constraints | N-A | Same |
| YANG custom validators | N-A | Same |
| CLI commands/flags | No | The install option is `installarg`'s, `spec-appliance-perm-kept-on-reinstall` |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No config |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No command output |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | The typed refusal leaves placement as values; the ONIE installer turns it into an operator error with its fix line and owns its code |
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
| 6 | Has a user guide page? | No | The operator meets the update through `spec-onie-3-installer`'s guide page |
| 7 | Wire format changed? | No | The reformat mark's field table is spec-onie-2's |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | One more tag on `LINUX-EXT4-DISK-LAYOUT-Super-16`, whose `{gap}` `spec-onie-2` already removed |
| 10 | Test infrastructure changed? | No | |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `on-device-installer.md`, `ota-push.md`, as Files to Modify says |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 12 |
| 17 | Existing docs show config/CLI/API examples for this area? | No | |

## Design presentation

### What changes

Laying an image on a disk that already holds a Ze install is an update, not a wipe: boot and the two root slots are rewritten and the persistent partition, with the configuration, is left as it is. The partition table is not written: the partitions keep their IDs, and the new boot partition's command line is made to name them, which is what `appliance push` already does. A persistent partition whose superblock passes its checksum is read as a finished install. One that holds anything else, a sector of zeros included, cannot be used and is never written over without the operator's answer, which the install always takes in the same form. With the refusing answer the install stops before any write and says what that sector holds, on which disk and at which partition, and the installer shows the same command with the option that accepts a reformat. With the accepting answer the installer first tells the operator what was found and that the partition is reformatted, then writes it from the image. A reformat that a power cut stopped is finished only by an install that accepts again. A usable partition is kept whatever the answer, and the installer says so. The ISO and PXE installers judge the persistent partition with the same function.

### Before and after

1. A disk that already holds a Ze install, and a newer image. After: boot and the root slots hold the new image, and the configuration written before is still there after the reboot. The partition table is byte for byte what it was, also when the new image was built under another hostname: the device boots from the IDs its disk had, as after `ze-host appliance push`. If the new image's boot or root partition has another size, placement refuses before writing and names the sizes.
2. A Ze run whose persistent partition holds neither a filesystem nor this disk's mark, for example a sector of zeros or a superblock that fails its checksum. After, with the refusing answer: placement refuses before writing, naming the disk, the partition and what its superblock sector holds; the ONIE installer ends with the same command and the accepting option. With the accepting answer: the installer says what it found and that it reformats the partition, then installs it from the image, and the device boots with an empty configuration. The same command with either answer, on a usable partition, keeps it and says so.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Remove an earlier Ze and its persistent data at every reinstall | Thomas ruled the opposite (D-6): keeping the configuration across an install is the basis of a router |
| Read a superblock sector of zeros as a first install that stopped | Zeros are an absence: an erased sector reads as zeros, so a finished install could look unfinished and lose its configuration. A mark is something only placement writes |
| Have the caller hand placement the text of its install command with the accepting answer, and have placement build the operator error | Placement is a core leaf that knows nothing of ONIE; the caller writes the message from the typed refusal, which carries what was found as values |
| At an update, rewrite the run's four unique IDs to the image's | It changes the persistent partition's ID whenever the hostname changed, where `appliance push` keeps every ID (`ota-push.md`, the `bootonly` row); it writes the table at every update, two more writes a power cut can stop; and it is a second answer to what the runtime already answers by replacing the boot ID in the two files |
| Compare the superblock sector with the bytes the plan would write there | The next placement holds another image, and the kernel writes the superblock again at every read-write mount, so a finished install's superblock no longer equals any image's |
| Refuse any disk that already holds Ze, and have the operator uninstall first | It makes every reinstall a wipe by the operator's own hand, where the first row of `on-device-installer.md`, "Design decisions", requires an update |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-3 | Which way the configuration is kept, and where the persistent filesystem is made. That it is kept is settled, never put to Thomas (D-6, widened by D-12, and the row on reformatting); the D-6 row of "Design documents" shows how the pre-release rule settles its meeting with D-9. Thomas said (voice-transcribed, about 23:45 on 2026-11-28): "I think we should format on first usage and then detect on subsequent to update If the partition is already appropriate to what we have as expectation". The reading put to him, not confirmed: the image ships no persistent filesystem; Ze formats it on first boot with its own kernel; later boots check it and bring it up to the expected format in place | (a) keep the image's filesystem, recommended: the build makes it from `permformat` (landed on `main`, `spec-appliance-perm-grows-at-install.md` closed), placement copies it with the superblock sector last, and the second half of his words is the in-place growth already designed; a filesystem of an earlier format cannot be used, which loses no user's configuration because Ze is pre-release, and a lab unit is reinstalled with the accepting answer. (b) the reading above: placement writes boot, the two roots and the in-progress mark and no filesystem; the mark then means "never formatted", the resume and the update become one row, and the superblock-last order and the table of torn sectors go; it needs an ext4 formatter that runs on the device, which is not designed (whether `github.com/gokrazy/mkfs` is one was not read), and the first boot's format must itself survive a cut. (c) (a), and an earlier format brought up in place rather than counted unusable: the conversion code `ai/META-DECISIONS.md` defers, "The code that converts one format change is written only once Ze has a stable release", so not open before a stable release and owed work once a release has shipped an image built before `permformat` landed | Decided: **(a)** — Thomas approved build-host formatting with `permformat` on 2026-12-20 (`on-device-installer.md`, "Design decisions") and confirmed `C-3(a)` on 2026-12-21 |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the run rows of `place.go` exist as stubs and `TestPlaceUpdatesARunInPlace` is red at them
   - Tests: `TestPlaceUpdatesARunInPlace`
   - Files: `place.go`
   - Verify: runs after spec-onie-2 (Depends)
2. **Phase: The update and the persistent judgment** -- step 8's rows, the typed refusal, the reformat, the replacements, the update plan, the judgment at a given entry
   - Tests: every test of the Unit Tests table, `TestReadSuperblockAfterTheKernelMountedIt` in the guest
   - Files: `place.go`, `superblock_integration_linux_test.go`, `on-device-installer.md`, `ota-push.md`
   - Verify: `./le rfc record` for the added Super-16 tag and `./le rfc check` are owed commands. `spec-appliance-perm-kept-on-reinstall` waits on this phase

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | An update writes no byte of the table or of the persistent partition; the replacements replace 36 bytes with 36 bytes |
| Data flow | The persistent partition enters the plan on two conditions only, this disk's first-install mark (spec-onie-5) or a partition that cannot be used with the accepting answer; no branch reads zeros, a failed read or an absent superblock as the mark, a missing answer as either answer, or a superblock as finished without `metadata_csum` and a matching checksum; the persistent row of the judgment and the judgment at a given entry are one function; the update plan exists only for a usable run read from the primary or the intermediate primary |
| Operator errors and doctor codes | The typed refusal carries the disk's ID, the entry number and the kind; placement builds no operator message and holds no command |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The update and the persistent judgment | the tests of the Unit Tests table pass |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Data destruction | A run's persistent partition is written only on this disk's first-install mark (spec-onie-5) or, when it cannot be used, on the accepting answer, which placement plans without writing; a usable one is never written, whatever the answer |
| Bytes written into a boot filesystem | The two replacements are computed from the image, never from the disk: each lies wholly inside the file the FAT reader answered and inside the boot partition, and replaces 36 bytes with 36 bytes, or the image is refused before any write |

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
| A second install updates boot and roots and keeps the persistent partition | Replace everything; refuse | Owner decision D-6, taken by Thomas on 2026-11-28; the layout already separates the system from the configuration |
| An update keeps the disk's partition IDs and replaces the boot ID in the new boot partition's two command-line files | Rewrite the run's four IDs in the table to the image's | It is what `appliance push` does (`/update/bootonly`), so a disk has one identity whichever way it is updated; it writes no table |
| Placement refuses a persistent partition it will not write with a typed error that carries what it found, the disk and the entry; the operator's message and its fix command are the caller's | Placement builds the operator error with a command its caller passes in; placement spells the option itself | Placement holds no installer code; the option's spelling is `installarg`'s; `ai/rules/user-facing-errors.md` binds the message where it reaches the operator, and the typed error stays the cause as evidence |
| A persistent partition that cannot be used is reformatted only when the operator's answer, an input of every call, accepts it, and placement plans the reformat without writing | Refuse every such partition, the fix being an uninstall; reformat on placement's own judgment; let the caller decide outside placement | The row on reformatting. A plan that writes nothing keeps "tell first" true at the one place that writes, and placement keeps one judgment of what can be used; the ISO and PXE installers map that judgment and the answer to their own action |

## Known Limitations
- An update in place needs the new image's boot and root partitions to have the sizes of the installed ones (AC-13). On an ONIE switch the route to another size is ONIE's uninstall, then the install, which spec-onie-2 lays over the boot partition the uninstall left (AC-25); the configuration is not kept on that route. What the ISO and PXE installers do with such an image is `spec-appliance-perm-kept-on-reinstall`'s.
- The persistent format carries `metadata_csum`, so the kernel refuses to mount a persistent partition whose superblock fails its checksum, where today it mounts whatever bytes are there. A superblock damaged after install then leaves the device without its persistent storage until `e2fsck -b` repairs it from a backup superblock; which system on a switch carries `e2fsck` has not been read. Placement refuses such a partition with the refusing answer (AC-20), and reformats it only with the accepting one (AC-28).
- An update keeps the partition IDs of the disk, so they are those of the first image installed, not of the image running.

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
- Landed in `b8df879f2f` (`Spec-work: onie-4-update-in-place`):
  - `internal/core/gptdisk/place.go`: `PersistentKind.String`, `PersistentUnusableError.Unwrap` and `Is`, `ErrCannotUpdate`, `ErrInvalidEntry`, strict bounds checks in `JudgePersistent` (sector size, entry `< 1`, entry `> EntryCount`, unused entry), `UpdatePlan` (allowing `TableCopyPrimary` and `TableCopyIntermediatePrimary` with `LayoutRun` and `PersistentUsable` only), and gokrazy GUID prefix/part/host/order checks in `parseImageEntries`.
  - `internal/core/gptdisk/place_test.go`: all 11 unit tests (`TestPlaceUpdatesARunInPlace`, `TestPlaceUpdateNamesTheRunsBootID`, `TestPlaceRefusesAnUpdateOfAnotherSize`, `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark` with `LINUX-EXT4-DISK-LAYOUT-Super-16` tag, `TestPlaceRefusalCarriesWhatItFound`, `TestPlaceRefusesAnUnreadablePersistentPartition`, `TestJudgePersistentAtAGivenEntry`, `TestUpdatePlanOnlyForAUsableRun`, `TestCopyReadsTheImageOnceInOrder`, `TestCopyRefusesBeforeItsFirstWrite`, `TestPlaceReformatsOnlyWithTheOperatorsAnswer`).
  - `internal/core/ext4fs/superblock_integration_linux_test.go`: `TestReadSuperblockAfterTheKernelMountedIt` verifying in the Linux guest that `ext4fs.ReadSuperblock` accepts a post-mount superblock whose `s_mnt_count` and recomputed `s_checksum` changed, and refuses a corrupted copy with `ErrInvalidChecksum`.
  - `docs/architecture/appliance/on-device-installer.md` and `docs/architecture/appliance/ota-push.md`: updated to document `Place` update-in-place, `JudgePersistent`, `UpdatePlan`, `PersistentUnusableError`, `MarkReformat`, and the boot-ID replacement performed by `gptdisk.Perform`.
- Closure cleanup in this session:
  - `internal/core/gptdisk/place.go`: removed dead exported `BootReplacement` and `Plan.BootReplacements` (`code-1`), and changed `validateImageBootRootArgs` to return `error`.
  - `internal/le/doc/wiring/allowlist.go`: removed `UpdatePlan` (now called by `internal/install/disk/judge.go`, `updateFromStream`) and repointed `TableWritePrimaryFromBackup` and `TableWriteFinishIntermediate` to `plan/post-release/features/spec-onie-5-stopped-install-recovery.md`.
  - Citers repointed to bare stem `spec-onie-4-update-in-place`: `plan/handover/onie-design-2026-11-29.md`, `plan/post-release/features/spec-onie-2-relative-partitions.md` (7 lines), and `plan/post-release/features/spec-onie-5-stopped-install-recovery.md`.

### Bugs Found/Fixed
- `code-1` (BLOCKER, fixed and verified CLEAN in Run 2): `BootReplacement` and `Plan.BootReplacements` (`internal/core/gptdisk/place.go`, `Plan` and `Place`) were added in `b8df879f2f` with zero readers anywhere in the repository; `Perform` recomputes `bootcode.FindRootArgs` directly from the streamed boot partition buffer. Deleted `BootReplacement`, `Plan.BootReplacements`, and the `Place` assignment (`validateImageBootRootArgs` now returns `error`); verified by `./le test unit pkg path ./internal/core/gptdisk` (`63.9s`, exit 0) and independent Run 2 reviewer `5e9a7cdd-6f00-4b3b-aa5b-7c6561bf0789`.

### Documentation Updates
- `docs/architecture/appliance/on-device-installer.md` (updated in `b8df879f2f`): added the update-in-place, `JudgePersistent`, six unusable kinds, `*PersistentUnusableError`, `MarkReformat`, and `UpdatePlan` summary with updated `<!-- source: internal/core/gptdisk/place.go -- ... -->` and `<!-- test: internal/core/gptdisk/place_test.go -- ... -->` anchors.
- `docs/architecture/appliance/ota-push.md` (updated in `b8df879f2f`): extended the `Stream bounded root, bootonly, and MBR boot-code payloads` decision row to note placement's in-place update performs the same boot-ID replacement via `gptdisk.UpdatePlan`, `gptdisk.Perform`, and `bootcode.FindRootArgs`.
- `./le doc check all`: exit 1 on unrelated pre-existing issues only (`internal/le/cli/catalog/catalog.go:0` row 509 `show vpn ipsec dataplane policy`, `ai/rules/CORE.md` stale warning, `ai/DOCS-TO-CODE.md`/`ai/CODE-TO-DOCS.md` stale warnings, `internal/component/ssh/warnings.go` doc coverage). Source anchors: `checked 7488 code paths, 1025 packages; all references valid`. Documentation hierarchy: `complete`. Digest anchors: `checked 3198 anchors across 23 digests, all resolve`. Zero hits for `gptdisk`, `ext4fs`, `on-device-installer.md`, `ota-push.md`, `allowlist.go`, or `onie-4`.

### Deviations from Plan
- `Plan` does not carry precomputed `BootReplacements` (`Perform` computes `bootcode.FindRootArgs(bootBuf, imgEntries[0].GUID)` from the stream so `UpdatePlan` needs no image reader); dead exported `BootReplacement` / `Plan.BootReplacements` removed in response to `code-1`.
- `TestPlaceRefusalCarriesWhatItFound` wraps errors with `errors.Join` instead of `fmt.Errorf("%w", err)`; both satisfy `errors.AsType` and `errors.Is`.
- Boot verification legs of AC-8, AC-23, and AC-28 are tracked under `Work Not Done` → `plan/post-release/features/spec-onie-7-relocated-proof.md`.
- `LINUX-EXT4-DISK-LAYOUT-Super-16` discrimination record is tracked under `Work Not Done` → `plan/post-release/engineering/spec-standards-folder-rfc-move.md`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `b8df879f2f` added `BootReplacement` / `Plan.BootReplacements` to satisfy the spec sentence without a consumer in `Perform` | `UpdatePlan` takes no image, so `Perform` must call `bootcode.FindRootArgs` directly from the streamed boot buffer for all plan kinds | Review Gate Run 1 (`ze-review` step 2 and style pass Q5) | Fixed by deleting `BootReplacement`/`Plan.BootReplacements`; verified CLEAN in Run 2 (`5e9a7cdd-6f00-4b3b-aa5b-7c6561bf0789`) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Update a finished Ze run in place without writing table or persistent partition | Done | `internal/core/gptdisk/place.go:653` (`placeOnExistingRun`) | Rewrites boot + root A + root B only; `TableWriteNone`, `WritePersistent: false` |
| Single persistent-partition judgment rule at a given entry | Done | `internal/core/gptdisk/place.go:308` (`JudgePersistent`) | Validates sector size and entry bounds before read; shared by `Judge` and external callers |
| Six unusable kinds + typed `*PersistentUnusableError` without operator text | Done | `internal/core/gptdisk/place.go:255` (`PersistentUnusableError`) | Carries `Disk`, `Entry`, `Found`, `Cause`; `Is(ErrPersistentUnusable)` and `Unwrap()` |
| Reformat only on `ReformatAccept`; plan writes nothing itself; writes `MarkReformat` first | Done | `internal/core/gptdisk/place.go:697` (`placeOnExistingRun`), `place.go:1005` (`Perform`) | Refuses `ReformatRefuse` with `*PersistentUnusableError`; `Perform` writes and syncs `MarkReformat` before partitions |
| `UpdatePlan` only for usable run read from primary or intermediate primary | Done | `internal/core/gptdisk/place.go:547` (`UpdatePlan`) | Refuses `nil`, `TableCopyNone`, `TableCopyBackup`, non-`LayoutRun`, non-`PersistentUsable` with `ErrCannotUpdate` |
| Boot command-line ID replacement on update/resume/reformat | Done | `internal/core/gptdisk/place.go` (`Perform`) | Replacement performed via `bootcode.FindRootArgs` for all plan kinds; dead `BootReplacement`/`Plan.BootReplacements` removed (`code-1`) |
| Relocated QEMU boot legs (AC-8, AC-23, AC-28) | Skipped | `plan/post-release/features/spec-onie-7-relocated-proof.md` | Owned by `spec-onie-7-relocated-proof.md` (listed in `Work Not Done`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-8 | Done (unit + guest superblock + live whole-disk); relocated boot owned by `spec-onie-7` | `TestPlaceUpdatesARunInPlace`, `TestReadSuperblockAfterTheKernelMountedIt`, `installer`/`installer-iso` | Relocated QEMU update leg homed in `spec-onie-7-relocated-proof.md` |
| AC-13 | Done | `TestPlaceRefusesAnUpdateOfAnotherSize` | Boot/root mismatch and persistent-larger refusal tested with 0 writes |
| AC-20 | Done | `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark`, `TestPlaceRefusalCarriesWhatItFound`, `TestPlaceRefusesAnUnreadablePersistentPartition` | All unusable kinds + read errors + checksum failures tested |
| AC-23 | Done (unit + live whole-disk); relocated boot owned by `spec-onie-7` | `TestPlaceUpdateNamesTheRunsBootID` | Both `/cmdline.txt` and `/loader/entries/gokrazy.conf` rewritten in place, same-host byte-equal |
| AC-28 | Done (unit + live whole-disk); relocated boot owned by `spec-onie-7` | `TestPlaceReformatsOnlyWithTheOperatorsAnswer`, `TestPlaceRefusalCarriesWhatItFound` | All kinds refused/accepted; `MarkReformat` distinct from `MarkFirstInstall` |
| AC-30 | Done | `TestUpdatePlanOnlyForAUsableRun`, `TestCopyReadsTheImageOnceInOrder`, `TestCopyRefusesBeforeItsFirstWrite` | Primary + intermediate primary accepted; backup refused; sequential single-pass copy proven |
| AC-33 | Done | `TestJudgePersistentAtAGivenEntry` | Single-sector read-only judgment matches `Judge`; invalid/unused/4096 refused before read |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestPlaceUpdatesARunInPlace` | Done | `internal/core/gptdisk/place_test.go:1197` | Passed in main-thread unit run |
| `TestPlaceUpdateNamesTheRunsBootID` | Done | `internal/core/gptdisk/place_test.go:1270` | Passed in main-thread unit run |
| `TestPlaceRefusesAnUpdateOfAnotherSize` | Done | `internal/core/gptdisk/place_test.go:1330` | Passed in main-thread unit run |
| `TestReadSuperblockAfterTheKernelMountedIt` | Done | `internal/core/ext4fs/superblock_integration_linux_test.go:36` | Passed in Linux guest when `b8df879f2f` landed |
| `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark` | Done | `internal/core/gptdisk/place_test.go:1429` | Tagged `LINUX-EXT4-DISK-LAYOUT-Super-16 positive` |
| `TestPlaceRefusalCarriesWhatItFound` | Done | `internal/core/gptdisk/place_test.go:1456` | Uses `errors.Join` instead of `fmt.Errorf` |
| `TestPlaceRefusesAnUnreadablePersistentPartition` | Done | `internal/core/gptdisk/place_test.go:1532` | First/second read errors, bad block log, bad checksum/type |
| `TestJudgePersistentAtAGivenEntry` | Done | `internal/core/gptdisk/place_test.go:1611` | Minor assertion-skip NOTE (`code-3`) |
| `TestUpdatePlanOnlyForAUsableRun` | Done | `internal/core/gptdisk/place_test.go:1712` | Passed in main-thread unit run |
| `TestCopyReadsTheImageOnceInOrder` | Done | `internal/core/gptdisk/place_test.go:1769` | Update, first install, accepted reformat |
| `TestCopyRefusesBeforeItsFirstWrite` | Done | `internal/core/gptdisk/place_test.go:1845` | Size mismatch, order, head mismatch, reformat missing root arg |
| `TestPlaceReformatsOnlyWithTheOperatorsAnswer` | Done | `internal/core/gptdisk/place_test.go:1933` | All unusable kinds + unspecified + usable + first-install mark |
| `installer-relocated` / `qemu-relocated` | Skipped | `plan/post-release/features/spec-onie-7-relocated-proof.md` | Owned by `spec-onie-7-relocated-proof.md` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/gptdisk/place.go` | Done | Committed in `b8df879f2f` |
| `internal/core/gptdisk/place_test.go` | Done | Committed in `b8df879f2f` |
| `internal/core/ext4fs/superblock_integration_linux_test.go` | Done | Created in `b8df879f2f` |
| `docs/architecture/appliance/on-device-installer.md` | Done | Updated in `b8df879f2f` |
| `docs/architecture/appliance/ota-push.md` | Done | Updated in `b8df879f2f` (excluded from Commit A per brief) |
| `internal/le/doc/wiring/allowlist.go` | Done | Edited in this closure (`UpdatePlan` removed; two table-write entries repointed to `spec-onie-5`) |

### Audit Summary
- **Total items:** 7 task requirements, 7 ACs, 13 test rows, 6 files
- **Done:** 7 task requirements (6 in `place.go` + relocated boot homed in `spec-onie-7`), 7 ACs (relocated QEMU legs homed in `spec-onie-7`), 12 test rows, 6 files
- **Partial:** 0 Partial
- **Skipped:** 0 unhomed; relocated QEMU proof (`installer-relocated` / `qemu-relocated`) homed in `spec-onie-7-relocated-proof.md`
- **Changed:** 0 unrecorded

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Update a finished Ze run in place keeping GPT and persistent partition | Unit + live QEMU reinstall | `TestPlaceUpdatesARunInPlace`, `TestPlaceUpdateNamesTheRunsBootID`, `TestReadSuperblockAfterTheKernelMountedIt`, `installer` (`INSTALL-QEMU: PASS`, `5m49s`), `installer-iso` (`INSTALL-ISO-QEMU: PASS`, `4m43s`) |
| Single persistent-partition judgment rule shared by all installers | Unit | `TestJudgePersistentAtAGivenEntry`, `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark`, `TestPlaceRefusesAnUnreadablePersistentPartition`; caller `internal/install/disk/judge.go:848` |
| Refuse unusable persistent partitions without operator acceptance; plan reformat without writing; resume interrupted reformat only on acceptance | Unit | `TestPlaceRefusalCarriesWhatItFound`, `TestPlaceReformatsOnlyWithTheOperatorsAnswer`, `TestCopyRefusesBeforeItsFirstWrite` |
| `UpdatePlan` and single-pass stream copy for ISO/PXE callers | Unit + live QEMU reinstall | `TestUpdatePlanOnlyForAUsableRun`, `TestCopyReadsTheImageOnceInOrder`, `internal/install/disk/judge.go:848`, `installer`/`installer-iso` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Relocated QEMU proof (`installer-relocated` / `test/install/qemu-relocated.ci`) exercising update, boot-ID rewrite, and reformat legs on a shared disk | Outside `gptdisk` unit scope; dedicated proof spec owns the relocated QEMU harness | `plan/post-release/features/spec-onie-7-relocated-proof.md` |
| `LINUX-EXT4-DISK-LAYOUT-Super-16` discrimination record (`standards/rfc/discrimination/linux-ext4-disk-layout.json`) | Non-RFC publisher standards under `standards/linux/short/` await the standards-folder RFC tooling move | `plan/post-release/engineering/spec-standards-folder-rfc-move.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | recorded below via `./le spec review record` |
| `./le spec review check` | pending check immediately after edit |
| Rounds | 2 (Run 1 found dead exported `BootReplacement`/`Plan.BootReplacements`; fixed in `place.go` and verified CLEAN in Run 2) |
| Reviewer lenses used | logic+wiring, security+edge-cases, spec+design-documents+7-question Go style pass |

### Run 1 Findings
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| `code-1` | BLOCKER | Unwired exported type `BootReplacement` and duplicate field `Plan.BootReplacements`, assigned in `Place` and read nowhere (`Perform` recomputes `bootcode.FindRootArgs` from the stream so `UpdatePlan` needs no image reader) | `internal/core/gptdisk/place.go` (`Plan`, `Place`) | resolved |
| `code-2` | NOTE | Unreachable `if len(head) < bootcode.CodeBytes` right after `make([]byte, imageHeadSectors*SectorBytes)` and `io.ReadFull` | `internal/core/gptdisk/place.go` (`Perform`) | note |
| `code-3` | NOTE | `strings.HasPrefix` skips non-run Kind assertion for `first-mark-dirty-tail` and `reformat-mark-dirty-tail` even though both should always yield `PersistentOtherContent` | `internal/core/gptdisk/place_test.go` (`TestJudgePersistentAtAGivenEntry`) | note |
| `code-4` | NOTE | `place.go` is 1089 lines (> 1000-line advisory threshold in `docs/contributing/ze-go-style.md`) | `internal/core/gptdisk/place.go` | note |
| `code-5` | NOTE | Unused `geom` parameter (`_ = geom`) in test helper `primaryAndBackupTableBytes` | `internal/core/gptdisk/place_test.go` (`primaryAndBackupTableBytes`) | note |

### Run 2 (Independent Verification — `5e9a7cdd-6f00-4b3b-aa5b-7c6561bf0789`)
- **Verdict:** CLEAN (0 BLOCKER, 0 ISSUE) across `internal/core/gptdisk/place.go` and `internal/le/doc/wiring/allowlist.go`.
- `code-1`: resolved — 0 `BootReplacement` hits in `*.go`, 0 style issues in both files.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | BLOCKER | Unwired exported type `BootReplacement` and duplicate field `Plan.BootReplacements` | `internal/core/gptdisk/place.go` | Deleted `BootReplacement`, `Plan.BootReplacements`, and the `Place` assignment (`validateImageBootRootArgs` returns `error`); verified by `./le test unit pkg path ./internal/core/gptdisk` (`63.9s`) and Run 2 reviewer `5e9a7cdd-6f00-4b3b-aa5b-7c6561bf0789` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/gptdisk/place.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 36962 Dec 21 16:44` |
| `internal/core/gptdisk/place_test.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 82936 Dec 21 16:45` |
| `internal/core/ext4fs/superblock_integration_linux_test.go` | Yes | `ls -la`: `-rw-r--r-- 1 thomas thomas 3323 Dec 21 15:23` |
| `plan/post-release/features/spec-onie-7-relocated-proof.md` | Yes | `ls -la`: `-rw-rw-r-- 1 thomas nogroup 52181 Dec 14 04:33` |
| `plan/post-release/engineering/spec-standards-folder-rfc-move.md` | Yes | `ls -la`: `-rw-rw-r-- 1 thomas nogroup 17837 Dec 6 21:34` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-8 | Update leaves table and persistent partition untouched; kernel post-mount superblock verifies | `./le test unit pkg path ./internal/core/gptdisk` exit 0 (`63.9s`, `32.042s` test time, `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-bed1860f.log`); prior `./le test unit pkg path ./internal/core/gptdisk path ./internal/core/ext4fs` exit 0 (`25.3s`, `tmp/session/2026-12-20-202502/scratch/job-unit-pkg-dc796ada.log`); `TestReadSuperblockAfterTheKernelMountedIt` passed in Linux guest (`b8df879f2f`); `installer` PASS (`5m49s`), `installer-iso` PASS (`4m43s`) |
| AC-13 | Mismatched boot/root or oversized persistent partition refused before write | `TestPlaceRefusesAnUpdateOfAnotherSize` passed in unit run above |
| AC-20 | Unusable persistent sectors return `*PersistentUnusableError` with kind/disk/entry/cause and 0 writes | `TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark`, `TestPlaceRefusalCarriesWhatItFound`, `TestPlaceRefusesAnUnreadablePersistentPartition` passed in unit run above |
| AC-23 | Boot command-line files carry run boot ID with preserved length | `TestPlaceUpdateNamesTheRunsBootID` passed in unit run above |
| AC-28 | Reformat only on `ReformatAccept`, mark written first, interrupted reformat distinct from first install | `TestPlaceReformatsOnlyWithTheOperatorsAnswer`, `TestPlaceRefusalCarriesWhatItFound` passed in unit run above |
| AC-30 | `UpdatePlan` limited to usable primary/intermediate-primary run; `Perform` streams once in order | `TestUpdatePlanOnlyForAUsableRun`, `TestCopyReadsTheImageOnceInOrder`, `TestCopyRefusesBeforeItsFirstWrite` passed in unit run above |
| AC-33 | `JudgePersistent` matches `Judge` using single-sector reads and refuses invalid entries before read | `TestJudgePersistentAtAGivenEntry` passed in unit run above |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `internal/install/disk/judge.go:848` calls `gptdisk.UpdatePlan(j)` and `gptdisk.Perform(&plan, disk, r)` | Live whole-disk QEMU reinstalls (`./le test qemu installer`, `./le test qemu installer-iso`) | Verified: `git grep -n UpdatePlan` shows `internal/install/disk/judge.go:848`; `INSTALL-QEMU: PASS` (`5m49s`), `INSTALL-ISO-QEMU: PASS` (`4m43s`); `UpdatePlan` removed from `internal/le/doc/wiring/allowlist.go` |
| Relocated shared-disk entry point (`installer-relocated`) | `test/install/qemu-relocated.ci` (not yet created) | Homed in `plan/post-release/features/spec-onie-7-relocated-proof.md` (`Work Not Done`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| (none) | confirmed | This spec declares zero `A-N` assumptions of its own (A-8 belongs to `spec-onie-2-relative-partitions` and is confirmed for ISO/PXE via `appliance-perm-kept-on-reinstall`'s A-21). Surviving risks: R-7, R-9, R-12, R-17. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/appliance/on-device-installer.md` (architecture + source anchors) | Updated in `b8df879f2f`; `./le doc check all` checked 7488 code paths, all source anchors valid; `git grep -n "source: internal/core/gptdisk/place.go" docs/` hits line 324 | Yes |
| `docs/architecture/appliance/ota-push.md` (architecture decision row) | Updated in `b8df879f2f` line 25 naming `gptdisk.UpdatePlan`, `gptdisk.Perform`, `bootcode.FindRootArgs` | Yes |
| `internal/le/doc/wiring/allowlist.go` | `UpdatePlan` removed; `TableWritePrimaryFromBackup`/`TableWriteFinishIntermediate` repointed to `spec-onie-5-stopped-install-recovery.md`; `./le go style check path internal/le/doc/wiring/allowlist.go` OK | Yes |
| Citers repointed to bare stem `spec-onie-4-update-in-place` | `plan/handover/onie-design-2026-11-29.md`, `plan/post-release/features/spec-onie-2-relative-partitions.md` (7 lines), `plan/post-release/features/spec-onie-5-stopped-install-recovery.md`; `git grep -n "spec-onie-4-update-in-place\.md"` returns 0 matches | Yes |
| Feature/config/CLI/API/plugin/guide/wire/comparison categories | No config, CLI, API, plugin, or wire changes (`git show --stat b8df879f2f`: 5 files in `gptdisk`, `ext4fs`, `docs/architecture/appliance/`) | No update needed |

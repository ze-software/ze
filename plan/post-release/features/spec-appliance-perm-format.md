# Spec: appliance-perm-format

| Field | Value |
|-------|-------|
| Status | verification |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | It exists for the container work, which is a post-release feature: the image store needs the kernel to refuse a write past a size cap on a folder of the persistent partition. Split on 2026-11-29 from `spec-appliance-perm-grows-at-install.md`, whose phases 1 to 3 wrote the leaves this spec uses. No shipped behavior is wrong without it |
| RFC gaps | LINUX-EXT4-DISK-LAYOUT-Super-16, LINUX-EXT4-DISK-LAYOUT-Checksums-1 |
| Depends | - (phases 1 to 3 of `spec-appliance-perm-grows-at-install.md`, which wrote `internal/appliance/permformat`, `internal/core/ext4fs` and `internal/core/projquota`, have landed). `spec-onie-2-relative-partitions.md`, `spec-appliance-perm-grows-at-install.md` (its AC-7) and `spec-appliance-perm-kept-on-reinstall.md` wait on phase 3 of this spec, the format with metadata checksums |
| Phase | 5/5 |
| Handoff | All phases implemented, verified across all 6 QEMU proofs, and Run 2 review CLEAN (9f9045b08d). |
| Design tier | development tier |
| Implementation tier | strongest tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The appliance's persistent partition is formatted by the build with the build host's `mkfs.ext4` defaults, minus metadata checksums, and with no quota feature. The container image store (`spec-container-2-image-store.md`) stores images, writable layers and volumes on that partition and needs the kernel to refuse a write past a size cap on a folder. The own-system QEMU guest that Ze's tests run in, the docker-host lab image, is formatted by a second formatter in development tooling with no feature list at all.

The goal is the size-cap facility and one named format. The persistent partition is formatted so the kernel enforces an ext4 project quota on it, with every property named and metadata checksums on (Thomas's decision of 2026-11-28), from one shared definition that the appliance build, the lab image build and the guest fixtures read. The kernels that mount it carry quota support, and Go code can give a folder a project id, set its limit and read its usage with no external tool. The build refuses a result that lacks a property, and refuses a host that cannot check it. The image store child uses the facility.

The work also fixes the initrd cache key, a defect found in this work: it hashes two folders by hand and misses every other package the installer compiles, so an edit to the installer's image writer is served from a stale initrd.

Ze is pre-release and no device is in the field. The new format is the format: no migration of an installed device is designed. The repository carries one other user of the format, the docker-host lab image, and this spec converts it in the same work (D-4).

### Owner decisions

| Decision | Ruling |
|----------|--------|
| The size cap | A size cap the kernel enforces. A host whose data directory cannot enforce one refuses a container config (umbrella spec, "Where containers run") |
| Metadata checksums (C-4) | Thomas answered "yes" (voice-transcribed) on 2026-11-28 to metadata checksums in the persistent format, recorded in `on-device-installer.md`, "Design decisions" |
| Format at image build (C-10) | Decided by Thomas on 2026-12-20, confirming option (a): format `/perm` at image build on the build host, never on first boot by the device; subsequent install and update detection, growth, and `ze doctor` operate on that build-formatted partition. Recorded in `on-device-installer.md`, "Design decisions" |

A ruling of the main thread, with no alternative left open:

| # | Ruling | Why | What follows in this spec |
|---|--------|-----|---------------------------|
| D-4 | The guest that Ze's own tests run in (the docker-host lab image, which is also the own-system QEMU guest) gets the same persistent-partition format as the appliance, from one shared definition of that format | That guest is formatted by `formatPerm`, a plain format with no feature list, so it cannot enforce a size cap and the container tests would be refused there. A change of format converts every user of it the repository carries (`ai/META-DECISIONS.md`, "Ze is pre-release") | `formatPerm` derives its format from the definition the appliance build uses, its skip of an already formatted partition is deleted, and AC-4 proves the guest's partition. The runtime, image store and network children of the container work run their guest tests on AC-4 |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/appliance.md` - the device, the installer, the build host
  → Constraint: an image in the field is the contract for a path under the persistent partition, a zefs key and the push protocol. This spec adds no path and no key
  → Constraint: the initrd cache key hashes the files of the installer command folder and the installer package only (`initrdSourceDirs`). Every package the installer imports is compiled into the initrd, so a hand list that misses one serves a stale initrd. Phase 2 derives the key's folders from the installer's import graph, as a fix of its own
- [ ] `ai/doors/core.md` - shared libraries
  → Decision: the superblock read and the quota calls are core leaf packages: libraries with no config lifecycle and no registry
- [ ] `ai/doors/le-tooling.md` - development tooling
  → Constraint: product code never imports `internal/le`, so the shared format definition lives in `internal/appliance/permformat`, which the lab formatter imports
  → Constraint: a test that needs a kernel feature runs in the QEMU guest on Ze's kernel
- [ ] `docs/architecture/appliance/on-device-installer.md` - build-side verification and the format
  → Constraint: "gokrazy does not reformat `/perm`. It mounts or skips." Nothing at boot repairs a filesystem the build got wrong
  → Decision: a pure-Go ext4 writer was studied and rejected, so the build keeps host e2fsprogs
  → Constraint: `debugfs -R` exits 0 when its subcommand fails. Every build step that uses an e2fsprogs tool is verified by reading the result
  → Decision: the ext4 format of the persistent partition carries metadata checksums, and the row forbids a persistent partition formatted without them by any formatter, so all three formatters take the feature from the shared definition
- [ ] `docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/appliance/build-artifacts.md` - kernels and caches
  → Constraint: a kernel option is requested in the fragment, required in the manifest, and the build refuses when the emitted config does not hold it as built in
  → Constraint: a downloaded installer kernel has no staleness check (R-4)
- [ ] `docs/architecture/appliance/docker-host.md` - the lab image, which is the own-system guest
  → Constraint: step 5 says the partition "is formatted ext4 when it carries no superblock: gok formats it only where `mkfs.ext4` is on its PATH". No packer in the tree formats it, so the sentence is wrong today and is replaced
  → Constraint: the image is cached under a key over its inputs, so a change of format reaches a machine only through a changed key
- [ ] `docs/architecture/appliance/installer-initrd.md` - "Traps", the initrd cache key
- [ ] `ai/rules/platform-linux.md`, `ai/rules/go-standards.md` - shipped code runs no external program, so the e2fsprogs tools stay on the build host; a probe that cannot run answers unknown with its reason

**Key insights:**
- The build formats with the host's `mkfs.ext4` defaults, minus metadata checksums, so which features the filesystem has depends on the build host's configuration file. Under the online resize the filesystem keeps its build-time properties for life.
- gokrazy init mounts the persistent partition as ext4 with no flag and no option string, so enforcement comes from an option stored in the superblock.
- The vendored system-call package has the quota system call number and no project-attribute ioctl or quota structures: the leaf packages define them.
- No packer in the tree formats partition 4 of an image file, so the lab formatter's skip of an already formatted partition never fires on the fresh file its one caller passes.

## Current Behavior (MANDATORY)

**Source files read:**
This section describes the tree with phases 1 to 3 of `spec-appliance-perm-grows-at-install.md` landed.

- [ ] `internal/appliance/cmd_build.go` - `injectZeFS` finds the last partition through `gptdisk.Parse` (`findLastPartition`), formats it with `mkfs.ext4` (quiet, forced, metadata checksums off, 4096-byte blocks, at the partition's offset), copies the partition out, writes the seed database and the build manifest into the `ze` folder with `debugfs`, sets the folder to root 0700 and the seed to root 0600, verifies, and writes the partition back. No quota or project feature is asked for. `ResolveE2FSTool` finds `mkfs.ext4`, `debugfs` and `e2fsck`
- [ ] `internal/appliance/diskverify.go` - `verifyInject` runs three checks: the seed bytes are in the image, `e2fsck` in forced read-only mode exits clean (skipped with a warning when the tool is absent), and a read-only loop mount on a Linux root build host
- [ ] `internal/appliance/permformat/permformat.go` - the one declaration of the format: the two tools (`FormatTool`, `QuotaTool`), the properties (`BlockSize`, `InodeSize` 256, `BytesPerInode` 16384, `JournalMiB` 64, `ResizeBlocksMax` 2^31 blocks, `ProjectQuotaType`, `MountOption` `prjquota`), `Features` (from `has_journal` to `project`, with no `metadata_csum` and a comment saying so), `FormatArgs`, and `QuotaFeatureArgs`, `MountOptionArgs` and `QuotaStepArgs`. It holds no list of the properties a check requires. Its one caller is `internal/test/ext4fixture`
- [ ] `internal/core/ext4fs/superblock.go` - `ReadSuperblock` reads the magic, the block size, the block count and, from the read-only compatible set at 0x64, the quota bit 0x100 and the project bit 0x2000. It reads no other feature, no inode size, reserved area, journal, quota inode or stored mount option
- [ ] `internal/core/projquota/quota.go`, `quota_linux.go`, `quota_other.go` - `Probe` answers enforced, not enforced, no feature, or unknown with its reason, from `Q_XGETQSTATV`, and from the superblock's feature bits when the kernel refuses the query with ENOSYS (`probeRefusedState`). `Enable`, `AssignProject`, `SetLimit` and `ReadUsage` exist. Only its guest tests call it
- [ ] `internal/test/ext4fixture/fixture.go` - makes the guest tests' filesystems with host `mkfs.ext4` from `permformat.FormatArgs`, then the quota step each fixture takes
- [ ] `internal/appliance/kernelreq.go`; `gokrazy/kernel/kernel.config`, `kernel.require`, `tools/installer-kernel/kernel.config`, `kernel.require` - both floors, both fragments and both manifests hold `CONFIG_QUOTA` and `CONFIG_QFMT_V2` since phase 2 of the parent
- [ ] `internal/appliance/cache.go` - `initrdSourceDirs` lists `cmd/ze-installer` and `internal/install/disk`, and `initrdSourceFiles` hashes their non-test Go files. The installer also compiles `internal/core/fetch`, `rescueauth`, `redact`, `subdispatch`, `textbuf`, `cmd/ze/install` and what they import, none of which keys the cache, so an edit to `fetch.go`, whose `ToDisk` writes the image, is served from an initrd built before it
- [ ] `internal/appliance/doctor_checks.go` - `checkE2fsprogs` reports a build host without `mkfs.ext4` and `debugfs`
- [ ] `internal/le/setup/docker/host/perm.go` - `formatPerm` formats the lab image's persistent partition, found by `permPartition` through `gptdisk.Parse`, with `mkfs.ext4`, the force flag, the offset and the size in KiB, and nothing else. `hasExt4` reads the magic, and `formatPerm` returns without formatting when it is there. `findMkfs` resolves the tool through `appliance.ResolveE2FSTool`
- [ ] `internal/le/setup/docker/host/build.go` - `builder.build` is the one caller of `formatPerm`, on the partial file `gok` has just written; an image already in the cache under its key is returned before `gok` runs. `digestRoots` does not hold `internal/appliance`
- [ ] `internal/le/setup/docker/host/actions.go`, `internal/le/setup/tools.go`, `internal/le/setup/probes.go` - the `check` action and the development setup probe `mkfs.ext4` and `debugfs`
- [ ] `test/appliance/appliance-build-no-gok.ci` - the shape of a `ze appliance build` refusal test: the command, its exit code and its stderr
- [ ] `gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go` - `mountfs` mounts partition 4 trying ext4, vfat, then bcachefs, each with flags 0 and an empty option string

**Behavior to preserve:**
- The contents and modes the build puts on the persistent partition: the `ze` folder as root 0700, the seed database as root 0600, the build manifest.
- An image already in the docker-host cache is returned as it is. The cache key decides whether an image is current, never a look at its partition.
- A downloaded initrd keeps its key of the release version and the architecture.

**Behavior to change:**
- The build names every filesystem property itself, adds the project and quota features and metadata checksums, and checks them in Go and with a required `e2fsck`.
- The lab image's persistent partition gets the same format from the shared definition and is formatted on every build (D-4).
- The initrd cache key covers every package the installer compiles.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Persistent format definition | `internal/appliance/permformat/permformat.go` `Features`, `FormatArgs`, `QuotaStepArgs`, `InodeSize`, `BytesPerInode`, `JournalMiB`, `ResizeBlocksMax`, `MountOption` | The format step's and the quota step's arguments, declared once; no `metadata_csum`, no checked property list; `ext4fixture` is its one caller | Extends (phase 3): `metadata_csum` joins `Features` with the reason in its comment, and the list of properties the Go check requires is added; `injectZeFS` (phase 3) and `formatPerm` (phase 4) move onto it. No second definition is written |
| Persistent partition formatter | `internal/appliance/cmd_build.go` `injectZeFS`; `InjectDatabase` for `internal/le/test/deployment/gokrazyimage.go` | The one formatter of an appliance image, through host e2fsprogs | Extends: the arguments come from the definition, and a step after the seed adds the quota feature |
| Docker-host formatter | `internal/le/setup/docker/host/perm.go` `formatPerm`, `hasExt4` | A plain `mkfs.ext4`, skipped when the partition holds an ext4 magic | Extends (D-4, phase 4): the shared definition, the same quota step, the same Go check and required structural check, on every image; the skip and `hasExt4` are deleted |
| Docker-host image key | `internal/le/setup/docker/host/build.go` `digestRoots`, `sourceDigest`; `pins.go` `ImageKey` | Hashes every file under six folders into the image key | Extends (phase 4): `internal/appliance/permformat` joins `digestRoots` (R-10) |
| ext4 superblock read | `internal/core/ext4fs/superblock.go` `ReadSuperblock`, `Superblock` | Block size, block count, the quota and project bits | Extends (phase 3): the metadata checksum bit 0x400, the group-descriptor checksum bit 0x10 and the other properties of the format table, and it keeps answering a superblock without metadata checksums |
| Project quota | `internal/core/projquota/quota_linux.go` `Probe`, `Enable`, `AssignProject`, `SetLimit`, `ReadUsage` | Written in the parent's phases 1 and 2, called by its guest tests | Reused, unchanged: the guest test of AC-4 calls `AssignProject` and `SetLimit` on the guest's own partition; `show host storage` reads `Probe` (`spec-appliance-perm-grows-at-install.md`); the image store calls the rest |
| Guest ext4 fixtures | `internal/test/ext4fixture` `Make`, called from `./le test qemu guest-binaries` (`internal/le/test/qemu/guestbin.go`) | The third formatter: it formats from `permformat.FormatArgs` already | Extends by use: phase 3's change to the definition reaches every fixture, and the parent's guest tests run again on them |
| Build-side verification | `internal/appliance/diskverify.go` `verifyInject`, `verifyE2fsck` | Seed read-back, a structural check skipped with a warning when `e2fsck` is absent, a loop mount | Extends: a fourth check reads the superblock in Go and refuses a missing property. Replaces the skip: the structural check becomes required (C-6, AC-1) |
| e2fsprogs tool resolution | `internal/appliance/cmd_build.go` `ResolveE2FSTool`; `internal/appliance/doctor_checks.go` `checkE2fsprogs`; `internal/le/setup/tools.go` | Resolves and reports `mkfs.ext4` and `debugfs`; says nothing of `e2fsck` | Extends: `tune2fs` is resolved and required, and `checkE2fsprogs` reports a host without `tune2fs` or `e2fsck` |
| Initrd cache key | `internal/appliance/cache.go` `initrdSourceDirs`, `initrdSourceFiles` | Hashes two folders, misses every other package the installer compiles | Replaces the hand list (phase 2): the key's files are those of every package of this module that `go list -deps` names for `./cmd/ze-installer` under the initrd build's `GOOS`, `GOARCH` and `ze_installer` tag, with the Go and embedded files that build compiles; `initrdSourceDirs` is deleted. When the graph cannot be read (no source tree or no `go`), the variant keeps today's fallback of the release version and the architecture |
| Kernel requirement files and floors | `gokrazy/kernel/kernel.config`, `kernel.require`, `tools/installer-kernel/kernel.config`, `kernel.require`; `internal/appliance/kernelreq.go` | The two quota options are in both bases, manifests and floors since the parent's phase 2 | Held there by `TestKernelFloorsRequireQuota` (phase 3) |
| Kernel capability enrolment | `internal/component/kernelcap/kernelcap.go` `MustRegister` | One verdict for doctor, start, reload and validate when a config uses a feature | Does not apply: no config uses this facility. The image store enrols its own capability, and this spec pins the option that enrolment names |
| Guest integration package list | `internal/le/test/qemu/alltests.go` `integrationPackages` | Holds `internal/core/ext4fs` and `internal/core/projquota` already | Extends by use: `TestGuestPersistentPartitionEnforcesProjectQuota` is in `internal/core/projquota` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | The format extends `permformat`, the build formatter, the lab formatter and the fixtures (Existing Mechanisms) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept. Thomas made this decision on 2026-11-28 for an installer that places Ze beside other partitions (the ONIE installer), and widened it on 2026-11-29 to every Ze installer. In his words (voice-transcribed), asked what a second ONIE install does to the Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", and of an install that wipes the configuration, that keeping it "is the basis of all router configuration". On 2026-11-29: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | This spec changes no installer; the format it gives the build is what lets an installer prove a kept partition whole (`spec-appliance-perm-kept-on-reinstall.md`) |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. In Thomas's words (voice-transcribed): "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup"." | agrees | The format changes the filesystem of partition 4 only; the layout is the packer's |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. In Thomas's words (voice-transcribed): "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine"." | agrees | The build formats a partition of an image file, never an installed one; C-10's option (b) would move the format onto the device and is put to Thomas |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option." | agrees | The format table names metadata checksums, both image formatters and the fixtures take them from the definition, and the property check refuses a result without them (AC-1, AC-4). `injectZeFS` loses its `-O ^metadata_csum` |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write" | agrees | This spec formats partition 4 inside an image file and writes no partition table, on an image or on a disk |
| `docs/architecture/appliance/on-device-installer.md` | Constraints the code does not state | `// Design:` page of `permformat.go`, `superblock.go`, `diskverify.go`; a page this spec modifies | "It mounts or skips, and leaves `/perm`" | agrees | Nothing at boot formats or repairs the partition: the build fixes the format |
| `docs/architecture/appliance/on-device-installer.md` | Constraints the code does not state | `// Design:` page of `diskverify.go`; a page this spec modifies | "The `e2fsck` structural check is required for the persistent partition: a build host without `e2fsck` fails the build and names the tool. The loopback mount verify stays root-only." | agrees | Updated on disk (authorized by Thomas on 2026-12-21): the `e2fsck` structural check is required for the persistent partition and the loopback mount verify stays root-only |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the format table rests on (the inode size) | "The ext4 inode keeps the project ID, `i_projid`, as a 32-bit field at offset 0x9C, past the 128 bytes of the original ext2 inode. A field past those 128 bytes exists only when the inode record the format chose (`s_inode_size` in the superblock) is larger than 128 bytes, and each inode's `i_extra_isize` records how many bytes past the 128 it uses. The record size is chosen at format time for every inode of the filesystem, and by default ext4 inode records are 256 bytes." | agrees | Why the format names 256-byte inodes |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the format table rests on (the bytes per inode) | "The kernel's online resize gives every group it adds the inodes per group the filesystem already has: `ext4_setup_new_descs` sets each new group's free inode count to `EXT4_INODES_PER_GROUP(sb)`, which reads `s_inodes_per_group`, and `ext4_update_super` adds that count times the number of new groups to the superblock's inode count. No line of `fs/ext4/resize.c` assigns `s_inodes_per_group`." | agrees | Why the format names the bytes per inode: the density chosen at build carries to every group a growth adds |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (C-10) | "Neither the gokrazy module cache of the repository nor its vendored gokrazy tree holds the module `github.com/gokrazy/mkfs`: the folders under `gokrazy/modcache/github.com/gokrazy` are those of `bakery`, `gokapi`, `gokrazy`, `internal`, `rpi-eeprom`, `serial-busybox`, `timestamps`, `tools` and `updater`, and those under `vendor/github.com/gokrazy` are `gokapi`, `internal`, `tools` and `updater`." | agrees | Why C-10's option (b) has no formatter on the device to start from |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "Three places in Ze's Go code run `mkfs.ext4` on a persistent partition, and only one formats from `permformat.FormatArgs`, the ext4 fixture set of the guest tests: the appliance build's `injectZeFS` gives `mkfs.ext4` an argument list of its own, which holds `-O ^metadata_csum`, and the lab image's `formatPerm` gives it no feature list, so that image takes the build host's default features." | agrees | Phases 3 and 4 move the other two formatters onto the definition, and rewrite the row |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "The format `permformat` declares for the persistent partition carries no metadata checksum: the feature list it gives `mkfs.ext4` starts with `none` and does not name `metadata_csum`." | agrees | Phase 3 adds `metadata_csum` and rewrites the row; the guest results of 2026-11-16 were taken on fixtures of that list and are owed again |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "The Linux kernel computes the checksum of an ext4 superblock with `crc32c`, seeded with all ones, over the bytes of the superblock that come before `s_checksum`; `metadata_csum` is the read-only compatible feature bit 0x0400. At mount it refuses a superblock whose stored checksum differs from the one it computes, with `EFSBADCRC` and the message "invalid superblock checksum", and one whose checksum type is not crc32c, with `EINVAL`." | agrees | The census reader rows of gokrazy's mount and the installer's mount name this check; A-18 owes the proof that each kernel carries it |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "The kernel's `config EXT4_FS` selects `CRC16` and `CRC32`. `gokrazy/kernel/kernel.config` and `tools/installer-kernel/kernel.config` each set `CONFIG_EXT4_FS=y`, and the `kernel.require` beside each names `CONFIG_EXT4_FS`. The emitted configuration of the arm64 runtime kernel holds `CONFIG_EXT4_FS=y` and `CONFIG_CRC32=y`." | agrees | The basis of A-18, with the row below and the amd64 row of `kernel-profiles.md` |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on (A-18) | "At v7.3 ext4 computes its metadata checksums with the kernel's CRC library, not the crypto API: `ext4_chksum` returns `crc32c(crc, address, length)`. `CONFIG_CRC32` builds that library: its help names the functions of `<linux/crc32.h>` and `<linux/crc32c.h>`, and the library's Makefile builds `crc32.o` under that option. `config EXT4_FS` selects `CRC32` and no crypto option, so a kernel with `CONFIG_EXT4_FS` set needs no other option for ext4's checksums." | agrees | Why A-18 needs no new kernel option |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "e2fsprogs 1.43, released on 17 May 2016, added support for the ext4 metadata checksum and project quota features." | agrees | The basis of A-8: AC-1 names the tool and its version when a host cannot make the format |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "The e2fsprogs that Homebrew installs on the owner's Mac is version 1.47.4, and its `sbin` folder holds `mkfs.ext4`, `tune2fs`, `debugfs` and `e2fsck`." | agrees | The Mac build host of A-8 and A-12 knows every feature of the format |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "No file of the repository pins the e2fsprogs version a build host carries: the development setup installs the package `e2fsprogs` through apt or Homebrew, with no version." | agrees | Why A-8 is settled one host at a time and the build refuses with the version named |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on (A-12) | "The manual page of `mke2fs` in e2fsprogs 1.47.4 lists `offset=` and `quotatype=` among its extended options and no option that stores a mount option string in the superblock; the default mount options its configuration file can set (`default_mntopts`) are those of `tune2fs -o`, whose list names no quota option. The manual page of `tune2fs` in that version lists the extended option `mount_opts=`, a string of at most 63 bytes stored in the superblock, and the quota option `-Q`, and no option that reaches a filesystem at an offset inside its file." | agrees | Why the quota step and the stored mount option come from `tune2fs` after the format, and why the lab formatter makes the filesystem in a file of its own |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (S1, D-4) | "The vendored gokrazy packer runs no `mkfs.ext4`: its only mentions of the tool are two `log.Printf` calls in `internal/packer/packerwrite.go`, which print the command as a hint. In each of the three copies of `github.com/gokrazy/tools` in the gokrazy module cache, `internal/packer/packerwrite.go` holds the same two calls." | agrees | Why `formatPerm`'s skip never fires, so S1 deletes it, and why the docker-host step 5 sentence is departed from |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-3, E1) | "On Ze's 7.3 runtime kernel, an ext4 filesystem of the `permformat` format, mounted with an empty option string, reads project quota as enforced with no caller step: the kernel applies the `prjquota` option stored in its superblock." | agrees | Route E1 rests on it; still owed on the guest's own partition (AC-4), on a booted appliance (`spec-appliance-perm-grows-at-install.md`) and on a fixture of the current format |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-4, E2) | "On Ze's 7.3 runtime kernel, an ext4 filesystem with the quota and project features and no stored mount option accounts project usage while enforcement is off, and `Q_QUOTAON` for the project type turns enforcement on while it is mounted." | agrees | Keeps E2 as the fallback, and is what `projquota.Enable` calls |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (AC-2) | "On Ze's 7.3 runtime kernel, a write into a folder whose project has a 1 MiB hard limit is refused with `EDQUOT` once the limit is reached, and a folder with no limit on the same filesystem takes the same 2 MiB." | agrees | The size cap the image store needs; AC-2 and AC-4 prove it again on the current format |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-13) | "On Ze's 7.3 runtime kernel, the quota state query `Q_XGETQSTATV` on an ext4 filesystem without the quota feature is refused with `ENOSYS`; it is not answered with every state flag 0." | agrees | Why `Probe` reads `no-feature` from the superblock's feature bits when the query is refused |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-2) | "A kernel built without quota support refuses to mount read-write an ext4 filesystem that has the quota or project feature." | agrees | Why both kernel floors require quota support. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-5) | "Growing a mounted ext4 filesystem inside its reserved group-descriptor area needs no conversion of its layout; beyond that area the kernel converts the filesystem to the meta-group layout and goes on growing it." | agrees | Why the reserved area is the largest the block size allows. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (R-12) | "A writer holding `CAP_SYS_RESOURCE` is let past every hard quota limit." | agrees | The constraint this spec puts on the image store child. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact the design rests on (A-14) | "In the read-only compatible feature set of the ext4 superblock, the quota feature is bit 0x0100 and the project feature is bit 0x2000." | agrees | `ext4fs` reads these bits and `Probe` reads `no-feature` from them |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-7) | "After `debugfs` writes files into an ext4 filesystem, `tune2fs` adding the quota feature computes the usage record from the inodes; on a filesystem with metadata checksums, each `debugfs` write and that `tune2fs` step leave valid the checksums of what they change." | agrees | Why the quota step runs after the seed and no fixing `e2fsck` pass is run. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | a fact this design rests on | "ext4 turns on the quota files its quota feature keeps in hidden inodes (`s_usr_quota_inum`, `s_grp_quota_inum`, `s_prj_quota_inum`) with the quota format `QFMT_VFS_V1`, in `ext4_enable_quotas`, and `fs/quota/quota_v2.c` registers the two formats whose `qf_fmt_id` is `QFMT_VFS_V0` and `QFMT_VFS_V1`." | agrees | Why `CONFIG_QFMT_V2` is required built in beside `CONFIG_QUOTA` |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the format table rests on (A-5) | "The kernel's online resize of a mounted ext4 filesystem with the `resize_inode` feature takes new group descriptor blocks only from the blocks the filesystem reserved for them, and lowers the new size to what those blocks describe; a filesystem with neither `resize_inode` nor `meta_bg` that needs more descriptor blocks is converted to `meta_bg` before it grows." | agrees | Why the format names the resize inode and the largest reserved area. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the format table rests on | "The kernel's online resize does not change the size of the ext4 journal." | agrees | Why the journal is sized for the grown filesystem at build, 64 MiB. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the format table rests on (A-5) | "`mke2fs` reserves at most as many group descriptor blocks as one block holds block numbers, 1024 with 4096-byte blocks, so with 64-byte descriptors the reserved area describes about 65536 groups of 128 MiB, about 8 TiB." | agrees | Where the bound of about 8 TiB comes from. Listed under "Choices for Thomas" |
| `docs/architecture/appliance/on-device-installer.md` | Facts | an unverified fact the design rests on (A-8) | "The e2fsprogs version of each Linux build host is at least 1.43, so it can make a filesystem with metadata checksums and project quota." | agrees | The build server is settled; the container images are not. Listed under "Choices for Thomas" |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the property check obeys | "[LINUX-EXT4-DISK-LAYOUT-Super-17] [MUST NOT] This filesystem supports metadata checksumming. (RO_COMPAT_METADATA_CSUM; implies RO_COMPAT_GDT_CSUM, though GDT_CSUM must not be set) (§Super Block)" | agrees | The feature list starts from `none` and never names `uninit_bg`, and the property check refuses a superblock whose bit 0x10 is set beside metadata checksums; `TestVerifyRefusesGroupDescriptorChecksum` carries the tag |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the design rests on | "[LINUX-EXT4-DISK-LAYOUT-Super-16] [MUST] 0x400 - This filesystem supports metadata checksumming. (§Super Block)" | agrees | Phase 3 adds `metadata_csum` to the list and the bit to `ReadSuperblock`, closing this spec's half of the gap; the superblock checksum is `spec-onie-2-relative-partitions.md`'s half |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the design rests on (A-14) | "[LINUX-EXT4-DISK-LAYOUT-Super-8] [MUST] 0x64 - __le32 - s_feature_ro_compat - Readonly-compatible feature set. (§Super Block)" | agrees | `ReadSuperblock` reads the set at 0x64; the code carries the id from phase 3 and `TestReadSuperblockProperties` the tag |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the design rests on (A-14) | "[LINUX-EXT4-DISK-LAYOUT-Super-15] [MUST] 0x100 - `Quota <Quota>`__ (RO_COMPAT_QUOTA). (§Super Block)" | agrees | `ext4fs` reads the quota bit and the quota step adds it |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the design rests on (A-14) | "[LINUX-EXT4-DISK-LAYOUT-Super-18] [MUST] 0x2000 - Filesystem tracks project quotas. (RO_COMPAT_PROJECT) (§Super Block)" | agrees | `ext4fs` reads the project bit and the feature list names `project` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the format table rests on (the resize inode) | "[LINUX-EXT4-DISK-LAYOUT-Super-13] [MUST] 0x10 - Has reserved GDT blocks for filesystem expansion (COMPAT_RESIZE_INODE). Requires RO_COMPAT_SPARSE_SUPER. (§Super Block)" | agrees | The list names `resize_inode` with `sparse_super` and asks for the largest reserved area |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the format table rests on (64-bit block numbers) | "[LINUX-EXT4-DISK-LAYOUT-Super-1] [MUST] 0x4 - __le32 - s_blocks_count_lo - Total block count. (§Super Block)" | agrees | Without the 64-bit feature the block count is this field alone, 16 TiB at 4096-byte blocks; the format names `64bit` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Compliance Checklist | a contract requirement the format table rests on (64-bit block numbers) | "[LINUX-EXT4-DISK-LAYOUT-Super-14] [MUST] 0x80 - Enable a filesystem size of 2^64 blocks (INCOMPAT_64BIT). (§Super Block)" | agrees | The list names `64bit`, so the reserved area, about 8 TiB, is the bound that matters |
| `docs/architecture/appliance/builder.md` | Decisions | `// Design:` page of `cmd_build.go`; a page this spec modifies | "JSON is kebab-case, matching the CLI rule." | agrees | The build gains a format and a Go check and no JSON; the page's injection steps gain the format and the quota step |
| `docs/architecture/appliance/installer-initrd.md` | Traps | anchored to `cache.go` `initrdCacheVariant`, `initrdSourceFiles`; a page this spec modifies | "`initrdCacheVariant` keys on version, architecture, and a hash of the Go and embedded files of every package of this module that the installer's import graph names under the initrd's tag and target (falling back to version and architecture when the import graph cannot be read)." | agrees | Updated on disk (authorized by Thomas on 2026-12-21): `initrdSourceFiles` derives the hashed file set from `go list -deps` for `./cmd/ze-installer` under the initrd's tag and target; the trap on build tags stays |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | `// Design:` page of `kernelreq.go`; a page this spec modifies | "request both, and their two `kernel.require` manifests require them." | agrees | The two quota options are requested, required and in both floors. An option metadata checksums turn out to need (A-18) takes the same three places |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact this design rests on | "The kernel's `config QUOTA` is a bool that selects `QUOTACTL`; `config QFMT_V2` is a tristate that depends on `QUOTA` and selects `QUOTA_TREE`; `config QUOTACTL` is a bool with no prompt and `default n`, so it is set only when an option selects it." | agrees | Why the two quota options are required and `QUOTACTL` is not |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact this design rests on | "The emitted configuration of the arm64 runtime kernel cached on the owner's Mac holds `CONFIG_QUOTA=y`, `CONFIG_QFMT_V2=y`, `CONFIG_QUOTACTL=y` and `CONFIG_BLK_DEV_LOOP=y`." | agrees | The arm64 runtime kernel carries quota support and the loop device the fixtures attach |
| `docs/architecture/appliance/kernel-profiles.md` | Facts | a fact this design rests on | "The emitted configuration of the amd64 runtime kernel cached on the Linux server holds `CONFIG_BLK_DEV_LOOP=y`, `CONFIG_BLK_DEV_NVME=y`, `CONFIG_BLK_DEV_SD=y`, `CONFIG_SATA_AHCI=y`, `CONFIG_IGC=m`, `CONFIG_EXT4_FS=y`, `CONFIG_QUOTA=y`, `CONFIG_QFMT_V2=y`, `CONFIG_QUOTACTL=y` and `CONFIG_CRC32=y`, and records `# CONFIG_IXGBE is not set`." | agrees | Both cached 7.3 runtime kernels resolve the options; the installer kernels are not read (A-9, A-18) |
| `docs/architecture/appliance/build-artifacts.md` | The docker-host image cache | `// Design:` page of `cache.go`, `doctor_checks.go` | "The key covers the pins, the runtime kernel key and the source" | agrees | `internal/appliance/permformat` joins `digestRoots`, so a change of format builds a new entry (R-10) |
| `docs/architecture/appliance/docker-host.md` | Building the image: `./le setup docker host build` | `// Design:` page of `perm.go`, `build.go`, `actions.go`; a page this spec modifies | "`/perm`, partition 4 of the image's GPT, is formatted by `formatPerm` on every image build. Because `tune2fs` has no offset option, `formatPerm` creates a sparse temporary file sized to whole 4096-byte blocks (rounding down past the 33-sector backup GPT), formats it with `permformat.FormatArgs()` (`mkfs.ext4`), applies `permformat.QuotaStepArgs()` (`tune2fs`), verifies the superblock with `ext4fs.ReadSuperblock` and `permformat.VerifySuperblock`, runs required `e2fsck -f -n`, and copies only non-zero 1 MiB chunks back at the partition offset from the GPT so the image stays sparse." | agrees | Updated on disk (authorized by Thomas on 2026-12-21): no packer formats partition 4, and `formatPerm` formats every image from `permformat` with required `e2fsck -f -n` (D-4, S1) |
| `docs/architecture/appliance/ota-push.md` | Trap | anchored to `cmd_build.go` `buildOne`, `runGokBuild` | | silent | The paragraph is about the update token and TLS material a named build hands gokrazy; the format touches neither |
| `docs/architecture/appliance/iso-installer.md` | Traps | anchored to `doctor_checks.go` `checkGrubBinary` | | silent | The paragraph is about the GRUB binary doctor reports; `checkE2fsprogs` gains two tools beside it and the GRUB check is unchanged |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Decisions | anchored to `cmd_build.go`, `actions.go` | | silent | No pin changes: the format touches neither a module pin nor the vendored packer |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact the design rests on (E1, A-3) | "The pinned runtime's `mountfs` mounts the persistent partition on `/perm` as `ext4`, then `vfat`, then `bcachefs`, each with flags 0 and an empty option string, and a mount that fails is logged and the next type is tried." | agrees | Why enforcement comes from the option stored in the superblock (E1) |
| `docs/architecture/testing/qemu-integration.md` | Quick Start | `// Design:` page of `fixture.go`; a page this spec modifies (Documentation checklist, row 10) | "The own-system command carrier can run a whole population in one VM. These" | agrees | The guest tests run in the own-system guest on fixtures the host makes from the shared definition, and AC-4 runs on the guest's own partition |
| `docs/architecture/core-design.md` | Related Documents | `// Design:` page of `tools.go`, `probes.go` | | silent | The section lists related pages and states no rule; this spec cites none of them |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | This spec adds no config and programs no data plane |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | No configuration verdict is added or changed |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | No firewall code or YANG annotation is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | No data-plane selector or backend name is added |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | No BGP code is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | agrees | No BGP policy is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | No filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | No UPDATE handling is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | agrees | No next-hop handling is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | No route origination is touched |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | No filter member is inserted |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Nothing in this spec stops the daemon from starting: a partition without the quota feature is reported by the image store's capability, never by a refusal to start |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | No VPP or kernel-plane verdict is touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The build host: `ze appliance build <name>` formats the persistent partition inside the image file.
- The lab: `./le setup docker host build`, and every action that ensures the lab image.
- A consumer: Go calls into the quota leaf from a process that runs as root.
- The initrd build: `ze appliance initrd` and every build that takes an initrd from the cache.

### Transformation Path

At build:
1. `injectZeFS` formats partition 4 with the definition's format step: every property of "The format" below, the project feature included.
2. It writes the seed and the manifest with `debugfs`, as today.
3. It runs the definition's quota step with `tune2fs`: the quota feature for the project type and the stored project-quota mount option. The filesystem carries metadata checksums from step 1, so every `debugfs` write and the `tune2fs` step must leave the checksums they touch valid (A-7).
4. `verifyInject` reads the seed back, reads the superblock in Go against the definition's checked list, and runs the required structural check, which also proves the quota usage record and the checksums. A host without `e2fsck` fails the build naming the tool.

At the lab image build:
1. `builder.build` runs `gok` into a partial file, as today.
2. `formatPerm` finds partition 4 through the shared parse and makes the filesystem, in a sparse file of the partition's size, with the format step and the quota step (A-12). No file is written between the two: the lab image carries no seed.
3. It runs the same Go property check and the same required structural check, then copies the file into the image at the partition's offset without filling the holes.
4. The image is renamed into the cache under a key that covers the shared definition.

A consumer, per folder: it marks an empty folder with a project id and the inherit flag, sets a hard block limit for that id, and reads the usage for that id.

The initrd key: `initrdSourceFiles` asks `go list -deps` for the installer's import graph under the initrd build's target and tag, and hashes the Go and embedded files of every package of this module it names.

### Design

**The format.** Under the kernel's online resize the filesystem keeps what the build chose, for life, so the build fixes these properties and no longer inherits the build host's defaults.

| Property | Today | New | Why |
|----------|-------|-----|-----|
| Feature list | The host's `mkfs.ext4` defaults, metadata checksums off | Named in full, starting from `none`: journal, extents, huge files, flexible groups, 64-bit, directory link count, extra inode size, resize inode, sparse superblocks, large files, file types, directory index, extended attributes, project, metadata checksums. The group-descriptor checksum (`uninit_bg`, bit 0x10) is never named, and the property check refuses a superblock that holds it beside metadata checksums (`LINUX-EXT4-DISK-LAYOUT-Super-17`) | A build on another host must give the same filesystem. With the resize inode an online resize takes its descriptor blocks from the reserved area with no conversion (A-5). With 64-bit block numbers the count may pass 2^32 blocks (`-Super-14`); without them it is `s_blocks_count_lo` alone, 16 TiB (`-Super-1`). Metadata checksums are Thomas's decision of 2026-11-28 |
| Inode size | The host default | 256 bytes | `i_projid` exists only in an inode record larger than 128 bytes, and the record size is fixed at format time (a row of "Facts") |
| Bytes per inode | The host default | 16384 | The resize gives every group it adds the same inode count, so the ratio chosen at build is the grown filesystem's for life |
| Reserved group-descriptor area | The host default | The largest the block size allows, about 8 TiB | Growth inside it needs no conversion (A-5) |
| Journal | The host default | 64 MiB | The online resize does not grow the journal, and layer extraction is metadata heavy |
| Quota feature | Absent | Present, project type only, added after the seed is written | The usage record is then computed from the files that are there (A-7) |
| Stored mount option | None | Project quota | gokrazy mounts with no option; the kernel applies the stored one (A-3) |

**One definition, three formatters.** The table is declared once in `internal/appliance/permformat`; phase 3 adds `metadata_csum` to its feature list and the list of properties the Go check requires. `injectZeFS` (phase 3), `formatPerm` (phase 4) and `ext4fixture.Make` (already) derive from it, and none names a property of its own.

| Question | Appliance build (`injectZeFS`) | Lab image build (`formatPerm`) |
|----------|--------------------------------|--------------------------------|
| Format step | The definition's arguments, at the partition's offset in the image | The same arguments, in a sparse file of the partition's size |
| Files written before the quota step | The seed and the manifest | None |
| Quota step | The definition's `tune2fs` arguments, on the in-memory copy of the partition the build already makes | The same arguments, on the filesystem file (A-12) |
| Check | The Go property check and the required `e2fsck` structural check | The same two checks |
| Size of the partition | Under 1 GiB on the default image | About 63 GiB on the default lab image |

`tune2fs` has no offset argument, so it cannot work on a partition inside an image: the appliance build copies the small partition out and back, and the lab formatter, whose partition is too large for that, formats a sparse file and copies it in without filling the holes.

**The skip of an already formatted partition.**

| # | Way | Verdict |
|---|-----|---------|
| S1 | Always format: delete the skip and `hasExt4` | Chosen. The one caller passes the file `gok` has just written, no packer formats partition 4, and the format already runs forced |
| S2 | Reformat only when the superblock lacks a required property | Set aside: two outcomes for one input, and a filesystem differing in an unchecked property would survive |

A lab image built before this work stays in the cache under its old key, so the definition's folder joins `digestRoots` and the next build makes a new image (R-10).

**Enforcement without a mount option.** gokrazy's init passes no option, and Ze does not patch it. The lab image is a gokrazy image too.

| # | Route | Step at run time | Failure mode | Verdict |
|---|-------|------------------|--------------|---------|
| E1 | The project-quota option is stored in the superblock at build; the kernel applies it at every mount | None | A kernel that refuses the stored string fails the mount; the first QEMU boot shows it | Recommended |
| E2 | `ze` turns enforcement on at start with the quota-on call | One call before any consumer, at every boot | The partition stays mounted and usable, with a doctor finding | The fallback if A-3 is false |
| E3 | A diff to gokrazy init's mount | None | A filesystem without the feature fails the mount | Rejected: it couples the mount to the format of every image ever booted |

**The facility a consumer gets.** Two core leaves, each with its syscalls in Linux-only files.

| Package | Operation | Mechanism |
|---------|-----------|-----------|
| `ext4fs` | Read the superblock properties, the metadata checksum bit among them | Pure Go read, which keeps answering a superblock without metadata checksums |
| `projquota` | Whether project quota is enforced on a path's filesystem: enforced, not enforced, no feature, or unknown with the reason | The quota state call for the project type |
| `projquota` | Give a folder a project id that new entries inherit | The project-attribute ioctl pair, with the inherit flag |
| `projquota` | Set a hard block limit for a project id; read its usage and limit | The quota set and get calls through `quotactl_fd` on a path (`quota_linux.go` `quotactlFd`) |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Build host to device | The superblock of partition 4 in the image file | No |
| Lab build to own-system guest | The superblock of the lab image's partition 4 | No |
| Consumer to kernel | The quota calls and the project-attribute ioctls | No |

### Changed-Wire Census

**Search evidence:** searched the first-party Go trees, the vendored gokrazy trees, the gokrazy module cache, the functional test files, Dockerfiles and the workflow, shell and Python files for `mkfs.ext4`, `mke2fs`, `debugfs`, `e2fsck`, `tune2fs`, `resize2fs`, `InjectDatabase` and `injectZeFS`. The positive control is `injectZeFS`, which the search finds; it also found the second formatter, `formatPerm`. No shell or Python carrier was found. The kernel is a reader outside the repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Persistent-partition ext4 superblock | writer | `internal/appliance/cmd_build.go` `injectZeFS`, reached also through `InjectDatabase` from `internal/le/test/deployment/gokrazyimage.go` | The one appliance formatter | Changed: named properties, project and quota features, metadata checksums, the stored mount option; its `-O ^metadata_csum` list is deleted |
| Persistent-partition ext4 superblock | writer | `internal/le/setup/docker/host/perm.go` `formatPerm` | A plain format for the lab image | Changed (D-4): the same format from the definition, on every image |
| Persistent-partition ext4 superblock | writer | `internal/test/ext4fixture` `Make` | Formats from `permformat.FormatArgs` already | Changed by use: gains metadata checksums with the definition |
| Persistent-partition ext4 superblock | reader | gokrazy `mountfs` in `gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go`, through the kernel's ext4 mount | Flags 0, no option | Preserved: the kernel applies the stored option (A-3); a kernel without quota support refuses the mount (A-2), so both kernels carry it; the kernel verifies the superblock checksum at mount (A-18) |
| Persistent-partition ext4 superblock | reader | `internal/install/disk/system.go` `mountInjectDB`, through the installer kernel's mount | Mounts read-write | Preserved, with the installer kernel's quota and checksum support required (A-18) |
| Persistent-partition ext4 superblock | reader | `internal/appliance/diskverify.go` `verifyE2fsck`, `tryLoopbackVerify` | Host `e2fsck`, skipped when absent, and a read-only host mount | Changed: the structural check is required and must be clean with the new features |
| Persistent-partition ext4 superblock | reader | `internal/le/test/qemu/install_storage.go` (host `debugfs` on a copy of the partition) | Reads and writes files in the installed partition | Preserved: host `debugfs` reads the new features (A-8) |
| Persistent-partition ext4 superblock | reader | `internal/core/ext4fs` `ReadSuperblock`; `projquota.Probe`; the image store's probe (`spec-container-2-image-store.md`) | Reads the quota and project bits today | Extended: the metadata checksum bit and the checked property list |

### Integration Points
- `internal/appliance/cmd_build.go` `injectZeFS` and `internal/appliance/diskverify.go` `verifyInject` - the format and its check.
- `internal/le/setup/docker/host/perm.go` `formatPerm` and `build.go` `digestRoots` - the lab format and the key that covers it.
- `internal/appliance/cache.go` `initrdSourceFiles` - the key's files from the installer's import graph.
- `spec-container-1-runtime.md`, `spec-container-2-image-store.md`, `spec-container-3-network.md` - their guest tests rest on AC-4. `spec-container-2-image-store.md` calls the `projquota` leaf for every quota operation, has no quota code of its own, never turns enforcement on and makes no filesystem; it reads `enforced` as present, `not-enforced` and `no-feature` as absent and `unknown` as cannot-determine, and its capped containers MUST NOT hold `CAP_SYS_RESOURCE` (R-12).
- `spec-onie-2-relative-partitions.md` - its placement refuses an image whose persistent superblock lacks metadata checksums, so it waits on phase 3.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-2 | A kernel built without quota support refuses to mount, read-write, a filesystem that has the quota or project feature | Recalled from the ext4 mount code. Not read | The quota options in the installer kernel are a safety pin rather than a requirement; nothing else changes | The kernel floors refuse a kernel without the options, so the question does not reach a device. Recorded as recalled | unvalidated |
| A-3 | The kernel applies a project-quota option stored in the superblock at every mount, and enforcement is then on with no caller step | Recalled | The design moves to E2 | `./le test qemu appliance-storage` (`spec-appliance-perm-grows-at-install.md`) on a booted appliance; `TestGuestPersistentPartitionEnforcesProjectQuota` (AC-4) | holds on the fixture: `TestProjectQuotaStoredOptionEnforcesAtMount` passed in the guest on 7.3 (2026-11-16) on a fixture without metadata checksums. Owed on a booted appliance, on the guest's own partition and again on a fixture of the current format |
| A-4 | With the quota feature and the project inode present, the kernel accounts usage from mount, and the quota-on call turns enforcement on for a mounted filesystem | Recalled from the generic quota code | E2 is not available, and E3 or a consumer-side remount is put to the owner | `TestProjectQuotaEnableOnMountedFilesystem` | holds: passed in the guest on 7.3 (2026-11-16), on a fixture without metadata checksums; owed again on the current format |
| A-5 | Growth inside the reserved group-descriptor area needs no conversion. Beyond it the kernel converts the filesystem to the meta-group layout and continues | Recalled. The second sentence is the weaker one | A disk above about 8 TiB grows only to the bound; doctor reports the rest as not grown | `TestOnlineResizeGrowsMountedFilesystem` (`spec-appliance-perm-grows-at-install.md`) inside the bound; nothing beyond it | holds inside the bound (256 MiB to 1 GiB, 2026-11-16, without metadata checksums, owed again on the current format); the second sentence stays unvalidated |
| A-7 | `debugfs` writes leave the quota usage record behind the files, and `tune2fs`, adding the quota feature afterwards, computes usage from the inodes; every `debugfs` write and the `tune2fs` step leave the checksums of what they change valid | Recalled from e2fsprogs; the checksum half not read | The structural check fails and names the fault; the fix is in the steps' order or tools, never a fixing `e2fsck` pass | `TestInjectedImagePassesStructuralCheck` with host e2fsprogs; every QEMU image build | unvalidated |
| A-8 | The host e2fsprogs every build host carries knows the project feature, the stored mount option and metadata checksums | e2fsprogs 1.43 added both features; Homebrew on the Mac carries 1.47.4; `mkfs.ext4 -V` on the Linux build server answered 1.47.0 on 2026-11-28; the container images were not read | The build refuses on that host with the tool and version named | The QEMU image builds on Linux, one build on the Mac, and `mkfs.ext4 -V` in each container image that builds an appliance | holds on the build server and the Mac by version, a build of the current format still owed; unvalidated for the container images |
| A-9 | arm64 kernels resolve the two quota options as built in once requested | The arm64 runtime kernel's emitted configuration holds them (`kernel-profiles.md`, "Facts"); the arm64 installer kernel's was not read | The arm64 installer kernel build refuses, by design, until the fragment is right | The emitted configuration of an arm64 installer kernel built on the Mac | holds for the arm64 runtime kernel; unvalidated for the arm64 installer kernel |
| A-12 | `tune2fs` cannot reach a filesystem at an offset inside an image file and `mkfs.ext4` cannot store the mount option, so the lab formatter formats a sparse file of the partition's size and copies it in without filling its holes, in a time and disk use close to today's, on Linux and on the Mac | The manual pages; the copy's cost was not measured | The lab build gets slower or larger, and the route changes to a loop device on Linux, which needs root | `TestFormatPermGivesTheApplianceFormat`, which checks the allocated size; one lab build on Linux and one on the Mac | unvalidated |
| A-13 | On a filesystem without the quota feature, the quota state query answers with every flag 0 | Recalled | `Probe` cannot tell no feature from a failed query | `TestProjectQuotaStateWithoutFeature` | corrected: WRONG. On 7.3 the query is refused with ENOSYS (2026-11-16); `Probe` now reads the superblock's feature bits (`probeRefusedState`). The fixed test has not been rerun |
| A-14 | `s_feature_ro_compat` is at 0x64, with the quota feature at bit 0x0100 and the project feature at bit 0x2000 | Read at the source on 2026-11-29 (two verified rows of `on-device-installer.md`, "Facts", and `-Super-8`, `-15`, `-18`) | `ext4fs` reads the wrong bits | `TestProjectQuotaStateWithoutFeature`; `TestReadSuperblockProperties` | holds at the source; the guest test has not run since the bits were added |
| A-18 | Every kernel that mounts the persistent partition (runtime and installer, amd64 and arm64) verifies its metadata checksums and mounts it read-write | `config EXT4_FS` selects `CRC32`, both bases set `CONFIG_EXT4_FS=y`, ext4 needs no other option, and both cached 7.3 runtime kernels hold `CONFIG_EXT4_FS=y` and `CONFIG_CRC32=y`; the installer kernels are not read | The mount fails; the missing option is then requested, required and floored as the quota options are | The guest tests mounting fixtures of the current format; `./le test qemu installer` mounting an image built from phase 3; each installer kernel's emitted configuration read | holds for the runtime kernels by configuration, a mount still owed; unvalidated for the installer kernels |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-3 | A new image meets a kernel without quota support and its persistent partition does not mount | The HTTP install fails at the seed step, or a booted device has no persistent storage | Both kernel floors require the options |
| R-4 | An installer kernel or initrd from before a change is served from a cache or a download | New installer code in the tree does not reach an install | The initrd key is derived from the installer's import graph (phase 2). A downloaded installer kernel has no staleness check: the failure is named at the seed mount, and the fix is a rebuilt installer kernel |
| R-5 | The build's format differs between build hosts | Two builds give different superblocks | Every property is named and the Go check refuses a difference |
| R-7 | The image store lands first and finds no enforced quota | Its capability reads absent everywhere | It declares this spec as a dependency |
| R-9 | The 64 MiB journal and the reserved area take about a tenth of a 944 MB partition before growth | A seed or a first-boot import that no longer fits on an ungrown device | The build fails if the seed does not fit, and the storage report shows the free space |
| R-10 | A lab image built before a change of the format is served from the docker-host cache | The own-system guest reports `no-feature`, and AC-4 is red on a machine with an old image | The definition's folder is in `digestRoots`; `TestImageKeyCoversThePermFormat` holds it there |
| R-11 | The three formatters drift apart again | A property differs in the guest, and a container test passes on a format no device has | No formatter names a property, and the two image formatters run the same two checks |
| R-12 | A writer holding `CAP_SYS_RESOURCE` passes every hard quota limit (recalled from `fs/quota/dquot.c` `ignore_hardlimit`; the quota tests write from a thread that dropped it) | A container fills its folder past its cap | A constraint on `spec-container-2-image-store.md`: a capped container MUST NOT hold `CAP_SYS_RESOURCE`. The runtime's default set (`defaultCapabilities`, `internal/plugins/container/describe_linux.go`) does not include it, so a change that adds it must be refused or reported for a capped container |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A device or a guest whose persistent partition does not mount, or a build that refuses on a host that could build before. The first QEMU boot shows the first; routing code is not touched |
| How is it reverted? | The commits revert. A device built in between keeps the new format, which older code mounts as long as its kernel has quota support |
| Who else touches this path? | `spec-container-2-image-store.md` (the consumer), `spec-container-1-runtime.md` and `spec-container-3-network.md` (their guest tests rest on AC-4), every session that boots the own-system guest or the Colima profile (the next lab image build makes a new image under a new key), `spec-onie-2-relative-partitions.md` (waits on phase 3 for metadata checksums), `spec-appliance-perm-grows-at-install.md` and `spec-appliance-perm-kept-on-reinstall.md` (their installs mount and judge this format), `plan/release/fixes/spec-crash-capture.md` (writes to the persistent partition) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze appliance build <name>` | → | `injectZeFS` format and `verifyInject` | `TestInjectFormatsPersistentPartition`; `TestInjectedImagePassesStructuralCheck`; `test/appliance/appliance-build-requires-e2fsck.ci` |
| A consumer's call into the quota leaf | → | The quota leaf on the runtime kernel | `TestProjectQuotaRefusesWritePastLimit` in `./le test qemu all` |
| A kernel build | → | `enforceKernelRequirements` with the two floors | `TestKernelFloorsRequireQuota` |
| `./le setup docker host build`, and the boot of the own-system guest that ensures the image | → | `builder.build`, then `formatPerm` with the shared definition | `TestFormatPermGivesTheApplianceFormat`; `TestGuestPersistentPartitionEnforcesProjectQuota` in `./le test qemu all` |
| A build that takes the initrd from the cache | → | `initrdCacheVariant`, `initrdSourceFiles` | `TestInitrdCacheKeyCoversEveryImportedPackage` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An appliance image is built | The persistent partition's superblock holds every property of the format table, metadata checksums included, the seed and manifest are present with their modes, and the structural check is clean, the checksums included. A build whose result lacks one property fails and names it. A build on a host without `e2fsck` fails and names the tool, because the structural check is what proves the quota record and the checksums | A build on a host whose e2fsprogs cannot make the format fails with the tool and its version named, because a silent other format is worse |
| AC-2 | On the runtime kernel, on a filesystem made by the build's formatter, a folder gets a project id and a 1 MiB limit, and a program writes 2 MiB into it | The write is refused with the quota error once the limit is reached, and the usage read back is within one block of the limit | A second folder with no limit takes the 2 MiB, which proves the refusal is the limit's |
| AC-3 | A runtime or installer kernel is built whose emitted config lacks either quota option as built in | The build refuses and names the option | A build with both options succeeds |
| AC-4 | The own-system guest boots from a lab image built from this work, and a test in it gives a folder on the guest's own persistent partition a project id and a 1 MiB limit, then writes 2 MiB into it | The superblock of the guest's persistent partition holds every property of the format table, metadata checksums included, the project-quota state reads `enforced` with no step taken in the guest, and the write is refused with the quota error once the limit is reached | A second folder with no limit takes the 2 MiB. The partition keeps the image's size, because this image is never installed. A guest booted from an older image is not covered: the image key changes with the format |

The runtime, image store and network children of the container work run their guest tests on AC-4: it is what makes the own-system guest a host whose data folder can enforce a size cap.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | A consumer caps a folder | The quota leaf: assign, limit, write refused, usage read | `TestProjectQuotaRefusesWritePastLimit` |
| 2 | A developer runs a container test in Ze's own-system guest | The lab image build, `formatPerm` with the shared definition, the guest boot, gokrazy's mount, the quota leaf on the guest's own partition | `TestGuestPersistentPartitionEnforcesProjectQuota` in `./le test qemu all` |

## 🧪 TDD Test Plan

The guest tests run in the QEMU guest on Ze's runtime kernel. `TestGuestPersistentPartitionEnforcesProjectQuota` runs on the guest's own persistent partition and proves AC-4. The others need a filesystem without the stored option or without the feature, which may not be the partition the guest lives on, so they use a fixture the host makes with the build's formatter before the guest boots and attaches through a loop device. A guest run that finds no fixture, or no persistent partition, fails; a native run skips with the reason.

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestReadSuperblockProperties` | `internal/core/ext4fs/superblock_test.go` | The features, the metadata checksum feature and the bit 0x10 among them, inode size, reserved area, journal size, quota inode and stored option are read; a superblock without metadata checksums still reads, the feature reported absent. Carries the tags `LINUX-EXT4-DISK-LAYOUT-Super-8`, `-Super-15`, `-Super-16` and `-Super-18`, each over a superblock with the bit set and one with it clear | |
| `TestPermFormatDefinitionNamesEveryProperty` | `internal/appliance/permformat/permformat_test.go` | The format step's arguments, the quota step's arguments and the checked list each cover every row of the format table. Carries the tags `-Super-13`, `-Super-16` and `-Super-18` | |
| `TestInjectFormatsPersistentPartition` | `internal/appliance/cmd_build_test.go` | The formatter's arguments name every property, `metadata_csum` included and no `^metadata_csum`, and the quota step runs after the seed writes | |
| `TestInjectZeFSMkfsArgsPinned` | `internal/appliance/cmd_build_test.go` | Exists and pins today's list, `-O ^metadata_csum` included. Phase 3 changes the pinned list to the definition's; a change to a pinned expectation that could lower what it proves is judged by an independent `ze-test-judge` agent | |
| `TestVerifyRefusesMissingProperty` | `internal/appliance/diskverify_test.go` | A superblock without one property, such as metadata checksums, fails the build and names it (AC-1) | |
| `TestVerifyRefusesGroupDescriptorChecksum` | `internal/appliance/diskverify_test.go` | Metadata checksums with bit 0x10 set fail the build and name the feature; the same with the bit clear passes. Carries the tag `-Super-17` (AC-1) | |
| `TestVerifyRefusesABuildWithoutE2fsck` | `internal/appliance/diskverify_test.go` | With no `e2fsck` resolved, and with a resolved path that no longer exists, `verifyInject` fails and names the tool (AC-1) | |
| `TestInjectedImagePassesStructuralCheck` | `internal/appliance/cmd_build_test.go` | With host e2fsprogs, a built partition passes the strict structural check and holds the seed (A-7) | |
| `TestKernelFloorsRequireQuota` | `internal/appliance/kernelreq_test.go` | Both floors, fragments and manifests hold the two options (AC-3) | |
| `TestInitrdCacheKeyCoversEveryImportedPackage` | `internal/appliance/cmd_initrd_test.go` | The key's files are those of every package of this module the installer's import graph names under the initrd's tag and target; an edit to a file of `internal/core/fetch` changes the variant, as one to `internal/install/disk` does; an edit to a test file or to a package the installer does not import leaves it alone. Red today on the `fetch` edit | |
| `TestProjectQuotaRefusesWritePastLimit` | `internal/core/projquota/quota_integration_linux_test.go` | In the guest: AC-2 with its control folder | passed in the guest on 7.3 (2026-11-16) on a fixture without metadata checksums; owed again on the current format |
| `TestProjectQuotaEnableOnMountedFilesystem` | `internal/core/projquota/quota_integration_linux_test.go` | In the guest: not enforced without the stored option, enforced after the quota-on call (A-4) | passed (2026-11-16), owed again on the current format |
| `TestProjectQuotaStateWithoutFeature` | `internal/core/projquota/quota_integration_linux_test.go` | In the guest: a plain filesystem reads `no-feature`, never `not-enforced`. Carries `-Super-15` and `-Super-18`, over the format fixture and the format-step fixture | failed in the guest (2026-11-16, A-13); fixed, not rerun |
| `TestProjectQuotaStoredOptionEnforcesAtMount` | `internal/core/projquota/quota_integration_linux_test.go` | In the guest: the format fixture, mounted with no option, reads `enforced` with no caller step (A-3 on a fixture) | passed (2026-11-16), owed again on the current format |
| `TestProjectQuotaRefusesBoundaries` | `internal/core/projquota/quota_integration_linux_test.go` | Project id 0, a limit under 4096 bytes, a limit that is no whole number of 1024-byte quota blocks, and a folder that is not empty are refused before any kernel call | |
| `projquota.Enable` (exercised by `TestProjectQuotaEnableOnMountedFilesystem` and `TestProjectQuotaStateWithoutFeature`) | `internal/core/projquota/quota_linux.go` | The quota-on call, answering nil only when a probe after it reads `enforced`, and `ErrNoFeature` without accounting; the call route E2 needs | |
| `TestGuestPersistentPartitionEnforcesProjectQuota` | `internal/core/projquota/quota_integration_linux_test.go` | In the guest, on its own persistent partition: every property in its superblock, `enforced`, a write past a 1 MiB limit refused, the control folder takes the write (AC-4) | |
| `TestFormatPermGivesTheApplianceFormat` | `internal/le/setup/docker/host/perm_test.go` | With host e2fsprogs, a sparse image with gokrazy's four partitions comes back with a partition 4 that passes the Go property check, and the allocated size stays near the filesystem's metadata (D-4, A-12) | |
| `TestFormatPermFormatsAnAlreadyFormattedPartition` | `internal/le/setup/docker/host/perm_test.go` | A partition 4 holding a plain ext4 filesystem is formatted again and passes the check | |
| `TestFormatPermRefusesAResultWithoutAProperty` | `internal/le/setup/docker/host/perm_test.go` | A formatter that leaves one property out fails the build, naming it | |
| `TestFormatPermRefusesAHostWithoutE2fsck` | `internal/le/setup/docker/host/perm_test.go` | With no `e2fsck`, the lab build fails naming the tool, and no image enters the cache (C-6) | |
| `TestImageKeyCoversThePermFormat` | `internal/le/setup/docker/host/build_digest_test.go` | The definition's folder is a digest root, so an edit to it gives a new image key (R-10) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Project id | 1 to 4294967295 | 4294967295 | 0: refused, it is the default project | N/A |
| Hard limit in bytes | 4096 and up | 4096 | 0: refused as a limit, it means none | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `appliance-build-requires-e2fsck` | `test/appliance/appliance-build-requires-e2fsck.ci` | `ze appliance build` run with a PATH that holds `mkfs.ext4`, `debugfs` and `tune2fs` but no `e2fsck` exits 1 and names `e2fsck` and its fix on stderr, and writes no image (AC-1) | |
| `./le test qemu all` | `internal/le/test/qemu/alltests.go` | The guest tests above, `TestGuestPersistentPartitionEnforcesProjectQuota` on a lab image built from this work, with the fixture check that refuses a skipped run (AC-2, AC-4) | |

## Files to Modify
- `internal/appliance/permformat/permformat.go` - `metadata_csum` in `Features` with its reason, the checked property list, the package comment's callers
- `internal/core/ext4fs/superblock.go` - the metadata checksum bit, bit 0x10 and the other properties of the format table, with the requirement comments of the ext4 contract; the package comment that defers them rewritten
- `internal/appliance/cmd_build.go`, `internal/appliance/cmd_build_test.go` - `injectZeFS` on the definition's format and quota steps, its own list deleted; `tune2fs` resolution
- `internal/appliance/diskverify.go`, `internal/appliance/diskverify_test.go` - the superblock property check, and the required structural check
- `internal/appliance/kernelreq.go` - both floors (done in the parent's phase 2), held by `TestKernelFloorsRequireQuota`
- `internal/appliance/cache.go`, `internal/appliance/cmd_initrd_test.go` - `initrdSourceDirs` deleted, `initrdSourceFiles` from the import graph
- `internal/appliance/doctor_checks.go`, `internal/le/setup/tools.go`, `internal/le/setup/probes.go` - `tune2fs` and `e2fsck` beside the other e2fsprogs tools
- `internal/le/setup/docker/host/perm.go`, `internal/le/setup/docker/host/perm_test.go` - `formatPerm` over the definition, the quota step, the two checks; the skip and `hasExt4` deleted, with the two `hasExt4` assertions of `TestPermPartitionIsReadFromTheGPT`; `findMkfs` widened to the tools the steps run
- `internal/le/setup/docker/host/build.go`, `internal/le/setup/docker/host/build_digest_test.go` - the definition's folder in `digestRoots`
- `internal/le/setup/docker/host/actions.go` - the `check` action reports `tune2fs` and `e2fsck`
- `internal/core/projquota/quota_integration_linux_test.go` - `TestGuestPersistentPartitionEnforcesProjectQuota`; the leaf's code does not change
- `standards/linux/short/linux-ext4-disk-layout.md` - this spec's half of the gaps on `-Super-16` and `-Checksums-1` dropped
- `docs/architecture/appliance/docker-host.md`, `docs/architecture/appliance/on-device-installer.md`, `docs/architecture/appliance/installer-initrd.md`, `docs/architecture/appliance/builder.md`, `docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/testing/qemu-integration.md`, `docs/guide/appliance.md` - the pages the documentation checklist names

## Files to Create
- `internal/core/ext4fs/superblock_test.go` - `TestReadSuperblockProperties`
- `internal/appliance/permformat/permformat_test.go` - `TestPermFormatDefinitionNamesEveryProperty`
- `test/appliance/appliance-build-requires-e2fsck.ci` - the build's refusal of a host without `e2fsck`, through the real command

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No command and no config |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | `ze appliance build` keeps its flags |
| CLI grammar (keyword before value) | N-A | No command added |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | N-A | No RPC; the build's new refusal has `appliance-build-requires-e2fsck.ci` |
| Pipe completeness | N-A | No output added |
| Env var registration | N-A | No setting |
| Doctor check for runtime dependencies | Yes | `internal/appliance/doctor_checks.go` `checkE2fsprogs` reports a build host without `tune2fs` or `e2fsck`, as it reports `mkfs.ext4` and `debugfs` |
| Doctor code per problem class | No | The quota-absent class belongs to the image store's capability; the build's refusals are build errors, not doctor findings |
| Prometheus counters/metrics | No | Nothing changes at run time |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The facility has no user surface until the image store uses it |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | Yes | `docs/guide/appliance.md`: the runtime kernel requirement rows (quota support) and the build host's e2fsprogs 1.43 or later with `tune2fs` and `e2fsck` |
| 7 | Wire format changed? | No | No protocol wire; the on-disk format is in the appliance pages |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/linux/short/linux-ext4-disk-layout.md`: the gaps of `-Super-16` and `-Checksums-1` lose this spec's half, and the tags on `-Super-8`, `-13`, `-15`, `-16`, `-17`, `-18` get their records |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md`: the guest fixture of the current format, and the own-system guest's persistent partition as a filesystem that enforces project quota |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `on-device-installer.md`: the "Constraints the code does not state" bullet that calls the structural check best-effort (phase 3); the "Decisions" bullet saying the leaves and `permformat` exist apart from the install, for `metadata_csum` and the properties `ext4fs` reads (phase 3); the two "Facts" rows that phases 3 and 4 make false (the format carries no metadata checksum; only one of three places formats from `permformat.FormatArgs`), with a new Source and Date; the guest rows of 2026-11-16 gain the run on the current format. `installer-initrd.md`, "Traps": the key's files. `builder.md`: the injection steps. `kernel-profiles.md`: the quota options. `docker-host.md`, step 5: the format on every build, the gok sentence removed, the definition as a path that shapes the key, `check` reporting `tune2fs` and `e2fsck` |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors spec plan/post-release/features/spec-appliance-perm-format.md` at the start of implementation; the pages of row 12 are the ones the changed files' design headers declare |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/appliance.md` build walk-through |

## Design presentation

### What changes

The persistent partition gets one named format, declared once and read by the appliance build, the lab image build and the guest fixtures: every property named, project quota enforced by a mount option stored in the superblock, and metadata checksums, so a superblock is proved whole by its checksum and the kernel refuses a torn one at mount. The build checks the result in Go and with a required `e2fsck`, and refuses a host that cannot. The own-system guest gets the same format, so container tests run there on a partition that enforces a size cap. Go code can give a folder a project id, set its limit and read its usage. The initrd cache key covers every package the installer compiles.

### Before and after

"Before" is the tree with phases 1 to 3 of `spec-appliance-perm-grows-at-install.md` landed.

1. The superblock of a newly built image: before, the build host's default features without metadata checksums and without quota; after, the named feature list with `project`, `quota` and `metadata_csum`, and the stored `prjquota` mount option.
2. `ze appliance build` on a host without `e2fsck`: before, a warning "e2fsck not found, skipping structural check" and an image that passes unchecked; after, the build fails and names the tool.
3. The own-system guest's persistent partition: before, the build host's default format, read by `projquota.Probe` as `no-feature`; after, the appliance's format, read as `enforced`.
4. An edit to `internal/core/fetch/fetch.go` and an install: before, the initrd from the cache, built before the edit; after, a new initrd.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Turn enforcement on at start (E2) or patch gokrazy's mount (E3) | E1 needs no run-time step; E2 stays the fallback if A-3 is false |
| Reformat the lab image only when a property is missing (S2) | Two outcomes for one input; a filesystem differing in an unchecked property would survive |
| Keep metadata checksums off and prove a superblock whole with a witness sector | Thomas chose metadata checksums on 2026-11-28 |
| Keep the `e2fsck` structural check best-effort, as `on-device-installer.md` says | A build that cannot verify the format it ships would pass in silence, and the check is the only proof of the quota record and the checksums |
| One formatter function for both images | The appliance writes a seed between its two steps on an in-memory copy of a small partition; the lab partition is about 63 GiB with no seed. What they share is the format, so that is declared once |

### Documents departed from

- `docs/architecture/appliance/docker-host.md`, "Building the image: `./le setup docker host build`", step 5: "`/perm`, partition 4 of the image's GPT, is formatted ext4 when it carries no superblock: gok formats it only where `mkfs.ext4` is on its PATH". After this work the step says that the lab build formats partition 4 of every image it makes with the shared format definition (project quota, the stored mount option, metadata checksums), checks the result in Go and with the required `e2fsck` structural check, and that no packer formats it.
- `docs/architecture/appliance/on-device-installer.md`, "Constraints the code does not state", the bullet on the two extra layers: "The first is best-effort, the second is root-only." After phase 3 the bullet says the `e2fsck` structural check is required for the persistent partition, so a build host without `e2fsck` fails the build naming the tool, and the loop mount stays root-only.
- `docs/architecture/appliance/installer-initrd.md`, "Traps", "The initrd cache key ignores build tags": "`initrdCacheVariant` keys on version, architecture, and a hash of a fixed source-file list." After phase 2 the sentence says the hash covers the files of every package of this module that the installer's import graph names under the initrd's tag and target, so an edit to any package the installer compiles gives a new initrd; the rest of the trap stays.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-4 | Close a torn superblock that keeps its magic number | (a) metadata checksums in the persistent format, recommended; (b) keep the format and add a witness sector | (a): Thomas answered "yes" (voice-transcribed) on 2026-11-28, recorded in `on-device-installer.md`, "Design decisions" |
| C-6 | The `e2fsck` structural check on a host without the tool | (a) required: the build fails naming the tool, recommended, departing from "best-effort" in `on-device-installer.md`; (b) best-effort as today, with AC-1 saying such a host ships an unchecked image | (a), taken on 2026-11-28 under its recommendation, open to Thomas at the final review |
| C-10 | His words of about 23:45 on 2026-11-28, voice-transcribed: "I think we should format on first usage and then detect on subsequent to update If the partition is already appropriate to what we have as expectation". The reading put to him, not confirmed: the image ships no persistent filesystem; Ze formats it on its first boot with its own kernel; later boots check it and bring it up to the format in place | (a) the build formats the persistent partition, as phase 3 designs, and the "detect on subsequent" half is the installers' judgment (`spec-appliance-perm-kept-on-reinstall.md`), the growth and `ze doctor`, recommended; (b) the reading above. Four points decide. A formatter on the device: shipped code runs no external program (`ai/rules/platform-linux.md`), the pure-Go ext4 writer was studied and rejected (`on-device-installer.md`, "Trap"), and the tree holds no other (the `github.com/gokrazy/mkfs` row of "Facts"), so (b) needs one of those reversed. The seed: the build writes the seed and the manifest into the partition, so under (b) they need another carrier. Growth at install: under (b) the first boot formats at the disk's size, so a first install needs no growth. The proof of a finished install: placement's and the installers' judgments read a superblock that proves itself whole, which a disk installed under (b) holds only after its first boot. "Bring it up in place" is, for the size, the growth; for a missing feature, no route in the tree changes an existing filesystem's features on the device. Under either option D-10 settles that a partition found unusable is reformatted only on the operator's acceptance | (a), decided by Thomas on 2026-12-20: "(Recommended) Format /perm at image build (implement spec-appliance-perm-format.md as designed, then close spec-appliance-perm-grows-at-install.md)" |

The design rests on these facts, which nobody has verified; each is a row of `on-device-installer.md`, "Facts", with the Status `unverified`. The question for each is whether the design may rest on it until what settles it has run.

| Unverified fact | What settles it | If it is wrong |
|-----------------|-----------------|----------------|
| A kernel built without quota support refuses to mount read-write an ext4 filesystem that has the quota or project feature. | Reading `ext4_feature_set_ok` in `fs/ext4/super.c` at v7.3 | The quota options in the installer kernel are a safety pin; nothing else changes (A-2) |
| Growing a mounted ext4 filesystem inside its reserved group-descriptor area needs no conversion of its layout; beyond that area the kernel converts the filesystem to the meta-group layout and goes on growing it. | Reading `ext4_resize_fs` in `fs/ext4/resize.c` at v7.3 for the second half | A disk above about 8 TiB grows only to the bound (A-5) |
| The kernel's online resize of a mounted ext4 filesystem with the `resize_inode` feature takes new group descriptor blocks only from the blocks the filesystem reserved for them, and lowers the new size to what those blocks describe; a filesystem with neither `resize_inode` nor `meta_bg` that needs more descriptor blocks is converted to `meta_bg` before it grows. | Reading `ext4_resize_fs` at v7.3 whole | The resize inode and the largest reserved area would not be what keeps a growth free of a conversion (A-5) |
| The kernel's online resize does not change the size of the ext4 journal. | Reading `ext4_resize_fs` at v7.3 whole | The 64 MiB journal could be smaller; nothing breaks |
| `mke2fs` reserves at most as many group descriptor blocks as one block holds block numbers, 1024 with 4096-byte blocks, so with 64-byte descriptors the reserved area describes about 65536 groups of 128 MiB, about 8 TiB. | Reading `calc_reserved_gdt_blocks` and the `resize=` handling of `mke2fs` in e2fsprogs v1.47.4 | The bound of about 8 TiB moves |
| The e2fsprogs version of each Linux build host is at least 1.43, so it can make a filesystem with metadata checksums and project quota. | `mkfs.ext4 -V` in each container image that builds an appliance | The build refuses there with the tool and version named (A-8) |
| A writer holding `CAP_SYS_RESOURCE` is let past every hard quota limit. | Reading `ignore_hardlimit` in `fs/quota/dquot.c` at v7.3, or a write past a limit in the guest from a writer that keeps the capability | The constraint on the image store child is unneeded but harmless (R-12) |
| After `debugfs` writes files into an ext4 filesystem, `tune2fs` adding the quota feature computes the usage record from the inodes; on a filesystem with metadata checksums, each `debugfs` write and that `tune2fs` step leave valid the checksums of what they change. | `TestInjectedImagePassesStructuralCheck` with host e2fsprogs | The structural check fails and names the fault; the fix is in the steps' order or tools (A-7) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the two image formatters reach the shared definition, and the build's refusal test exists
   - Tests: `TestInjectFormatsPersistentPartition`, `TestFormatPermGivesTheApplianceFormat`, `test/appliance/appliance-build-requires-e2fsck.ci`
   - Files: `internal/appliance/cmd_build.go`, `internal/le/setup/docker/host/perm.go`, `test/appliance/appliance-build-requires-e2fsck.ci`
   - Verify: both entry points (`ze appliance build`, `./le setup docker host build`) reach their formatter, and the tests fail on today's own argument lists and today's skipped check
2. **Phase: Initrd cache key** -- a fix of its own, with its own commit, before any change to a package the installer imports
   - Tests: `TestInitrdCacheKeyCoversEveryImportedPackage`, red on the `fetch` edit before the fix
   - Files: `internal/appliance/cache.go`, `internal/appliance/cmd_initrd_test.go`, and the trap of `installer-initrd.md`
3. **Phase: Build format** -- the definition with metadata checksums and the checked list, `injectZeFS` on it, the quota step, the property check, the required structural check, `tune2fs`
   - Tests: `TestPermFormatDefinitionNamesEveryProperty`, `TestReadSuperblockProperties`, `TestInjectFormatsPersistentPartition`, `TestInjectZeFSMkfsArgsPinned`, `TestVerifyRefusesMissingProperty`, `TestVerifyRefusesGroupDescriptorChecksum`, `TestVerifyRefusesABuildWithoutE2fsck`, `TestInjectedImagePassesStructuralCheck`, `TestKernelFloorsRequireQuota`, `appliance-build-requires-e2fsck`
   - Files: `permformat.go`, `cmd_build.go`, `cmd_build_test.go`, `superblock.go`, `diskverify.go`, `doctor_checks.go`, `internal/le/setup/tools.go`, `probes.go`, and the "Constraints the code does not state" bullet of `on-device-installer.md`
   - The ext4 contract: the code that reads the read-only compatible set and each of its bits, and the feature list of `permformat`, each carry the requirement id (`-Super-8`, `-13`, `-15`, `-16`, `-18`, and `-17` above the property check's refusal of bit 0x10) and its quoted checklist line directly above it; the bits phase 2 of the parent reads gain theirs here. Each tag added owes its discrimination record, which the main thread takes, and the summary's gaps drop this spec's half in the same change
   - Verify: AC-1, AC-3; A-7 and A-8 on the build host; the parent's guest tests (`TestOnlineResizeGrowsMountedFilesystem` of `spec-appliance-perm-grows-at-install.md` and the quota tests above) run again on fixtures of the new format (A-1, A-3, A-4, A-5, A-10), and A-18 read from the first mounts
4. **Phase: Own-system guest format** -- the lab formatter on the definition, the deleted skip, the image key, a new lab image and the guest test on its own partition; it follows phase 3
   - Tests: `TestFormatPermGivesTheApplianceFormat`, `TestFormatPermFormatsAnAlreadyFormattedPartition`, `TestFormatPermRefusesAResultWithoutAProperty`, `TestFormatPermRefusesAHostWithoutE2fsck`, `TestImageKeyCoversThePermFormat`, `TestGuestPersistentPartitionEnforcesProjectQuota`
   - Files: `perm.go`, `build.go`, `actions.go`, `quota_integration_linux_test.go`
   - Verify: AC-2, AC-4, and A-12 on a Linux and a Mac host
5. **Phase: Pages** -- every page of the documentation checklist, in the phase that makes it wrong where that is earlier

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | The feature list starts from `none`, names `metadata_csum` and never `uninit_bg`; the quota step runs after the seed; the property check reads every row of the checked list |
| Naming | The leaf packages hold no gokrazy name |
| Data flow | The two image formatters and the fixtures read one definition; product code imports no `internal/le` |
| Operator errors and doctor codes | Every refusal names the tool, the version or the property and its fix; `checkE2fsprogs` reports each tool the build needs |
| Rule: `ai/rules/go-standards.md` | No external program from a leaf package. A quota state that cannot be read answers unknown with its reason, never enforced |
| Rule: `ai/rules/no-layering.md` | `hasExt4` and the skip in `formatPerm` are deleted, and `injectZeFS`'s own list, not kept beside the definition |
| One definition of the format | A search for a feature name, the inode size or the journal size finds each in the definition only, and no `^metadata_csum` anywhere in the formatters |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The build's format is fixed and checked | `./le test unit pkg path ./internal/appliance/`; `./le test functional appliance` reaching `appliance-build-requires-e2fsck` |
| The quota is enforced by the kernel | `./le test qemu all` reaching `TestProjectQuotaRefusesWritePastLimit`, and the fixture check that refuses a skipped run |
| The own-system guest has the appliance's format and enforces a size cap | `./le test unit pkg path ./internal/le/setup/docker/host/`, and `./le test qemu all` reaching `TestGuestPersistentPartitionEnforcesProjectQuota` on a lab image built from this work |
| Both kernels require quota support | A search for the two option names finds each in both fragments, both manifests and both floors |
| The pages are right | `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | The superblock read from an image or a disk is untrusted: every offset is bounded before use |
| Destructive write to the wrong target | The lab formatter, which now formats without looking, is given only the partial file its own build has just written, never an image in the cache or a device |
| Resource exhaustion | The quota leaf refuses a zero limit and project id 0 |
| Fail-open state | A quota state that cannot be read is `unknown`, and a consumer treats it as not enforced |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A recalled kernel behavior is false in the guest (A-3, A-4) | STOP. Report the observed behavior; the fallback each assumption names is a design change the main thread presents |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The quota features bind the kernel that mounts the filesystem, not only the consumer. The installer kernel is a reader of the superblock.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The `e2fsck` structural check is required for the persistent partition (C-6) | Best-effort, as today | It is the proof of the quota record and the metadata checksums |
| The build names every filesystem property | Keep the host's defaults and add two features | The filesystem keeps its build-time properties for life after an online resize, so a host-dependent format becomes a per-device difference nobody can see |
| The persistent format carries metadata checksums | Keep them off, as the build has since `e6069ffd19`, which gives no reason | Thomas's decision of 2026-11-28: a superblock is proved whole by its checksum, and a torn one is refused |
| The quota feature is added after the seed, by `tune2fs` | Ask for it at format and trust `debugfs`; repair with a fixing `e2fsck` pass | A fixing pass would also repair a real structural fault and hide it from the strict check |
| Enforcement by a mount option stored in the superblock (E1) | `ze` turns it on at start (E2); a diff to gokrazy's mount (E3) | No run-time step and the same answer for every process; E2 is the fallback when A-3 is false |
| Project quota type only | User and group types as well | Nothing uses them, and a changed owner in the seed step would then also need its usage recomputed |
| The lab image takes the appliance's format from one shared definition (D-4) | The lab image keeps its plain format and the guest tests use only a fixture | The lab image is the guest the container tests run in, and a guest that cannot enforce a size cap refuses a container config |
| The lab formatter always formats (S1) | Reformat only when the superblock lacks a property | The skip guards a case that does not occur; one path cannot keep an old format |
| The initrd key is derived from the installer's import graph | Add the missing folders to the hand list | A hand list misses the next package the installer imports |

## Known Limitations
- A device formatted before this work keeps a filesystem without the quota feature and without metadata checksums. Ze is pre-release and no migration is designed: every appliance built before phase 3 is such a device. What an install over one does is `spec-appliance-perm-kept-on-reinstall.md`'s.
- The journal stays at its build-time size on every device.
- A downloaded installer kernel has no staleness check (R-4).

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
- [ ] AC-1..AC-4 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the appliance functional suite and the QEMU guest run this spec names. No agent runs any `./le verify` command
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
Landed across 9 commits on `main`:
- `b2b4b471ec` — `docs,spec: record C-10 decision to format /perm at image build`
- `3746b07801` — `appliance: derive initrd cache key from installer import graph`
- `4e164b7928` — `appliance,ext4fs,setup: enforce perm format, metadata_csum and e2fsck`
- `fa9f205970` — `docker-host,projquota: format lab /perm from permformat and test AC-4`
- `f986767bb7` — `qemu,fixture: require enforced project-quota and test missing e2fsck`
- `f49510c8a3` — `docker-host: round /perm size down to whole 4096-byte blocks`
- `685d933f96` — `permformat,test,docs: fix inodes/group check, promote e2fsck CI`
- `9d91fffb5d` — `docs: record AC-7 and A-18 QEMU proof results`
- `9f9045b08d` — `permformat,ext4fixture,docker-host: fix review findings on perm format`

Summary of behavior:
- **Initrd cache key (`internal/appliance/cache.go`):** replaced fixed `initrdSourceDirs` list with `initrdSourceFiles` querying `go list -deps -json` for `./cmd/ze-installer` under the initrd target `GOOS`/`GOARCH`/build tags (including `ze_installer_fault` when `ze.initrd.fault` is set), falling back to version-arch when the graph cannot be read.
- **Single format definition & superblock read (`internal/appliance/permformat/permformat.go`, `internal/core/ext4fs/superblock.go`):** added `metadata_csum` (never `uninit_bg`), `CheckTool` (`e2fsck`), and `VerifySuperblock` checking all format properties including rejecting `RO_COMPAT_GDT_CSUM` beside `RO_COMPAT_METADATA_CSUM` (`LINUX-EXT4-DISK-LAYOUT-Super-17`) and matching `mke2fs` inode-per-group distribution across partial last block groups with overflow-free ceiling division. Extended `ext4fs.ReadSuperblock` with `metadata_csum`, `gdt_csum`, reserved GDT blocks, journal inode, descriptor size, stored mount options, and project quota inode while continuing to read superblocks without `metadata_csum`.
- **Appliance build formatter & required checks (`internal/appliance/cmd_build.go`, `diskverify.go`, `doctor_checks.go`, `internal/le/setup/tools.go`, `probes.go`):** moved `injectZeFS` onto `permformat.FormatArgs` and `permformat.QuotaStepArgs`, removed `-O ^metadata_csum`, required all four e2fsprogs tools (`mkfs.ext4`, `debugfs`, `tune2fs`, `e2fsck`), added `verifySuperblockProperties`, made `verifyE2fsck` fail naming `e2fsck` when absent, and added `tune2fs`/`e2fsck` to `checkE2fsprogs` and `./le setup` probes.
- **Docker-host lab image formatter (`internal/le/setup/docker/host/perm.go`, `build.go`):** replaced plain `mkfs.ext4` and removed `hasExt4` skip; `formatPerm` now formats a sparse temporary file sized to whole 4096-byte blocks (rounding down past the 33-sector backup GPT) using `permformat.FormatArgs`/`QuotaStepArgs`, verifies via `ext4fs.ReadSuperblock` + `permformat.VerifySuperblock` + required `e2fsck -f -n`, and copies only non-zero 1 MiB chunks back sparsely. Added `internal/appliance/permformat` to `digestRoots`.
- **Guest verification & fixtures (`internal/test/ext4fixture`, `internal/core/projquota/quota_integration_linux_test.go`, `internal/test/fixture/register_appliance_e2fsck.go`, `test/appliance/appliance-build-requires-e2fsck.ci`, `internal/le/test/qemu/install_storage_grow.go`):** added `ext4fixture.VerifyPermSuperblock`, delegated `verifyGuestPermSuperblock` to it, required strict `project-quota: "enforced"` in `storage-grow-qemu`, and promoted `test/appliance/appliance-build-requires-e2fsck.ci`.

### Bugs Found/Fixed
- Backup GPT 33-sector offset leaves 3072 trailing bytes on 64 GiB docker-host `/perm` partition; rounded down to whole `permformat.BlockSize` blocks (`f49510c8a3`), covered by `TestFormatPermRoundsDownTrailingSectors`.
- Partial last block group in `mke2fs` produces 7552 instead of 8192 inodes/group on 944 MiB `/perm`; matched `mke2fs` distribution in `VerifySuperblock` (`685d933f96`), covered by `TestVerifySuperblockInodesPerGroupDistribution`.
- `go env GOVERSION` absent in docker-host guest during `checkGokHost` in `appliance-build-requires-e2fsck.ci`; stubbed in `internal/test/fixture/register_appliance_e2fsck.go` (`685d933f96`).
- Run 1 review findings (`rev-1` uint64 ceil overflow in `VerifySuperblock`, `rev-2` duplicate checks in `verifyGuestPermSuperblock`, `rev-3` missing zeroed-dest doc on `copySparseAt`, `rev-4` partial file leak in `createSparseFile`); all fixed in `9f9045b08d` and covered by `MaxUint64` regression test and `ext4fixture.VerifyPermSuperblock`.

### Documentation Updates
- `docs/architecture/appliance/on-device-installer.md` — recorded C-10 decision (`b2b4b471ec`), updated `Constraints the code does not state` for required `e2fsck` (`4e164b7928`), updated Facts rows for `permformat`, all three formatters, A-7, A-12, Proof 3 (`685d933f96`), and AC-7/A-18 (`9d91fffb5d`).
- `docs/architecture/appliance/installer-initrd.md` — updated `Traps` for import-graph-derived initrd cache key (`3746b07801`).
- `docs/architecture/appliance/docker-host.md` — updated step 5 for sparse `formatPerm` using `permformat` and required `e2fsck` (`685d933f96`).
- `docs/architecture/appliance/builder.md` — updated image injection steps and source anchors (`685d933f96`).
- `docs/architecture/testing/qemu-integration.md` — updated ext4 fixture documentation for `metadata_csum` (`685d933f96`).
- `docs/guide/appliance.md` — documented e2fsprogs 1.43+ and all four required tools (`685d933f96`).
- `standards/linux/short/linux-ext4-disk-layout.md` — updated `-Super-16` / `-Checksums-1` gap descriptions (`685d933f96`).
- `website/changes/fragments/appliance-perm-format.md` — operator-facing news fragment written for closure commit A.
- `./le doc check all` — 0 errors on files touched by this spec (see `Pre-Commit Verification` / closing agent report).

### Deviations from Plan
- **macOS host (A-8/A-12), arm64 installer kernel (A-9/A-18), and container-image `e2fsprogs` version checks:** this closure ran on Linux amd64; Linux amd64 proofs passed end-to-end. Non-Linux macOS build host, arm64 installer kernel, and container-image `mkfs.ext4 -V` checks were not run in this Linux session.
- **No `ze_installer_fault` tag string in `initrdCacheVariant`:** retained existing design note in `docs/architecture/appliance/installer-initrd.md` (`Traps`); `initrdSourceFiles` includes `ze_installer_fault` when `ze.initrd.fault` is set.
- **3 `departs` rows in `## Design documents`:** flipped to `agrees` quoting the exact updated text now on disk (authorized by Thomas on 2026-12-21 via "Update what you need"), bringing `departs` count to 0.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | `formatPerm` passed partition 4's byte size directly to `mkfs.ext4` assuming 4096-byte alignment | `gok` places partition 4 before the 33-sector backup GPT, leaving 3072 trailing bytes on a 64 GiB docker-host image | Proof 1 (`./le setup docker host build`) | Rounded `/perm` size down to whole `permformat.BlockSize` blocks (`f49510c8a3`), added `TestFormatPermRoundsDownTrailingSectors` |
| assumption | `VerifySuperblock` assumed every block group holds `8192` inodes/group | Partial last block group in `mke2fs` distributes inodes across groups, yielding `7552` instead of `8192` on a 944 MiB appliance `/perm` | Proof 5 (`storage-grow-qemu`) | Matched `mke2fs` inode-per-group calculation in `VerifySuperblock` (`685d933f96`), added `TestVerifySuperblockInodesPerGroupDistribution` |
| approach | Used `(x+y-1)/y` integer ceiling division in `VerifySuperblock` | `(x+y-1)` can overflow `uint64` near `math.MaxUint64` | Review Run 1 (`rev-1`, BLOCKER) | Switched to overflow-free ceiling division with `MaxUint64` regression test (`9f9045b08d`) |
| assumption | `appliance-build-requires-e2fsck.ci` assumed `go env GOVERSION` is available inside Ze's docker-host guest | The guest lacks a Go toolchain so `checkGokHost` failed before reaching `missingE2FSToolsError` | Proof 4 (`test/appliance/appliance-build-requires-e2fsck.ci`) | Added a `go env GOVERSION` stub in `internal/test/fixture/register_appliance_e2fsck.go` (`685d933f96`) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| One named ext4 format with `metadata_csum`, `project`/`quota`, stored `prjquota`, 256B inodes, 16384 B/inode, 64 MiB journal, reserved GDT | Done | `internal/appliance/permformat/permformat.go` | Shared by `injectZeFS`, `formatPerm`, and `ext4fixture.Make` |
| Appliance build refuses missing property or missing `e2fsck` | Done | `internal/appliance/cmd_build.go`, `internal/appliance/diskverify.go` | `verifySuperblockProperties` + required `verifyE2fsck` |
| Lab image `/perm` uses same format on every build (D-4, S1) | Done | `internal/le/setup/docker/host/perm.go`, `build.go` | `hasExt4` removed; `internal/appliance/permformat` in `digestRoots` |
| Go code reads superblock properties, assigns project IDs, sets limits, reads usage | Done | `internal/core/ext4fs/superblock.go`, `internal/core/projquota/quota_linux.go` | Verified in guest Proof 3 (`task-1209`, `task-1470`) |
| Both runtime and installer kernels require quota support | Done | `internal/appliance/kernelreq.go`, `deploy/kernel/{runtime,installer}/kernel.{config,require}` | Held by `TestKernelFloorsRequireQuota` |
| Initrd cache key covers every package compiled into installer | Done | `internal/appliance/cache.go` `initrdSourceFiles` | `go list -deps -json` for `./cmd/ze-installer`; `initrdSourceDirs` deleted |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestInjectFormatsPersistentPartition`, `TestInjectedImagePassesStructuralCheck`, `TestVerifyRefusesMissingProperty`, `TestVerifyRefusesGroupDescriptorChecksum`, `TestVerifyRefusesABuildWithoutE2fsck`, `test/appliance/appliance-build-requires-e2fsck.ci` | Unit tests PASS (`internal/appliance` `293.924s`), CI test PASS (`6.4s`, `20261221T010034Z-685d933f96`) |
| AC-2 | Done | `TestProjectQuotaRefusesWritePastLimit` in Proof 3 guest run (`task-1209`) | PASS on `metadata_csum` fixture in Ze 7.3 runtime kernel |
| AC-3 | Done | `TestKernelFloorsRequireQuota` (`internal/appliance/kernelreq_test.go`, `TestKernelFloorsRequireQuota`) | Both floors, fragments, and require manifests verified |
| AC-4 | Done | `TestGuestPersistentPartitionEnforcesProjectQuota` (`task-1209` and post-`rev-2` `task-1470`, `0.05s`) | PASS on docker-host image `d5dec0353792d504` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestReadSuperblockProperties` | Done | `internal/core/ext4fs/superblock_test.go`, `TestReadSuperblockProperties` | PASS (`internal/core/ext4fs` `1.030s`, guest Proof 3) |
| `TestPermFormatDefinitionNamesEveryProperty` | Done | `internal/appliance/permformat/permformat_test.go`, `TestPermFormatDefinitionNamesEveryProperty` | PASS (`1.021s` after `rev-1`) |
| `TestVerifySuperblockInodesPerGroupDistribution` | Done | `internal/appliance/permformat/permformat_test.go`, `TestVerifySuperblockInodesPerGroupDistribution` | Added in `685d933f96`, `MaxUint64` case in `9f9045b08d` |
| `TestInjectFormatsPersistentPartition` | Done | `internal/appliance/cmd_build_test.go`, `TestInjectFormatsPersistentPartition` | PASS |
| `TestInjectZeFSMkfsArgsPinned` | Done | `internal/appliance/cmd_build_test.go`, `TestInjectZeFSMkfsArgsPinned` | Updated to pin `permformat.FormatArgs` (`Weakening-approved` in `4e164b7928`) |
| `TestVerifyRefusesMissingProperty` | Done | `internal/appliance/diskverify_test.go`, `TestVerifyRefusesMissingProperty` | PASS |
| `TestVerifyRefusesGroupDescriptorChecksum` | Done | `internal/appliance/diskverify_test.go`, `TestVerifyRefusesGroupDescriptorChecksum` | PASS |
| `TestVerifyRefusesABuildWithoutE2fsck` | Done | `internal/appliance/diskverify_test.go`, `TestVerifyRefusesABuildWithoutE2fsck` | Replaced skipped-check test (`Weakening-approved` in `4e164b7928`) |
| `TestInjectedImagePassesStructuralCheck` | Done | `internal/appliance/cmd_build_test.go`, `TestInjectedImagePassesStructuralCheck` | PASS in `internal/appliance` (`293.924s`), proves A-7 |
| `TestKernelFloorsRequireQuota` | Done | `internal/appliance/kernelreq_test.go`, `TestKernelFloorsRequireQuota` | PASS |
| `TestInitrdCacheKeyCoversEveryImportedPackage` | Done | `internal/appliance/cmd_initrd_test.go`, `TestInitrdCacheKeyCoversEveryImportedPackage` | PASS |
| `TestProjectQuotaRefusesWritePastLimit` | Done | `internal/core/projquota/quota_integration_linux_test.go`, `TestProjectQuotaRefusesWritePastLimit` | PASS in guest (`task-1209`, `task-1470`) |
| `TestProjectQuotaEnableOnMountedFilesystem` | Done | `internal/core/projquota/quota_integration_linux_test.go`, `TestProjectQuotaEnableOnMountedFilesystem` | PASS in guest (`task-1209`, `task-1470`) |
| `TestProjectQuotaStateWithoutFeature` | Done | `internal/core/projquota/quota_integration_linux_test.go`, `TestProjectQuotaStateWithoutFeature` | PASS in guest (`task-1209`, `task-1470`) |
| `TestProjectQuotaStoredOptionEnforcesAtMount` | Done | `internal/core/projquota/quota_integration_linux_test.go`, `TestProjectQuotaStoredOptionEnforcesAtMount` | PASS in guest (`task-1209`, `task-1470`) |
| `TestProjectQuotaRefusesBoundaries` | Done | `internal/core/projquota/quota_integration_linux_test.go`, `TestProjectQuotaRefusesBoundaries` | PASS in guest (`task-1209`, `task-1470`) |
| `TestGuestPersistentPartitionEnforcesProjectQuota` | Done | `internal/core/projquota/quota_integration_linux_test.go`, `TestGuestPersistentPartitionEnforcesProjectQuota` | PASS in guest (`task-1209`, post-`rev-2` `task-1470` `0.05s`) |
| `TestFormatPermGivesTheApplianceFormat` | Done | `internal/le/setup/docker/host/perm_test.go`, `TestFormatPermGivesTheApplianceFormat` | PASS (`15.967s` after `rev-4`) |
| `TestFormatPermFormatsAnAlreadyFormattedPartition` | Done | `internal/le/setup/docker/host/perm_test.go`, `TestFormatPermFormatsAnAlreadyFormattedPartition` | PASS |
| `TestFormatPermRefusesAResultWithoutAProperty` | Done | `internal/le/setup/docker/host/perm_test.go`, `TestFormatPermRefusesAResultWithoutAProperty` | PASS |
| `TestFormatPermRefusesAHostWithoutE2fsck` | Done | `internal/le/setup/docker/host/perm_test.go`, `TestFormatPermRefusesAHostWithoutE2fsck` | PASS |
| `TestFormatPermRoundsDownTrailingSectors` | Done | `internal/le/setup/docker/host/perm_test.go`, `TestFormatPermRoundsDownTrailingSectors` | Added in `f49510c8a3`, PASS |
| `TestImageKeyCoversThePermFormat` | Done | `internal/le/setup/docker/host/build_digest_test.go`, `TestImageKeyCoversThePermFormat` | PASS (`1.164s`) |
| `appliance-build-requires-e2fsck` | Done | `test/appliance/appliance-build-requires-e2fsck.ci` | PASS (`6.4s`, `20261221T010034Z-685d933f96`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/appliance/permformat/permformat.go`, `permformat_test.go` | Done | Single format declaration + `VerifySuperblock` + tests |
| `internal/core/ext4fs/superblock.go`, `superblock_test.go` | Done | Extended superblock fields + `TestReadSuperblockProperties` |
| `internal/appliance/cmd_build.go`, `cmd_build_test.go` | Done | `injectZeFS` on `permformat`, 4 required e2fsprogs tools |
| `internal/appliance/diskverify.go`, `diskverify_test.go` | Done | `verifySuperblockProperties` + required `verifyE2fsck` |
| `internal/appliance/kernelreq.go`, `kernelreq_test.go` | Done | Quota floors verified by `TestKernelFloorsRequireQuota` |
| `internal/appliance/cache.go`, `cmd_initrd_test.go` | Done | Import-graph `initrdSourceFiles` |
| `internal/appliance/doctor_checks.go`, `internal/le/setup/tools.go`, `probes.go` | Done | `tune2fs` and `e2fsck` reported |
| `internal/le/setup/docker/host/perm.go`, `perm_test.go`, `build.go`, `build_digest_test.go` | Done | Sparse `formatPerm` + `digestRoots` |
| `internal/core/projquota/quota_integration_linux_test.go`, `internal/test/ext4fixture/fixture.go` | Done | `VerifyPermSuperblock` shared across guest checks |
| `internal/test/fixture/register_appliance_e2fsck.go`, `test/appliance/appliance-build-requires-e2fsck.ci` | Done | Promoted CI refusal test |
| `internal/le/test/qemu/install_storage_grow.go` | Done | Strict `project-quota: "enforced"` |
| `standards/linux/short/linux-ext4-disk-layout.md` | Done | `-Super-16` / `-Checksums-1` gaps updated |
| Appliance docs (7 pages) | Done | Updated across `b2b4b471ec`, `3746b07801`, `4e164b7928`, `685d933f96`, `9d91fffb5d` |

### Audit Summary
- **Total items:** 24 tests + 6 task requirements + 4 ACs
- **Done:** All
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 `departs` rows updated to `agrees` matching landed docs; macOS/arm64/container-image e2fsprogs checks noted as not run on Linux amd64 host

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| One named persistent-partition format with `metadata_csum` shared by appliance build, lab image build, and guest fixtures | Unit + Functional + QEMU | `TestPermFormatDefinitionNamesEveryProperty`, `TestInjectFormatsPersistentPartition`, `TestInjectedImagePassesStructuralCheck` (`internal/appliance` `293.924s`), `TestFormatPermGivesTheApplianceFormat` (`15.967s`), `TestImageKeyCoversThePermFormat` (`1.164s`), `storage-grow-qemu` PASS (`192.2s`), `INSTALL-QEMU: PASS` (`3m56s`) |
| Build refuses a result missing a property or a host missing `e2fsck` | Unit + Functional `.ci` | `TestVerifyRefusesMissingProperty`, `TestVerifyRefusesGroupDescriptorChecksum`, `TestVerifyRefusesABuildWithoutE2fsck`, `TestFormatPermRefusesAResultWithoutAProperty`, `TestFormatPermRefusesAHostWithoutE2fsck`, `test/appliance/appliance-build-requires-e2fsck.ci` PASS (`6.4s`) |
| Kernel enforces ext4 project quota via stored `prjquota` mount option and Go leaf API | QEMU guest integration | Proof 3 (`task-1209`, `1m59s`, all 9 tests PASS incl. A-10 `354.624308ms`) and post-`rev-2` (`task-1470`, `2m7s`, all 6 `projquota.test` PASS incl. `TestGuestPersistentPartitionEnforcesProjectQuota (0.05s)`); `storage-grow-qemu` PASS (`192.2s`, strict `project-quota: "enforced"`) |
| Both runtime and installer kernels carry quota support and amd64 installer mounts `metadata_csum` `/perm` | Unit + QEMU installer | `TestKernelFloorsRequireQuota`, `ZE_INSTALL_KERNEL=cache/installer-kernel/7.3-installer-amd64-qemu-qemu-6caf0d66-2a0808c1/Image ./le test qemu installer` (`INSTALL-QEMU: PASS`, `3m56s`) |
| Lab docker-host image builds sparsely with the shared format (D-4, A-12 on Linux) | QEMU/Host build | `./le setup docker host build` PASS (`2m28s`, `d5dec0353792d504/docker-host.img`, `218M` allocated of `64G` virtual) |
| Initrd cache key covers every package compiled by the installer | Unit | `TestInitrdCacheKeyCoversEveryImportedPackage` PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope Linux amd64 requirements are implemented, verified, and reviewed CLEAN. Non-Linux macOS build host (A-8/A-12), arm64 installer kernel (A-9/A-18), and container-image `mkfs.ext4 -V` checks were not run in this Linux session; see Notes/Assumptions. | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | to be recorded by main thread via `./le spec review record spec appliance-perm-format` |
| `./le spec review check` | pending main-thread record |
| Rounds | 2 (Run 1 `26f619e1`: 1 BLOCKER + 3 ISSUEs; Run 2 `7d70615b`: CLEAN, 0 BLOCKER, 0 ISSUE) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, style pass (`ze-go-style.md`), test weakening judge (`35c78595`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| rev-1 | BLOCKER | `(x+y-1)/y` uint64 ceiling division overflow risk in `VerifySuperblock` | `internal/appliance/permformat/permformat.go` | `9f9045b08d` (overflow-free ceil division + `MaxUint64` regression test) |
| rev-2 | ISSUE | Duplicate superblock checks in `verifyGuestPermSuperblock` | `internal/core/projquota/quota_integration_linux_test.go` | `9f9045b08d` (delegated to `ext4fixture.VerifyPermSuperblock`; approved by judge `35c78595`) |
| rev-3 | ISSUE | Missing zeroed-destination precondition doc on `copySparseAt` | `internal/le/setup/docker/host/perm.go` | `9f9045b08d` |
| rev-4 | ISSUE | Partial temp file leak on `Truncate`/`Close` failure in `createSparseFile` | `internal/le/setup/docker/host/perm.go` | `9f9045b08d` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/ext4fs/superblock_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 9975 Dec 20 23:27 internal/core/ext4fs/superblock_test.go` |
| `internal/appliance/permformat/permformat_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 11832 Dec 21 01:14 internal/appliance/permformat/permformat_test.go` |
| `internal/appliance/cmd_build.go` | Yes | `-rw-rw-r-- 1 thomas nogroup 31832 Dec 20 23:34 internal/appliance/cmd_build.go` |
| `internal/appliance/diskverify.go` | Yes | `-rw-rw-r-- 1 thomas nogroup 7640 Dec 20 23:30 internal/appliance/diskverify.go` |
| `internal/appliance/cache.go` | Yes | `-rw-rw-r-- 1 thomas nogroup 27953 Dec 20 23:22 internal/appliance/cache.go` |
| `internal/le/setup/docker/host/perm.go` | Yes | `-rw-rw-r-- 1 thomas nogroup 9361 Dec 21 01:13 internal/le/setup/docker/host/perm.go` |
| `internal/le/setup/docker/host/build.go` | Yes | `-rw-rw-r-- 1 thomas thomas 17607 Dec 21 00:50 internal/le/setup/docker/host/build.go` |
| `internal/core/projquota/quota_integration_linux_test.go` | Yes | `-rw-rw-r-- 1 thomas nogroup 13339 Dec 21 01:16 internal/core/projquota/quota_integration_linux_test.go` |
| `test/appliance/appliance-build-requires-e2fsck.ci` | Yes | `-rw-r--r-- 1 thomas thomas 1026 Dec 21 00:51 test/appliance/appliance-build-requires-e2fsck.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Single `metadata_csum` definition, no `^metadata_csum` in formatters, required `e2fsck` refusal | `git grep` shows `metadata_csum` only in `permformat.go` (`features`, `requiredROCompatFeatures`) and tests; `internal/appliance` PASS (`293.924s`); `test/appliance/appliance-build-requires-e2fsck.ci` PASS (`6.4s`) |
| AC-2 | Write past 1 MiB limit refused with `EDQUOT`, control folder writes 2 MiB | Proof 3 guest run (`task-1209`, `1m59s`, all 9 tests PASS incl. `TestProjectQuotaRefusesWritePastLimit`) |
| AC-3 | Both kernel floors, fragments, and manifests hold `CONFIG_QUOTA` and `CONFIG_QFMT_V2` | `git grep` finds `CONFIG_QUOTA` and `CONFIG_QFMT_V2` in `deploy/kernel/installer/kernel.{config,require}`, `deploy/kernel/runtime/kernel.{config,require}`, and `internal/appliance/kernelreq.go` (`universalKernelRequirements`, `runtimeKernelRequirements`); `TestKernelFloorsRequireQuota` PASS |
| AC-4 | Own-system guest `/perm` holds every property, `enforced`, refuses write past 1 MiB | Proof 3 (`task-1209`) and post-`rev-2` (`task-1470`, `2m7s`, `TestGuestPersistentPartitionEnforcesProjectQuota (0.05s)`) on `d5dec0353792d504/docker-host.img` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze appliance build` missing `e2fsck` refusal | `test/appliance/appliance-build-requires-e2fsck.ci` | Read file: runs `le test fixture appliance/build-requires-e2fsck`, asserts exit 0 and `OK: ze appliance build refused missing e2fsck`; PASS `6.4s` on `20261221T010034Z-685d933f96` |
| `ze appliance build` + online resize + strict `project-quota: "enforced"` | `test/appliance/storage-grow-qemu.ci` | PASS `1/1` in `192.2s` on `20261221T010034Z-685d933f96` (`9d91fffb5d`) |
| `./le test qemu installer` (`metadata_csum` `/perm` mount/write) | (QEMU action) | `ZE_INSTALL_KERNEL=cache/installer-kernel/7.3-installer-amd64-qemu-qemu-6caf0d66-2a0808c1/Image ./le test qemu installer` printed `INSTALL-QEMU: PASS` in `3m56s` |
| `./le setup docker host build` -> guest `projquota.test` | (QEMU action) | Built `d5dec0353792d504/docker-host.img` (`2m28s`, `218M` / `64G`); guest tests PASS (`task-1209`, `task-1470`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-2 | confirmed (by kernel floors) | Both kernel floors require `CONFIG_QUOTA`/`CONFIG_QFMT_V2` (`TestKernelFloorsRequireQuota`); runtime kernel read-only-refusal behavior not separately forced |
| A-3 | confirmed | Proof 3 (`task-1209`, `task-1470`) and `storage-grow-qemu` (`192.2s`, `project-quota: "enforced"`) on `metadata_csum` |
| A-4 | confirmed | `TestProjectQuotaEnableOnMountedFilesystem` PASS on `metadata_csum` fixture (`task-1209`, `task-1470`) |
| A-5 | confirmed (within reserved area) | `TestOnlineResizeGrowsMountedFilesystem` PASS in `354.624308ms` (`task-1209`) on `metadata_csum` (beyond 8 TiB remains outside test hardware) |
| A-7 | confirmed | `TestInjectedImagePassesStructuralCheck` PASS in `internal/appliance` (`293.924s`) with host e2fsprogs 1.47.0 |
| A-8 | confirmed (Linux build server) | Build server e2fsprogs 1.47.0 passed all 6 proofs; macOS build host (1.47.4) and container-image `mkfs.ext4 -V` not run in this Linux session |
| A-9 | confirmed (amd64; arm64 not run) | amd64 installer kernel config holds both options; arm64 installer kernel build was not run in this Linux session |
| A-12 | confirmed (Linux) | `./le setup docker host build` took `2m28s`, `218M` allocated of `64G` virtual; macOS host build was not run in this Linux session |
| A-13 | broken (corrected) | On 7.3 `Q_XGETQSTATV` returns `ENOSYS` without quota feature; `Probe` reads superblock bits; `TestProjectQuotaStateWithoutFeature` PASS in `task-1209`/`task-1470` |
| A-14 | confirmed | Source-verified + `TestReadSuperblockProperties` and `TestProjectQuotaStateWithoutFeature` PASS in `task-1209`/`task-1470` |
| A-18 | confirmed (amd64; arm64 not run) | Runtime `task-1209`/`task-1470` + installer `INSTALL-QEMU: PASS` (`3m56s`) on amd64; arm64 installer kernel not run in this Linux session |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/appliance/on-device-installer.md` (C-10, required `e2fsck`, Facts rows) | `Constraints the code does not state`, `Design decisions`, and `Facts` rows match `permformat.go`, `cmd_build.go`, `diskverify.go`, `perm.go` | Yes |
| `docs/architecture/appliance/installer-initrd.md` (`Traps`) | Matches `internal/appliance/cache.go` `initrdSourceFiles` | Yes |
| `docs/architecture/appliance/docker-host.md` (step 5) | Matches `internal/le/setup/docker/host/perm.go` `formatPerm` | Yes |
| `docs/architecture/appliance/builder.md` (image injection) | Matches `cmd_build.go` and `diskverify.go` anchors | Yes |
| `docs/guide/appliance.md` (e2fsprogs 1.43+, 4 tools) | Matches `ResolveE2FSTool`, `missingE2FSToolsError`, `verifyE2fsck` | Yes |
| `docs/architecture/testing/qemu-integration.md` (ext4 fixtures) | Matches `permformat` with `metadata_csum` | Yes |
| `standards/linux/short/linux-ext4-disk-layout.md` (`-Super-16`, `-Checksums-1`) | Remaining gap scoped to `spec-onie-2-relative-partitions.md` | Yes |
| `internal/appliance/doctor_checks.go`, `internal/le/setup/tools.go`, `probes.go` | Grep verified `checkE2fsprogs`, `tune2fs`, `e2fsck` | Yes |
| Unchanged categories (config syntax, CLI, API/RPC, plugins, metrics) | No YANG, CLI flags, RPCs, plugins, or metrics changed; `git show --stat` across the 9 commits confirms | Yes |

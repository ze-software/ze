# Linux ext4 On-Disk Layout (kernel documentation)

## Meta

| Field | Value |
|-------|-------|
| Spec | ext4 Data Structures and Algorithms, the Linux kernel's `Documentation/filesystems/ext4/` |
| Title | ext4 Data Structures and Algorithms: High Level Design, Block Groups, Checksums, Super Block, Block Group Descriptors |
| Author | The Linux kernel developers (the files carry no author or copyright line of their own) |
| Status | Linux kernel documentation, not a standard |
| Authoritative URL | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/Documentation/filesystems/ext4?h=v7.3 |
| Source revision | v7.3, commit c03c1a14507dfaf8b856c2608f9ac216021fc222 |
| Source capture | `cd Documentation/filesystems/ext4 && cat overview.rst blockgroup.rst checksums.rst super.rst group_descr.rst` |
| Licence | GPL-2.0, the `SPDX-License-Identifier` line each of the five files opens with, kept in the capture; the licence text, `LICENSES/preferred/GPL-2.0` at the same commit, unchanged, is `standards/linux/full/linux-ext4-disk-layout.GPL-2.0` |
| Enrolment | enrolled |
| Enrolment reason | The on-disk format of the appliance persistent partition. Walked on 2026-11-29: the five lowercase must sites and every layout row the appliance designs rest on. `internal/core/ext4fs` ReadSuperblock reads the superblock fields including `s_feature_compat`, `s_feature_ro_compat` (`metadata_csum` and `gdt_csum`), `s_reserved_gdt_blocks`, `s_desc_size`, `s_mount_opts[64]`, `s_prj_quota_inum`, inode geometry, and `s_journal_inum`, and `internal/appliance/permformat` FormatArgs names `metadata_csum`; `s_checksum_type` and `s_checksum` remain owed to `spec-onie-2-relative-partitions.md`. |
| Implementation | mixed |
| Implementation reason | Ze's Go reads the superblock (internal/core/ext4fs/superblock.go ReadSuperblock) and decides the format's block size, feature list (including `metadata_csum`), and stored mount option (internal/appliance/permformat/permformat.go FormatArgs, QuotaStepArgs), and verifies those properties with VerifySuperblock. e2fsprogs `mke2fs` and `tune2fs` write the format from those arguments, `e2fsck -f -n` checks the written filesystem, and the Linux ext4 driver (`fs/ext4/super.c`) rewrites the superblock and its checksum at every read-write mount. `s_checksum_type` and `s_checksum` verification remain owed to `spec-onie-2-relative-partitions.md`. |
| Support | drafts |
| Support area | ext4 on-disk format of the appliance persistent partition |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the kernel's description of how ext4 lays a filesystem on disk:
the block groups, the superblock at byte 1024, its fields and feature sets,
the metadata checksums, and the group descriptors. It is the format of the
appliance's persistent partition, which `internal/core/ext4fs` reads, which
`internal/appliance/permformat` chooses the features of, and which the ONIE
and on-device installers judge a finished install by
(`docs/architecture/appliance/on-device-installer.md`).

**Scope:** the five files captured. The rest of
`Documentation/filesystems/ext4/` (inodes, extents, directories, the journal,
bitmaps, special inodes, quota files) is not captured: no design rests on it
yet. The documents describe the format rather than oblige a speaker: they hold
no RFC 2119 keyword, and their five lowercase "must" sentences are format
invariants. A row here quotes the layout a reader or a formatter of the format
must match, as `standards/rfc/short/sflow-v5.md` quotes the sFlow XDR structures.

**Capture:** the five files are concatenated unchanged, in the order the
documentation's own toctrees place them: `overview` lists `blockgroup` before
`checksums`, and `globals` lists `super` before `group_descr`. Each keeps its
`SPDX-License-Identifier: GPL-2.0` line. The tag object of v7.3 is
091b06388b117fefdcb63336ac09956a4914b961.

**Sections:** the capture's headings are reStructuredText underlines, which
the row-quote reader does not cut on, so the whole text is one citable
section. Each row cites the heading it sits under, and its id takes that
heading's first word: `High` (High Level Design, `overview.rst`), `Layout`
(Block Groups, Layout, `blockgroup.rst`), `Checksums` (`checksums.rst`) and
`Super` (Super Block, `super.rst`).

## Byte order

All on-disk fields are little-endian; the journal (jbd2) is big-endian
(`overview.rst`).

## Where the superblock is

| Item | Value | Source file |
|------|-------|-------------|
| Superblock start | byte 1024 of the filesystem, whatever the block size | `blockgroup.rst`, Layout |
| Bytes 0 to 1023 of group 0 | unused by ext4 ("to allow for the installation of x86 boot sectors") | `blockgroup.rst`, Layout |
| 1024-byte blocks | block 0 is marked in use and the superblock is block 1; its byte offset is still 1024 | `blockgroup.rst`, Layout |
| Superblock size | 1024 bytes | `super.rst` |
| Backup superblocks | with `sparse_super`, only in groups 0 and powers of 3, 5 and 7; without it, in every group; with `meta_bg`, beside the descriptor block in the first, second and last group of each meta group | `super.rst`, `blockgroup.rst`, `group_descr.rst` |

## Superblock fields Ze reads or decides

| Offset | Size | Field | Meaning | Ze |
|--------|------|-------|---------|----|
| 0x0 | __le32 | s_inodes_count | total inode count | `ReadSuperblock` |
| 0x4 | __le32 | s_blocks_count_lo | total block count, low half | `ReadSuperblock` |
| 0x14 | __le32 | s_first_data_block | at least 1 for 1k blocks, typically 0 otherwise | `FormatArgs` passes `-b 4096` |
| 0x18 | __le32 | s_log_block_size | block size 2 ^ (10 + value) | `ReadSuperblock` |
| 0x1C | __le32 | s_log_cluster_size | equals s_log_block_size without bigalloc | no bigalloc in `FormatArgs` |
| 0x20 | __le32 | s_blocks_per_group | blocks per group | `ReadSuperblock` |
| 0x24 | __le32 | s_clusters_per_group | equals s_blocks_per_group without bigalloc | no bigalloc in `FormatArgs` |
| 0x28 | __le32 | s_inodes_per_group | inodes per group | `ReadSuperblock` |
| 0x38 | __le16 | s_magic | 0xEF53 | `ReadSuperblock` refuses another |
| 0x58 | __le16 | s_inode_size | size of inode structure, in bytes | `ReadSuperblock` |
| 0x5C | __le32 | s_feature_compat | compatible features | `ReadSuperblock` + `FormatArgs` (`resize_inode`) |
| 0x60 | __le32 | s_feature_incompat | incompatible features | `ReadSuperblock` (64bit) |
| 0x64 | __le32 | s_feature_ro_compat | read-only compatible features | `ReadSuperblock` (quota, project, metadata_csum, gdt_csum) |
| 0xCE | __le16 | s_reserved_gdt_blocks | reserved GDT blocks for growth | `ReadSuperblock` + `FormatArgs` (`resize=`) |
| 0xE0 | __le32 | s_journal_inum | inode number of journal file | `ReadSuperblock` |
| 0xFE | __le16 | s_desc_size | group descriptor size with 64bit | `ReadSuperblock` |
| 0x150 | __le32 | s_blocks_count_hi | block count, high half with 64bit | `ReadSuperblock` |
| 0x175 | __u8 | s_checksum_type | 1, crc32c, the only valid value | owed |
| 0x200 | __u8 | s_mount_opts[64] | ASCIIZ mount option string | `ReadSuperblock` + `MountOptionArgs` (`tune2fs` stores `prjquota`) |
| 0x26C | __le32 | s_prj_quota_inum | project quota inode | `ReadSuperblock` |
| 0x270 | __le32 | s_checksum_seed | crc32c(~0, original UUID), with `csum_seed` | none |
| 0x3FC | __le32 | s_checksum | superblock checksum | owed |

## Feature bits Ze reads or decides

| Set | Bit | Name | Note |
|-----|-----|------|------|
| compat | 0x10 | COMPAT_RESIZE_INODE | reserved GDT blocks; requires RO_COMPAT_SPARSE_SUPER |
| incompat | 0x10 | INCOMPAT_META_BG | descriptors in the first group of each meta group |
| incompat | 0x80 | INCOMPAT_64BIT | 2^64 blocks; s_blocks_count_hi and 64-byte descriptors |
| ro_compat | 0x1 | RO_COMPAT_SPARSE_SUPER | sparse backup superblocks |
| ro_compat | 0x10 | RO_COMPAT_GDT_CSUM | `uninit_bg`; never set beside metadata_csum |
| ro_compat | 0x100 | RO_COMPAT_QUOTA | quota; `permformat.QuotaFeatureArgs` adds it with `tune2fs` after the format |
| ro_compat | 0x400 | RO_COMPAT_METADATA_CSUM | metadata checksums |
| ro_compat | 0x2000 | RO_COMPAT_PROJECT | project quota |

A kernel or fsck that does not know an incompatible bit stops; a kernel that
does not know a read-only compatible bit can still mount read-only. That second
rule is what lets an old kernel (ONIE's 3.2) mount a `metadata_csum`
filesystem read-only only (`onie-installer.md` and `on-device-installer.md`,
"Facts").

## Checksums

The algorithm is the one the superblock names (`s_checksum_type`), crc32c
since 2012. The superblock's checksum covers the superblock up to the
`s_checksum` field, the UUID included. Group descriptor checksums keep the
low 16 bits: crc32c of the UUID, the group number and the descriptor with
`metadata_csum`, crc16 with `gdt_csum`. The documents do not state the seed
of the superblock checksum: that the kernel seeds it with all ones is a row of
`on-device-installer.md`, "Facts", read in `fs/ext4/super.c`.

## Growth

`mkfs` reserves GDT blocks after the descriptors so a filesystem can grow, by
default by a factor of 1024. Without `meta_bg` every descriptor copy sits in
the first group, which bounds a filesystem at 2^21 groups with 64-byte
descriptors and 128 MiB groups (256 TiB). With `meta_bg` the descriptors of
each meta group (64 groups at 4 KiB blocks) sit in its first group, and an
existing filesystem can be resized on-line into that layout, `s_first_meta_bg`
naming the first group that uses it. What the kernel's resize does at the
boundary is read in `fs/ext4/resize.c`, not here.

## Pitfalls

- A sector-sized write of the superblock can tear: the feature set (0x64) and
  the checksum type (0x175) lie in its first 512 bytes, the checksum (0x3FC)
  in its second.
- `0x100`, `0x400` and `0x2000` each name a different feature in the compat,
  incompat and ro_compat tables; a reader reads the bit from the set's own
  offset.
- `super.rst` carries lines of trailing blanks inside the `EXT4_DYNAMIC_REV`
  note; the capture keeps them, and a whitespace fixer must not strip them.

## Compliance Checklist

- [ ] [LINUX-EXT4-DISK-LAYOUT-High-1] [MUST] All fields in ext4 are written to disk in little-endian order. (§High Level Design)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Layout-1] [MUST] The superblock will start at offset 1024 bytes, whichever block that happens to be (usually 0). (§Layout)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Checksums-1] [MUST] The desired checksum algorithm is indicated in the superblock, though as of October 2012 the only supported algorithm is crc32c. (§Checksums) {gap: internal/core/ext4fs/superblock.go::ReadSuperblock computes no checksum; plan/post-release/features/spec-onie-2-relative-partitions.md owns the superblock checksum verification}
- [ ] [LINUX-EXT4-DISK-LAYOUT-Checksums-2] [MUST] Superblock - __le32 - The entire superblock up to the checksum field. (§Checksums) {gap: internal/core/ext4fs/superblock.go::ReadSuperblock computes no superblock checksum; plan/post-release/features/spec-onie-2-relative-partitions.md owns the check}
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-1] [MUST] 0x4 - __le32 - s_blocks_count_lo - Total block count. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-2] [MUST] 0x14 - __le32 - s_first_data_block - First data block. This must be at least 1 for 1k-block filesystems and is typically 0 for all other block sizes. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-3] [MUST] 0x18 - __le32 - s_log_block_size - Block size is 2 ^ (10 + s_log_block_size). (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-4] [MUST] 0x1C - __le32 - s_log_cluster_size - Cluster size is 2 ^ (10 + s_log_cluster_size) blocks if bigalloc is enabled. Otherwise s_log_cluster_size must equal s_log_block_size. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-5] [MUST] 0x24 - __le32 - s_clusters_per_group - Clusters per group, if bigalloc is enabled. Otherwise s_clusters_per_group must equal s_blocks_per_group. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-6] [MUST] 0x38 - __le16 - s_magic - Magic signature, 0xEF53 (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-7] [MUST] 0x60 - __le32 - s_feature_incompat - Incompatible feature set. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-8] [MUST] 0x64 - __le32 - s_feature_ro_compat - Readonly-compatible feature set. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-9] [MUST] 0x150 - __le32 - s_blocks_count_hi - High 32-bits of the block count. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-10] [MUST] 0x175 - __u8 - s_checksum_type - Metadata checksum algorithm type. The only valid value is 1 (crc32c). (§Super Block) {gap: internal/core/ext4fs/superblock.go::ReadSuperblock does not read s_checksum_type; plan/post-release/features/spec-onie-2-relative-partitions.md owns the check}
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-11] [MUST] 0x200 - __u8 - s_mount_opts[64] - ASCIIZ string of mount options. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-12] [MUST] 0x3FC - __le32 - s_checksum - Superblock checksum. (§Super Block) {gap: internal/core/ext4fs/superblock.go::ReadSuperblock does not read s_checksum; plan/post-release/features/spec-onie-2-relative-partitions.md owns the check}
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-13] [MUST] 0x10 - Has reserved GDT blocks for filesystem expansion (COMPAT_RESIZE_INODE). Requires RO_COMPAT_SPARSE_SUPER. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-14] [MUST] 0x80 - Enable a filesystem size of 2^64 blocks (INCOMPAT_64BIT). (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-15] [MUST] 0x100 - `Quota <Quota>`__ (RO_COMPAT_QUOTA). (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-16] [MUST] 0x400 - This filesystem supports metadata checksumming. (§Super Block) {gap: internal/core/ext4fs/superblock.go::ReadSuperblock computes no superblock checksum; plan/post-release/features/spec-onie-2-relative-partitions.md owns the superblock checksum verification}
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-17] [MUST NOT] This filesystem supports metadata checksumming. (RO_COMPAT_METADATA_CSUM; implies RO_COMPAT_GDT_CSUM, though GDT_CSUM must not be set) (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-18] [MUST] 0x2000 - Filesystem tracks project quotas. (RO_COMPAT_PROJECT) (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-19] [MUST] Total size of the superblock is 1024 bytes. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-20] [SHOULD] Note: the difference between the compatible feature set and the incompatible feature set is that if there is a bit set in the incompatible feature set that the kernel doesn't know about, it should refuse to mount the filesystem. (§Super Block)
- [ ] [LINUX-EXT4-DISK-LAYOUT-Super-21] [MAY] If the kernel doesn't understand one of these bits, it can still mount read-only. (§Super Block)

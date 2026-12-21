// Design: docs/architecture/appliance/on-device-installer.md -- the ext4 leaf: superblock properties and online resize
// Detail: resize_linux.go -- the online resize of a mounted filesystem
// Detail: resize_other.go -- the refusal on a system that is not Linux

// Package ext4fs reads the properties of an ext4 superblock and grows a
// mounted ext4 filesystem.
//
// It is a core leaf with no registry and no config lifecycle. The superblock
// read is pure Go, so the build host checks an image with it; the resize is a
// kernel call in a Linux-only file.
//
// The superblock read answers the block size, block count, inode geometry,
// feature sets (including metadata_csum and gdt_csum), reserved GDT blocks,
// journal inode, descriptor size, stored mount options, and project quota
// inode. When metadata_csum is set, ReadSuperblock verifies s_checksum_type
// (0x175) is 1 (crc32c) and s_checksum (0x3FC) matches the crc32c over bytes
// 0..0x3FB seeded with all ones. Superblocks without metadata_csum are read
// without error.
//
// Safe for concurrent use: no function holds state.
package ext4fs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

// ErrUnsupported is what Resize answers on a system that is not Linux.
var ErrUnsupported = errors.New("ext4fs: an ext4 filesystem is resized on Linux only")

// ErrNotExt4 is what ReadSuperblock answers when the bytes hold no ext4
// superblock.
var ErrNotExt4 = errors.New("ext4fs: no ext4 superblock")

// ErrInvalidChecksum is what ReadSuperblock answers when metadata_csum is set
// and s_checksum_type is not crc32c or s_checksum does not match.
var ErrInvalidChecksum = errors.New("ext4fs: invalid superblock checksum")

// ErrZeroBlockCount is what Resize answers for a block count of zero.
var ErrZeroBlockCount = errors.New("ext4fs: a filesystem cannot be resized to zero blocks")

// crc32cTable is the Castagnoli table Linux uses for ext4 metadata checksums.
// LINUX-EXT4-DISK-LAYOUT Section Checksums: "The desired checksum algorithm is indicated in the superblock, though as of October 2012 the only supported algorithm is crc32c."
var crc32cTable = crc32.MakeTable(crc32.Castagnoli)

// Superblock holds the properties of an ext4 filesystem read from its
// superblock.
type Superblock struct {
	// InodesCount is the total number of inodes (s_inodes_count).
	InodesCount uint32
	// BlockSize is the filesystem block size in bytes.
	BlockSize uint32
	// BlockCount is the number of blocks of the filesystem.
	BlockCount uint64
	// BlocksPerGroup is the number of blocks per block group
	// (s_blocks_per_group).
	BlocksPerGroup uint32
	// InodesPerGroup is the number of inodes per block group
	// (s_inodes_per_group).
	InodesPerGroup uint32
	// InodeSize is the on-disk inode record size in bytes (s_inode_size).
	InodeSize uint16
	// FeatureCompat is the compatible feature bitmask (s_feature_compat).
	FeatureCompat uint32
	// FeatureIncompat is the incompatible feature bitmask
	// (s_feature_incompat).
	FeatureIncompat uint32
	// FeatureROCompat is the read-only-compatible feature bitmask
	// (s_feature_ro_compat).
	FeatureROCompat uint32
	// ReservedGDTBlocks is the number of reserved group-descriptor table
	// blocks for online expansion (s_reserved_gdt_blocks).
	ReservedGDTBlocks uint16
	// JournalInum is the inode number of the journal file (s_journal_inum).
	JournalInum uint32
	// DescSize is the group descriptor size in bytes when 64bit is set
	// (s_desc_size).
	DescSize uint16
	// MountOpts is the NUL-terminated default mount option string stored in
	// the superblock (s_mount_opts).
	MountOpts string
	// ProjectQuotaInum is the inode number that tracks project quotas
	// (s_prj_quota_inum).
	ProjectQuotaInum uint32
	// VolumeName is the NUL-terminated volume label (s_volume_name, offset 0x78).
	VolumeName string
	// QuotaFeature says the filesystem carries quota in hidden system inodes
	// (the read-only-compatible feature "quota").
	QuotaFeature bool
	// ProjectFeature says the filesystem stores a project id per inode (the
	// read-only-compatible feature "project").
	ProjectFeature bool
	// MetadataCsumFeature says the filesystem carries metadata checksums
	// (the read-only-compatible feature "metadata_csum").
	MetadataCsumFeature bool
	// GDTCsumFeature says the filesystem carries group descriptor checksums
	// (the read-only-compatible feature "gdt_csum", printed as "uninit_bg").
	GDTCsumFeature bool
}

// Compatible feature bits (s_feature_compat, offset 0x5C).
const (
	// CompatHasJournal is EXT4_FEATURE_COMPAT_HAS_JOURNAL.
	CompatHasJournal = 0x0004
	// CompatExtAttr is EXT4_FEATURE_COMPAT_EXT_ATTR.
	CompatExtAttr = 0x0008
	// CompatResizeInode is EXT4_FEATURE_COMPAT_RESIZE_INODE.
	// LINUX-EXT4-DISK-LAYOUT-Super-13: "0x10 - Has reserved GDT blocks for filesystem expansion (COMPAT_RESIZE_INODE). Requires RO_COMPAT_SPARSE_SUPER."
	CompatResizeInode = 0x0010
	// CompatDirIndex is EXT4_FEATURE_COMPAT_DIR_INDEX.
	CompatDirIndex = 0x0020
)

// Incompatible feature bits (s_feature_incompat, offset 0x60).
const (
	// IncompatFiletype is EXT4_FEATURE_INCOMPAT_FILETYPE.
	IncompatFiletype = 0x0002
	// IncompatExtents is EXT4_FEATURE_INCOMPAT_EXTENTS.
	IncompatExtents = 0x0040
	// Incompat64Bit is EXT4_FEATURE_INCOMPAT_64BIT.
	Incompat64Bit = 0x0080
	// IncompatFlexBG is EXT4_FEATURE_INCOMPAT_FLEX_BG.
	IncompatFlexBG = 0x0200
)

// Read-only-compatible feature bits (s_feature_ro_compat, offset 0x64).
const (
	// ROCompatSparseSuper is EXT4_FEATURE_RO_COMPAT_SPARSE_SUPER.
	ROCompatSparseSuper = 0x0001
	// ROCompatLargeFile is EXT4_FEATURE_RO_COMPAT_LARGE_FILE.
	ROCompatLargeFile = 0x0002
	// ROCompatHugeFile is EXT4_FEATURE_RO_COMPAT_HUGE_FILE.
	ROCompatHugeFile = 0x0008
	// ROCompatGDTCsum is EXT4_FEATURE_RO_COMPAT_GDT_CSUM (uninit_bg).
	ROCompatGDTCsum = 0x0010
	// ROCompatDirNlink is EXT4_FEATURE_RO_COMPAT_DIR_NLINK.
	ROCompatDirNlink = 0x0020
	// ROCompatExtraIsize is EXT4_FEATURE_RO_COMPAT_EXTRA_ISIZE.
	ROCompatExtraIsize = 0x0040
	// ROCompatQuota is EXT4_FEATURE_RO_COMPAT_QUOTA.
	// LINUX-EXT4-DISK-LAYOUT-Super-15: "0x100 - `Quota <Quota>`__ (RO_COMPAT_QUOTA)."
	ROCompatQuota = 0x0100
	// ROCompatMetadataCsum is EXT4_FEATURE_RO_COMPAT_METADATA_CSUM.
	// LINUX-EXT4-DISK-LAYOUT-Super-16: "0x400 - This filesystem supports metadata checksumming."
	ROCompatMetadataCsum = 0x0400
	// ROCompatProject is EXT4_FEATURE_RO_COMPAT_PROJECT.
	// LINUX-EXT4-DISK-LAYOUT-Super-18: "0x2000 - Filesystem tracks project quotas. (RO_COMPAT_PROJECT)"
	ROCompatProject = 0x2000
)

// On-disk ext4_super_block offsets and limits verified against
// standards/linux/full/linux-ext4-disk-layout.txt (Linux v7.3 super.rst).
const (
	// superblockOffset is where the superblock starts, past the boot area.
	superblockOffset = 1024
	// superblockBytes is the superblock's size on disk.
	superblockBytes = 1024
	// s_inodes_count, a little-endian 32-bit count.
	inodesCountOffset = 0x00
	// s_blocks_count_lo, a little-endian 32-bit count.
	blocksCountLoOffset = 0x04
	// s_log_block_size: the block size is 1024 shifted left by it.
	logBlockSizeOffset = 0x18
	// s_blocks_per_group, a little-endian 32-bit count.
	blocksPerGroupOffset = 0x20
	// s_inodes_per_group, a little-endian 32-bit count.
	inodesPerGroupOffset = 0x28
	// s_magic, a little-endian 16-bit value.
	magicOffset = 0x38
	// s_inode_size, a little-endian 16-bit byte size.
	inodeSizeOffset = 0x58
	// s_feature_compat, a little-endian 32-bit set.
	featureCompatOffset = 0x5C
	// s_feature_incompat, a little-endian 32-bit set.
	featureIncompatOffset = 0x60
	// s_feature_ro_compat, a little-endian 32-bit set.
	// LINUX-EXT4-DISK-LAYOUT-Super-8: "0x64 - __le32 - s_feature_ro_compat - Readonly-compatible feature set."
	featureROCompatOffset = 0x64
	// s_volume_name, 16-byte volume label (may lack a trailing NUL when full).
	volumeNameOffset = 0x78
	volumeNameLen    = 16
	// s_reserved_gdt_blocks, a little-endian 16-bit count.
	reservedGDTBlocksOffset = 0xCE
	// s_journal_inum, a little-endian 32-bit inode number.
	journalInumOffset = 0xE0
	// s_desc_size, a little-endian 16-bit byte size.
	descSizeOffset = 0xFE
	// s_blocks_count_hi, the high half of the block count with 64bit.
	blocksCountHiOffset = 0x150
	// s_checksum_type, a single byte naming the metadata checksum algorithm.
	// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x175 - __u8 - s_checksum_type - Metadata checksum algorithm type. The only valid value is 1 (crc32c)."
	checksumTypeOffset = 0x175
	checksumTypeCRC32C = 1
	// s_mount_opts, a 64-byte NUL-terminated ASCIIZ string.
	mountOptsOffset = 0x200
	mountOptsLen    = 64
	// s_prj_quota_inum, a little-endian 32-bit inode number.
	projectQuotaInumOffset = 0x26C
	// s_checksum, a little-endian 32-bit crc32c over bytes 0..0x3FB.
	// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x3FC - __le32 - s_checksum - Superblock checksum."
	checksumOffset = 0x3FC
	// ext4Magic is EXT4_SUPER_MAGIC (golang.org/x/sys/unix carries it too).
	ext4Magic = 0xEF53
	// logBlockSizeMax bounds s_log_block_size: 64 KiB blocks, the largest
	// ext4 makes.
	logBlockSizeMax = 6
)

// ReadSuperblock reads the superblock of the ext4 filesystem that starts at
// the first byte of filesystem. When metadata_csum is set, it verifies
// s_checksum_type (0x175) and s_checksum (0x3FC) before reading or judging any
// other field. Superblocks without metadata_csum are read cleanly with
// MetadataCsumFeature set to false.
func ReadSuperblock(filesystem io.ReaderAt) (Superblock, error) {
	raw := make([]byte, superblockBytes)
	if _, err := filesystem.ReadAt(raw, superblockOffset); err != nil {
		return Superblock{}, fmt.Errorf("ext4fs: read the superblock: %w", err)
	}
	if binary.LittleEndian.Uint16(raw[magicOffset:]) != ext4Magic {
		return Superblock{}, ErrNotExt4
	}
	// LINUX-EXT4-DISK-LAYOUT-Super-8: "0x64 - __le32 - s_feature_ro_compat - Readonly-compatible feature set."
	featureROCompat := binary.LittleEndian.Uint32(raw[featureROCompatOffset:])
	if featureROCompat&ROCompatMetadataCsum != 0 {
		if err := verifySuperblockChecksum(raw); err != nil {
			return Superblock{}, err
		}
	}
	logBlockSize := binary.LittleEndian.Uint32(raw[logBlockSizeOffset:])
	if logBlockSize > logBlockSizeMax {
		return Superblock{}, fmt.Errorf("ext4fs: the superblock's block size exponent %d is above %d", logBlockSize, logBlockSizeMax)
	}
	featureCompat := binary.LittleEndian.Uint32(raw[featureCompatOffset:])
	featureIncompat := binary.LittleEndian.Uint32(raw[featureIncompatOffset:])
	count := uint64(binary.LittleEndian.Uint32(raw[blocksCountLoOffset:]))
	if featureIncompat&Incompat64Bit != 0 {
		count |= uint64(binary.LittleEndian.Uint32(raw[blocksCountHiOffset:])) << 32
	}
	mountOptsRaw := raw[mountOptsOffset : mountOptsOffset+mountOptsLen]
	if nul := bytes.IndexByte(mountOptsRaw, 0); nul >= 0 {
		mountOptsRaw = mountOptsRaw[:nul]
	}
	volumeNameRaw := raw[volumeNameOffset : volumeNameOffset+volumeNameLen]
	if nul := bytes.IndexByte(volumeNameRaw, 0); nul >= 0 {
		volumeNameRaw = volumeNameRaw[:nul]
	}
	return Superblock{
		InodesCount:       binary.LittleEndian.Uint32(raw[inodesCountOffset:]),
		BlockSize:         1024 << logBlockSize,
		BlockCount:        count,
		BlocksPerGroup:    binary.LittleEndian.Uint32(raw[blocksPerGroupOffset:]),
		InodesPerGroup:    binary.LittleEndian.Uint32(raw[inodesPerGroupOffset:]),
		InodeSize:         binary.LittleEndian.Uint16(raw[inodeSizeOffset:]),
		FeatureCompat:     featureCompat,
		FeatureIncompat:   featureIncompat,
		FeatureROCompat:   featureROCompat,
		ReservedGDTBlocks: binary.LittleEndian.Uint16(raw[reservedGDTBlocksOffset:]),
		JournalInum:       binary.LittleEndian.Uint32(raw[journalInumOffset:]),
		DescSize:          binary.LittleEndian.Uint16(raw[descSizeOffset:]),
		MountOpts:         string(mountOptsRaw),
		ProjectQuotaInum:  binary.LittleEndian.Uint32(raw[projectQuotaInumOffset:]),
		VolumeName:        string(volumeNameRaw),
		// LINUX-EXT4-DISK-LAYOUT-Super-15: "0x100 - `Quota <Quota>`__ (RO_COMPAT_QUOTA)."
		QuotaFeature: featureROCompat&ROCompatQuota != 0,
		// LINUX-EXT4-DISK-LAYOUT-Super-18: "0x2000 - Filesystem tracks project quotas. (RO_COMPAT_PROJECT)"
		ProjectFeature: featureROCompat&ROCompatProject != 0,
		// LINUX-EXT4-DISK-LAYOUT-Super-16: "0x400 - This filesystem supports metadata checksumming."
		MetadataCsumFeature: featureROCompat&ROCompatMetadataCsum != 0,
		GDTCsumFeature:      featureROCompat&ROCompatGDTCsum != 0,
	}, nil
}

// verifySuperblockChecksum verifies s_checksum_type and s_checksum of an ext4
// superblock with RO_COMPAT_METADATA_CSUM set.
func verifySuperblockChecksum(raw []byte) error {
	// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x175 - __u8 - s_checksum_type - Metadata checksum algorithm type. The only valid value is 1 (crc32c)."
	if csumType := raw[checksumTypeOffset]; csumType != checksumTypeCRC32C {
		return fmt.Errorf("%w: checksum type %d, want %d (crc32c)", ErrInvalidChecksum, csumType, checksumTypeCRC32C)
	}
	// LINUX-EXT4-DISK-LAYOUT Section High Level Design: "All fields in ext4 are written to disk in little-endian order."
	// LINUX-EXT4-DISK-LAYOUT Section Super Block: "0x3FC - __le32 - s_checksum - Superblock checksum."
	stored := binary.LittleEndian.Uint32(raw[checksumOffset:])
	// LINUX-EXT4-DISK-LAYOUT Section Checksums: "Superblock - __le32 - The entire superblock up to the checksum field."
	// LINUX-EXT4-DISK-LAYOUT Section Checksums: "The desired checksum algorithm is indicated in the superblock, though as of October 2012 the only supported algorithm is crc32c."
	// Linux computes crc32c(~0, es, offsetof(es, s_checksum)) without final inversion.
	computed := ^crc32.Checksum(raw[:checksumOffset], crc32cTable)
	if stored != computed {
		return fmt.Errorf("%w: stored 0x%08x, computed 0x%08x", ErrInvalidChecksum, stored, computed)
	}
	return nil
}

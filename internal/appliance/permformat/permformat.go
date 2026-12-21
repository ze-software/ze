// Design: docs/architecture/appliance/on-device-installer.md -- the one definition of the persistent partition's format

// Package permformat declares the format of the appliance's persistent
// partition once: the arguments of the format step and of the quota step that
// follows it, the structural check tool, and the superblock verification check.
//
// The filesystem keeps its build-time properties for life, because a device
// grows it with the kernel's online resize and never formats it again. A
// format that inherited the build host's mke2fs defaults would therefore be a
// per-device difference nobody can see, so every property is named here.
//
// Every formatter of a persistent partition derives its arguments from this
// package and names no property of its own: the ext4 fixture set the QEMU
// guest tests attach (internal/test/ext4fixture), the appliance build
// (internal/appliance injectZeFS), and the docker-host lab image
// (internal/le/setup/docker/host formatPerm), as specified in
// plan/post-release/features/spec-appliance-perm-format.md.
//
// The package holds declarations and pure superblock verification only and
// runs no external tool. Safe for concurrent use.
package permformat

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/ext4fs"
)

// The e2fsprogs programs the format, quota, and check steps run. Each caller
// resolves the path itself (appliance.ResolveE2FSTool on a build host).
const (
	// FormatTool makes the filesystem.
	FormatTool = "mkfs.ext4"
	// QuotaTool adds the quota feature and stores the mount option, after
	// the files the build injects are written.
	QuotaTool = "tune2fs"
	// CheckTool verifies filesystem structure, quota accounting, and metadata
	// checksums.
	CheckTool = "e2fsck"
)

// The properties of the format.
const (
	// BlockSize is the filesystem block size in bytes.
	BlockSize = 4096
	// InodeSize is the on-disk inode size in bytes. The project id lives in
	// the extended part of the inode, which a 128-byte inode lacks.
	InodeSize = 256
	// BytesPerInode fixes the inodes per group, which every group the
	// online resize adds carries too.
	BytesPerInode = 16384
	// JournalMiB is the journal size. The journal does not grow with the
	// filesystem, and image layer extraction is metadata heavy.
	JournalMiB = 64
	// ResizeBlocksMax is the block count the reserved group-descriptor
	// area is sized for: 2^31 blocks of 4096 bytes, 8 TiB. mke2fs caps the
	// reserved area at what one block of descriptor pointers holds, so this
	// asks for the largest area the block size allows.
	ResizeBlocksMax = 1 << 31
	// ProjectQuotaType is the only quota type the filesystem carries.
	ProjectQuotaType = "prjquota"
	// MountOption is the mount option stored in the superblock, which the
	// kernel applies at every mount: gokrazy mounts the persistent
	// partition with no option string.
	MountOption = "prjquota"
)

type featureFlag struct {
	name string
	bit  uint32
}

// features is the whole feature list of the format step. uninit_bg
// (RO_COMPAT_GDT_CSUM) is never named because it must not be set beside
// metadata_csum.
// LINUX-EXT4-DISK-LAYOUT-Super-13: "0x10 - Has reserved GDT blocks for filesystem expansion (COMPAT_RESIZE_INODE). Requires RO_COMPAT_SPARSE_SUPER."
// LINUX-EXT4-DISK-LAYOUT-Super-16: "0x400 - This filesystem supports metadata checksumming."
// LINUX-EXT4-DISK-LAYOUT-Super-18: "0x2000 - Filesystem tracks project quotas. (RO_COMPAT_PROJECT)"
var features = []string{
	"has_journal",
	"extent",
	"huge_file",
	"flex_bg",
	"64bit",
	"dir_nlink",
	"extra_isize",
	"resize_inode",
	"sparse_super",
	"large_file",
	"filetype",
	"dir_index",
	"ext_attr",
	"project",
	"metadata_csum",
}

var requiredCompatFeatures = []featureFlag{
	{name: "has_journal", bit: ext4fs.CompatHasJournal},
	{name: "ext_attr", bit: ext4fs.CompatExtAttr},
	{name: "resize_inode", bit: ext4fs.CompatResizeInode},
	{name: "dir_index", bit: ext4fs.CompatDirIndex},
}

var requiredIncompatFeatures = []featureFlag{
	{name: "filetype", bit: ext4fs.IncompatFiletype},
	{name: "extent", bit: ext4fs.IncompatExtents},
	{name: "64bit", bit: ext4fs.Incompat64Bit},
	{name: "flex_bg", bit: ext4fs.IncompatFlexBG},
}

var requiredROCompatFeatures = []featureFlag{
	{name: "sparse_super", bit: ext4fs.ROCompatSparseSuper},
	{name: "large_file", bit: ext4fs.ROCompatLargeFile},
	{name: "huge_file", bit: ext4fs.ROCompatHugeFile},
	{name: "dir_nlink", bit: ext4fs.ROCompatDirNlink},
	{name: "extra_isize", bit: ext4fs.ROCompatExtraIsize},
	{name: "quota", bit: ext4fs.ROCompatQuota},
	{name: "metadata_csum", bit: ext4fs.ROCompatMetadataCsum},
	{name: "project", bit: ext4fs.ROCompatProject},
}

// Features answers the feature list of the format step, in order. The caller
// owns the slice.
func Features() []string {
	return slices.Clone(features)
}

// FormatArgs answers the arguments of the format step, without the target
// and its size, which the caller appends.
//
// extended carries the extended options the caller needs beside the format's
// own (the appliance build will pass "offset=<bytes>"). They join the one -E
// argument, because mke2fs keeps only the last -E it is given.
//
// The feature list starts with "none", which clears the build host's
// mke2fs.conf defaults (mke2fs(8), "-O"), so the list is the whole set.
func FormatArgs(extended ...string) []string {
	options := append([]string{"resize=" + strconv.Itoa(ResizeBlocksMax)}, extended...)
	return []string{
		"-q", "-F",
		"-t", "ext4",
		"-b", strconv.Itoa(BlockSize),
		"-I", strconv.Itoa(InodeSize),
		"-i", strconv.Itoa(BytesPerInode),
		"-J", "size=" + strconv.Itoa(JournalMiB),
		"-E", strings.Join(options, ","),
		"-O", "none," + strings.Join(features, ","),
	}
}

// QuotaFeatureArgs answers the half of the quota step that adds the quota
// feature with a project quota inode only (tune2fs(8), "-Q"). tune2fs computes
// the usage record from the inodes already on the filesystem.
func QuotaFeatureArgs() []string {
	return []string{"-Q", ProjectQuotaType}
}

// MountOptionArgs answers the half of the quota step that stores the
// project-quota mount option in the superblock (tune2fs(8), "-E mount_opts").
func MountOptionArgs() []string {
	return []string{"-E", "mount_opts=" + MountOption}
}

// QuotaStepArgs answers the whole quota step, without the filesystem file,
// which the caller appends.
func QuotaStepArgs() []string {
	return append(QuotaFeatureArgs(), MountOptionArgs()...)
}

// VerifySuperblock checks that sb holds every property required for the
// appliance persistent partition.
func VerifySuperblock(sb ext4fs.Superblock) error {
	if sb.BlockSize != BlockSize {
		return fmt.Errorf("permformat: superblock block size is %d bytes, want %d", sb.BlockSize, BlockSize)
	}
	if sb.InodeSize != InodeSize {
		return fmt.Errorf("permformat: superblock inode size is %d bytes, want %d", sb.InodeSize, InodeSize)
	}
	// LINUX-EXT4-DISK-LAYOUT-Super-17: "This filesystem supports metadata checksumming. (RO_COMPAT_METADATA_CSUM; implies RO_COMPAT_GDT_CSUM, though GDT_CSUM must not be set)"
	if sb.FeatureROCompat&ext4fs.ROCompatMetadataCsum != 0 {
		if sb.FeatureROCompat&ext4fs.ROCompatGDTCsum != 0 {
			return fmt.Errorf("permformat: superblock sets gdt_csum (uninit_bg, 0x%x) beside metadata_csum", ext4fs.ROCompatGDTCsum)
		}
	}
	if err := checkFeatures("compat", sb.FeatureCompat, requiredCompatFeatures); err != nil {
		return err
	}
	if err := checkFeatures("incompat", sb.FeatureIncompat, requiredIncompatFeatures); err != nil {
		return err
	}
	if err := checkFeatures("ro_compat", sb.FeatureROCompat, requiredROCompatFeatures); err != nil {
		return err
	}
	if sb.ReservedGDTBlocks == 0 {
		return fmt.Errorf("permformat: superblock reserved GDT blocks is 0, want > 0")
	}
	if sb.JournalInum == 0 {
		return fmt.Errorf("permformat: superblock journal inode is 0, want non-zero")
	}
	if sb.ProjectQuotaInum == 0 {
		return fmt.Errorf("permformat: superblock project quota inode is 0, want non-zero")
	}
	if sb.BlockCount == 0 {
		return fmt.Errorf("permformat: superblock block count is 0, want > 0")
	}
	if sb.BlocksPerGroup == 0 {
		return fmt.Errorf("permformat: superblock blocks per group is 0, want > 0")
	}
	if sb.InodesPerGroup == 0 {
		return fmt.Errorf("permformat: superblock inodes per group is 0, want > 0")
	}
	// mke2fs spreads totalBytes / BytesPerInode evenly across all block groups
	// (including a partial last group), rounded up to a multiple of inodes per
	// block. On a 944 MiB appliance /perm (241664 blocks, 8 groups) that yields
	// 7552 inodes per group rather than 8192. Use overflow-free ceil division
	// ((x - 1) / y + 1) because sb.BlockCount is a full 64-bit untrusted value.
	groups := (sb.BlockCount-1)/uint64(sb.BlocksPerGroup) + 1
	blocksPerInode := BytesPerInode / uint64(sb.BlockSize)
	inodesPerBlock := uint64(sb.BlockSize) / uint64(sb.InodeSize)
	wantTotal := (sb.BlockCount-1)/blocksPerInode + 1
	perGroup := (wantTotal-1)/groups + 1
	wantInodesPerGroup := ((perGroup-1)/inodesPerBlock + 1) * inodesPerBlock
	if uint64(sb.InodesPerGroup) != wantInodesPerGroup {
		return fmt.Errorf("permformat: superblock inodes per group is %d, want %d for %d bytes per inode", sb.InodesPerGroup, wantInodesPerGroup, BytesPerInode)
	}
	if !slices.Contains(strings.Split(sb.MountOpts, ","), MountOption) {
		return fmt.Errorf("permformat: superblock mount options %q do not contain %q", sb.MountOpts, MountOption)
	}
	return nil
}

func checkFeatures(set string, got uint32, required []featureFlag) error {
	for _, f := range required {
		if got&f.bit == 0 {
			return fmt.Errorf("permformat: superblock missing %s feature %s (0x%x)", set, f.name, f.bit)
		}
	}
	return nil
}

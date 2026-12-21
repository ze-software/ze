// Design: docs/architecture/appliance/on-device-installer.md -- the one definition of the persistent partition's format
// Related: permformat.go -- the format definition and superblock verification under test

package permformat

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/ext4fs"
)

func validSuperblock() ext4fs.Superblock {
	return ext4fs.Superblock{
		InodesCount:         16384,
		BlockSize:           BlockSize,
		BlockCount:          65536,
		BlocksPerGroup:      32768,
		InodesPerGroup:      8192,
		InodeSize:           InodeSize,
		FeatureCompat:       ext4fs.CompatHasJournal | ext4fs.CompatExtAttr | ext4fs.CompatResizeInode | ext4fs.CompatDirIndex,
		FeatureIncompat:     ext4fs.IncompatFiletype | ext4fs.IncompatExtents | ext4fs.Incompat64Bit | ext4fs.IncompatFlexBG,
		FeatureROCompat:     ext4fs.ROCompatSparseSuper | ext4fs.ROCompatLargeFile | ext4fs.ROCompatHugeFile | ext4fs.ROCompatDirNlink | ext4fs.ROCompatExtraIsize | ext4fs.ROCompatQuota | ext4fs.ROCompatMetadataCsum | ext4fs.ROCompatProject,
		ReservedGDTBlocks:   1024,
		JournalInum:         8,
		DescSize:            64,
		MountOpts:           MountOption,
		ProjectQuotaInum:    14,
		QuotaFeature:        true,
		ProjectFeature:      true,
		MetadataCsumFeature: true,
	}
}

func argValue(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

// TestPermFormatDefinitionNamesEveryProperty validates that the shared
// persistent partition definition declares every required format property,
// includes metadata_csum without uninit_bg, and verifies every property in
// VerifySuperblock.
//
// VALIDATES: Features, FormatArgs, QuotaStepArgs, CheckTool, and
// VerifySuperblock positive and negative checks.
func TestPermFormatDefinitionNamesEveryProperty(t *testing.T) {
	if CheckTool != "e2fsck" {
		t.Fatalf("CheckTool = %q, want %q", CheckTool, "e2fsck")
	}

	feats := Features()
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-13 positive -- Features declares resize_inode together with sparse_super.
	if !slices.Contains(feats, "resize_inode") || !slices.Contains(feats, "sparse_super") {
		t.Errorf("Features() = %v, want both resize_inode and sparse_super", feats)
	}
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16 positive -- Features declares metadata_csum.
	if !slices.Contains(feats, "metadata_csum") {
		t.Errorf("Features() = %v, want metadata_csum", feats)
	}
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-18 positive -- Features declares project.
	if !slices.Contains(feats, "project") {
		t.Errorf("Features() = %v, want project", feats)
	}
	if slices.Contains(feats, "uninit_bg") {
		t.Errorf("Features() = %v, must never contain uninit_bg", feats)
	}

	args := FormatArgs("offset=1048576")
	wantFlags := map[string]string{
		"-t": "ext4",
		"-b": "4096",
		"-I": "256",
		"-i": "16384",
		"-J": "size=64",
		"-E": "resize=2147483648,offset=1048576",
	}
	for flag, want := range wantFlags {
		got, ok := argValue(args, flag)
		if !ok || got != want {
			t.Errorf("FormatArgs %s = %q (present=%v), want %q", flag, got, ok, want)
		}
	}
	optArg, ok := argValue(args, "-O")
	if !ok {
		t.Fatal("FormatArgs missing -O")
	}
	if !strings.HasPrefix(optArg, "none,") {
		t.Errorf("FormatArgs -O = %q, must start with none,", optArg)
	}
	optList := strings.Split(optArg, ",")
	if !slices.Contains(optList, "metadata_csum") {
		t.Errorf("FormatArgs -O = %q, missing metadata_csum", optArg)
	}
	if slices.Contains(optList, "uninit_bg") {
		t.Errorf("FormatArgs -O = %q, must never contain uninit_bg", optArg)
	}

	quotaArgs := QuotaStepArgs()
	if got, ok := argValue(quotaArgs, "-Q"); !ok || got != ProjectQuotaType {
		t.Errorf("QuotaStepArgs -Q = %q (present=%v), want %q", got, ok, ProjectQuotaType)
	}
	if got, ok := argValue(quotaArgs, "-E"); !ok || got != "mount_opts="+MountOption {
		t.Errorf("QuotaStepArgs -E = %q (present=%v), want %q", got, ok, "mount_opts="+MountOption)
	}

	t.Run("valid superblock passes", func(t *testing.T) {
		if err := VerifySuperblock(validSuperblock()); err != nil {
			t.Fatalf("VerifySuperblock(valid) = %v, want nil", err)
		}
	})

	t.Run("multiple comma-separated mount options containing prjquota pass", func(t *testing.T) {
		sb := validSuperblock()
		sb.MountOpts = "errors=remount-ro," + MountOption
		if err := VerifySuperblock(sb); err != nil {
			t.Fatalf("VerifySuperblock(multi mount_opts) = %v, want nil", err)
		}
	})

	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-17 positive -- VerifySuperblock accepts RO_COMPAT_METADATA_CSUM when RO_COMPAT_GDT_CSUM is clear.
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-17 negative -- VerifySuperblock refuses RO_COMPAT_GDT_CSUM set beside RO_COMPAT_METADATA_CSUM.
	t.Run("LINUX-EXT4-DISK-LAYOUT-Super-17 refuses gdt_csum beside metadata_csum", func(t *testing.T) {
		clean := validSuperblock()
		if err := VerifySuperblock(clean); err != nil {
			t.Fatalf("VerifySuperblock(gdt_csum clear) = %v, want nil", err)
		}
		both := clean
		both.FeatureROCompat |= ext4fs.ROCompatGDTCsum
		both.GDTCsumFeature = true
		err := VerifySuperblock(both)
		if err == nil {
			t.Fatal("VerifySuperblock accepted gdt_csum beside metadata_csum")
		}
		if !strings.Contains(err.Error(), "gdt_csum") {
			t.Errorf("err = %q, want mention of gdt_csum", err.Error())
		}
	})

	cases := []struct {
		name    string
		mutate  func(sb *ext4fs.Superblock)
		wantSub string
	}{
		{
			name:    "wrong block size",
			mutate:  func(sb *ext4fs.Superblock) { sb.BlockSize = 1024 },
			wantSub: "block size",
		},
		{
			name:    "wrong inode size",
			mutate:  func(sb *ext4fs.Superblock) { sb.InodeSize = 128 },
			wantSub: "inode size",
		},
		{
			name:    "missing has_journal",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureCompat &^= ext4fs.CompatHasJournal },
			wantSub: "has_journal",
		},
		{
			name:    "missing ext_attr",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureCompat &^= ext4fs.CompatExtAttr },
			wantSub: "ext_attr",
		},
		{
			name:    "missing resize_inode",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureCompat &^= ext4fs.CompatResizeInode },
			wantSub: "resize_inode",
		},
		{
			name:    "missing dir_index",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureCompat &^= ext4fs.CompatDirIndex },
			wantSub: "dir_index",
		},
		{
			name:    "missing filetype",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureIncompat &^= ext4fs.IncompatFiletype },
			wantSub: "filetype",
		},
		{
			name:    "missing extent",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureIncompat &^= ext4fs.IncompatExtents },
			wantSub: "extent",
		},
		{
			name:    "missing 64bit",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureIncompat &^= ext4fs.Incompat64Bit },
			wantSub: "64bit",
		},
		{
			name:    "missing flex_bg",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureIncompat &^= ext4fs.IncompatFlexBG },
			wantSub: "flex_bg",
		},
		{
			name:    "missing sparse_super",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatSparseSuper },
			wantSub: "sparse_super",
		},
		{
			name:    "missing large_file",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatLargeFile },
			wantSub: "large_file",
		},
		{
			name:    "missing huge_file",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatHugeFile },
			wantSub: "huge_file",
		},
		{
			name:    "missing dir_nlink",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatDirNlink },
			wantSub: "dir_nlink",
		},
		{
			name:    "missing extra_isize",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatExtraIsize },
			wantSub: "extra_isize",
		},
		{
			name:    "missing quota",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatQuota },
			wantSub: "quota",
		},
		{
			name:    "missing metadata_csum",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatMetadataCsum },
			wantSub: "metadata_csum",
		},
		{
			name:    "missing project",
			mutate:  func(sb *ext4fs.Superblock) { sb.FeatureROCompat &^= ext4fs.ROCompatProject },
			wantSub: "project",
		},
		{
			name:    "zero reserved GDT blocks",
			mutate:  func(sb *ext4fs.Superblock) { sb.ReservedGDTBlocks = 0 },
			wantSub: "reserved GDT blocks",
		},
		{
			name:    "zero journal inode",
			mutate:  func(sb *ext4fs.Superblock) { sb.JournalInum = 0 },
			wantSub: "journal inode",
		},
		{
			name:    "zero project quota inode",
			mutate:  func(sb *ext4fs.Superblock) { sb.ProjectQuotaInum = 0 },
			wantSub: "project quota inode",
		},
		{
			name:    "zero blocks per group",
			mutate:  func(sb *ext4fs.Superblock) { sb.BlocksPerGroup = 0 },
			wantSub: "blocks per group",
		},
		{
			name:    "zero inodes per group",
			mutate:  func(sb *ext4fs.Superblock) { sb.InodesPerGroup = 0 },
			wantSub: "inodes per group",
		},
		{
			name:    "wrong inode density",
			mutate:  func(sb *ext4fs.Superblock) { sb.InodesPerGroup = 4096 },
			wantSub: "inodes per group",
		},
		{
			name:    "empty mount options",
			mutate:  func(sb *ext4fs.Superblock) { sb.MountOpts = "" },
			wantSub: "mount options",
		},
		{
			name:    "substring mount option rejected",
			mutate:  func(sb *ext4fs.Superblock) { sb.MountOpts = "noprjquota" },
			wantSub: "mount options",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sb := validSuperblock()
			tc.mutate(&sb)
			err := VerifySuperblock(sb)
			if err == nil {
				t.Fatalf("VerifySuperblock succeeded, want error containing %q", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("err = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

// TestVerifySuperblockInodesPerGroupDistribution validates that
// VerifySuperblock matches mke2fs's exact inode-per-group distribution across
// partial last block groups (measured with e2fsprogs 1.47.0 on 943 MiB,
// 944 MiB, 945 MiB, 1000 MiB, and 1500 MiB images).
//
// VALIDATES: real 944 MiB appliance /perm partition passes VerifySuperblock
// (7552 inodes per group across 8 groups, not 8192).
// PREVENTS: appliance builds failing superblock verification when partition 4
// is not an exact multiple of 128 MiB.
func TestVerifySuperblockInodesPerGroupDistribution(t *testing.T) {
	sizeCases := []struct {
		name           string
		blockCount     uint64
		inodesPerGroup uint32
	}{
		{name: "943 MiB", blockCount: 241408, inodesPerGroup: 7552},
		{name: "944 MiB", blockCount: 241664, inodesPerGroup: 7552},
		{name: "945 MiB", blockCount: 241920, inodesPerGroup: 7568},
		{name: "1000 MiB", blockCount: 256000, inodesPerGroup: 8000},
		{name: "1500 MiB", blockCount: 384000, inodesPerGroup: 8000},
	}
	for _, sc := range sizeCases {
		t.Run(sc.name, func(t *testing.T) {
			sb := validSuperblock()
			sb.BlockCount = sc.blockCount
			sb.InodesPerGroup = sc.inodesPerGroup
			if err := VerifySuperblock(sb); err != nil {
				t.Fatalf("VerifySuperblock(%s) failed: %v", sc.name, err)
			}
		})
	}
	t.Run("zero block count refused", func(t *testing.T) {
		sb := validSuperblock()
		sb.BlockCount = 0
		if err := VerifySuperblock(sb); err == nil || !strings.Contains(err.Error(), "block count") {
			t.Fatalf("VerifySuperblock(BlockCount=0) = %v, want block count error", err)
		}
	})
	t.Run("max uint64 block count does not panic", func(t *testing.T) {
		sb := validSuperblock()
		sb.BlockCount = math.MaxUint64
		sb.InodesPerGroup = 4096
		if err := VerifySuperblock(sb); err == nil || !strings.Contains(err.Error(), "inodes per group") {
			t.Fatalf("VerifySuperblock(BlockCount=MaxUint64, InodesPerGroup=4096) = %v, want inodes per group error", err)
		}
	})
}

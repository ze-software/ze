// Design: docs/architecture/appliance/on-device-installer.md -- the ext4 leaf: superblock properties and online resize
// Related: superblock.go -- the superblock reader under test

package ext4fs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func makeSuperblockImage(modify func(raw []byte)) *bytes.Reader {
	img := make([]byte, superblockOffset+superblockBytes)
	raw := img[superblockOffset:]
	binary.LittleEndian.PutUint16(raw[magicOffset:], ext4Magic)
	binary.LittleEndian.PutUint32(raw[logBlockSizeOffset:], 2) // 4096-byte blocks
	binary.LittleEndian.PutUint32(raw[blocksCountLoOffset:], 65536)
	binary.LittleEndian.PutUint32(raw[inodesCountOffset:], 16384)
	binary.LittleEndian.PutUint32(raw[blocksPerGroupOffset:], 32768)
	binary.LittleEndian.PutUint32(raw[inodesPerGroupOffset:], 8192)
	binary.LittleEndian.PutUint16(raw[inodeSizeOffset:], 256)
	binary.LittleEndian.PutUint32(raw[featureCompatOffset:], CompatHasJournal|CompatExtAttr|CompatResizeInode|CompatDirIndex)
	binary.LittleEndian.PutUint32(raw[featureIncompatOffset:], IncompatFiletype|IncompatExtents|Incompat64Bit|IncompatFlexBG)
	binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ROCompatSparseSuper|ROCompatLargeFile|ROCompatHugeFile|ROCompatDirNlink|ROCompatExtraIsize|ROCompatQuota|ROCompatMetadataCsum|ROCompatProject)
	binary.LittleEndian.PutUint16(raw[reservedGDTBlocksOffset:], 1024)
	binary.LittleEndian.PutUint32(raw[journalInumOffset:], 8)
	binary.LittleEndian.PutUint16(raw[descSizeOffset:], 64)
	binary.LittleEndian.PutUint32(raw[blocksCountHiOffset:], 2)
	copy(raw[mountOptsOffset:], "prjquota\x00trailing")
	binary.LittleEndian.PutUint32(raw[projectQuotaInumOffset:], 14)
	if modify != nil {
		modify(raw)
	}
	return bytes.NewReader(img)
}

// TestReadSuperblockProperties validates that ReadSuperblock decodes every
// superblock property used by the appliance persistent partition format and
// reads superblocks with or without metadata_csum.
//
// VALIDATES: Superblock field offsets, 64-bit block count, NUL-terminated
// mount options, and ro_compat feature flags (including bit-set and bit-clear
// cases).
func TestReadSuperblockProperties(t *testing.T) {
	t.Run("all fields populated", func(t *testing.T) {
		sb, err := ReadSuperblock(makeSuperblockImage(nil))
		if err != nil {
			t.Fatalf("ReadSuperblock: %v", err)
		}
		if sb.InodesCount != 16384 {
			t.Errorf("InodesCount = %d, want 16384", sb.InodesCount)
		}
		if sb.BlockSize != 4096 {
			t.Errorf("BlockSize = %d, want 4096", sb.BlockSize)
		}
		wantBlocks := uint64(65536) | (uint64(2) << 32)
		if sb.BlockCount != wantBlocks {
			t.Errorf("BlockCount = %d, want %d", sb.BlockCount, wantBlocks)
		}
		if sb.BlocksPerGroup != 32768 {
			t.Errorf("BlocksPerGroup = %d, want 32768", sb.BlocksPerGroup)
		}
		if sb.InodesPerGroup != 8192 {
			t.Errorf("InodesPerGroup = %d, want 8192", sb.InodesPerGroup)
		}
		if sb.InodeSize != 256 {
			t.Errorf("InodeSize = %d, want 256", sb.InodeSize)
		}
		wantCompat := uint32(CompatHasJournal | CompatExtAttr | CompatResizeInode | CompatDirIndex)
		if sb.FeatureCompat != wantCompat {
			t.Errorf("FeatureCompat = 0x%x, want 0x%x", sb.FeatureCompat, wantCompat)
		}
		wantIncompat := uint32(IncompatFiletype | IncompatExtents | Incompat64Bit | IncompatFlexBG)
		if sb.FeatureIncompat != wantIncompat {
			t.Errorf("FeatureIncompat = 0x%x, want 0x%x", sb.FeatureIncompat, wantIncompat)
		}
		wantROCompat := uint32(ROCompatSparseSuper | ROCompatLargeFile | ROCompatHugeFile | ROCompatDirNlink | ROCompatExtraIsize | ROCompatQuota | ROCompatMetadataCsum | ROCompatProject)
		if sb.FeatureROCompat != wantROCompat {
			t.Errorf("FeatureROCompat = 0x%x, want 0x%x", sb.FeatureROCompat, wantROCompat)
		}
		if sb.ReservedGDTBlocks != 1024 {
			t.Errorf("ReservedGDTBlocks = %d, want 1024", sb.ReservedGDTBlocks)
		}
		if sb.JournalInum != 8 {
			t.Errorf("JournalInum = %d, want 8", sb.JournalInum)
		}
		if sb.DescSize != 64 {
			t.Errorf("DescSize = %d, want 64", sb.DescSize)
		}
		if sb.MountOpts != "prjquota" {
			t.Errorf("MountOpts = %q, want %q", sb.MountOpts, "prjquota")
		}
		if sb.ProjectQuotaInum != 14 {
			t.Errorf("ProjectQuotaInum = %d, want 14", sb.ProjectQuotaInum)
		}
		if !sb.QuotaFeature {
			t.Error("QuotaFeature = false, want true")
		}
		if !sb.ProjectFeature {
			t.Error("ProjectFeature = false, want true")
		}
		if !sb.MetadataCsumFeature {
			t.Error("MetadataCsumFeature = false, want true")
		}
		if sb.GDTCsumFeature {
			t.Error("GDTCsumFeature = true, want false")
		}
	})

	t.Run("gdt_csum bit set", func(t *testing.T) {
		sb, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ROCompatGDTCsum)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock: %v", err)
		}
		if !sb.GDTCsumFeature {
			t.Error("GDTCsumFeature = false, want true")
		}
	})

	t.Run("64bit incompat clear ignores blocks_count_hi", func(t *testing.T) {
		sb, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureIncompatOffset:], IncompatExtents)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock: %v", err)
		}
		if sb.BlockCount != 65536 {
			t.Errorf("BlockCount = %d, want 65536", sb.BlockCount)
		}
	})

	t.Run("mount options without NUL fill 64 bytes", func(t *testing.T) {
		full := string(bytes.Repeat([]byte("a"), mountOptsLen))
		sb, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			copy(raw[mountOptsOffset:], full)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock: %v", err)
		}
		if sb.MountOpts != full {
			t.Errorf("MountOpts len = %d, want %d", len(sb.MountOpts), len(full))
		}
	})

	t.Run("bad magic rejected", func(t *testing.T) {
		_, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint16(raw[magicOffset:], 0x1234)
		}))
		if !errors.Is(err, ErrNotExt4) {
			t.Errorf("err = %v, want ErrNotExt4", err)
		}
	})

	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-8 positive -- s_feature_ro_compat at 0x64 is decoded with its bitmask intact.
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-8 negative -- clearing s_feature_ro_compat at 0x64 yields zero FeatureROCompat.
	t.Run("LINUX-EXT4-DISK-LAYOUT-Super-8 ro_compat set and clear", func(t *testing.T) {
		const mask = uint32(0x12345678)
		sbSet, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], mask)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock set: %v", err)
		}
		if sbSet.FeatureROCompat != mask {
			t.Errorf("FeatureROCompat = 0x%x, want 0x%x", sbSet.FeatureROCompat, mask)
		}

		sbClear, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], 0)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock clear: %v", err)
		}
		if sbClear.FeatureROCompat != 0 {
			t.Errorf("FeatureROCompat = 0x%x, want 0", sbClear.FeatureROCompat)
		}
	})

	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-15 positive -- RO_COMPAT_QUOTA (0x100) sets QuotaFeature true.
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-15 negative -- clearing RO_COMPAT_QUOTA (0x100) sets QuotaFeature false.
	t.Run("LINUX-EXT4-DISK-LAYOUT-Super-15 quota set and clear", func(t *testing.T) {
		sbSet, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ROCompatQuota)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock set: %v", err)
		}
		if !sbSet.QuotaFeature {
			t.Error("QuotaFeature = false, want true")
		}

		sbClear, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ^uint32(ROCompatQuota))
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock clear: %v", err)
		}
		if sbClear.QuotaFeature {
			t.Error("QuotaFeature = true, want false")
		}
	})

	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16 positive -- RO_COMPAT_METADATA_CSUM (0x400) sets MetadataCsumFeature true.
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-16 negative -- clearing RO_COMPAT_METADATA_CSUM (0x400) still reads cleanly with MetadataCsumFeature false.
	t.Run("LINUX-EXT4-DISK-LAYOUT-Super-16 metadata_csum set and clear", func(t *testing.T) {
		sbSet, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ROCompatMetadataCsum)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock set: %v", err)
		}
		if !sbSet.MetadataCsumFeature {
			t.Error("MetadataCsumFeature = false, want true")
		}

		sbClear, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			cur := binary.LittleEndian.Uint32(raw[featureROCompatOffset:])
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], cur&^uint32(ROCompatMetadataCsum))
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock without metadata_csum failed: %v", err)
		}
		if sbClear.MetadataCsumFeature {
			t.Error("MetadataCsumFeature = true, want false")
		}
	})

	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-18 positive -- RO_COMPAT_PROJECT (0x2000) sets ProjectFeature true.
	// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-18 negative -- clearing RO_COMPAT_PROJECT (0x2000) sets ProjectFeature false.
	t.Run("LINUX-EXT4-DISK-LAYOUT-Super-18 project set and clear", func(t *testing.T) {
		sbSet, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ROCompatProject)
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock set: %v", err)
		}
		if !sbSet.ProjectFeature {
			t.Error("ProjectFeature = false, want true")
		}

		sbClear, err := ReadSuperblock(makeSuperblockImage(func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[featureROCompatOffset:], ^uint32(ROCompatProject))
		}))
		if err != nil {
			t.Fatalf("ReadSuperblock clear: %v", err)
		}
		if sbClear.ProjectFeature {
			t.Error("ProjectFeature = true, want false")
		}
	})
}

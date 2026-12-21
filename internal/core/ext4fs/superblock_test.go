// Design: docs/architecture/appliance/on-device-installer.md -- the ext4 leaf: superblock properties and online resize
// Related: superblock.go -- the superblock reader under test

package ext4fs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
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
	raw[checksumTypeOffset] = checksumTypeCRC32C
	copy(raw[mountOptsOffset:], "prjquota\x00trailing")
	binary.LittleEndian.PutUint32(raw[projectQuotaInumOffset:], 14)
	if modify != nil {
		modify(raw)
	}
	if binary.LittleEndian.Uint32(raw[featureROCompatOffset:])&ROCompatMetadataCsum != 0 {
		binary.LittleEndian.PutUint32(raw[checksumOffset:], ^crc32.Checksum(raw[:checksumOffset], crc32cTable))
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

// TestReadSuperblockVerifiesTheChecksum verifies ReadSuperblock against a real
// superblock formatted with mkfs.ext4 and tune2fs (the PermFormat recipe of
// ./le test qemu guest-binaries / internal/test/ext4fixture, checked in as
// testdata/superblock-metadata-csum.bin). The test does not compute the
// expected checksum itself.
//
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Checksums-1 positive -- accepts a real crc32c-checksummed ext4 superblock.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Checksums-1 negative -- refuses a superblock with metadata_csum whose checksum does not match crc32c.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Checksums-2 positive -- accepts the unmodified superblock whose checksum covers bytes 0..0x3FB.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Checksums-2 negative -- refuses the superblock when any byte below 0x3FC changes.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-10 positive -- accepts s_checksum_type 1 (crc32c) at offset 0x175.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-10 negative -- refuses s_checksum_type 0 and 2 at offset 0x175.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-12 positive -- accepts the little-endian stored s_checksum at offset 0x3FC.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-12 negative -- refuses a flipped stored s_checksum at offset 0x3FC.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-High-1 positive -- reads s_checksum in little-endian byte order matching mkfs.ext4 output.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-High-1 negative -- refuses a byte-swapped s_checksum at offset 0x3FC.
func TestReadSuperblockVerifiesTheChecksum(t *testing.T) {
	fixture, err := os.ReadFile("testdata/superblock-metadata-csum.bin")
	if err != nil {
		t.Fatalf("read superblock fixture: %v", err)
	}
	if len(fixture) != superblockBytes {
		t.Fatalf("fixture len = %d, want %d", len(fixture), superblockBytes)
	}
	wrap := func(sb []byte) *bytes.Reader {
		img := make([]byte, superblockOffset+superblockBytes)
		copy(img[superblockOffset:], sb)
		return bytes.NewReader(img)
	}

	t.Run("real fixture passes", func(t *testing.T) {
		sb, err := ReadSuperblock(wrap(fixture))
		if err != nil {
			t.Fatalf("ReadSuperblock(fixture): %v", err)
		}
		if !sb.MetadataCsumFeature {
			t.Error("MetadataCsumFeature = false, want true")
		}
	})

	t.Run("corrupted byte below 0x3FC refused", func(t *testing.T) {
		mut := bytes.Clone(fixture)
		mut[0x200] ^= 0x01
		sb, err := ReadSuperblock(wrap(mut))
		if !errors.Is(err, ErrInvalidChecksum) {
			t.Fatalf("err = %v, want ErrInvalidChecksum", err)
		}
		if sb != (Superblock{}) {
			t.Errorf("got non-zero Superblock %+v on checksum failure", sb)
		}
	})

	t.Run("flipped stored checksum at 0x3FC refused", func(t *testing.T) {
		mut := bytes.Clone(fixture)
		mut[checksumOffset] ^= 0x01
		sb, err := ReadSuperblock(wrap(mut))
		if !errors.Is(err, ErrInvalidChecksum) {
			t.Fatalf("err = %v, want ErrInvalidChecksum", err)
		}
		if sb != (Superblock{}) {
			t.Errorf("got non-zero Superblock %+v on checksum failure", sb)
		}
	})

	t.Run("byte-swapped stored checksum refused", func(t *testing.T) {
		mut := bytes.Clone(fixture)
		mut[checksumOffset], mut[checksumOffset+3] = mut[checksumOffset+3], mut[checksumOffset]
		mut[checksumOffset+1], mut[checksumOffset+2] = mut[checksumOffset+2], mut[checksumOffset+1]
		sb, err := ReadSuperblock(wrap(mut))
		if !errors.Is(err, ErrInvalidChecksum) {
			t.Fatalf("err = %v, want ErrInvalidChecksum", err)
		}
		if sb != (Superblock{}) {
			t.Errorf("got non-zero Superblock %+v on checksum failure", sb)
		}
	})

	for _, badType := range []byte{0, 2} {
		t.Run("checksum type boundary refused", func(t *testing.T) {
			mut := bytes.Clone(fixture)
			mut[checksumTypeOffset] = badType
			sb, err := ReadSuperblock(wrap(mut))
			if !errors.Is(err, ErrInvalidChecksum) {
				t.Fatalf("type %d: err = %v, want ErrInvalidChecksum", badType, err)
			}
			if sb != (Superblock{}) {
				t.Errorf("type %d: got non-zero Superblock %+v", badType, sb)
			}
		})
	}

	t.Run("without metadata_csum ignores checksum type and value", func(t *testing.T) {
		mut := bytes.Clone(fixture)
		ro := binary.LittleEndian.Uint32(mut[featureROCompatOffset:])
		binary.LittleEndian.PutUint32(mut[featureROCompatOffset:], ro&^uint32(ROCompatMetadataCsum))
		mut[checksumTypeOffset] = 0x7f
		binary.LittleEndian.PutUint32(mut[checksumOffset:], 0xdeadbeef)
		sb, err := ReadSuperblock(wrap(mut))
		if err != nil {
			t.Fatalf("ReadSuperblock without metadata_csum: %v", err)
		}
		if sb.MetadataCsumFeature {
			t.Error("MetadataCsumFeature = true, want false")
		}
	})
}

// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-22 positive -- reads s_volume_name (16 bytes at 0x78), including NUL-terminated and full 16-byte labels.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-22 negative -- an all-zero volume label reads as empty, and bytes past 0x87 are never included.
func TestReadSuperblockVolumeLabel(t *testing.T) {
	for _, tc := range []struct {
		name  string
		label string
		want  string
	}{
		{name: "empty", label: "", want: ""},
		{name: "nul-terminated", label: "ONIE-BOOT\x00noise", want: "ONIE-BOOT"},
		{name: "full-16-chars-no-nul", label: "0123456789ABCDEF", want: "0123456789ABCDEF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := makeSuperblockImage(func(raw []byte) {
				clear(raw[volumeNameOffset : volumeNameOffset+volumeNameLen])
				copy(raw[volumeNameOffset:volumeNameOffset+volumeNameLen], tc.label)
				raw[volumeNameOffset+volumeNameLen] = 'Z'
			})
			sb, err := ReadSuperblock(img)
			if err != nil {
				t.Fatalf("ReadSuperblock: %v", err)
			}
			if sb.VolumeName != tc.want {
				t.Fatalf("VolumeName = %q, want %q", sb.VolumeName, tc.want)
			}
		})
	}
}

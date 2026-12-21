// VALIDATES: AC-1 (silent debugfs failure caught), AC-2 (content mismatch), AC-3 (e2fsck)
// PREVENTS: bricked appliance from silently failed inject

package appliance

import (
	"context"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/core/ext4fs"
)

// writeValidPermSuperblock writes an ext4 superblock passing
// permformat.VerifySuperblock at offset 1024 of permImg without truncating the
// file, applying modify to the 1024-byte superblock slice before writing.
func writeValidPermSuperblock(t *testing.T, permImg string, modify func(raw []byte)) {
	t.Helper()
	raw := make([]byte, 1024)
	binary.LittleEndian.PutUint32(raw[0x00:], 16384) // s_inodes_count
	binary.LittleEndian.PutUint32(raw[0x04:], 65536) // s_blocks_count_lo
	binary.LittleEndian.PutUint32(raw[0x18:], 2)     // s_log_block_size (4096)
	binary.LittleEndian.PutUint32(raw[0x20:], 32768) // s_blocks_per_group
	binary.LittleEndian.PutUint32(raw[0x28:], 8192)  // s_inodes_per_group (16384 bytes/inode)
	binary.LittleEndian.PutUint16(raw[0x38:], 0xEF53)
	binary.LittleEndian.PutUint16(raw[0x58:], permformat.InodeSize)
	binary.LittleEndian.PutUint32(raw[0x5C:], ext4fs.CompatHasJournal|ext4fs.CompatExtAttr|ext4fs.CompatResizeInode|ext4fs.CompatDirIndex)
	binary.LittleEndian.PutUint32(raw[0x60:], ext4fs.IncompatFiletype|ext4fs.IncompatExtents|ext4fs.Incompat64Bit|ext4fs.IncompatFlexBG)
	binary.LittleEndian.PutUint32(raw[0x64:], ext4fs.ROCompatSparseSuper|ext4fs.ROCompatLargeFile|ext4fs.ROCompatHugeFile|ext4fs.ROCompatDirNlink|ext4fs.ROCompatExtraIsize|ext4fs.ROCompatQuota|ext4fs.ROCompatMetadataCsum|ext4fs.ROCompatProject)
	binary.LittleEndian.PutUint16(raw[0xCE:], 1024) // s_reserved_gdt_blocks
	binary.LittleEndian.PutUint32(raw[0xE0:], 8)    // s_journal_inum
	binary.LittleEndian.PutUint16(raw[0xFE:], 64)   // s_desc_size
	copy(raw[0x200:], permformat.MountOption+"\x00")
	binary.LittleEndian.PutUint32(raw[0x26C:], 14) // s_prj_quota_inum
	raw[0x175] = 1                                 // s_checksum_type (crc32c)
	if modify != nil {
		modify(raw)
	}
	if binary.LittleEndian.Uint32(raw[0x64:])&ext4fs.ROCompatMetadataCsum != 0 {
		binary.LittleEndian.PutUint32(raw[0x3FC:], ^crc32.Checksum(raw[:0x3FC], crc32.MakeTable(crc32.Castagnoli)))
	}
	f, err := os.OpenFile(permImg, os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // test fixture
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(raw, 1024); err != nil {
		f.Close() //nolint:errcheck // test cleanup
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyInjectedDBCatchesSilentFailure(t *testing.T) {
	dir := t.TempDir()
	permImg := filepath.Join(dir, "perm.img")
	dbPath := filepath.Join(dir, "database.zefs")
	dbContent := []byte("test database content with unique data")

	if err := os.WriteFile(permImg, []byte("empty-ext4-region-no-database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, dbContent, 0o644); err != nil {
		t.Fatal(err)
	}

	err := verifyInjectedDB(permImg, dbPath)
	if err == nil {
		t.Fatal("verifyInjectedDB should fail when database bytes are absent from perm image")
	}
	if !strings.Contains(err.Error(), "silently failed") {
		t.Fatalf("error should mention silent failure, got: %v", err)
	}
}

func TestVerifyInjectedDBPassesOnMatch(t *testing.T) {
	dir := t.TempDir()
	permImg := filepath.Join(dir, "perm.img")
	dbPath := filepath.Join(dir, "database.zefs")
	dbContent := []byte("test database content")

	perm := make([]byte, 0, 4096+len(dbContent))
	perm = append(perm, make([]byte, 4096)...)
	perm = append(perm, dbContent...)
	if err := os.WriteFile(permImg, perm, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, dbContent, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := verifyInjectedDB(permImg, dbPath); err != nil {
		t.Fatalf("verifyInjectedDB should pass when database bytes are present, got: %v", err)
	}
}

func TestVerifyInjectedDBRejectsEmptySource(t *testing.T) {
	dir := t.TempDir()
	permImg := filepath.Join(dir, "perm.img")
	dbPath := filepath.Join(dir, "database.zefs")

	if err := os.WriteFile(permImg, []byte("some-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	err := verifyInjectedDB(permImg, dbPath)
	if err == nil {
		t.Fatal("verifyInjectedDB should reject empty source database")
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Fatalf("error should mention empty source, got: %v", err)
	}
}

func TestVerifyE2fsckReportsErrors(t *testing.T) {
	dir := t.TempDir()
	permImg := filepath.Join(dir, "perm.img")
	if err := os.WriteFile(permImg, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	e2fs := t.TempDir()
	if err := os.WriteFile(filepath.Join(e2fs, "e2fsck"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	useE2FSDir(t, e2fs)

	old := runExternalFn
	runExternalFn = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return nil, os.ErrPermission
	}
	defer func() { runExternalFn = old }()

	err := verifyE2fsck(t.Context(), permImg, runExternalFn)
	if err == nil {
		t.Fatal("verifyE2fsck should report e2fsck errors")
	}
	if !strings.Contains(err.Error(), "structural check failed") {
		t.Fatalf("error should mention structural check, got: %v", err)
	}
}

// VALIDATES: AC-1 and C-6 of spec-appliance-perm-format — verifyE2fsck and
// verifyInject fail naming e2fsck both when no e2fsck is resolved and when the
// resolved path no longer exists.
func TestVerifyRefusesABuildWithoutE2fsck(t *testing.T) {
	dbContent := []byte("required-e2fsck-db")
	cases := []struct {
		name  string
		setup func(t *testing.T)
	}{
		{
			name: "empty path",
			setup: func(t *testing.T) {
				t.Helper()
				old := e2fsE2fsck
				e2fsE2fsck = ""
				t.Cleanup(func() { e2fsE2fsck = old })
			},
		},
		{
			name: "missing path",
			setup: func(t *testing.T) {
				t.Helper()
				old := e2fsE2fsck
				e2fsE2fsck = filepath.Join(t.TempDir(), "e2fsck")
				t.Cleanup(func() { e2fsE2fsck = old })
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup(t)

			dir := t.TempDir()
			permImg := filepath.Join(dir, "perm.img")
			dbPath := filepath.Join(dir, "database.zefs")
			writeValidPermSuperblock(t, permImg, nil)
			f, err := os.OpenFile(permImg, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // test fixture
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write(dbContent); err != nil {
				f.Close() //nolint:errcheck // test cleanup
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dbPath, dbContent, 0o600); err != nil {
				t.Fatal(err)
			}

			if err := verifyE2fsck(t.Context(), permImg, runExternalFn); err == nil {
				t.Fatal("verifyE2fsck succeeded without e2fsck")
			} else if !strings.Contains(err.Error(), permformat.CheckTool) {
				t.Fatalf("verifyE2fsck error = %v, want %q named", err, permformat.CheckTool)
			}

			if err := verifyInject(t.Context(), permImg, dbPath, runExternalFn); err == nil {
				t.Fatal("verifyInject succeeded without e2fsck")
			} else if !strings.Contains(err.Error(), permformat.CheckTool) {
				t.Fatalf("verifyInject error = %v, want %q named", err, permformat.CheckTool)
			}
		})
	}
}

func TestExtractPartitionReadsAtOffset(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "test.img")

	img := make([]byte, 8192)
	copy(img[4096:], "partition-data-here")
	if err := os.WriteFile(imgPath, img, 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := extractPartition(imgPath, 4096, 4096)
	if err != nil {
		t.Fatalf("extractPartition: %v", err)
	}
	if len(data) != 4096 {
		t.Fatalf("got %d bytes, want 4096", len(data))
	}
	if string(data[:19]) != "partition-data-here" {
		t.Fatalf("data = %q, want prefix %q", data[:19], "partition-data-here")
	}
}

func TestWritePartitionWritesAtOffset(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "test.img")

	img := make([]byte, 8192)
	if err := os.WriteFile(imgPath, img, 0o644); err != nil {
		t.Fatal(err)
	}

	payload := []byte("written-at-offset")
	if err := writePartition(imgPath, payload, 4096); err != nil {
		t.Fatalf("writePartition: %v", err)
	}

	result, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(result[4096:4096+len(payload)]) != "written-at-offset" {
		t.Fatalf("data at offset 4096 = %q, want %q", result[4096:4096+len(payload)], "written-at-offset")
	}
	if len(result) != 8192 {
		t.Fatalf("file size = %d, want 8192 (no truncation)", len(result))
	}
}

// VALIDATES: AC-1 of spec-appliance-perm-format — verifySuperblockProperties
// refuses a superblock missing any required format property and names it.
func TestVerifyRefusesMissingProperty(t *testing.T) {
	t.Run("valid superblock passes", func(t *testing.T) {
		permImg := filepath.Join(t.TempDir(), "perm.img")
		writeValidPermSuperblock(t, permImg, nil)
		if err := verifySuperblockProperties(permImg); err != nil {
			t.Fatalf("verifySuperblockProperties(valid) = %v, want nil", err)
		}
	})

	cases := []struct {
		name    string
		modify  func(raw []byte)
		wantSub string
	}{
		{
			name: "missing metadata_csum",
			modify: func(raw []byte) {
				v := binary.LittleEndian.Uint32(raw[0x64:]) &^ ext4fs.ROCompatMetadataCsum
				binary.LittleEndian.PutUint32(raw[0x64:], v)
			},
			wantSub: "metadata_csum",
		},
		{
			name: "missing quota",
			modify: func(raw []byte) {
				v := binary.LittleEndian.Uint32(raw[0x64:]) &^ ext4fs.ROCompatQuota
				binary.LittleEndian.PutUint32(raw[0x64:], v)
			},
			wantSub: "quota",
		},
		{
			name: "missing project",
			modify: func(raw []byte) {
				v := binary.LittleEndian.Uint32(raw[0x64:]) &^ ext4fs.ROCompatProject
				binary.LittleEndian.PutUint32(raw[0x64:], v)
			},
			wantSub: "project",
		},
		{
			name: "missing prjquota mount option",
			modify: func(raw []byte) {
				clear(raw[0x200 : 0x200+64])
			},
			wantSub: permformat.MountOption,
		},
		{
			name: "wrong inode size",
			modify: func(raw []byte) {
				binary.LittleEndian.PutUint16(raw[0x58:], 128)
			},
			wantSub: "inode size",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			permImg := filepath.Join(t.TempDir(), "perm.img")
			writeValidPermSuperblock(t, permImg, tc.modify)
			err := verifySuperblockProperties(permImg)
			if err == nil {
				t.Fatalf("verifySuperblockProperties succeeded, want error naming %q", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-17 positive -- verifySuperblockProperties accepts metadata_csum when RO_COMPAT_GDT_CSUM is clear.
// RFC requirement: LINUX-EXT4-DISK-LAYOUT-Super-17 negative -- verifySuperblockProperties refuses RO_COMPAT_GDT_CSUM set beside metadata_csum.
func TestVerifyRefusesGroupDescriptorChecksum(t *testing.T) {
	cleanImg := filepath.Join(t.TempDir(), "clean.img")
	writeValidPermSuperblock(t, cleanImg, nil)
	if err := verifySuperblockProperties(cleanImg); err != nil {
		t.Fatalf("verifySuperblockProperties(gdt_csum clear) = %v, want nil", err)
	}

	badImg := filepath.Join(t.TempDir(), "bad.img")
	writeValidPermSuperblock(t, badImg, func(raw []byte) {
		v := binary.LittleEndian.Uint32(raw[0x64:]) | ext4fs.ROCompatGDTCsum
		binary.LittleEndian.PutUint32(raw[0x64:], v)
	})
	err := verifySuperblockProperties(badImg)
	if err == nil {
		t.Fatal("verifySuperblockProperties accepted RO_COMPAT_GDT_CSUM beside metadata_csum")
	}
	if !strings.Contains(err.Error(), "gdt_csum") {
		t.Errorf("error = %q, want mention of gdt_csum", err.Error())
	}
}

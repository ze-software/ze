// Design: docs/architecture/appliance/on-device-installer.md -- unit tests for installer growth wiring

//go:build linux

package disk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

func fakeBlockGeometry(t *testing.T, sizeBytes uint64, sectorBytes uint32) {
	t.Helper()
	oldSize, oldSector := blkSizeBytes, blkSectorBytes
	t.Cleanup(func() {
		blkSizeBytes, blkSectorBytes = oldSize, oldSector
	})
	blkSizeBytes = func(string) (uint64, error) { return sizeBytes, nil }
	blkSectorBytes = func(string) (uint32, error) { return sectorBytes, nil }
}

func writeMinimalExt4(t *testing.T, path string, blockSizeLog, blockCount uint32) {
	t.Helper()
	buf := make([]byte, 4096)
	binary.LittleEndian.PutUint32(buf[1024+0x04:], blockCount)
	binary.LittleEndian.PutUint32(buf[1024+0x18:], blockSizeLog)
	binary.LittleEndian.PutUint16(buf[1024+0x38:], 0xEF53)
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: sysGrowPermTable extends partition 4 to fill a disk larger than the
// image, leaving entries 1..3 unchanged and no rewrite in progress.
// PREVENTS: an install onto a larger disk leaving partition 4 at image size.
func TestSysGrowPermTableGrowsLargerDisk(t *testing.T) {
	layout := gptfixture.Appliance(64)
	diskPath := filepath.Join(t.TempDir(), "disk.img")
	diskBytes := (layout.DiskSectors + 256) * gptfixture.SectorBytes
	file, err := os.OpenFile(diskPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(int64(diskBytes)); err != nil {
		file.Close() //nolint:errcheck // test cleanup
		t.Fatal(err)
	}
	if err := layout.Write(file); err != nil {
		file.Close() //nolint:errcheck // test cleanup
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	fakeBlockGeometry(t, diskBytes, gptdisk.SectorBytes)
	if err := sysGrowPermTable(diskPath); err != nil {
		t.Fatalf("sysGrowPermTable: %v", err)
	}

	grownFile, err := os.Open(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	defer grownFile.Close() //nolint:errcheck // read-only test file
	table, err := gptdisk.Parse(grownFile, diskBytes)
	if err != nil {
		t.Fatalf("gptdisk.Parse after growth: %v", err)
	}
	if table.RewriteInProgress {
		t.Fatal("table left with RewriteInProgress=true")
	}
	grown, err := gptdisk.IsPartitionGrown(table, gptdisk.PersistentPartition)
	if err != nil {
		t.Fatalf("IsPartitionGrown: %v", err)
	}
	if !grown {
		t.Fatalf("partition 4 not grown after sysGrowPermTable: %+v", table.Entries)
	}
	for number := 1; number <= 3; number++ {
		entry, ok := table.Partition(number)
		if !ok {
			t.Fatalf("missing partition %d after growth", number)
		}
		orig := layout.Partitions[number-1]
		if entry.FirstLBA != orig.First || entry.LastLBA != orig.Last || entry.Type != orig.Type || entry.GUID != orig.GUID {
			t.Fatalf("partition %d changed: got %+v, want %+v", number, entry, orig)
		}
	}
}

// VALIDATES: sysGrowPermTable makes no change and logs the already-full message
// when the disk matches the image size (AC-3).
// PREVENTS: an unnecessary rewrite on an exact-size disk.
func TestSysGrowPermTableIsIdempotentOnExactDisk(t *testing.T) {
	layout := gptfixture.Appliance(64)
	before := layout.Image()
	diskPath := filepath.Join(t.TempDir(), "disk.img")
	if err := os.WriteFile(diskPath, before, 0o600); err != nil {
		t.Fatal(err)
	}
	capture := captureDefaultSlog(t)
	fakeBlockGeometry(t, uint64(len(before)), gptdisk.SectorBytes)

	if err := sysGrowPermTable(diskPath); err != nil {
		t.Fatalf("sysGrowPermTable: %v", err)
	}
	after, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("exact-size disk bytes changed")
	}
	found := false
	for _, rec := range capture.snapshot() {
		if rec.msg == "persistent storage already uses the whole disk" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected already-uses-whole-disk log; got %+v", capture.snapshot())
	}
}

// VALIDATES: sysGrowPermTable refuses a 4096-byte logical sector size with
// gptdisk.ErrUnsupportedDisk.
// PREVENTS: rewriting a 512-byte-sector GPT on a 4K-native disk.
func TestSysGrowPermTableRefuses4KSectors(t *testing.T) {
	layout := gptfixture.Appliance(64)
	before := layout.Image()
	diskPath := filepath.Join(t.TempDir(), "disk.img")
	if err := os.WriteFile(diskPath, before, 0o600); err != nil {
		t.Fatal(err)
	}
	fakeBlockGeometry(t, uint64(len(before))+4096, 4096)

	err := sysGrowPermTable(diskPath)
	if err == nil {
		t.Fatal("expected error for 4096-byte sectors, got nil")
	}
	if !errors.Is(err, gptdisk.ErrUnsupportedDisk) {
		t.Fatalf("err = %v, want ErrUnsupportedDisk", err)
	}
}

// VALIDATES: sysGrowPermFS returns nil without calling ext4fs.Resize when the
// partition already holds no more whole blocks than the superblock records.
// PREVENTS: an unnecessary or shrinking resize ioctl on an already-filled fs.
func TestSysGrowPermFSSkipsWhenAlreadyFilled(t *testing.T) {
	partPath := filepath.Join(t.TempDir(), "part4")
	writeMinimalExt4(t, partPath, 2, 100) // 4096-byte blocks, 100 blocks

	for _, partBytes := range []uint64{100 * 4096, 99 * 4096} {
		fakeBlockGeometry(t, partBytes, gptdisk.SectorBytes)
		if err := sysGrowPermFS(t.TempDir(), partPath); err != nil {
			t.Fatalf("sysGrowPermFS(partBytes=%d): %v", partBytes, err)
		}
	}
}

// VALIDATES: sysGrowPermFS refuses a partition without an ext4 superblock.
// PREVENTS: issuing a resize ioctl for an unrecognized filesystem.
func TestSysGrowPermFSRefusesNonExt4(t *testing.T) {
	partPath := filepath.Join(t.TempDir(), "part4")
	if err := os.WriteFile(partPath, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeBlockGeometry(t, 4096*200, gptdisk.SectorBytes)

	err := sysGrowPermFS(t.TempDir(), partPath)
	if err == nil {
		t.Fatal("expected error for non-ext4 partition, got nil")
	}
	if !errors.Is(err, ext4fs.ErrNotExt4) {
		t.Fatalf("err = %v, want ErrNotExt4", err)
	}
}

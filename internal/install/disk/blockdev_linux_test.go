// Design: docs/architecture/appliance/installer-initrd.md -- block device ioctl tests

//go:build linux

package disk

import (
	"os"
	"path/filepath"
	"testing"
)

// VALIDATES: the size and the sector size of an open disk come from a block
// device, and an open file that is none gets an error.
// PREVENTS: a failed ioctl answered as a disk of zero bytes.
func TestOpenDiskGeometryRefusesARegularFile(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "disk.img"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // an empty test file
	if size, err := openDiskSizeBytes(file); err == nil {
		t.Errorf("openDiskSizeBytes = %d with no error", size)
	}
	if size, err := openDiskSectorBytes(file); err == nil {
		t.Errorf("openDiskSectorBytes = %d with no error", size)
	}
}

// VALIDATES: a file that is no block device has no sequence number, by its open
// handle and by its name.
// PREVENTS: a failed ioctl answered as the number zero.
func TestDiskSequenceRefusesARegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "disk.img")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // an empty test file
	if sequence, err := sysOpenDiskSequence(file); err == nil {
		t.Errorf("sysOpenDiskSequence = %d with no error", sequence)
	}
	if sequence, err := sysDeviceSequence(path); err == nil {
		t.Errorf("sysDeviceSequence = %d with no error", sequence)
	}
}

func TestBlockdevRereadPartSignature(t *testing.T) {
	var fn = blkRereadPart
	var sizeFn = blkSizeBytes
	var sectorFn = blkSectorBytes
	_ = fn
	_ = sizeFn
	_ = sectorFn
}

func TestSyscallVarsWired(t *testing.T) {
	if blkRereadPart == nil {
		t.Fatal("blkRereadPart not wired on linux")
	}
	if blkSizeBytes == nil {
		t.Fatal("blkSizeBytes not wired on linux")
	}
	if blkSectorBytes == nil {
		t.Fatal("blkSectorBytes not wired on linux")
	}
	if growPermTable == nil {
		t.Fatal("growPermTable not wired on linux")
	}
	if growPermFS == nil {
		t.Fatal("growPermFS not wired on linux")
	}
	if syncFS == nil {
		t.Fatal("syncFS not wired on linux")
	}
	if rebootFS == nil {
		t.Fatal("rebootFS not wired on linux")
	}
	if poweroffFS == nil {
		t.Fatal("poweroffFS not wired on linux")
	}
}

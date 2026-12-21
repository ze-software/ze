// Design: docs/architecture/appliance/on-device-installer.md -- placement of an appliance run on a shared GPT disk
// Related: superblock.go -- ReadSuperblock checksum verification
//
// The test needs `integration && linux`: it attaches a loop device and mounts
// ext4, which only root of the initial user namespace may do, so it runs in
// the QEMU guest on Ze's runtime kernel over a fixture the host made with the
// persistent partition's format.

//go:build integration && linux

package ext4fs_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/test/ext4fixture"
)

const (
	testSuperblockOffset = 1024
	testSuperblockBytes  = 1024
	testMountCountOffset = 0x34
	testMountCountEnd    = 0x36
)

// TestReadSuperblockAfterTheKernelMountedIt verifies AC-8 in the guest: the
// Linux kernel rewrites the superblock on a read-write mount (advancing
// s_mnt_count) and recomputes s_checksum, so ext4fs.ReadSuperblock still
// accepts it and still refuses a corrupted copy.
func TestReadSuperblockAfterTheKernelMountedIt(t *testing.T) {
	ext4fixture.RequireGuestRoot(t)

	source := filepath.Join(os.Getenv(ext4fixture.DirEnv), string(ext4fixture.PermFormat))
	beforeRaw := readRawSuperblock(t, source)
	mntBefore := binary.LittleEndian.Uint16(beforeRaw[testMountCountOffset:testMountCountEnd])

	srcFile, err := os.Open(filepath.Clean(source))
	if err != nil {
		t.Fatal(err)
	}
	sbBefore, err := ext4fs.ReadSuperblock(srcFile)
	srcFile.Close() //nolint:errcheck,gosec // read-only
	if err != nil {
		t.Fatalf("ReadSuperblock before mount: %v", err)
	}
	if !sbBefore.MetadataCsumFeature {
		t.Fatalf("fixture %s lacks metadata_csum", ext4fixture.PermFormat)
	}

	m := ext4fixture.Mount(t, ext4fixture.PermFormat)
	m.Unmount(t)

	afterRaw := readRawSuperblock(t, m.Backing)
	mntAfter := binary.LittleEndian.Uint16(afterRaw[testMountCountOffset:testMountCountEnd])
	if mntAfter <= mntBefore {
		t.Fatalf("s_mnt_count after read-write mount = %d, want > %d", mntAfter, mntBefore)
	}
	if bytes.Equal(beforeRaw, afterRaw) {
		t.Fatal("superblock bytes did not change after read-write mount and unmount")
	}

	backingFile, err := os.Open(filepath.Clean(m.Backing))
	if err != nil {
		t.Fatal(err)
	}
	defer backingFile.Close() //nolint:errcheck // read-only
	sbAfter, err := ext4fs.ReadSuperblock(backingFile)
	if err != nil {
		t.Fatalf("ReadSuperblock after mount: %v", err)
	}
	if !sbAfter.MetadataCsumFeature {
		t.Fatal("ReadSuperblock after mount reported MetadataCsumFeature = false")
	}

	corrupted := make([]byte, testSuperblockOffset+len(afterRaw))
	copy(corrupted[testSuperblockOffset:], afterRaw)
	corrupted[testSuperblockOffset+0x10] ^= 0x01
	if _, err := ext4fs.ReadSuperblock(bytes.NewReader(corrupted)); !errors.Is(err, ext4fs.ErrInvalidChecksum) {
		t.Fatalf("ReadSuperblock on corrupted post-mount superblock = %v, want ErrInvalidChecksum", err)
	}
}

func readRawSuperblock(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // read-only
	raw := make([]byte, testSuperblockBytes)
	if _, err := f.ReadAt(raw, testSuperblockOffset); err != nil {
		t.Fatal(err)
	}
	return raw
}

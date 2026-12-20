// Design: docs/architecture/host/inventory.md -- request system storage grow

//go:build linux

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/gptdisk"
)

func saveStorageGrowSeams(t *testing.T) {
	t.Helper()
	origDetect := storageGrowDetectPlatform
	origResolve := storageGrowResolveMount
	origOpenDisk := storageGrowOpenDisk
	origOpenPart := storageGrowOpenPart
	origTable := storageGrowTable
	origKernel := storageGrowKernelPart
	origReadSB := storageGrowReadSB
	origResize := storageGrowResizeFS
	t.Cleanup(func() {
		storageGrowDetectPlatform = origDetect
		storageGrowResolveMount = origResolve
		storageGrowOpenDisk = origOpenDisk
		storageGrowOpenPart = origOpenPart
		storageGrowTable = origTable
		storageGrowKernelPart = origKernel
		storageGrowReadSB = origReadSB
		storageGrowResizeFS = origResize
	})
}

func makeTempFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func validApplianceMount() host.PersistentMount {
	return host.PersistentMount{
		Device:      "/dev/sda4",
		MountPoint:  "/perm",
		FSType:      "ext4",
		PartDevice:  "/dev/sda4",
		DiskDevice:  "/dev/sda",
		PartNumber:  4,
		DiskBytes:   10 << 30,
		PartBytes:   1 << 30,
		SectorBytes: gptdisk.SectorBytes,
	}
}

func assertRefusal(t *testing.T, resp *plugin.Response, err error, wantSubstr string) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	if resp == nil {
		t.Fatal("nil response, want refusal")
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("response status = %q, want error (data=%v, err=%q)", resp.Status, resp.Data, resp.Error)
	}
	if !strings.Contains(resp.Error, wantSubstr) {
		t.Errorf("refusal %q does not contain %q", resp.Error, wantSubstr)
	}
}

func decodeGrowResult(t *testing.T, resp *plugin.Response, err error) storageGrowResult {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp == nil || resp.Status != plugin.StatusDone {
		t.Fatalf("response = %+v, want StatusDone", resp)
	}
	raw, ok := resp.Data.(plugin.RawJSON)
	if !ok {
		t.Fatalf("data type = %T, want plugin.RawJSON", resp.Data)
	}
	var out storageGrowResult
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode grow result JSON %q: %v", string(raw), err)
	}
	return out
}

// TestStorageGrowRefusals exercises every pre-write refusal path and the
// grow, resume-after-stop, and idempotent paths of handleStorageGrow.
//
// VALIDATES: non-appliance hosts, missing /perm mount, non-ext4 fstype,
// invalid partition number, non-512B sector size, and invalid GPT tables are
// refused before writing; ResizeInKernel receives sysfs PartBytes as
// PartitionBytesBefore (covering resumed growth); and an already-grown disk
// returns changed=false without resizing.
// PREVENTS: writing to a non-appliance disk, skipping BLKPG after a stopped
// rewrite, or reporting changed=true on an idempotent run.
func TestStorageGrowRefusals(t *testing.T) {
	t.Run("non-appliance platform", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformPlainLinux}, nil
		}
		opened := false
		storageGrowOpenDisk = func(string) (*os.File, error) {
			opened = true
			return nil, errors.New("must not open")
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "not a Ze appliance")
		if opened {
			t.Error("opened disk on non-appliance platform")
		}
	})

	t.Run("nil platform", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return nil, nil //nolint:nilnil // tests handleStorageGrow refusing a nil PlatformInfo
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "not a Ze appliance")
	})

	t.Run("no persistent mount", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			return host.PersistentMount{}, host.ErrNoPersistentStorage
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "/perm")
		assertRefusal(t, resp, err, "show host | storage")
	})

	t.Run("mount resolution error", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			return host.PersistentMount{}, errors.New("sysfs read failed")
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "sysfs read failed")
		assertRefusal(t, resp, err, "show host | storage")
	})

	t.Run("non-ext4 fstype", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			pm := validApplianceMount()
			pm.FSType = "xfs"
			return pm, nil
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "xfs")
		assertRefusal(t, resp, err, "ext4")
	})

	t.Run("invalid partition number", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			pm := validApplianceMount()
			pm.PartNumber = 0
			return pm, nil
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "invalid partition number 0")
	})

	t.Run("non-512B sector size", func(t *testing.T) {
		saveStorageGrowSeams(t)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			pm := validApplianceMount()
			pm.SectorBytes = 4096
			return pm, nil
		}
		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "4096-byte sectors")
	})

	t.Run("invalid GPT table performs zero writes", func(t *testing.T) {
		saveStorageGrowSeams(t)
		origBytes := bytes.Repeat([]byte{0xA5}, 64*gptdisk.SectorBytes)
		diskPath := makeTempFile(t, "bad-gpt.img", origBytes)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			pm := validApplianceMount()
			pm.DiskDevice = diskPath
			pm.DiskBytes = uint64(len(origBytes))
			return pm, nil
		}
		storageGrowTable = gptdisk.Grow

		resp, err := handleStorageGrow(nil, commandtest.Args())
		assertRefusal(t, resp, err, "cannot extend partition table")

		afterBytes, readErr := os.ReadFile(diskPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !bytes.Equal(origBytes, afterBytes) {
			t.Fatal("invalid GPT refusal modified disk bytes")
		}
	})

	t.Run("happy path grows table kernel and filesystem", func(t *testing.T) {
		saveStorageGrowSeams(t)
		diskPath := makeTempFile(t, "disk.img", []byte{0})
		partPath := makeTempFile(t, "part.img", []byte{0})
		const (
			diskBytes   = uint64(10 << 30)
			partBefore  = uint64(1 << 30)
			partAfter   = uint64(9 << 30)
			blockSize   = uint32(4096)
			blocksStart = partBefore / uint64(blockSize)
			blocksEnd   = partAfter / uint64(blockSize)
		)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			return host.PersistentMount{
				Device:      partPath,
				MountPoint:  "/perm",
				FSType:      "ext4",
				PartDevice:  partPath,
				DiskDevice:  diskPath,
				PartNumber:  4,
				DiskBytes:   diskBytes,
				PartBytes:   partBefore,
				SectorBytes: gptdisk.SectorBytes,
			}, nil
		}
		storageGrowTable = func(_ gptdisk.Disk, geom gptdisk.Geometry, part int) (gptdisk.Growth, error) {
			if geom.DiskBytes != diskBytes || geom.SectorBytes != gptdisk.SectorBytes || part != 4 {
				t.Errorf("unexpected Grow args: geom=%+v part=%d", geom, part)
			}
			return gptdisk.Growth{
				Partition:            4,
				PartitionOffsetBytes: 1 << 30,
				PartitionBytesBefore: partBefore,
				PartitionBytesAfter:  partAfter,
				Written:              true,
			}, nil
		}
		var gotKernel gptdisk.Growth
		storageGrowKernelPart = func(_ *os.File, g gptdisk.Growth) error {
			gotKernel = g
			return nil
		}
		storageGrowReadSB = func(io.ReaderAt) (ext4fs.Superblock, error) {
			return ext4fs.Superblock{BlockSize: blockSize, BlockCount: blocksStart}, nil
		}
		var gotMount string
		var gotBlocks uint64
		storageGrowResizeFS = func(mount string, blocks uint64) error {
			gotMount = mount
			gotBlocks = blocks
			return nil
		}

		resp, err := handleStorageGrow(nil, commandtest.Args())
		res := decodeGrowResult(t, resp, err)
		if gotKernel.PartitionBytesBefore != partBefore || gotKernel.PartitionBytesAfter != partAfter {
			t.Errorf("kernel growth = %+v, want before=%d after=%d", gotKernel, partBefore, partAfter)
		}
		if gotMount != "/perm" || gotBlocks != blocksEnd {
			t.Errorf("resizeFS(%q, %d), want (%q, %d)", gotMount, gotBlocks, "/perm", blocksEnd)
		}
		if !res.Changed {
			t.Error("changed = false, want true")
		}
		if res.Message != "persistent storage grown to the size of its disk" {
			t.Errorf("message = %q, want grown message", res.Message)
		}
		if res.PartitionBytesBefore != partBefore || res.PartitionBytesAfter != partAfter {
			t.Errorf("partition bytes = %d -> %d, want %d -> %d", res.PartitionBytesBefore, res.PartitionBytesAfter, partBefore, partAfter)
		}
		if res.FilesystemBytesBefore != partBefore || res.FilesystemBytesAfter != partAfter {
			t.Errorf("filesystem bytes = %d -> %d, want %d -> %d", res.FilesystemBytesBefore, res.FilesystemBytesAfter, partBefore, partAfter)
		}
	})

	t.Run("resumed after stop passes kernel PartBytes to ResizeInKernel", func(t *testing.T) {
		saveStorageGrowSeams(t)
		diskPath := makeTempFile(t, "disk.img", []byte{0})
		partPath := makeTempFile(t, "part.img", []byte{0})
		const (
			diskBytes  = uint64(10 << 30)
			kernelSize = uint64(1 << 30)
			tableSize  = uint64(9 << 30)
			blockSize  = uint32(4096)
		)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			return host.PersistentMount{
				Device:      partPath,
				MountPoint:  "/perm",
				FSType:      "ext4",
				PartDevice:  partPath,
				DiskDevice:  diskPath,
				PartNumber:  4,
				DiskBytes:   diskBytes,
				PartBytes:   kernelSize,
				SectorBytes: gptdisk.SectorBytes,
			}, nil
		}
		storageGrowTable = func(gptdisk.Disk, gptdisk.Geometry, int) (gptdisk.Growth, error) {
			// Table already holds tableSize from the interrupted run.
			return gptdisk.Growth{
				Partition:            4,
				PartitionOffsetBytes: 1 << 30,
				PartitionBytesBefore: tableSize,
				PartitionBytesAfter:  tableSize,
				Written:              false,
			}, nil
		}
		var gotKernel gptdisk.Growth
		storageGrowKernelPart = func(_ *os.File, g gptdisk.Growth) error {
			gotKernel = g
			return nil
		}
		storageGrowReadSB = func(io.ReaderAt) (ext4fs.Superblock, error) {
			return ext4fs.Superblock{BlockSize: blockSize, BlockCount: kernelSize / uint64(blockSize)}, nil
		}
		storageGrowResizeFS = func(string, uint64) error { return nil }

		resp, err := handleStorageGrow(nil, commandtest.Args())
		res := decodeGrowResult(t, resp, err)
		if gotKernel.PartitionBytesBefore != kernelSize {
			t.Errorf("ResizeInKernel PartitionBytesBefore = %d, want sysfs PartBytes %d", gotKernel.PartitionBytesBefore, kernelSize)
		}
		if gotKernel.PartitionBytesAfter != tableSize {
			t.Errorf("ResizeInKernel PartitionBytesAfter = %d, want %d", gotKernel.PartitionBytesAfter, tableSize)
		}
		if !res.Changed {
			t.Error("changed = false, want true")
		}
	})

	t.Run("idempotent when already grown", func(t *testing.T) {
		saveStorageGrowSeams(t)
		diskPath := makeTempFile(t, "disk.img", []byte{0})
		partPath := makeTempFile(t, "part.img", []byte{0})
		const (
			diskBytes = uint64(10 << 30)
			fullSize  = uint64(9 << 30)
			blockSize = uint32(4096)
		)
		storageGrowDetectPlatform = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil
		}
		storageGrowResolveMount = func() (host.PersistentMount, error) {
			return host.PersistentMount{
				Device:      partPath,
				MountPoint:  "/perm",
				FSType:      "ext4",
				PartDevice:  partPath,
				DiskDevice:  diskPath,
				PartNumber:  4,
				DiskBytes:   diskBytes,
				PartBytes:   fullSize,
				SectorBytes: gptdisk.SectorBytes,
			}, nil
		}
		storageGrowTable = func(gptdisk.Disk, gptdisk.Geometry, int) (gptdisk.Growth, error) {
			return gptdisk.Growth{
				Partition:            4,
				PartitionOffsetBytes: 1 << 30,
				PartitionBytesBefore: fullSize,
				PartitionBytesAfter:  fullSize,
				Written:              false,
			}, nil
		}
		var gotKernel gptdisk.Growth
		storageGrowKernelPart = func(_ *os.File, g gptdisk.Growth) error {
			gotKernel = g
			return nil
		}
		storageGrowReadSB = func(io.ReaderAt) (ext4fs.Superblock, error) {
			return ext4fs.Superblock{BlockSize: blockSize, BlockCount: fullSize / uint64(blockSize)}, nil
		}
		resized := false
		storageGrowResizeFS = func(string, uint64) error {
			resized = true
			return nil
		}

		resp, err := handleStorageGrow(nil, commandtest.Args())
		res := decodeGrowResult(t, resp, err)
		if gotKernel.PartitionBytesBefore != gotKernel.PartitionBytesAfter {
			t.Errorf("kernel growth = %+v, want equal before and after", gotKernel)
		}
		if resized {
			t.Error("resizeFS called on already-grown filesystem")
		}
		if res.Changed {
			t.Error("changed = true, want false")
		}
		if res.Message != "persistent storage already uses the whole disk" {
			t.Errorf("message = %q, want already-grown message", res.Message)
		}
	})
}

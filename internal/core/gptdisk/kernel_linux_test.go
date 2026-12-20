// Design: docs/architecture/appliance/on-device-installer.md -- telling the kernel a grown partition's size

//go:build linux

package gptdisk

import (
	"strings"
	"testing"
)

// TestResizeInKernelRefusesShrink checks that ResizeInKernel refuses a shrink
// before touching the disk file descriptor or issuing BLKPG.
// PREVENTS: ResizeInKernel issuing BLKPG_RESIZE_PARTITION to shrink a mounted
// partition when PartitionBytesAfter is smaller than PartitionBytesBefore.
func TestResizeInKernelRefusesShrink(t *testing.T) {
	growth := Growth{
		Partition:            4,
		PartitionBytesBefore: 2048,
		PartitionBytesAfter:  1024,
	}
	err := ResizeInKernel(nil, growth)
	if err == nil {
		t.Fatal("ResizeInKernel accepted a shrink, want error")
	}
	if !strings.Contains(err.Error(), "shrink") {
		t.Fatalf("ResizeInKernel error = %q, want it to contain %q", err.Error(), "shrink")
	}
}

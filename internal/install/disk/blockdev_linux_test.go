// Design: docs/architecture/appliance/installer-initrd.md -- block device ioctl tests

//go:build linux

package disk

import "testing"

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

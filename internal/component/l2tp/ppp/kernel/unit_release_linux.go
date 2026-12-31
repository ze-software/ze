//go:build linux

// Design: docs/architecture/appliance/kernel-profiles.md -- PPPIOCRELEASEUNITS
// Related: unit_release.go -- unitReleaser, which gathers the units
// UAPI: deploy/kernel/runtime/patches/0017-ppp-release-units.patch

package kernel

import (
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	pppReleaseUnitsABI   = 1
	pppReleaseUnitsMax   = 256
	pppReleaseUnitsQuery = 0xc4087429 // PPPIOCRELEASEUNITS: _IOWR('t', 41, struct ppp_release_units).
)

// pppReleaseUnits is struct ppp_release_units. An entry holds a descriptor on
// input, and 0 or a negative errno on output.
type pppReleaseUnits struct {
	abi, count uint32
	entry      [pppReleaseUnitsMax]int32
}

var (
	_ [8 + 4*pppReleaseUnitsMax - int(unsafe.Sizeof(pppReleaseUnits{}))]byte
	_ [int(unsafe.Sizeof(pppReleaseUnits{})) - 8 - 4*pppReleaseUnitsMax]byte
	_ [pppReleaseUnitsMax - maxUnitsPerRelease]byte
)

// originalUnitReleaser serves every unit of this process. The kernel request
// needs no namespace, so units of different namespaces can share one.
var originalUnitReleaser = newUnitReleaser(releaseOriginalUnits)

// releaseOriginalUnits asks the kernel to remove the units of these creator
// descriptors together. Each descriptor is its own authority: the kernel refuses
// one that did not create a live unit and still removes the others. The file's
// Close removes whatever this request did not, so an entry's errno is not needed.
func releaseOriginalUnits(fds []int) bool {
	request := pppReleaseUnits{abi: pppReleaseUnitsABI, count: uint32(len(fds))}
	for i, fd := range fds {
		request.entry[i] = int32(fd)
	}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fds[0]), pppReleaseUnitsQuery,
		uintptr(unsafe.Pointer(&request))) //nolint:gosec // exact PPP release UAPI pointer.
	runtime.KeepAlive(&request)
	// ENOTTY is the kernel's answer to a request it does not know. EINVAL is its
	// answer to a version it does not know. Neither changes by asking again.
	return !errors.Is(errno, unix.ENOTTY) && !errors.Is(errno, unix.EINVAL)
}

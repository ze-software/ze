//go:build integration && linux

// Design: docs/architecture/appliance/kernel-profiles.md -- PPPIOCRELEASEUNITS
// Related: native_owner_guard_integration_linux_test.go -- the fixture and the owner guard
// UAPI: deploy/kernel/runtime/patches/0017-ppp-release-units.patch
// The first tests prove the kernel ABI. The last one proves that Ze's own units
// close through it, or through their files on a kernel without the request.

package kernel_test

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"unsafe"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

const nativeReleaseIoctl = 0xc4087429 // _IOWR('t', 41, struct ppp_release_units), 1032 bytes.

// Native layout: 0 abi:u32, 4 count:u32, 8 entry:s32[256].
type nativeReleaseRequest struct {
	abi, count uint32
	entry      [256]int32
}

func nativeReleaseOf(fds ...int) *nativeReleaseRequest {
	request := &nativeReleaseRequest{abi: nativeOwnerABI, count: uint32(len(fds))}
	for i, fd := range fds {
		request.entry[i] = int32(fd)
	}
	return request
}

// nativeRelease sends request on a /dev/ppp file that is bound to no unit.
func nativeRelease(t *testing.T, request *nativeReleaseRequest) error {
	t.Helper()
	control, err := unix.Open("/dev/ppp", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer nativeOwnerClose(t, control)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(control), nativeReleaseIoctl, uintptr(unsafe.Pointer(request))) //nolint:gosec // test-owned UAPI pointer.
	runtime.KeepAlive(request)
	if errno == unix.ENOTTY && !*nativeOwnerRequired {
		t.Skip("this kernel does not carry 0017-ppp-release-units.patch")
	}
	if errno != 0 {
		return errno
	}
	return nil
}

func nativeReleaseRequireEntries(t *testing.T, request *nativeReleaseRequest, want ...unix.Errno) {
	t.Helper()
	for i, errno := range want {
		if request.entry[i] != -int32(errno) {
			t.Errorf("entry %d answered %d, want %d", i, request.entry[i], -int32(errno))
		}
	}
}

func nativeReleaseRequireLink(t *testing.T, link netlink.Link, present bool) {
	t.Helper()
	_, err := netlink.LinkByIndex(link.Attrs().Index)
	if present && err != nil {
		t.Errorf("%s is gone: %v", link.Attrs().Name, err)
	}
	if !present && err == nil {
		t.Errorf("%s is still there", link.Attrs().Name)
	}
}

// TestNativeReleaseUnitsRemovesOnlyTheNamedFiles proves that the units of the
// given files go, and that another live unit and a device of another kind stay.
func TestNativeReleaseUnitsRemovesOnlyTheNamedFiles(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	first, second, bystander := nativeOwnerFixtureNew(t), nativeOwnerFixtureNew(t), nativeOwnerFixtureNew(t)
	other := nativeOwnerDummy(t, "zrel-other", 0)

	request := nativeReleaseOf(first.fd, second.fd)
	if err := nativeRelease(t, request); err != nil {
		t.Fatal(err)
	}
	nativeReleaseRequireEntries(t, request, 0, 0)
	nativeReleaseRequireLink(t, first.link, false)
	nativeReleaseRequireLink(t, second.link, false)
	nativeReleaseRequireLink(t, bystander.link, true)
	nativeReleaseRequireLink(t, other, true)
	bystander.probe(t, bystander.fd)

	// The files stay open. A reader sees the end of its unit, not a wait.
	fds := []unix.PollFd{{Fd: int32(first.fd), Events: unix.POLLIN}}
	if _, err := unix.Poll(fds, 0); err != nil {
		t.Fatal(err)
	}
	if fds[0].Revents&unix.POLLHUP == 0 {
		t.Errorf("released file polls %#x, want POLLHUP", fds[0].Revents)
	}
}

// TestNativeReleaseUnitsRefusesEachWrongFileAlone proves that no wrong file
// releases a unit, and that it does not stop the right file beside it.
func TestNativeReleaseUnitsRefusesEachWrongFileAlone(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	owned, attachedTo, dead := nativeOwnerFixtureNew(t), nativeOwnerFixtureNew(t), nativeOwnerFixtureNew(t)
	attached, err := unix.Open("/dev/ppp", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nativeOwnerClose(t, attached) })
	if err := unix.IoctlSetPointerInt(attached, 0x4004743d, attachedTo.number); err != nil {
		t.Fatalf("PPPIOCATTACH: %v", err)
	}
	unbound, err := unix.Open("/dev/ppp", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nativeOwnerClose(t, unbound) })
	foreign, err := unix.Open("/dev/null", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nativeOwnerClose(t, foreign) })
	if err := netlink.LinkDel(dead.link); err != nil {
		t.Fatal(err)
	}

	request := nativeReleaseOf(attached, unbound, foreign, -1, dead.fd, owned.fd)
	if err := nativeRelease(t, request); err != nil {
		t.Fatal(err)
	}
	nativeReleaseRequireEntries(t, request, unix.ESTALE, unix.ESTALE, unix.EINVAL, unix.EBADF, unix.ESTALE, 0)
	nativeReleaseRequireLink(t, attachedTo.link, true)
	nativeReleaseRequireLink(t, owned.link, false)
}

// TestNativeReleaseUnitsRefusesMalformedRequests proves that a request the
// kernel cannot read in full releases nothing.
func TestNativeReleaseUnitsRefusesMalformedRequests(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	fixture := nativeOwnerFixtureNew(t)
	for _, change := range []struct {
		name  string
		apply func(*nativeReleaseRequest)
	}{
		{"version", func(request *nativeReleaseRequest) { request.abi++ }},
		{"no entry", func(request *nativeReleaseRequest) { request.count = 0; request.entry[0] = 0 }},
		{"too many entries", func(request *nativeReleaseRequest) { request.count = 257 }},
		{"entry after the count", func(request *nativeReleaseRequest) { request.entry[255] = 1 }},
	} {
		t.Run(change.name, func(t *testing.T) {
			request := nativeReleaseOf(fixture.fd)
			change.apply(request)
			nativeOwnerErrno(t, nativeRelease(t, request), unix.EINVAL)
			nativeReleaseRequireLink(t, fixture.link, true)
		})
	}
}

// TestNativeReleaseUnitsAcceptsOneFileTwice proves that a duplicate descriptor
// and a repeated one release their unit once.
func TestNativeReleaseUnitsAcceptsOneFileTwice(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	fixture := nativeOwnerFixtureNew(t)
	duplicate, err := unix.FcntlInt(uintptr(fixture.fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nativeOwnerClose(t, duplicate) })
	request := nativeReleaseOf(fixture.fd, duplicate, fixture.fd)
	if err := nativeRelease(t, request); err != nil {
		t.Fatal(err)
	}
	nativeReleaseRequireEntries(t, request, 0, 0, 0)
	nativeReleaseRequireLink(t, fixture.link, false)
}

// TestNativeReleaseUnitsFollowsTheFileAcrossNamespaces proves that the file is
// the authority: a caller in another namespace releases that unit, and a device
// with the same name and index in its own namespace stays.
func TestNativeReleaseUnitsFollowsTheFileAcrossNamespaces(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	fixture := nativeOwnerFixtureNew(t)
	createdUnitForeignNamespace(t, func() {
		victim := nativeOwnerDummy(t, fixture.link.Attrs().Name, fixture.link.Attrs().Index)
		request := nativeReleaseOf(fixture.fd)
		if err := nativeRelease(t, request); err != nil {
			t.Fatal(err)
		}
		nativeReleaseRequireEntries(t, request, 0)
		nativeReleaseRequireLink(t, victim, true)
	})
	nativeReleaseRequireLink(t, fixture.link, false)
}

// TestCreatedUnitsThatCloseTogetherLeaveOthers proves that many units closed at
// once all go, each with no error, while a live unit and another device stay.
func TestCreatedUnitsThatCloseTogetherLeaveOthers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bystander, _, bystanderLink := createdUnitNative(t, "zgrp-stays")
	other := nativeOwnerDummy(t, "zgrp-other", 0)
	const lines = 150
	links := make([]netlink.Link, lines)
	failures := make([]error, lines)
	var closing sync.WaitGroup
	start := make(chan struct{})
	for i := range lines {
		unit, _, link := createdUnitNative(t, fmt.Sprintf("zgrp%d", i))
		links[i] = link
		closing.Go(func() {
			<-start
			failures[i] = unit.Close()
		})
	}
	close(start)
	closing.Wait()
	for i, err := range failures {
		if err != nil {
			t.Errorf("close unit %d: %v", i, err)
		}
		nativeReleaseRequireLink(t, links[i], false)
	}
	nativeReleaseRequireLink(t, bystanderLink, true)
	nativeReleaseRequireLink(t, other, true)
	if _, err := bystander.Counters(); err != nil {
		t.Errorf("the unit that stays cannot read its counters: %v", err)
	}
}

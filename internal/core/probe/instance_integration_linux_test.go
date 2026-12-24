//go:build linux

// Design: docs/architecture/diagnostics/active-probes.md -- a probe inside one network instance, proven against the kernel
//
// Topology: the clamped path of errqueue_integration_linux_test.go, and a
// second link from the sender to the same router. That link is in the VRF
// device red, whose table has its own route to the far network:
//
//	sender ----sr0/rs0---- router ----rf0/fr0---- far
//	       main table      |  |   1400
//	sender ----sr1/rs1-----+--+
//	10.99.3.1  table 1001  10.99.3.2

package probe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

const (
	redDevice = "red"
	redTable  = 1001
)

var (
	redSender4 = netip.MustParseAddr("10.99.3.1")
	redRouter4 = netip.MustParseAddr("10.99.3.2")
	redSender6 = netip.MustParseAddr("fd99:3::1")
	redRouter6 = netip.MustParseAddr("fd99:3::2")
)

// addRedPath makes the second link. The calling goroutine is in the sender
// namespace, as withClampedPath leaves it.
func addRedPath(t *testing.T, p *clampedPath) {
	t.Helper()
	red := vrftest.AddDevice(t, redDevice, redTable, "")
	sender := handleAt(t, p.sender)
	addVeth(t, sender, "sr1", "rs1", p.router)
	link, err := sender.LinkByName("sr1")
	if err != nil {
		t.Fatalf("link sr1: %v", err)
	}
	// The master comes before the addresses: the kernel puts their routes in the
	// table of the master.
	if err := sender.LinkSetMaster(link, red); err != nil {
		t.Fatalf("put sr1 in %s: %v", redDevice, err)
	}
	configureLink(t, sender, "sr1", pathLinkMTU, redSender4, redSender6)
	configureLink(t, p.routerHandle, "rs1", pathLinkMTU, redRouter4, redRouter6)
	if err := sender.RouteAdd(&netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv4(10, 99, 2, 0).To4(), Mask: net.CIDRMask(24, 32)},
		Gw:        redRouter4.AsSlice(),
		Table:     redTable,
	}); err != nil {
		t.Fatalf("add the route of %s: %v", redDevice, err)
	}
	addRoute(t, p.farHandle, "fr0", netip.MustParsePrefix("10.99.3.0/24"), routerFarAddr)
}

// requireRedProbe sends one oversized probe in red and checks that the refusal
// came over the link of red, and that the kernel learned the path MTU in the
// table of red alone.
func requireRedProbe(t *testing.T, want SocketKind) {
	t.Helper()
	sock, err := OpenICMP(context.Background(), FamilyIPv4, netip.Addr{}, DFHonorCache, redDevice)
	if err != nil {
		t.Fatalf("OpenICMP in %s: %v", redDevice, err)
	}
	t.Cleanup(func() { sock.Close() }) //nolint:errcheck // test cleanup
	if sock.Kind() != want {
		t.Fatalf("kind %v, want %v", sock.Kind(), want)
	}
	const seq = 1
	if err := sendEcho(t, sock, FamilyIPv4, farAddr4, sock.Identifier(), seq, pathFillPayload); err != nil {
		t.Fatalf("send in %s: %v", redDevice, err)
	}
	got := awaitReadEvent(t, sock, FamilyIPv4, sock.Identifier(), seq)
	if !errors.Is(got.readErr, unix.EMSGSIZE) {
		t.Fatalf("the probe in %s ended with reply=%v error=%v, want the refusal EMSGSIZE", redDevice, got.reply, got.readErr)
	}
	entries := drainAll(t, sock, FamilyIPv4)
	if len(entries) != 1 {
		t.Fatalf("%d queued entries, want 1: %+v", len(entries), entries)
	}
	if entries[0].MTU != pathClampMTU {
		t.Errorf("the refusal reports %d, want %d", entries[0].MTU, pathClampMTU)
	}
	if entries[0].Offender != redRouter4 {
		t.Errorf("the refusal came from %v, want %v, the router on the link of %s", entries[0].Offender, redRouter4, redDevice)
	}

	inRed, err := KernelPathMTU(context.Background(), farAddr4, redDevice)
	if err != nil {
		t.Fatalf("KernelPathMTU in %s: %v", redDevice, err)
	}
	if inRed != pathClampMTU {
		t.Errorf("the estimate of %s is %d, want the learned %d", redDevice, inRed, pathClampMTU)
	}
	inMain, err := KernelPathMTU(context.Background(), farAddr4, "")
	if err != nil {
		t.Fatalf("KernelPathMTU in the default instance: %v", err)
	}
	if inMain != pathLinkMTU {
		t.Errorf("the estimate of the default instance is %d, want %d: nothing probed there", inMain, pathLinkMTU)
	}
}

// VALIDATES: spec-vrf-4a AC-12, K-12 and A-4: a raw probe of red leaves through
// red, and the estimate read for red is the one of its table, while the main
// table keeps its own for the same address. A device that is gone fails the
// open, although the main table reaches the address.
// PREVENTS: a figure of the default instance in the answer for red.
//
// MUTATION: socket.go, OpenICMP: remove the call of enterInstance from control.
// The refusal then comes from 10.99.1.2.
// MUTATION: errqueue_linux.go, KernelPathMTU: pass "" to instanceControl. The
// estimate of red is then 1500.
func TestInstanceProbeRawSocket(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withClampedPath(t, func(p *clampedPath) {
		addRedPath(t, p)
		requireRedProbe(t, SocketRaw)

		sock, err := OpenICMP(context.Background(), FamilyIPv4, netip.Addr{}, DFHonorCache, absentDevice)
		if err == nil {
			sock.Close() //nolint:errcheck // the test failed already
			t.Fatal("a probe socket opened for a device that does not exist")
		}
		if !strings.Contains(err.Error(), absentDevice) {
			t.Errorf("error %q does not name the device", err)
		}
	})
}

// VALIDATES: the same for the unprivileged datagram socket, which is what a
// process with no CAP_NET_RAW gets.
// PREVENTS: an unprivileged probe of red that leaves from the default instance.
//
// MUTATION: socket_linux.go, listenDatagramICMP: remove the call of
// bindInstance.
func TestInstanceProbeDatagramSocket(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withClampedPath(t, func(p *clampedPath) {
		addRedPath(t, p)
		setPingGroupRange(t, "0 0")
		dropNetRawOnThisThread(t)
		requireRedProbe(t, SocketDatagram)
	})
}

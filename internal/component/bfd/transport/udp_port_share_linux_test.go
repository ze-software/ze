//go:build linux

package transport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/test/userns"
)

// shareTestPort answers a UDP port free at the time of the call. The test runs
// in a user namespace of its own and needs one port for several sockets, so
// the kernel cannot choose a port for each of them.
func shareTestPort(t *testing.T, addr string) uint16 {
	t.Helper()
	free, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(addr), 0)))
	if err != nil {
		t.Fatalf("find a free port: %v", err)
	}
	bound, ok := free.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("the probe socket has address %v, want a UDP address", free.LocalAddr())
	}
	port := bound.AddrPort().Port()
	if err := free.Close(); err != nil {
		t.Fatalf("close the probe socket: %v", err)
	}
	return port
}

// startShared starts a transport on port bound to device and stops it when the
// test ends.
func startShared(t *testing.T, addr string, port uint16, device string) error {
	t.Helper()
	u := &UDP{
		Bind:   netip.AddrPortFrom(netip.MustParseAddr(addr), port),
		Mode:   api.MultiHop,
		Device: device,
	}
	if err := u.Start(); err != nil {
		return err
	}
	t.Cleanup(func() {
		if err := u.Stop(); err != nil {
			t.Errorf("Stop %q: %v", device, err)
		}
	})
	return nil
}

// VALIDATES: AC-22: a loop bound to no device (the default network instance)
// and a loop bound to a device (a named one) hold one BFD port together, in
// both start orders and for both address families. "lo" stands in for the
// device: the kernel compares the bound indexes and not the kind of device.
// PREVENTS: a session with `vrf red` that never starts, with "address already
// in use", on a router that also runs BFD in the default instance.
// MUTATION: return false from portTable.heldForOtherDevices, and the second
// Start of each case fails.
func TestUDPPortSharedBetweenNetworkInstances(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, addr := range []string{"0.0.0.0", "::"} {
		for _, order := range [][2]string{{"", "lo"}, {"lo", ""}} {
			t.Run(addr+" "+order[0]+" then "+order[1], func(t *testing.T) {
				port := shareTestPort(t, addr)
				for _, device := range order {
					if err := startShared(t, addr, port, device); err != nil {
						t.Fatalf("Start with device %q: %v", device, err)
					}
				}
			})
		}
	}
}

// VALIDATES: a port that two loops share stays closed to every other socket: a
// second loop on the same device, and a socket of another program that sets
// SO_REUSEADDR itself.
// PREVENTS: a second BFD daemon that starts without an error and takes packets.
// MUTATION: drop the deferred reset in portTable.bindShared, and the foreign
// socket binds. Return true from heldForOtherDevices for an equal device, and
// the second loop on "lo" starts.
func TestUDPSharedPortStaysClosedToOthers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const addr = "0.0.0.0"
	port := shareTestPort(t, addr)
	for _, device := range []string{"", "lo"} {
		if err := startShared(t, addr, port, device); err != nil {
			t.Fatalf("Start with device %q: %v", device, err)
		}
	}

	if err := startShared(t, addr, port, "lo"); !errors.Is(err, syscall.EADDRINUSE) {
		t.Errorf("second loop on lo: error = %v, want %v", err, syscall.EADDRINUSE)
	}

	foreign := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		return setPortSharing(c, true)
	}}
	conn, err := foreign.ListenPacket(context.Background(), "udp4", netip.AddrPortFrom(netip.MustParseAddr(addr), port).String())
	if err == nil {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close the foreign socket: %v", closeErr)
		}
		t.Fatal("a foreign socket with SO_REUSEADDR took the port the loops share")
	}
	if !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("foreign socket: error = %v, want %v", err, syscall.EADDRINUSE)
	}
}

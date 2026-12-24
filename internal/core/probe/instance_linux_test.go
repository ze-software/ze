//go:build linux

// Design: docs/architecture/diagnostics/active-probes.md -- a probe inside one network instance

package probe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// absentDevice is a device no host has. A socket for it must fail.
const absentDevice = "zenodev0"

// VALIDATES: spec-vrf-4a AC-12 and K-12: the options of the raw socket bind it
// to the device of the instance, so a device the kernel does not have fails the
// open with its name, and the datagram opener is not tried. The empty device
// binds nothing, and the open succeeds.
// PREVENTS: a probe for an instance that leaves from the default one.
// METHOD: a UDP socket stands in for the raw one and runs the same Control, so
// the kernel judges the device with no privilege.
//
// MUTATION: socket.go, OpenICMP: remove the call of enterInstance from control.
// The open for the absent device then succeeds.
func TestOpenICMPBindsTheRawSocketToTheDevice(t *testing.T) {
	fallbackTried := stubOpeners(t, nil, nil)
	openRawICMP = func(ctx context.Context, _, _ string, control func(string, string, syscall.RawConn) error) (net.PacketConn, error) {
		lc := net.ListenConfig{Control: control}
		return lc.ListenPacket(ctx, "udp4", "127.0.0.1:0")
	}

	sock, err := OpenICMP(context.Background(), FamilyIPv4, netip.Addr{}, DFOff, absentDevice)
	if err == nil {
		sock.Close() //nolint:errcheck // the test failed already
		t.Fatal("a socket opened for a device the kernel does not have")
	}
	if !errors.Is(err, unix.ENODEV) {
		t.Errorf("err = %v, want ENODEV", err)
	}
	if !strings.Contains(err.Error(), absentDevice) {
		t.Errorf("error %q does not name the device", err)
	}
	if *fallbackTried {
		t.Error("the datagram opener was tried for a device that does not exist")
	}

	sock, err = OpenICMP(context.Background(), FamilyIPv4, netip.Addr{}, DFOff, "")
	if err != nil {
		t.Fatalf("the default instance: %v", err)
	}
	if err := sock.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}

// VALIDATES: spec-vrf-4a AC-12 and K-12 on the unprivileged fallback: it gets
// the device of the instance, and its failure to enter the instance is the
// answer, without the advice to change ping_group_range.
// PREVENTS: a fallback that opens in the default instance.
//
// MUTATION: socket.go, OpenICMP: hand "" to openUnprivilegedICMP.
func TestOpenICMPHandsTheDeviceToTheDatagramSocket(t *testing.T) {
	stubOpeners(t, syscall.EPERM, nil)
	handed := "not called"
	openUnprivilegedICMP = func(_ Family, _ netip.Addr, _ DFMode, device string) (net.PacketConn, uint16, error) {
		handed = device
		return nil, 0, unix.ENODEV
	}
	_, err := OpenICMP(context.Background(), FamilyIPv4, netip.Addr{}, DFOff, absentDevice)
	if handed != absentDevice {
		t.Errorf("the datagram opener got device %q, want %q", handed, absentDevice)
	}
	if !errors.Is(err, unix.ENODEV) {
		t.Fatalf("err = %v, want ENODEV", err)
	}
	if strings.Contains(err.Error(), "ping_group_range") {
		t.Errorf("error %q names a fix for a privilege, and the device is what is missing", err)
	}
}

// VALIDATES: spec-vrf-4a AC-12 and K-12: the estimate for an instance whose
// device is gone is an error that names the device.
// PREVENTS: the estimate of the default instance in its place, and
// ErrPathMTUUnknown, which show mtu reads as "the kernel holds no estimate" and
// reports to nobody.
//
// MUTATION: errqueue_linux.go, KernelPathMTU: remove the check of enterErr.
func TestKernelPathMTUNamesTheMissingDevice(t *testing.T) {
	mtu, err := KernelPathMTU(context.Background(), netip.MustParseAddr("127.0.0.1"), absentDevice)
	if !errors.Is(err, unix.ENODEV) {
		t.Fatalf("KernelPathMTU = %d, %v; want ENODEV", mtu, err)
	}
	if errors.Is(err, ErrPathMTUUnknown) {
		t.Errorf("error %v reads as a kernel with no estimate", err)
	}
	if !strings.Contains(err.Error(), absentDevice) {
		t.Errorf("error %q does not name the device", err)
	}
}

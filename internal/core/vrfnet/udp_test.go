package vrfnet

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 -- ListenUDP and
// DialUDP work in the default instance, and fail naming the absent device
// without falling back to the default instance when a named device is missing.
// PREVENTS: UDP clients silently opening default-instance sockets when a VRF
// device is absent.
func TestListenAndDialUDPDefaultAndAbsentDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	listener, err := ListenUDP(ctx, "", "udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("ListenUDP in default instance: %v", err)
	}
	defer func() { _ = listener.Close() }()

	wildcard, err := ListenUDP(ctx, "", "udp4", nil)
	if err != nil {
		t.Fatalf("ListenUDP(nil) in default instance: %v", err)
	}
	if err := wildcard.Close(); err != nil {
		t.Errorf("close wildcard: %v", err)
	}

	raddr, ok := listener.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("LocalAddr %T is not *net.UDPAddr", listener.LocalAddr())
	}
	conn, err := DialUDP(ctx, "", "udp4", nil, raddr)
	if err != nil {
		t.Fatalf("DialUDP in default instance: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if err := listener.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	buf := make([]byte, 16)
	n, _, err := listener.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != "ping" {
		t.Fatalf("ReadFromUDP = (%q, %v), want ping", string(buf[:n]), err)
	}

	for _, device := range []string{"ze-absent", "ze-a-name-of-more-than-15"} {
		opened, err := ListenUDP(ctx, device, "udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err == nil {
			_ = opened.Close()
			t.Errorf("ListenUDP on absent device %s succeeded", device)
		} else if !strings.Contains(err.Error(), device) {
			t.Errorf("ListenUDP error %q does not name %s", err, device)
		}
		dialed, err := DialUDP(ctx, device, "udp4", nil, raddr)
		if err == nil {
			_ = dialed.Close()
			t.Errorf("DialUDP on absent device %s succeeded", device)
		} else if !strings.Contains(err.Error(), device) {
			t.Errorf("DialUDP error %q does not name %s", err, device)
		}
	}
}

// VALIDATES: ListenUDP and DialUDP reject non-UDP networks, nil remote
// addresses, non-IP remote addresses, and canceled contexts before opening
// sockets.
// PREVENTS: silent TCP/raw pass-through, nil dereferences, or Go resolver use.
func TestUDPValidationAndRefusals(t *testing.T) {
	ctx := t.Context()

	for _, nw := range []string{"", "tcp", "tcp4", "ip4:icmp"} {
		if c, err := ListenUDP(ctx, "", nw, nil); err == nil {
			_ = c.Close()
			t.Errorf("ListenUDP(%q) succeeded, want error", nw)
		}
		if c, err := DialUDP(ctx, "", nw, nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53}); err == nil {
			_ = c.Close()
			t.Errorf("DialUDP(%q) succeeded, want error", nw)
		}
	}

	if c, err := DialUDP(ctx, "", "udp4", nil, nil); err == nil {
		_ = c.Close()
		t.Error("DialUDP(nil raddr) succeeded, want error")
	}

	if c, err := DialUDP(ctx, "", "udp4", nil, &net.UDPAddr{Port: 53}); err == nil {
		_ = c.Close()
		t.Error("DialUDP(empty IP) succeeded, want refusal")
	} else if !strings.Contains(err.Error(), "network.LookupHost") {
		t.Errorf("DialUDP(empty IP) error %q does not direct caller to network.LookupHost", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if c, err := ListenUDP(canceled, "", "udp4", nil); !errors.Is(err, context.Canceled) {
		if c != nil {
			_ = c.Close()
		}
		t.Errorf("ListenUDP(canceled) = %v, want context.Canceled", err)
	}
	if c, err := DialUDP(canceled, "", "udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53}); !errors.Is(err, context.Canceled) {
		if c != nil {
			_ = c.Close()
		}
		t.Errorf("DialUDP(canceled) = %v, want context.Canceled", err)
	}
}

// VALIDATES: DeviceIndex returns 0 for empty and "default", returns the OS
// index for an existing interface, and returns an error for an absent device.
// PREVENTS: looking up a Linux device literally named "default" or returning a
// silent zero for a missing device.
func TestDeviceIndex(t *testing.T) {
	for _, def := range []string{"", networkinstance.DefaultName} {
		idx, err := DeviceIndex(def)
		if err != nil || idx != 0 {
			t.Errorf("DeviceIndex(%q) = (%d, %v), want (0, nil)", def, idx, err)
		}
	}

	if idx, err := DeviceIndex("ze-absent-dev"); err == nil || idx != 0 {
		t.Errorf("DeviceIndex(ze-absent-dev) = (%d, %v), want (0, err)", idx, err)
	}

	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skipf("no host interfaces to probe: %v", err)
	}
	want := ifaces[0]
	idx, err := DeviceIndex(want.Name)
	if err != nil || idx != want.Index {
		t.Errorf("DeviceIndex(%q) = (%d, %v), want (%d, nil)", want.Name, idx, err, want.Index)
	}
}

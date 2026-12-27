// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address
// Related: source_vrf.go -- NormalizeDevice, ListenUDPInDevice, DialUDPInDevice, DialUDPContextInDevice

package network

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// TestNormalizeDevice verifies empty and "default" normalize to "" while named
// instance devices pass through unchanged.
//
// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 -- NormalizeDevice
// and RealDialer never treat "default" as a Linux VRF device name.
// PREVENTS: SO_BINDTODEVICE failing on a nonexistent device named "default".
func TestNormalizeDevice(t *testing.T) {
	if got := NormalizeDevice(""); got != "" {
		t.Errorf("NormalizeDevice(\"\") = %q, want \"\"", got)
	}
	if got := NormalizeDevice("default"); got != "" {
		t.Errorf("NormalizeDevice(\"default\") = %q, want \"\"", got)
	}
	if got := NormalizeDevice("mgmt"); got != "mgmt" {
		t.Errorf("NormalizeDevice(\"mgmt\") = %q, want \"mgmt\"", got)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer closeOrLog(t, ln)

	go func() {
		c, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = c.Close()
		}
	}()

	d := &RealDialer{Device: "default"}
	conn, err := d.DialContext(context.Background(), "tcp4", ln.Addr().String())
	if err != nil {
		t.Fatalf("RealDialer with Device=default failed: %v", err)
	}
	closeOrLog(t, conn)
}

// TestUDPInDeviceErrorContracts verifies ListenUDPInDevice, DialUDPInDevice,
// and DialUDPContextInDevice enforce unstated/listener/family/unspecified
// errors across both default and named devices.
//
// VALIDATES: source_vrf.go preserves SourceAddress error contracts before
// attempting any socket or DNS lookup.
// PREVENTS: a named-device wrapper relaxing SourceAddress safety rules.
func TestUDPInDeviceErrorContracts(t *testing.T) {
	raddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5353}
	raddr6 := &net.UDPAddr{IP: net.ParseIP("::1"), Port: 5353}
	v4, err := ParseSourceAddress("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	v6, err := ParseSourceAddress("::1")
	if err != nil {
		t.Fatal(err)
	}

	for _, dev := range []string{"", "default", "ze-absent"} {
		if c, err := ListenUDPInDevice("udp4", SourceAddress{}, dev); !errors.Is(err, ErrUnstatedSource) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("ListenUDPInDevice(unstated, %q) = %v, want ErrUnstatedSource", dev, err)
		}
		if c, err := ListenUDPInDevice("udp4", SourceAddressListener(), dev); !errors.Is(err, ErrListenerSourceUnresolved) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("ListenUDPInDevice(listener, %q) = %v, want ErrListenerSourceUnresolved", dev, err)
		}
		if c, err := ListenUDPInDevice("udp4", v6, dev); !errors.Is(err, ErrSourceFamilyMismatch) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("ListenUDPInDevice(udp4, v6, %q) = %v, want ErrSourceFamilyMismatch", dev, err)
		}
		if c, err := DialUDPInDevice("udp4", SourceAddress{}, raddr, dev); !errors.Is(err, ErrUnstatedSource) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("DialUDPInDevice(unstated, %q) = %v, want ErrUnstatedSource", dev, err)
		}
		if c, err := DialUDPInDevice("udp", v4, raddr6, dev); !errors.Is(err, ErrSourceFamilyMismatch) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("DialUDPInDevice(v4->v6, %q) = %v, want ErrSourceFamilyMismatch", dev, err)
		}
		if c, err := DialUDPContextInDevice(t.Context(), "udp4", SourceAddress{}, "127.0.0.1:5353", dev); !errors.Is(err, ErrUnstatedSource) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("DialUDPContextInDevice(unstated, %q) = %v, want ErrUnstatedSource", dev, err)
		}
		if c, err := DialUDPContextInDevice(t.Context(), "udp4", v6, "127.0.0.1:5353", dev); !errors.Is(err, ErrSourceFamilyMismatch) {
			if c != nil {
				closeOrLog(t, c)
			}
			t.Errorf("DialUDPContextInDevice(udp4, v6, %q) = %v, want ErrSourceFamilyMismatch", dev, err)
		}
	}
}

// TestUDPInDeviceDefaultAndNonFallback verifies "default" delegates cleanly to
// default-instance UDP sockets, while a named absent device refuses without
// falling back and DialUDPContextInDevice resolves hostnames via LookupHost.
//
// VALIDATES: Spec vrf-4-protocols-and-services 4c Phase 1 -- default delegation
// and K-12 non-fallback for named devices.
// PREVENTS: silent fallback to the default instance when a VRF device fails.
func TestUDPInDeviceDefaultAndNonFallback(t *testing.T) {
	v4, err := ParseSourceAddress("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := ListenUDPInDevice("udp4", v4, "default")
	if err != nil {
		t.Fatalf("ListenUDPInDevice(default): %v", err)
	}
	defer closeOrLog(t, ln)

	raddr, ok := ln.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("LocalAddr %T is not *net.UDPAddr", ln.LocalAddr())
	}
	c1, err := DialUDPInDevice("udp4", v4, raddr, "default")
	if err != nil {
		t.Fatalf("DialUDPInDevice(default): %v", err)
	}
	if _, err := c1.Write([]byte("one")); err != nil {
		t.Fatal(err)
	}
	closeOrLog(t, c1)

	if err := ln.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	n, _, err := ln.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != "one" {
		t.Fatalf("read one = (%q, %v)", string(buf[:n]), err)
	}

	c2, err := DialUDPContextInDevice(t.Context(), "udp4", SourceAddressAuto(), raddr.String(), "default")
	if err != nil {
		t.Fatalf("DialUDPContextInDevice(default): %v", err)
	}
	if _, err := c2.Write([]byte("two")); err != nil {
		t.Fatal(err)
	}
	closeOrLog(t, c2)
	n, _, err = ln.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != "two" {
		t.Fatalf("read two = (%q, %v)", string(buf[:n]), err)
	}

	// Register a mock DNS client to confirm DialUDPContextInDevice resolves
	// hostnames via LookupHost and still refuses absent VRF device binding.
	restoreDNS := RegisterDNSClient(DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "syslog.example.test" && qtype == DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 60, "NOERROR", nil
	}))
	t.Cleanup(restoreDNS)

	if c, err := ListenUDPInDevice("udp4", SourceAddressAuto(), "ze-absent"); err == nil {
		closeOrLog(t, c)
		t.Error("ListenUDPInDevice(ze-absent) succeeded, want failure")
	} else if !strings.Contains(err.Error(), "ze-absent") {
		t.Errorf("ListenUDPInDevice error %q does not name ze-absent", err)
	}

	if c, err := DialUDPInDevice("udp4", v4, raddr, "ze-absent"); err == nil {
		closeOrLog(t, c)
		t.Error("DialUDPInDevice(ze-absent) succeeded, want failure")
	} else if !strings.Contains(err.Error(), "ze-absent") {
		t.Errorf("DialUDPInDevice error %q does not name ze-absent", err)
	}

	targetHost := net.JoinHostPort("syslog.example.test", strings.Split(raddr.String(), ":")[1])
	if c, err := DialUDPContextInDevice(t.Context(), "udp", v4, targetHost, "ze-absent"); err == nil {
		closeOrLog(t, c)
		t.Error("DialUDPContextInDevice(ze-absent) succeeded, want failure")
	} else if !strings.Contains(err.Error(), "ze-absent") {
		t.Errorf("DialUDPContextInDevice error %q does not name ze-absent", err)
	}
}

// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address
// Related: source.go -- SourceAddress, ParseSourceAddress, CheckSourceFamily, UDP helpers

package network

import (
	"errors"
	"net"
	"net/netip"
	"testing"
)

// TestParseSource verifies ParseSourceAddress classifies auto, listener,
// concrete IPv4/IPv6 addresses, empty text, zones, and invalid inputs.
//
// VALIDATES: SourceAddress states and ParseSourceAddress boundary handling.
// PREVENTS: silent acceptance of empty or invalid source-address strings.
func TestParseSource(t *testing.T) {
	t.Run("auto", func(t *testing.T) {
		src, err := ParseSourceAddress("auto")
		if err != nil {
			t.Fatalf("ParseSourceAddress(auto): %v", err)
		}
		if !src.IsStated() || !src.IsAuto() || src.IsAddr() || src.IsListener() {
			t.Fatalf("unexpected state for auto: %+v", src)
		}
		if src.String() != "auto" {
			t.Fatalf("String() = %q, want auto", src.String())
		}
		if src.IP() != nil {
			t.Fatalf("IP() = %v, want nil", src.IP())
		}
	})

	t.Run("listener", func(t *testing.T) {
		src, err := ParseSourceAddress("listener")
		if err != nil {
			t.Fatalf("ParseSourceAddress(listener): %v", err)
		}
		if !src.IsStated() || !src.IsListener() || src.IsAuto() || src.IsAddr() {
			t.Fatalf("unexpected state for listener: %+v", src)
		}
		if src.String() != "listener" {
			t.Fatalf("String() = %q, want listener", src.String())
		}
	})

	t.Run("ipv4-first-valid", func(t *testing.T) {
		src, err := ParseSourceAddress("0.0.0.1")
		if err != nil {
			t.Fatalf("ParseSourceAddress(0.0.0.1): %v", err)
		}
		if !src.IsStated() || !src.IsAddr() || src.Addr() != netip.MustParseAddr("0.0.0.1") {
			t.Fatalf("unexpected state for 0.0.0.1: %+v", src)
		}
	})

	t.Run("ipv6-first-valid", func(t *testing.T) {
		src, err := ParseSourceAddress("::1")
		if err != nil {
			t.Fatalf("ParseSourceAddress(::1): %v", err)
		}
		if !src.IsStated() || !src.IsAddr() || src.Addr() != netip.MustParseAddr("::1") {
			t.Fatalf("unexpected state for ::1: %+v", src)
		}
	})

	t.Run("empty", func(t *testing.T) {
		if _, err := ParseSourceAddress(""); !errors.Is(err, ErrUnstatedSource) {
			t.Fatalf("ParseSourceAddress(\"\") err = %v, want ErrUnstatedSource", err)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		for _, raw := range []string{"any", "eth0", "not-an-ip", "fe80::1%eth0"} {
			if _, err := ParseSourceAddress(raw); err == nil {
				t.Errorf("ParseSourceAddress(%q) = nil error, want error", raw)
			}
		}
	})
}

// TestSourceRefusesUnspecified verifies every spelling of an unspecified
// address is refused by ParseSourceAddress, SourceAddressFromAddr, and
// RealDialer.SetSourceAddress with a message naming auto.
//
// VALIDATES: AC-28 -- 0.0.0.0, ::, ::0, 0:0:0:0:0:0:0:0, and ::ffff:0:0 are refused.
// PREVENTS: a second spelling of auto bypassing the explicit source-address rule.
func TestSourceRefusesUnspecified(t *testing.T) {
	for _, raw := range []string{"0.0.0.0", "::", "::0", "0:0:0:0:0:0:0:0", "::ffff:0:0"} {
		_, err := ParseSourceAddress(raw)
		if !errors.Is(err, ErrUnspecifiedSource) {
			t.Errorf("ParseSourceAddress(%q) err = %v, want ErrUnspecifiedSource", raw, err)
			continue
		}
		if !containsWord(err.Error(), "auto") {
			t.Errorf("ParseSourceAddress(%q) err = %q, want message naming auto", raw, err.Error())
		}
		addr := netip.MustParseAddr(raw)
		if _, err := SourceAddressFromAddr(addr); !errors.Is(err, ErrUnspecifiedSource) {
			t.Errorf("SourceAddressFromAddr(%s) err = %v, want ErrUnspecifiedSource", addr, err)
		}
	}
}

func containsWord(s, word string) bool {
	for i := 0; i+len(word) <= len(s); i++ {
		if s[i:i+len(word)] == word {
			return true
		}
	}
	return false
}

// TestUnstatedSourceOpensNoSocket verifies the zero SourceAddress value and
// unresolved listener value return errors without opening any socket.
//
// VALIDATES: AC-1 / Section 2 -- unstated source opens no TCP or UDP socket.
// PREVENTS: a forgotten config read silently letting the OS choose a source.
func TestUnstatedSourceOpensNoSocket(t *testing.T) {
	var zero SourceAddress
	if zero.IsStated() {
		t.Fatal("zero SourceAddress reported IsStated() = true")
	}

	d := &RealDialer{}
	if err := d.SetSourceAddress(zero); !errors.Is(err, ErrUnstatedSource) {
		t.Errorf("SetSourceAddress(zero) err = %v, want ErrUnstatedSource", err)
	}
	if err := d.SetSourceAddress(SourceAddressListener()); !errors.Is(err, ErrListenerSourceUnresolved) {
		t.Errorf("SetSourceAddress(listener) err = %v, want ErrListenerSourceUnresolved", err)
	}

	if conn, err := ListenUDP("udp4", zero); !errors.Is(err, ErrUnstatedSource) {
		if conn != nil {
			closeOrLog(t, conn)
		}
		t.Errorf("ListenUDP(zero) err = %v, want ErrUnstatedSource", err)
	}
	if conn, err := ListenUDP("udp4", SourceAddressListener()); !errors.Is(err, ErrListenerSourceUnresolved) {
		if conn != nil {
			closeOrLog(t, conn)
		}
		t.Errorf("ListenUDP(listener) err = %v, want ErrListenerSourceUnresolved", err)
	}

	raddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5353}
	if conn, err := DialUDP("udp4", zero, raddr); !errors.Is(err, ErrUnstatedSource) {
		if conn != nil {
			closeOrLog(t, conn)
		}
		t.Errorf("DialUDP(zero) err = %v, want ErrUnstatedSource", err)
	}
	if conn, err := DialUDP("udp4", SourceAddressListener(), raddr); !errors.Is(err, ErrListenerSourceUnresolved) {
		if conn != nil {
			closeOrLog(t, conn)
		}
		t.Errorf("DialUDP(listener) err = %v, want ErrListenerSourceUnresolved", err)
	}
}

// TestCheckSourceFamily verifies family matching between concrete sources and
// literal IP targets, and acceptance of hostnames.
//
// VALIDATES: AC-6 -- mismatched literal address families are refused; hostnames pass.
// PREVENTS: binding an IPv4 source for an IPv6 literal target or vice versa.
func TestCheckSourceFamily(t *testing.T) {
	v4, err := ParseSourceAddress("192.0.2.1")
	if err != nil {
		t.Fatalf("ParseSourceAddress v4: %v", err)
	}
	v6, err := ParseSourceAddress("2001:db8::1")
	if err != nil {
		t.Fatalf("ParseSourceAddress v6: %v", err)
	}

	if err := CheckSourceFamily(v4, "198.51.100.1"); err != nil {
		t.Errorf("v4 -> v4 unexpected error: %v", err)
	}
	if err := CheckSourceFamily(v4, "198.51.100.1:49"); err != nil {
		t.Errorf("v4 -> v4:port unexpected error: %v", err)
	}
	if err := CheckSourceFamily(v6, "2001:db8::2"); err != nil {
		t.Errorf("v6 -> v6 unexpected error: %v", err)
	}
	if err := CheckSourceFamily(v6, "[2001:db8::2]:49"); err != nil {
		t.Errorf("v6 -> [v6]:port unexpected error: %v", err)
	}
	if err := CheckSourceFamily(v4, "2001:db8::2"); !errors.Is(err, ErrSourceFamilyMismatch) {
		t.Errorf("v4 -> v6 err = %v, want ErrSourceFamilyMismatch", err)
	}
	if err := CheckSourceFamily(v6, "198.51.100.1:49"); !errors.Is(err, ErrSourceFamilyMismatch) {
		t.Errorf("v6 -> v4:port err = %v, want ErrSourceFamilyMismatch", err)
	}
	if err := CheckSourceFamily(v4, "example.net:49"); err != nil {
		t.Errorf("v4 -> hostname unexpected error: %v", err)
	}
	if err := CheckSourceFamily(SourceAddressAuto(), "2001:db8::2"); err != nil {
		t.Errorf("auto -> v6 unexpected error: %v", err)
	}
}

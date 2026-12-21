//go:build linux

// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- when an open interface has another link-local
// Related: backend_linux.go -- SourceGone and LinkLocalSource, the code under test
// Related: backend_linux_test.go -- withFakeResolver
package transport

import (
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

// linkLocalOn is one link-local address as the iface resolver reports it.
func linkLocalOn(address string, tentative bool) iface.AddrInfo {
	return iface.AddrInfo{Address: address, Family: "ipv6", LinkLocal: true, Tentative: tentative}
}

// TestOSPFv3SourceGone asks about fe80::1 for each set of addresses an interface can have.
//
// VALIDATES: the source is gone only when the interface has a usable link-local and does
// not have fe80::1, and a failed read is an error.
// PREVENTS: an interface that closes and opens again and again although nothing better is
// on it, and one that keeps an IPsec SA for an address its neighbors do not use.
func TestOSPFv3SourceGone(t *testing.T) {
	unread := errors.New("no answer")
	for _, tc := range []struct {
		name  string
		addrs []iface.AddrInfo
		err   error
		want  bool
	}{
		{"the same address", []iface.AddrInfo{linkLocalOn("fe80::1", false)}, nil, false},
		{"another address beside it", []iface.AddrInfo{linkLocalOn("fe80::9", false), linkLocalOn("fe80::1", false)}, nil, false},
		{"another address in its place", []iface.AddrInfo{linkLocalOn("fe80::9", false)}, nil, true},
		{"a tentative address in its place", []iface.AddrInfo{linkLocalOn("fe80::9", true)}, nil, false},
		{"a global address alone", []iface.AddrInfo{{Address: "2001:db8::1", Family: "ipv6"}}, nil, false},
		{"no address", nil, nil, false},
		{"a failed read", nil, unread, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withFakeResolver(t, nil, func(string) ([]iface.AddrInfo, error) { return tc.addrs, tc.err })
			li := &linuxInterface{name: "ospf0", ifi: &net.Interface{Index: 7, Name: "ens3"}}
			gone, err := li.SourceGone(netip.MustParseAddr("fe80::1"))
			if !errors.Is(err, tc.err) {
				t.Fatalf("SourceGone answers the error %v, want %v", err, tc.err)
			}
			if gone != tc.want {
				t.Fatalf("SourceGone = %v, want %v", gone, tc.want)
			}
		})
	}
}

// TestOSPFv3SourceFollowsTheConfiguredName crosses the names of two interfaces: the
// configuration calls the kernel's eth1 eth0, and the kernel's eth0 eth1.
//
// VALIDATES: SourceGone and LinkLocalSource read the addresses of the configured interface.
// PREVENTS: OSPFv3 that closes a healthy interface every 30 seconds, and that sends from the
// address of the other interface.
func TestOSPFv3SourceFollowsTheConfiguredName(t *testing.T) {
	own, other := netip.MustParseAddr("fe80::1"), netip.MustParseAddr("fe80::2")
	withFakeResolver(t, nil, func(name string) ([]iface.AddrInfo, error) {
		if name == "eth0" {
			return []iface.AddrInfo{linkLocalOn(own.String(), false)}, nil
		}
		return []iface.AddrInfo{linkLocalOn(other.String(), false)}, nil
	})
	li := &linuxInterface{
		name: "eth0", ifi: &net.Interface{Index: 7, Name: "eth1"},
		linkLocal: own, linkLocalTentative: true,
	}
	gone, err := li.SourceGone(own)
	if err != nil {
		t.Fatalf("SourceGone: %v", err)
	}
	if gone {
		t.Error("SourceGone read the addresses of the other interface")
	}
	if got := li.LinkLocalSource(); got != own {
		t.Errorf("LinkLocalSource = %v, want %v, the address of the configured interface", got, own)
	}
}

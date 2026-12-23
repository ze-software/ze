// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the default route of a session in a named network instance
// Related: native_ppp_model_linux_test.go -- the byte models of the other PPP requests

//go:build linux

package ifacenetlink

import (
	"maps"
	"net/netip"
	"slices"
	"testing"

	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// TestNativePPPRouteNamesTable compares the route write of a session in an instance with
// that of a session in the default instance.
//
// VALIDATES: spec-vrf-3-linux-instances step 5 -- the write names the table of the instance
// in RTA_TABLE, and the owner attribute stays the last one, where the kernel wants it.
// PREVENTS: the default route of the uplink of an instance in the main table, and a write
// that the owner guard of the kernel refuses.
// MUTATION: remove RTA_TABLE from nativePPPTableRouteRequest, or append it after the owner,
// or leave the main table in the header, and it is red.
func TestNativePPPRouteNamesTable(t *testing.T) {
	const table = 1001
	for _, pair := range []struct{ destination, gateway string }{
		{"0.0.0.0/0", "198.51.100.2"},
		{"::/0", "fe80::2"},
		{"0.0.0.0/0", ""},
	} {
		for _, kind := range []int{unix.RTM_NEWROUTE, unix.RTM_DELROUTE} {
			destination := netip.MustParsePrefix(pair.destination)
			var gateway netip.Addr
			if pair.gateway != "" {
				gateway = netip.MustParseAddr(pair.gateway)
			}
			plain := nativePPPRouteRequest(kind, 37, destination, gateway, 19, rtproto.Iface).Serialize()
			plainHeader := plain[unix.SizeofNlMsghdr:]
			wanted := nativePPPModelAttributes(t, plainHeader[unix.SizeofRtMsg:])
			if _, named := wanted[unix.RTA_TABLE]; named {
				t.Fatalf("kind %d %s: a write of the main table has RTA_TABLE", kind, destination)
			}

			wire := nativePPPTableRouteRequest(kind, 37, destination, gateway, 19, rtproto.Iface, table).Serialize()
			header := wire[unix.SizeofNlMsghdr:]
			if header[4] != unix.RT_TABLE_UNSPEC {
				t.Fatalf("kind %d %s: the header names table %d beside RTA_TABLE", kind, destination, header[4])
			}
			nativePPPModelOwnerLast(t, wire, nativePPPRouteOwnerAttribute)
			attributes := nativePPPModelAttributes(t, header[unix.SizeofRtMsg:])
			encoded, named := attributes[unix.RTA_TABLE]
			if !named {
				t.Fatalf("kind %d %s: no RTA_TABLE", kind, destination)
			}
			if got := nl.NativeEndian().Uint32(encoded); got != table {
				t.Fatalf("kind %d %s: RTA_TABLE is %d, want %d", kind, destination, got, table)
			}
			delete(attributes, unix.RTA_TABLE)
			if !maps.EqualFunc(attributes, wanted, slices.Equal[[]byte]) {
				t.Fatalf("kind %d %s: the other attributes are %v, want %v", kind, destination, attributes, wanted)
			}
		}
	}
}

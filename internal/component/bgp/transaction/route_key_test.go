package transaction

import (
	"encoding/hex"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// testWireNLRI creates an NLRI with no path identifier from its octets in hex.
func testWireNLRI(t *testing.T, fam family.Family, octets string) nlri.NLRI {
	t.Helper()
	data, err := hex.DecodeString(octets)
	if err != nil {
		t.Fatalf("octets %q: %v", octets, err)
	}
	n, err := nlri.NewWireNLRI(fam, data, false)
	if err != nil {
		t.Fatalf("NewWireNLRI %q: %v", octets, err)
	}
	return n
}

// TestTransaction_LabelNamesNoOtherRoute announces one prefix with two MPLS
// labels, then withdraws it with a third label field.
//
// VALIDATES: the label is not part of the route for labeled unicast and for MPLS
// VPN. The later line replaces the earlier one, and a withdrawal that names
// another label stack cancels it.
// PREVENTS: a commit that holds two routes for one prefix, and a withdrawal that
// leaves the announcement because it was typed with another label.
func TestTransaction_LabelNamesNoOtherRoute(t *testing.T) {
	// The octets are: length in bits, labels 100 (000641) and 200 (000c81), or
	// both as a stack, the RD of the VPN route, then 10.0.0.0/24.
	tests := []struct {
		name                  string
		family                family.Family
		first, later, stacked string
	}{
		{
			name:    "labeled unicast",
			family:  family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel},
			first:   "30" + "000641" + "0a0000",
			later:   "30" + "000c81" + "0a0000",
			stacked: "48" + "000640" + "000c81" + "0a0000",
		},
		{
			name:    "vpn",
			family:  family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN},
			first:   "70" + "000641" + "0000fde800000001" + "0a0000",
			later:   "70" + "000c81" + "0000fde800000001" + "0a0000",
			stacked: "88" + "000640" + "000c81" + "0000fde800000001" + "0a0000",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := NewTransaction("labels", allPeers)
			firstHop := netip.MustParseAddr("192.0.2.1")
			laterHop := netip.MustParseAddr("192.0.2.2")
			later := testWireNLRI(t, tt.family, tt.later)

			mustAnnounce(t, tx, testPath(testWireNLRI(t, tt.family, tt.first), firstHop))
			mustAnnounce(t, tx, testPath(later, laterHop))
			routes := heldRoutes(tx)
			if len(routes) != 1 || tx.Count() != 1 {
				t.Fatalf("got %d routes, count %d, want the later one alone", len(routes), tx.Count())
			}
			if routes[0].nlri != later || routes[0].nextHop != laterHop {
				t.Errorf("held %x via %v, want %s via %v",
					routes[0].nlri.Bytes(), routes[0].nextHop, tt.later, laterHop)
			}

			mustWithdraw(t, tx, testWireNLRI(t, tt.family, tt.stacked))
			if tx.Count() != 0 || tx.WithdrawalCount() != 1 {
				t.Errorf("got %d routes and %d withdrawals, want 0 and 1", tx.Count(), tx.WithdrawalCount())
			}
		})
	}
}

// TestTransaction_RDSeparatesVPNRoutes announces one prefix under two route
// distinguishers.
//
// VALIDATES: the RD is part of the VPN route. Both are held, a new label for one
// replaces that one alone, and the withdrawal of one keeps the other.
// PREVENTS: a VPN route replaced or withdrawn by the same prefix of another VPN.
func TestTransaction_RDSeparatesVPNRoutes(t *testing.T) {
	vpn := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	hop := netip.MustParseAddr("192.0.2.1")
	red := testWireNLRI(t, vpn, "70"+"000641"+"0000fde800000001"+"0a0000")
	blue := testWireNLRI(t, vpn, "70"+"000641"+"0000fde800000002"+"0a0000")
	redLater := testWireNLRI(t, vpn, "70"+"000c81"+"0000fde800000001"+"0a0000")

	tx := NewTransaction("vpn", allPeers)
	mustAnnounce(t, tx, testPath(red, hop))
	mustAnnounce(t, tx, testPath(blue, hop))
	if tx.Count() != 2 {
		t.Fatalf("got %d routes, want one for each RD", tx.Count())
	}

	mustAnnounce(t, tx, testPath(redLater, hop))
	routes := heldRoutes(tx)
	if len(routes) != 2 {
		t.Fatalf("got %d routes after the new label, want 2", len(routes))
	}
	if routes[0].nlri != blue || routes[1].nlri != redLater {
		t.Errorf("held %x and %x, want the second RD and the new label of the first",
			routes[0].nlri.Bytes(), routes[1].nlri.Bytes())
	}

	mustWithdraw(t, tx, red)
	routes = heldRoutes(tx)
	if len(routes) != 1 {
		t.Fatalf("got %d routes after the withdrawal, want 1", len(routes))
	}
	if routes[0].nlri != blue {
		t.Errorf("held %x, want the route of the second RD", routes[0].nlri.Bytes())
	}
}

// TestTransaction_HostBitsNameNoOtherRoute announces a prefix with bits set past
// its length, then the prefix itself.
//
// VALIDATES: both are one route, and the later one is held. The other half of
// the covering prefix, which differs in a bit the length counts, stays a second
// route.
// PREVENTS: a commit that holds two routes where the peer keeps one.
func TestTransaction_HostBitsNameNoOtherRoute(t *testing.T) {
	// The host bits are in the last octet each prefix writes. A bit in a later
	// octet is never written, so it would prove nothing here.
	inet := func(fam family.Family, prefix string) nlri.NLRI {
		return nlri.NewINET(fam, netip.MustParsePrefix(prefix), 0, false)
	}
	labeled := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	tests := []struct {
		name                     string
		hostBits, network, other nlri.NLRI
	}{
		{
			name:     "IPv4",
			hostBits: inet(family.IPv4Unicast, "10.0.0.1/25"),
			network:  inet(family.IPv4Unicast, "10.0.0.0/25"),
			other:    inet(family.IPv4Unicast, "10.0.0.128/25"),
		},
		{
			name:     "IPv6",
			hostBits: inet(family.IPv6Unicast, "2001:db8:4000::/33"),
			network:  inet(family.IPv6Unicast, "2001:db8::/33"),
			other:    inet(family.IPv6Unicast, "2001:db8:8000::/33"),
		},
		{
			name:     "labeled unicast",
			hostBits: testWireNLRI(t, labeled, "31"+"000641"+"0a000001"),
			network:  testWireNLRI(t, labeled, "31"+"000641"+"0a000000"),
			other:    testWireNLRI(t, labeled, "31"+"000641"+"0a000080"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hop := netip.MustParseAddr("192.0.2.1")
			tx := NewTransaction("bits", allPeers)
			mustAnnounce(t, tx, testPath(tt.hostBits, hop))
			mustAnnounce(t, tx, testPath(tt.network, hop))
			routes := heldRoutes(tx)
			if len(routes) != 1 || tx.Count() != 1 {
				t.Fatalf("got %d routes, count %d, want 1", len(routes), tx.Count())
			}
			if routes[0].nlri != tt.network {
				t.Errorf("held %x, want the later line's %x", routes[0].nlri.Bytes(), tt.network.Bytes())
			}

			mustAnnounce(t, tx, testPath(tt.other, hop))
			if tx.Count() != 2 {
				t.Errorf("got %d routes, want a second one for the other prefix", tx.Count())
			}
		})
	}
}

// TestTransaction_RouteOfAFamilyWithNoPrefixKey holds routes of families that
// registered no prefix key, and one a registered key cannot read.
//
// VALIDATES: such a route is identified by its family and all of its octets, also
// past the scratch buffer a key is written to. The same octets replace and
// cancel, and a different last octet or family is another route.
// PREVENTS: a commit that drops a route, or fails, for a family that needs no
// key of its own.
func TestTransaction_RouteOfAFamilyWithNoPrefixKey(t *testing.T) {
	long := strings.Repeat("ab", nlrisplit.PrefixKeyScratchSize+8)
	tests := []struct {
		name   string
		family family.Family
		octets string
	}{
		{"link-state", family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}, long},
		{"mvpn", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMVPN}, long},
		{"family nothing registered", family.Family{AFI: 9999, SAFI: 241}, long},
		// The labels never reach the bottom of the stack, so the labeled key
		// answers an error.
		{"unreadable label stack", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}, "38" + "000640" + "0a0000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hop := netip.MustParseAddr("192.0.2.1")
			first := testWireNLRI(t, tt.family, tt.octets+"00")
			again := testWireNLRI(t, tt.family, tt.octets+"00")
			second := testWireNLRI(t, tt.family, tt.octets+"02")
			elsewhere := testWireNLRI(t, family.Family{AFI: 9999, SAFI: 242}, tt.octets+"00")

			tx := NewTransaction("opaque", allPeers)
			mustAnnounce(t, tx, testPath(first, hop))
			mustAnnounce(t, tx, testPath(second, hop))
			mustAnnounce(t, tx, testPath(elsewhere, hop))
			if tx.Count() != 3 {
				t.Fatalf("got %d routes, want 3", tx.Count())
			}
			mustAnnounce(t, tx, testPath(again, hop))
			if tx.Count() != 3 {
				t.Fatalf("got %d routes after the same octets again, want 3", tx.Count())
			}
			mustWithdraw(t, tx, first)
			routes := heldRoutes(tx)
			if len(routes) != 2 {
				t.Fatalf("got %d routes after the withdrawal, want 2", len(routes))
			}
			if routes[0].nlri != second || routes[1].nlri != elsewhere {
				t.Errorf("the withdrawal took another route: held %x and %x",
					routes[0].nlri.Bytes(), routes[1].nlri.Bytes())
			}
		})
	}
}

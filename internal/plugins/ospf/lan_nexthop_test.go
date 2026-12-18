// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- the next hop on a broadcast or NBMA link.
// Related: afstrategy_v6.go -- v6NextHop.TransitNextHop, which answers for a router on a LAN.
// Related: gr_helper_nexthop_test.go -- helpedEngine, the engine and Loc-RIB these tests run on.
//
// VALIDATES: RFC 5340 Section 4.8.2 on the routes Ze installs. On a LAN where neither Ze nor X
// is the Designated Router or the Backup, the route to a prefix of X goes to X itself, for IPv6
// and for IPv4 over OSPFv3: from X's Hello while X is 2-Way, and from X's Link-LSA when Ze has
// no such neighbor.
// PREVENTS: every route through X missing, with no log line, on an OSPFv3 broadcast or NBMA LAN.
package ospf

import (
	"net/netip"
	"testing"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

const lanDRID = 31 // the Designated Router's Interface ID, which names the Network-LSA

// lanDR is the Designated Router of the LAN. It is neither this router nor X (helpedPeer).
var lanDR = types.RouterID{192, 0, 2, 9}

// installLAN installs what the Designated Router flooded: the Router-LSAs of the three routers,
// each with its link to the LAN, the Network-LSA that lists them, and X's prefix.
func installLAN(t *testing.T, e *engine, prefix string) {
	t.Helper()
	opts := ospfv3types.OptV6 | ospfv3types.OptR
	var attached []ospfv3types.RouterID
	for _, r := range []struct {
		id      types.RouterID
		ifaceID ospfv3types.InterfaceID
	}{{helpedSelf, helpedLocalID}, {lanDR, lanDRID}, {helpedPeer, helpedRemoteID}} {
		attached = append(attached, ospfv3types.RouterID(r.id))
		installHelpedLSA(t, e, v6SelfLSA(ospfv3packet.LSA{
			Header: v6OriginHeader(ospfv3types.LSTypeRouter, ospfv3types.LinkStateID{}, r.id, types.InitialSequenceNumber, false),
			Router: &ospfv3packet.RouterLSA{Options: opts, Links: []ospfv3packet.RouterLink{{
				Type: ospfv3packet.RouterLinkTypeTransit, Metric: 10, InterfaceID: r.ifaceID,
				NeighborInterfaceID: lanDRID, NeighborRouterID: ospfv3types.RouterID(lanDR),
			}}},
		}))
	}
	installHelpedLSA(t, e, v6SelfLSA(ospfv3packet.LSA{
		Header:  v6OriginHeader(ospfv3types.LSTypeNetwork, ospfv3types.LinkStateID(v6SummaryLSID(lanDRID)), lanDR, types.InitialSequenceNumber, false),
		Network: &ospfv3packet.NetworkLSA{Options: opts, AttachedRouters: attached},
	}))
	installV6IntraPrefix(t, e.lsdb, types.BackboneArea, helpedPeer, prefix)
}

// receiveLANLinkLSA delivers X's Link-LSA, which the Designated Router passes on. An IPv4
// address takes the first 32 bits of the link-local field (RFC 5838 Section 2.5).
func receiveLANLinkLSA(t *testing.T, e *engine, l helpedLink, addr netip.Addr) {
	t.Helper()
	var field [16]byte
	copy(field[:], addr.AsSlice())
	drAddr := netip.MustParseAddr("fe80::9")
	e.lsdb.SetTopology(func() []ospflsdb.InterfaceInfo {
		return []ospflsdb.InterfaceInfo{{
			Name: l.name, AreaID: types.BackboneArea, NetworkType: l.network, State: "dr-other",
			RouterID: helpedSelf, InterfaceID: helpedLocalID, IsV6: true, DR: lanDR,
			Neighbors: []ospflsdb.NeighborInfo{{RouterID: lanDR, Address: drAddr, State: ospflsdb.NeighborStateFull, InterfaceID: lanDRID}},
		}}
	})
	lsa := v6SelfLSA(ospfv3packet.LSA{
		Header: v6OriginHeader(ospfv3types.LSTypeLink, ospfv3types.LinkStateID(v6SummaryLSID(helpedRemoteID)), helpedPeer, types.InitialSequenceNumber, false),
		Link:   &ospfv3packet.LinkLSA{Options: ospfv3types.OptV6 | ospfv3types.OptR, LinkLocalAddr: field},
	})
	if reason := e.lsdb.ReceiveUpdate(ospflsdb.ReceiveInput{
		Interface: l.name, AreaID: types.BackboneArea, RouterID: lanDR, Src: drAddr,
		Update: packet.LSUpdate{LSAs: []packet.LSA{lsa}},
	}); reason != "" {
		t.Fatalf("Link-LSA receive: %s", reason)
	}
	if _, ok := e.lsdb.LookupLinkLSA(l.name, v6LinkKey(helpedPeer, helpedRemoteID)); !ok {
		t.Fatal("X's Link-LSA is not in the database; the setup is void")
	}
}

// lanFamilies are the two kinds of route an OSPFv3 instance computes.
var lanFamilies = []struct {
	name    string
	af      addressFamily
	prefix  string
	nextHop netip.Addr // X's address on the LAN
}{
	{name: "IPv6", af: afIPv6Unicast, prefix: "2001:db8:100::/64", nextHop: netip.MustParseAddr("fe80::2")},
	{name: "IPv4 over OSPFv3", af: afIPv4Unicast, prefix: "203.0.113.0/24", nextHop: netip.MustParseAddr("172.30.0.3")},
}

// TestLANRoutersReachEachOtherWithoutTheDR runs SPF over a LAN of three routers, of which the
// third is the Designated Router, in each state the neighbor table can hold X.
func TestLANRoutersReachEachOtherWithoutTheDR(t *testing.T) {
	for _, tc := range []struct {
		name    string
		network string
		hello   bool // X sent a Hello
		twoWay  bool // and it lists Ze
		state   string
		linkLSA bool
		route   bool
	}{
		{name: "broadcast, 2-Way", network: types.NetworkBroadcast, hello: true, twoWay: true, state: "2-way", linkLSA: true, route: true},
		{name: "NBMA, 2-Way", network: types.NetworkNBMA, hello: true, twoWay: true, state: "2-way", linkLSA: true, route: true},
		{name: "NBMA, no Hello between them", network: types.NetworkNBMA, linkLSA: true, route: true},
		{name: "broadcast, X restarts", network: types.NetworkBroadcast, hello: true, state: "init", linkLSA: true, route: true},
		{name: "NBMA, no Hello and no Link-LSA", network: types.NetworkNBMA},
		{name: "broadcast, X restarts, no Link-LSA", network: types.NetworkBroadcast, hello: true, state: "init"},
	} {
		for _, fam := range lanFamilies {
			t.Run(tc.name+", "+fam.name, func(t *testing.T) {
				link := helpedLink{name: "eth12", network: tc.network, peerAddr: netip.MustParseAddr("fe80::2")}
				e, loc := helpedEngine(t, true, fam.af, false)
				e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
					Name: link.name, AreaID: types.BackboneArea, RouterID: helpedSelf, NetworkType: link.network,
					InterfaceID: helpedLocalID, Options: types.OptionE, DeadInterval: 40, InterfaceMTU: 1500, LocalDR: lanDR,
				})
				if tc.hello {
					if reason := e.neighbors.Hello(link.hello(tc.twoWay, helpedRemoteID)); reason != "" {
						t.Fatalf("Hello: %s", reason)
					}
				}
				if got := link.state(e); got != tc.state {
					t.Fatalf("X is %q, want %q; the setup is void", got, tc.state)
				}
				installLAN(t, e, fam.prefix)
				if tc.linkLSA {
					receiveLANLinkLSA(t, e, link, fam.nextHop)
				}

				e.spf.Run()
				best, ok := loc.Best(e.installFamily(), netip.MustParsePrefix(fam.prefix))
				if ok != tc.route {
					t.Fatalf("route to X's prefix = %v (via %s), want %v", ok, best.NextHop, tc.route)
				}
				if !ok {
					return
				}
				if best.NextHop != fam.nextHop || best.Interface != link.name {
					t.Fatalf("route via %s on %q, want %s on %q", best.NextHop, best.Interface, fam.nextHop, link.name)
				}
			})
		}
	}
}

// TestLANNeighborNeedsNoLinkLSAForIPv6 takes the next hop from X's Hello. X is 2-Way and its
// Link-LSA has not arrived, so nothing else names the address.
func TestLANNeighborNeedsNoLinkLSAForIPv6(t *testing.T) {
	link := helpedLink{name: "eth12", network: types.NetworkBroadcast, peerAddr: netip.MustParseAddr("fe80::2")}
	e, loc := helpedEngine(t, true, afIPv6Unicast, false)
	e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
		Name: link.name, AreaID: types.BackboneArea, RouterID: helpedSelf, NetworkType: link.network,
		InterfaceID: helpedLocalID, Options: types.OptionE, DeadInterval: 40, InterfaceMTU: 1500, LocalDR: lanDR,
	})
	if reason := e.neighbors.Hello(link.hello(true, helpedRemoteID)); reason != "" {
		t.Fatalf("Hello: %s", reason)
	}
	if got := link.state(e); got != "2-way" {
		t.Fatalf("X is %q, want 2-way; the setup is void", got)
	}
	installLAN(t, e, "2001:db8:100::/64")

	e.spf.Run()
	best, ok := loc.Best(e.installFamily(), netip.MustParsePrefix("2001:db8:100::/64"))
	if !ok {
		t.Fatal("no route to X's prefix")
	}
	if best.NextHop != link.peerAddr || best.Interface != link.name {
		t.Fatalf("route via %s on %q, want %s on %q", best.NextHop, best.Interface, link.peerAddr, link.name)
	}
}

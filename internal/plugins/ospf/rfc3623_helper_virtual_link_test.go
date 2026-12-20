// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- help over a virtual link.
// Related: virtual_link.go -- virtualNeighbors, the neighbor list both Router-LSAs are built from.
// Related: gr_helper_nexthop_test.go -- helpedLink, the neighbor these tests restart.
//
// VALIDATES: RFC 3623 Section 3 on a virtual link, in OSPFv2 and OSPFv3. While Ze helps the far
// end restart, its backbone Router-LSA keeps the virtual link and its transit area Router-LSA
// keeps bit V, and neither outlives the help.
// PREVENTS: a virtual link that leaves the backbone during the restart of its far end although
// Ze holds a helper session for it.
package ospf

import (
	"net/netip"
	"testing"
	"time"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

var helpedTransit = types.AreaID{0, 0, 0, 1}

// helpedVirtualLink is an engine whose virtual link through helpedTransit is up, with
// helpedPeer Full on it. The test supplies the transit SPF result and originates by itself:
// neither the SPF timer nor the maintenance worker runs.
func helpedVirtualLink(t *testing.T, v6 bool) (*engine, helpedLink) {
	t.Helper()
	installDrainAddressBackend(t) // eth0 holds 192.0.2.1/24 and 2001:db8:1::1/64
	e := grEnableEngine(t, v6, time.Now())
	e.spf.Stop()
	e.retransmitOnce.Do(func() {})
	t.Cleanup(e.shutdown)
	e.neighbors.SetSender(nopNbrSender{})
	e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})

	cfg := defaultOSPFConfig()
	cfg.RouterID = helpedSelf
	cfg.VirtualLinks = []virtualLinkConfig{{TransitArea: helpedTransit, RemoteRouterID: helpedPeer}}
	e.mu.Lock()
	e.cfg = cfg
	e.running["eth0"] = interfaceConfig{
		Name: "eth0", AreaID: helpedTransit, Enabled: true, NetworkType: types.NetworkPointToPoint,
		Cost: 10, HasCost: true,
	}
	e.mu.Unlock()
	e.restoreInterfaceIDs(map[string]uint32{"eth0": 1})
	e.configureVirtualLinks(cfg)

	link := helpedLink{
		name:     virtualLinkName(virtualLinkKey{transit: helpedTransit, neighbor: helpedPeer}),
		network:  types.NetworkVirtual,
		peerAddr: netip.MustParseAddr("192.0.2.2"),
	}
	transitHop := link.peerAddr
	if v6 {
		link.peerAddr = netip.MustParseAddr("2001:db8:2::2")
		transitHop = netip.MustParseAddr("fe80::2")
		// An OSPFv3 virtual link needs the global address each end advertises in the transit area.
		e.originateSelfLSAs()
		installV6IntraPrefix(t, e.lsdb, helpedTransit, helpedPeer, "2001:db8:2::2/128")
	}
	e.onVirtualLinksResolved([]ospfspf.VirtualNeighborResult{{
		TransitArea: helpedTransit, Neighbor: helpedPeer, Reachable: true, Cost: 10,
		Address:  link.peerAddr,
		NextHops: []ospfspf.NextHop{{Addr: transitHop, Interface: "eth0"}},
	}})
	link.reachFull(t, e)
	requireVirtualLink(t, e, v6, "with the adjacency Full", true)
	return e, link
}

// requireVirtualLink originates, then fails unless the virtual link in the backbone Router-LSA
// and bit V in the transit area's are both present, or both absent when want is false.
func requireVirtualLink(t *testing.T, e *engine, v6 bool, when string, want bool) {
	t.Helper()
	e.originateSelfLSAs()
	link := false
	var bitV bool
	if v6 {
		for _, l := range v6DecodeAreaRouter(t, e, types.BackboneArea, helpedSelf).Links {
			if l.Type == ospfv3packet.RouterLinkTypeVirtual && l.NeighborRouterID == ospfv3types.RouterID(helpedPeer) {
				link = true
			}
		}
		bitV = v6DecodeAreaRouter(t, e, helpedTransit, helpedSelf).Flags&ospfv3packet.RouterFlagV != 0
	} else {
		for _, l := range vlDecodeRouter(t, e.lsdb, types.BackboneArea, helpedSelf).Links {
			if l.Type == packet.RouterLinkTypeVirtual && l.LinkID == types.LinkStateID(helpedPeer) {
				link = true
			}
		}
		bitV = vlDecodeRouter(t, e.lsdb, helpedTransit, helpedSelf).Flags&packet.RouterFlagV != 0
	}
	if link != want {
		t.Errorf("%s: virtual link in the backbone Router-LSA = %v, want %v", when, link, want)
	}
	if bitV != want {
		t.Errorf("%s: bit V in the transit area Router-LSA = %v, want %v", when, bitV, want)
	}
}

// TestRFC3623HelperKeepsBitVOverAVirtualLink restarts the far end of a virtual link after its
// Grace-LSA: its first Hello lists no router, then it goes Down.
//
// RFC requirement: RFC3623-3-1 positive -- while Ze helps the neighbor at the far end of a
// virtual link, the Router-LSA Ze originates for the transit area keeps bit V, and the backbone
// one keeps the virtual link, with the adjacency in Init and with it Down, in OSPFv2 and OSPFv3.
func TestRFC3623HelperKeepsBitVOverAVirtualLink(t *testing.T) {
	for _, tc := range grFamilyCases {
		t.Run(tc.name, func(t *testing.T) {
			e, link := helpedVirtualLink(t, tc.v6)

			link.grace(t, e, tc.v6, false)
			link.restart(t, e, helpedRemoteID)
			if got := link.state(e); got != "init" {
				t.Fatalf("after the neighbor's first Hello it is %q, want init", got)
			}
			requireVirtualLink(t, e, tc.v6, "after the neighbor's first Hello", true)

			e.neighbors.NeighborDown(link.name, helpedPeer)
			if got := link.state(e); got != "down" {
				t.Fatalf("after NeighborDown the neighbor is %q, want down", got)
			}
			requireVirtualLink(t, e, tc.v6, "with the neighbor Down", true)
		})
	}
}

// TestRFC3623BitVNeedsTheHelp is the other side: an adjacency that is not Full and that Ze
// does not help keeps nothing.
//
// RFC requirement: RFC3623-3-1 negative -- bit V does not stay for a neighbor Ze does not help:
// when the far end of the virtual link restarts with no Grace-LSA, and when the Grace-LSA is
// flushed while the adjacency is in Init, the transit area Router-LSA has no bit V and the
// backbone one no virtual link, in OSPFv2 and OSPFv3.
func TestRFC3623BitVNeedsTheHelp(t *testing.T) {
	for _, tc := range grFamilyCases {
		t.Run(tc.name+", no Grace-LSA", func(t *testing.T) {
			e, link := helpedVirtualLink(t, tc.v6)
			link.restart(t, e, helpedRemoteID)
			requireVirtualLink(t, e, tc.v6, "after a restart Ze does not help", false)
		})
		t.Run(tc.name+", Grace-LSA flushed", func(t *testing.T) {
			e, link := helpedVirtualLink(t, tc.v6)
			link.grace(t, e, tc.v6, false)
			link.restart(t, e, helpedRemoteID)
			link.grace(t, e, tc.v6, true)
			requireVirtualLink(t, e, tc.v6, "after the flush", false)
		})
	}
}

// TestExternalChangeKeepsTheVirtualLinkHelped covers the strict LSA checking of RFC 3623
// Section 3.2 on a virtual link. It ends the help only for an LSA that "would have been flooded
// to X", and no virtual link carries an AS-external-LSA (RFC 2328 Section 15).
func TestExternalChangeKeepsTheVirtualLinkHelped(t *testing.T) {
	for _, tc := range grFamilyCases {
		t.Run(tc.name, func(t *testing.T) {
			external, router := types.LSTypeASExternal, types.LSTypeRouter
			if tc.v6 {
				external, router = 0x4005, 0x2001
			}
			e, link := helpedVirtualLink(t, tc.v6)
			link.grace(t, e, tc.v6, false)

			e.gr.onContentChange(helpedTransit, external)
			if !e.gr.isHelping(link.name, helpedPeer) {
				t.Fatal("a changed AS-external-LSA ended the help over the virtual link")
			}
			e.gr.onContentChange(types.BackboneArea, router)
			if e.gr.isHelping(link.name, helpedPeer) {
				t.Fatal("a changed backbone Router-LSA did not end the help over the virtual link")
			}
		})
	}
}

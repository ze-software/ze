// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- routes through a neighbor Ze helps restart.
// Related: gr_helper.go -- helpedNeighbor and helpedInterfaces, which answer for the helper session.
//
// VALIDATES: RFC 3623 Section 3 on the routes Ze installs. While Ze helps X restart, an SPF run
// keeps the routes through X, on the same next hop and interface, although X's first Hello after
// the restart took the adjacency out of Full. The end of the help ends that at once.
// PREVENTS: traffic lost for the length of a neighbor's graceful restart on OSPFv3 links and on
// OSPFv2 unnumbered links, and a route sent to the address of a parallel link that is down.
package ospf

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

const (
	helpedLocalID  = 12 // this router's Interface ID (the ifIndex on OSPFv2)
	helpedRemoteID = 21 // the neighbor's
)

var (
	helpedSelf = types.RouterID{10, 0, 0, 1}
	// The neighbor's Router ID sorts above this router's, so it is the DBD master.
	helpedPeer = types.RouterID{172, 16, 0, 2}
)

// helpedEngine is an engine that helps restarting neighbors, with the SPF computer of
// production over a Loc-RIB of its own. cfg.RouterID stays unset, so the engine originates no
// LSA: the Router-LSA each test installs stands for the one Ze keeps while it helps
// (mergeHelpingNeighbors), and for the one it still holds just after the help ended.
func helpedEngine(t *testing.T, v6 bool, af addressFamily, metricsBound bool) (*engine, *locrib.RIB) {
	t.Helper()
	e := grEnableEngine(t, v6, time.Now())
	e.af = af
	if e.srReplayUnsub != nil {
		e.srReplayUnsub()
		e.srReplayUnsub = nil
	}
	e.spf.Stop()
	loc := locrib.NewRIB()
	e.initSPFWithLocRIB(loc)
	t.Cleanup(e.shutdown)
	if metricsBound {
		// As register.go does after newEngine: it replaces the neighbor table.
		e.setMetrics(metrics.NopRegistry{})
	}
	e.neighbors.SetSender(nopNbrSender{})
	e.spf.SetTimers(time.Hour, time.Hour, time.Hour)
	e.spf.SetRoot(helpedSelf)
	e.spf.SetAreas([]types.AreaID{types.BackboneArea})
	return e, loc
}

// helpedLink is one interface of this router with the neighbor on it.
type helpedLink struct {
	name      string
	network   string
	localAddr [4]byte
	peerAddr  netip.Addr // source of the neighbor's Hellos
}

func (l helpedLink) hello(twoWay bool, peerID uint32) ospfneighbor.HelloInput {
	return ospfneighbor.HelloInput{
		InterfaceName: l.name, AreaID: types.BackboneArea, LocalRouterID: helpedSelf, NeighborID: helpedPeer,
		Address: l.peerAddr, InterfaceID: peerID, TwoWay: twoWay, Now: time.Now(),
	}
}

func (l helpedLink) state(e *engine) string {
	snap, _ := e.neighbors.Lookup(l.name, helpedPeer)
	return snap.State
}

// connect configures the link and brings the neighbor to Full on it.
func (l helpedLink) connect(t *testing.T, e *engine) {
	t.Helper()
	cfg := ospfneighbor.InterfaceConfig{
		Name: l.name, AreaID: types.BackboneArea, RouterID: helpedSelf, NetworkType: l.network,
		InterfaceAddress: l.localAddr, InterfaceID: helpedLocalID, Options: types.OptionE,
		DeadInterval: 40, InterfaceMTU: 1500,
	}
	if l.network == types.NetworkBroadcast {
		cfg.LocalDR = helpedPeer
	}
	e.neighbors.ConfigureInterface(cfg)
	l.reachFull(t, e)
}

// reachFull brings the neighbor to Full through the Hello and Database Description exchange.
func (l helpedLink) reachFull(t *testing.T, e *engine) {
	t.Helper()
	if reason := e.neighbors.Hello(l.hello(true, helpedRemoteID)); reason != "" {
		t.Fatalf("%s: Hello: %s", l.name, reason)
	}
	for _, dd := range []packet.DBDesc{
		{InterfaceMTU: 1500, Options: types.OptionE, Flags: packet.DDFlagInit | packet.DDFlagMore | packet.DDFlagMaster, DDSequence: 7},
		{InterfaceMTU: 1500, Options: types.OptionE, Flags: packet.DDFlagMaster, DDSequence: 8},
	} {
		if reason := e.neighbors.HandleDBDesc(l.name, helpedPeer, dd); reason != "" {
			t.Fatalf("%s: Database Description: %s", l.name, reason)
		}
	}
	if got := l.state(e); got != neighborStateFull {
		t.Fatalf("%s: neighbor is %s, want Full", l.name, got)
	}
}

// grace delivers the neighbor's Grace-LSA on the link, or its flush, to the helper's receive
// entry of the address family.
func (l helpedLink) grace(t *testing.T, e *engine, v6, flush bool) {
	t.Helper()
	switch {
	case v6:
		up := v6GraceUpdate(helpedPeer, []byte{0, 1, 0, 4, 0, 0, 0, 120, 0, 2, 0, 1, 1, 0, 0, 0})
		if flush {
			up.LSAs[0].Header.Age = types.LSAge(types.MaxAge)
		}
		e.grInspectV6Update(l.name, up)
	case flush:
		grIdentityFlush(e, l.name, helpedPeer, l.peerAddr, true)
	default:
		grIdentityReceive(e, l.name, helpedPeer, l.peerAddr, true)
	}
	if got := e.gr.isHelping(l.name, helpedPeer); got == flush {
		t.Fatalf("%s: helping = %v after a Grace-LSA with flush = %v", l.name, got, flush)
	}
}

// restart is the neighbor's first Hello after its restart: it lists no router yet.
func (l helpedLink) restart(t *testing.T, e *engine, peerID uint32) {
	t.Helper()
	if reason := e.neighbors.Hello(l.hello(false, peerID)); reason != "" {
		t.Fatalf("%s: Hello after the restart: %s", l.name, reason)
	}
	if got := l.state(e); got == neighborStateFull {
		t.Fatalf("%s: neighbor still Full after a one-way Hello; the setup is void", l.name)
	}
}

func installHelpedLSA(t *testing.T, e *engine, lsa packet.LSA) {
	t.Helper()
	if !e.lsdb.Install(types.BackboneArea, lsa) {
		t.Fatalf("install LSA %+v", lsa.Header)
	}
}

// helpedRouterLinksV4 installs the two OSPFv2 Router-LSAs: one point-to-point link each way
// and the neighbor's stub 203.0.113.0/24.
func helpedRouterLinksV4(t *testing.T, e *engine, local, remote [4]byte) {
	t.Helper()
	installHelpedLSA(t, e, bgplsReachabilityRouter(helpedSelf, helpedP2P(helpedPeer, local)))
	installHelpedLSA(t, e, bgplsReachabilityRouter(helpedPeer, helpedP2P(helpedSelf, remote), helpedStub()))
}

func helpedP2P(to types.RouterID, data [4]byte) packet.RouterLink {
	return packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(to), LinkData: data, Metric: 10}
}

func helpedStub() packet.RouterLink {
	return packet.RouterLink{Type: packet.RouterLinkTypeStub, LinkID: types.LinkStateID{203, 0, 113, 0}, LinkData: [4]byte{255, 255, 255, 0}, Metric: 1}
}

// helpedRouterLinksV6 installs the two OSPFv3 Router-LSAs, joined point-to-point or through a
// transit network whose Designated Router is the neighbor, and the neighbor's prefix.
func helpedRouterLinksV6(t *testing.T, e *engine, transit bool, prefix string) {
	t.Helper()
	opts := ospfv3types.OptV6 | ospfv3types.OptR
	link := func(local, remote uint32, to types.RouterID) ospfv3packet.RouterLink {
		l := ospfv3packet.RouterLink{
			Type: ospfv3packet.RouterLinkTypeP2P, Metric: 10, InterfaceID: ospfv3types.InterfaceID(local),
			NeighborInterfaceID: ospfv3types.InterfaceID(remote), NeighborRouterID: ospfv3types.RouterID(to),
		}
		if transit {
			l.Type = ospfv3packet.RouterLinkTypeTransit
			l.NeighborInterfaceID, l.NeighborRouterID = helpedRemoteID, ospfv3types.RouterID(helpedPeer)
		}
		return l
	}
	router := func(id types.RouterID, l ospfv3packet.RouterLink) {
		installHelpedLSA(t, e, v6SelfLSA(ospfv3packet.LSA{
			Header: v6OriginHeader(ospfv3types.LSTypeRouter, ospfv3types.LinkStateID{}, id, types.InitialSequenceNumber, false),
			Router: &ospfv3packet.RouterLSA{Options: opts, Links: []ospfv3packet.RouterLink{l}},
		}))
	}
	router(helpedSelf, link(helpedLocalID, helpedRemoteID, helpedPeer))
	router(helpedPeer, link(helpedRemoteID, helpedLocalID, helpedSelf))
	if transit {
		installHelpedLSA(t, e, v6SelfLSA(ospfv3packet.LSA{
			Header: v6OriginHeader(ospfv3types.LSTypeNetwork, ospfv3types.LinkStateID(v6SummaryLSID(helpedRemoteID)), helpedPeer, types.InitialSequenceNumber, false),
			Network: &ospfv3packet.NetworkLSA{
				Options: opts, AttachedRouters: []ospfv3types.RouterID{ospfv3types.RouterID(helpedSelf), ospfv3types.RouterID(helpedPeer)},
			},
		}))
	}
	installV6IntraPrefix(t, e.lsdb, types.BackboneArea, helpedPeer, prefix)
}

// helpedLinkLSA delivers the neighbor's Link-LSA, which holds the next hop of an IPv4 address
// family (RFC 5838 Section 2.5).
func helpedLinkLSA(t *testing.T, e *engine, l helpedLink, ipv4 [4]byte) {
	t.Helper()
	e.lsdb.SetTopology(func() []ospflsdb.InterfaceInfo {
		return []ospflsdb.InterfaceInfo{{
			Name: l.name, AreaID: types.BackboneArea, NetworkType: l.network, State: "point-to-point",
			RouterID: helpedSelf, InterfaceID: helpedLocalID, IsV6: true,
			Neighbors: []ospflsdb.NeighborInfo{{RouterID: helpedPeer, Address: l.peerAddr, State: ospflsdb.NeighborStateFull, InterfaceID: helpedRemoteID}},
		}}
	})
	if reason := e.lsdb.ReceiveUpdate(ospflsdb.ReceiveInput{
		Interface: l.name, AreaID: types.BackboneArea, RouterID: helpedPeer, Src: l.peerAddr,
		Update: packet.LSUpdate{LSAs: []packet.LSA{ipv4AFLinkLSA(t, helpedPeer, helpedRemoteID, ipv4)}},
	}); reason != "" {
		t.Fatalf("Link-LSA receive: %s", reason)
	}
}

// TestHelpedNeighborKeepsItsRoutes restarts the neighbor on each kind of link. The numbered link
// takes its next hop from the neighbor's Router-LSA, so only its interface depends on the help.
func TestHelpedNeighborKeepsItsRoutes(t *testing.T) {
	linkLocal := netip.MustParseAddr("fe80::2")
	donor := netip.MustParseAddr("198.51.100.2")
	for _, tc := range []struct {
		name      string
		v6        bool
		af        addressFamily
		link      helpedLink
		lsas      func(t *testing.T, e *engine, l helpedLink)
		prefix    string
		nextHop   netip.Addr
		newPeerID uint32 // Interface ID in the Hello after the restart
		numbered  bool
	}{
		{
			name: "OSPFv2 unnumbered", af: afIPv4Unicast, newPeerID: helpedRemoteID,
			link: helpedLink{name: "eth12", network: types.NetworkPointToPoint, localAddr: [4]byte{198, 51, 100, 1}, peerAddr: donor},
			lsas: func(t *testing.T, e *engine, _ helpedLink) {
				helpedRouterLinksV4(t, e, [4]byte{0, 0, 0, helpedLocalID}, [4]byte{0, 0, 0, helpedRemoteID})
			},
			prefix: "203.0.113.0/24", nextHop: donor,
		},
		{
			name: "OSPFv2 numbered", af: afIPv4Unicast, newPeerID: helpedRemoteID,
			link: helpedLink{name: "eth12", network: types.NetworkPointToPoint, localAddr: [4]byte{10, 111, 0, 2}, peerAddr: netip.MustParseAddr("10.111.0.3")},
			lsas: func(t *testing.T, e *engine, _ helpedLink) {
				helpedRouterLinksV4(t, e, [4]byte{10, 111, 0, 2}, [4]byte{10, 111, 0, 3})
			},
			prefix: "203.0.113.0/24", nextHop: netip.MustParseAddr("10.111.0.3"), numbered: true,
		},
		{
			name: "OSPFv3 point-to-point", v6: true, af: afIPv6Unicast, newPeerID: helpedRemoteID,
			link: helpedLink{name: "eth12", network: types.NetworkPointToPoint, peerAddr: linkLocal},
			lsas: func(t *testing.T, e *engine, _ helpedLink) {
				helpedRouterLinksV6(t, e, false, "2001:db8:100::/64")
			},
			prefix: "2001:db8:100::/64", nextHop: linkLocal,
		},
		{
			name: "OSPFv3 broadcast", v6: true, af: afIPv6Unicast, newPeerID: helpedRemoteID,
			link:   helpedLink{name: "eth12", network: types.NetworkBroadcast, peerAddr: linkLocal},
			lsas:   func(t *testing.T, e *engine, _ helpedLink) { helpedRouterLinksV6(t, e, true, "2001:db8:100::/64") },
			prefix: "2001:db8:100::/64", nextHop: linkLocal,
		},
		{
			// The Hello carries another Interface ID. The Link-LSA Ze holds is the one from
			// before the restart, so it is found by the ID recorded then.
			name: "IPv4 over OSPFv3", v6: true, af: afIPv4Unicast, newPeerID: 99,
			link: helpedLink{name: "eth12", network: types.NetworkPointToPoint, peerAddr: linkLocal},
			lsas: func(t *testing.T, e *engine, l helpedLink) {
				helpedRouterLinksV6(t, e, false, "203.0.113.0/24")
				helpedLinkLSA(t, e, l, [4]byte{172, 30, 0, 3})
			},
			prefix: "203.0.113.0/24", nextHop: netip.MustParseAddr("172.30.0.3"),
		},
	} {
		for _, metricsBound := range []bool{false, true} {
			name := tc.name
			if metricsBound {
				name += ", metrics bound"
			}
			t.Run(name, func(t *testing.T) {
				e, loc := helpedEngine(t, tc.v6, tc.af, metricsBound)
				prefix := netip.MustParsePrefix(tc.prefix)
				// route runs SPF and requires the route at tc.nextHop on iface.
				route := func(when, iface string) {
					t.Helper()
					e.spf.Run()
					best, ok := loc.Best(e.installFamily(), prefix)
					if !ok {
						t.Fatalf("%s: no route to %s", when, prefix)
					}
					if best.NextHop != tc.nextHop || best.Interface != iface {
						t.Fatalf("%s: route via %s on %q, want %s on %q", when, best.NextHop, best.Interface, tc.nextHop, iface)
					}
				}

				tc.link.connect(t, e)
				tc.lsas(t, e, tc.link)
				route("before the restart", tc.link.name)

				tc.link.grace(t, e, tc.v6, false)
				tc.link.restart(t, e, tc.newPeerID)
				route("after the neighbor's first Hello", tc.link.name)

				e.neighbors.NeighborDown(tc.link.name, helpedPeer)
				route("with the neighbor Down", tc.link.name)

				tc.link.grace(t, e, tc.v6, true)
				if tc.numbered {
					route("after the help ended", "")
					return
				}
				e.spf.Run()
				if best, ok := loc.Best(e.installFamily(), prefix); ok {
					t.Fatalf("the help ended and the neighbor is Down, but the route stays via %s", best.NextHop)
				}
			})
		}
	}
}

// TestHelpedParallelLinkKeepsItsOwnAddress helps the neighbor on two Point-to-MultiPoint links,
// whose ends no subnet names, then loses the link whose far end the neighbor lists first. The
// route on the link that is up must go to that link's own far end.
func TestHelpedParallelLinkKeepsItsOwnAddress(t *testing.T) {
	first := helpedLink{name: "eth1", network: types.NetworkPointToMultipoint, localAddr: [4]byte{10, 111, 0, 2}, peerAddr: netip.MustParseAddr("10.111.0.3")}
	second := helpedLink{name: "eth2", network: types.NetworkPointToMultipoint, localAddr: [4]byte{10, 112, 0, 2}, peerAddr: netip.MustParseAddr("10.112.0.3")}
	e, loc := helpedEngine(t, false, afIPv4Unicast, false)
	wantLinks := func(when string, links ...helpedLink) {
		t.Helper()
		e.spf.Run()
		group, _ := loc.Lookup(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"))
		got := make(map[string]netip.Addr, len(group.Paths))
		for i := range group.Paths {
			got[group.Paths[i].Interface] = group.Paths[i].NextHop
		}
		if len(group.Paths) != len(links) {
			t.Fatalf("%s: paths = %v, want %d", when, got, len(links))
		}
		for _, l := range links {
			if got[l.name] != l.peerAddr {
				t.Fatalf("%s: paths = %v, want %s on %s", when, got, l.peerAddr, l.name)
			}
		}
	}

	first.connect(t, e)
	second.connect(t, e)
	self := bgplsReachabilityRouter(helpedSelf, helpedP2P(helpedPeer, first.localAddr), helpedP2P(helpedPeer, second.localAddr))
	installHelpedLSA(t, e, self)
	installHelpedLSA(t, e, bgplsReachabilityRouter(helpedPeer,
		helpedP2P(helpedSelf, first.peerAddr.As4()), helpedP2P(helpedSelf, second.peerAddr.As4()), helpedStub()))
	wantLinks("before the restart", first, second)

	for _, l := range []helpedLink{first, second} {
		l.grace(t, e, false, false)
		l.restart(t, e, helpedRemoteID)
	}
	wantLinks("after the neighbor's first Hellos", first, second)

	e.neighbors.InterfaceDown(first.name)
	self = bgplsReachabilityRouter(helpedSelf, helpedP2P(helpedPeer, second.localAddr))
	self.Header.Sequence++
	installHelpedLSA(t, e, self)
	wantLinks("with the first link down", second)
}

// TestHelpedInterfaceNoLongerConfiguredIsNotNamed takes the link's interface out of the
// configuration while Ze helps the neighbor. The helper session on it stands until its grace
// period ends, but a route that names the interface could not forward. The neighbor's
// Router-LSA still gives the next hop.
func TestHelpedInterfaceNoLongerConfiguredIsNotNamed(t *testing.T) {
	link := helpedLink{name: "eth12", network: types.NetworkPointToPoint, localAddr: [4]byte{10, 111, 0, 2}, peerAddr: netip.MustParseAddr("10.111.0.3")}
	e, loc := helpedEngine(t, false, afIPv4Unicast, false)
	routeOn := func(when, iface string) {
		t.Helper()
		e.spf.Run()
		best, ok := loc.Best(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"))
		if !ok {
			t.Fatalf("%s: no route", when)
		}
		if best.NextHop != link.peerAddr || best.Interface != iface {
			t.Fatalf("%s: route via %s on %q, want %s on %q", when, best.NextHop, best.Interface, link.peerAddr, iface)
		}
	}

	link.connect(t, e)
	helpedRouterLinksV4(t, e, link.localAddr, link.peerAddr.As4())
	link.grace(t, e, false, false)
	link.restart(t, e, helpedRemoteID)
	routeOn("with eth12 configured", link.name)

	e.neighbors.DeleteInterface(link.name)
	if !e.gr.isHelping(link.name, helpedPeer) {
		t.Fatal("the helper session on eth12 is gone; the setup is void")
	}
	routeOn("with eth12 out of the configuration", "")
}

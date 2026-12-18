// Design: docs/architecture/ospf/ospf-af-unify.md -- OSPFv3 self-origination
// Related: origination_v6.go -- v6OriginatesNetworkLSA, v6TransitLink, v6InterfacePrefixes
// Related: drain_test.go -- setupDrainEngine, driveDrainNeighborFull

package ospf

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
)

// TestOSPFv3DRNeedsAFullNeighborForTheNetworkLSA elects this router Designated
// Router on a broadcast link through a real Hello, then takes the neighbor to
// Full and back down through the neighbor table, originating after each step.
//
// VALIDATES: the Network-LSA and the Router-LSA's transit link exist only while
// the neighbor is Full, the Network-LSA is flushed when it leaves, and the link's
// own prefix is in the Router-referencing Intra-Area-Prefix-LSA at every step.
// PREVENTS: a Designated Router alone on a link originating a Network-LSA, and a
// connected prefix lost when the Network-LSA is withheld.
//
// RFC 5340 Section 4.4.3.3: "A network-LSA is originated for every broadcast or
// NBMA link with an elected Designated Router that is fully adjacent with at
// least one other router on the link."
func TestOSPFv3DRNeedsAFullNeighborForTheNetworkLSA(t *testing.T) {
	e, self, _ := setupDrainEngine(t, true, gracefulRestartConfig{})
	// This test originates by hand, so a neighbor event must not start the
	// engine's own maintenance worker beside it.
	e.neighbors.SetEventSink(nil)
	e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
	area := types.BackboneArea
	peer := types.RouterID{10, 0, 0, 2}

	ifc := ospfiface.New(ospfiface.Config{
		Name: "eth0", AreaID: area, AreaType: types.AreaTypeNormal, RouterID: self,
		NetworkType: types.NetworkBroadcast, HelloInterval: 10, DeadInterval: 40,
		Priority: 10, IsV6: true, InterfaceID: 1,
	}, nil, ospfiface.NopMetrics())
	ifc.Start()
	t.Cleanup(ifc.Stop)
	// A priority-0 neighbor that names itself Backup ends the wait at once and
	// leaves this router the only candidate.
	require.Empty(t, ifc.ReceiveHello(peer, packet.Hello{
		HelloInterval: 10, Options: types.OptionE, Priority: 0, DeadInterval: 40,
		BDR: [4]byte(peer), Neighbors: []types.RouterID{self},
	}, time.Now()))
	require.Equal(t, self, ifc.DR(), "eth0 must elect self as DR")
	e.mu.Lock()
	e.interfaces["eth0"] = ifc
	e.running["eth0"] = interfaceConfig{
		Name: "eth0", AreaID: area, Enabled: true, NetworkType: types.NetworkBroadcast,
		Cost: 10, HasCost: true, Priority: 10,
	}
	e.mu.Unlock()

	requireSegment := func(step string, full bool) {
		t.Helper()
		e.v6OriginateSelf(self, false, false)

		networks := 0
		for _, h := range e.lsdb.Summary(area) {
			if h.Type == v6NetworkKey(self, 0).Type && !h.Age.IsMaxAge() {
				networks++
			}
		}
		lsa, ok := e.lsdb.LookupLSA(area, v6RouterKey(self))
		require.True(t, ok, "%s: no Router-LSA", step)
		decoded, err := ospfv3packet.DecodeLSA(lsa.RawBytes)
		require.NoError(t, err)
		router, err := decoded.DecodeRouter()
		require.NoError(t, err)
		transit := 0
		for _, l := range router.Links {
			if l.Type == ospfv3packet.RouterLinkTypeTransit {
				transit++
			}
		}
		want := 0
		if full {
			want = 1
		}
		require.Equal(t, want, networks, "%s: live Network-LSAs", step)
		require.Equal(t, want, transit, "%s: transit links", step)

		var prefixes []netip.Prefix
		for _, p := range decodeV6SelfIntraAreaPrefix(t, e, self).Prefixes {
			pfx, ok := v6PrefixToNetip(p, afIPv6Unicast)
			require.True(t, ok)
			prefixes = append(prefixes, pfx)
		}
		require.Contains(t, prefixes, netip.MustParsePrefix("2001:db8:1::/64"), "%s: the link's own prefix", step)
	}

	requireSegment("before the neighbor is Full", false)
	driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("fe80::2"), true)
	requireSegment("neighbor Full", true)
	e.neighbors.NeighborDown("eth0", peer)
	requireSegment("neighbor gone", false)
}

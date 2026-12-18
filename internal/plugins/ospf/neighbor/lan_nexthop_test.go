// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- the next hop on a broadcast or NBMA link.
// Related: table.go -- NextHopOnLink and InterfaceOnLink, the lookups under test.
//
// VALIDATES: RFC 5340 Section 4.8.2 on the neighbor table. On a broadcast or NBMA link a
// neighbor answers from 2-Way upward, because two routers that are neither Designated Router
// nor Backup never go further. On every other link only a Full adjacency answers.
// PREVENTS: an OSPFv3 LAN whose routers install no route through each other unless one of
// them is the Designated Router or the Backup.
package neighbor

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// TestNextHopOnLinkByLinkType asks for the same neighbor in every state on every link type.
func TestNextHopOnLinkByLinkType(t *testing.T) {
	const localID = 12
	states := []state{stateDown, stateAttempt, stateInit, stateTwoWay, stateExStart, stateExchange, stateLoading, stateFull}
	for _, tc := range []struct {
		network string
		from    state // the lowest state that has a next hop
	}{
		{network: types.NetworkBroadcast, from: stateTwoWay},
		{network: types.NetworkNBMA, from: stateTwoWay},
		{network: types.NetworkPointToPoint, from: stateFull},
		{network: types.NetworkPointToMultipoint, from: stateFull},
		{network: types.NetworkVirtual, from: stateFull},
	} {
		for _, st := range states {
			t.Run(tc.network+" "+st.String(), func(t *testing.T) {
				tbl, cfg := testTable(t, tc.network)
				cfg.Name, cfg.InterfaceID = "eth12", localID
				peer := rid(t, "2.2.2.2")
				addAdjacency(tbl, cfg, peer, "fe80::2%eth12", st)
				addr, iface, ok := tbl.NextHopOnLink(cfg.AreaID, cfg.RouterID, localID, peer)
				if want := st >= tc.from; ok != want {
					t.Fatalf("next hop resolved = %v (%s on %q), want %v", ok, addr, iface, want)
				}
				if !ok {
					return
				}
				if addr != netip.MustParseAddr("fe80::2") || iface != cfg.Name {
					t.Fatalf("next hop %s on %q, want fe80::2 on %q", addr, iface, cfg.Name)
				}
			})
		}
	}
}

// TestInterfaceOnLinkNeedsNoNeighbor finds the interface by what this router's own Router-LSA
// says of it, and by all of that: the area, the Router ID and the Interface ID.
func TestInterfaceOnLinkNeedsNoNeighbor(t *testing.T) {
	const localID = 12
	tbl, cfg := testTable(t, types.NetworkNBMA)
	cfg.Name, cfg.InterfaceID = "eth12", localID
	tbl.ConfigureInterface(cfg)
	if name, ok := tbl.InterfaceOnLink(cfg.AreaID, cfg.RouterID, localID); !ok || name != cfg.Name {
		t.Fatalf("InterfaceOnLink = %q, %v, want %q", name, ok, cfg.Name)
	}
	for _, other := range []struct {
		what string
		area types.AreaID
		root types.RouterID
		id   uint32
	}{
		{what: "area", area: area(t, "0.0.0.7"), root: cfg.RouterID, id: localID},
		{what: "Router ID", area: cfg.AreaID, root: rid(t, "9.9.9.9"), id: localID},
		{what: "Interface ID", area: cfg.AreaID, root: cfg.RouterID, id: localID + 1},
	} {
		if name, ok := tbl.InterfaceOnLink(other.area, other.root, other.id); ok {
			t.Fatalf("InterfaceOnLink answered %q for another %s", name, other.what)
		}
	}
}

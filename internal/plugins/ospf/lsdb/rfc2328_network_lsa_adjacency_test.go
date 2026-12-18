// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- Network-LSA origination by the Designated Router
// Related: origination.go -- TransitAdjacent, OriginateFromTopology, routerLinks

package lsdb

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// lanLinks answers this router's links of each kind for the 10.0.0.0/24 segment.
func lanLinks(t *testing.T, db *LSDB) (transit, stub []packet.RouterLink) {
	t.Helper()
	router := rid("1.1.1.1")
	key := types.LSAKey{Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(router), AdvertisingRouter: router}
	lsa, ok := db.LookupLSA(area("0.0.0.0"), key)
	if !ok {
		t.Fatal("no Router-LSA")
	}
	body, err := lsa.DecodeRouter()
	if err != nil {
		t.Fatalf("DecodeRouter: %v", err)
	}
	for _, l := range body.Links {
		switch l.Type {
		case packet.RouterLinkTypeTransit:
			transit = append(transit, l)
		case packet.RouterLinkTypeStub:
			stub = append(stub, l)
		}
	}
	return transit, stub
}

// TestRFC2328DRNeedsAFullNeighborForTheNetworkLSA walks one broadcast segment
// whose Designated Router is this router through its only neighbor's adjacency:
// Two-Way, Loading, Full, then back to Two-Way.
//
// VALIDATES: the network-LSA and the transit link exist only while the neighbor
// is Full, the network-LSA is flushed when it leaves Full, and the subnet's stub
// link is in the Router-LSA at every step.
// PREVENTS: a Designated Router alone on a segment originating a network-LSA that
// lists no other router, and a connected subnet lost when it is withheld.
//
// RFC 2328 Section 12.4.2: "The Designated Router originates the LSA only if it
// is fully adjacent to at least one other router on the network."
//
// RFC requirement: RFC2328-9.1-1 negative -- a Designated Router whose only neighbor on the broadcast network is Two-Way or Loading originates no network-LSA for it and describes the subnet with a stub link and no transit link, and it flushes the network-LSA when that neighbor leaves Full.
func TestRFC2328DRNeedsAFullNeighborForTheNetworkLSA(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	db := newTestDB(clock)
	lan := originTopology()[0]
	db.SetTopology(func() []InterfaceInfo { return []InterfaceInfo{lan} })
	key := types.LSAKey{Type: types.LSTypeNetwork, LinkStateID: types.LinkStateID(ip4("10.0.0.1")), AdvertisingRouter: rid("1.1.1.1")}

	for _, step := range []struct {
		state   string
		full    bool
		flushed bool
	}{
		{"two-way", false, false},
		{NeighborStateLoading, false, false},
		{NeighborStateFull, true, false},
		{"two-way", false, true},
	} {
		lan.Neighbors = []NeighborInfo{{RouterID: rid("2.2.2.2"), Address: naddr4("10.0.0.2"), State: step.state}}
		db.OriginateFromTopology(rid("1.1.1.1"), false, false)
		h, held := db.Lookup(area("0.0.0.0"), key)
		live := held && !h.Age.IsMaxAge()
		if live != step.full {
			t.Fatalf("neighbor %s: network-LSA originated = %v, want %v", step.state, live, step.full)
		}
		// A flush leaves the LSA in the database at MaxAge to be reflooded; an LSA
		// deleted in silence, or never originated, is not held at all.
		if flushed := held && h.Age.IsMaxAge(); flushed != step.flushed {
			t.Fatalf("neighbor %s: network-LSA held at MaxAge = %v, want %v", step.state, flushed, step.flushed)
		}
		transit, stub := lanLinks(t, db)
		if (len(transit) == 1) != step.full {
			t.Fatalf("neighbor %s: transit links = %+v, want one only while Full", step.state, transit)
		}
		if len(stub) != 1 || stub[0].LinkID != types.LinkStateID(ip4("10.0.0.0")) {
			t.Fatalf("neighbor %s: stub links = %+v, want the connected subnet 10.0.0.0", step.state, stub)
		}
		// Past MinLSInterval, so the next change is originated rather than delayed.
		clock.Add(6 * time.Second)
	}
}

// TestTransitLinkNeedsAFullDesignatedRouter covers the other half of RFC 2328
// Section 12.4.1.2 for a router that is not the Designated Router: "If the router
// is fully adjacent to the Designated Router".
//
// VALIDATES: the transit link appears only when the Designated Router itself is
// Full; a Full Backup beside a Loading Designated Router leaves the stub alone.
// PREVENTS: any Full neighbor on the segment standing in for the Designated Router.
func TestTransitLinkNeedsAFullDesignatedRouter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		drState string
		want    int
	}{
		{"designated router loading", NeighborStateLoading, 0},
		{"designated router full", NeighborStateFull, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(&fakeClock{now: time.Unix(0, 0)})
			lan := originTopology()[0]
			lan.State = "dr-other"
			lan.DR, lan.BDR = rid("2.2.2.2"), rid("3.3.3.3")
			lan.Neighbors = []NeighborInfo{
				{RouterID: rid("3.3.3.3"), Address: naddr4("10.0.0.3"), State: NeighborStateFull},
				{RouterID: rid("2.2.2.2"), Address: naddr4("10.0.0.2"), State: tc.drState},
			}
			db.SetTopology(func() []InterfaceInfo { return []InterfaceInfo{lan} })
			db.OriginateFromTopology(rid("1.1.1.1"), false, false)
			transit, stub := lanLinks(t, db)
			if len(transit) != tc.want {
				t.Fatalf("transit links = %+v, want %d", transit, tc.want)
			}
			if len(stub) != 1 {
				t.Fatalf("stub links = %+v, want the connected subnet", stub)
			}
		})
	}
}

// Design: docs/architecture/wire/ospfv3.md -- OSPFv3 Segment Routing next hops
// Related: sr_fib.go -- srScopedNextHop
// Related: rfc8666_adjsid_fsm_test.go -- v6AdjDriveFull, the DD exchange used here
// Related: instance_view_test.go -- twoAFViewSet, the engines with a learned route

package ospf

import (
	"net/netip"
	"testing"
	"testing/synctest"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// VALIDATES: an OSPFv3 neighbor that reaches Full gets an Adjacency-SID pop whose
// link-local next hop names the interface the neighbor is on.
// PREVENTS: the refusal seen in the ospfv3-sr-frr interop log, "mpls: link-local next hop
// requires an interface zone", which left every OSPFv3 Adjacency-SID advertised with no
// forwarding entry behind it. The method drives the engine's own neighbor state machine.
func TestSRAdjSIDLinkLocalNextHopNamesItsInterface(t *testing.T) {
	srWire.clear()
	t.Cleanup(srWire.clear)
	eng := newV6RIEngine(t)
	t.Cleanup(eng.shutdown)
	bus := &srCaptureBus{}
	self := types.RouterID{1, 1, 1, 1}
	nbr := types.RouterID{2, 2, 2, 2}
	eng.mu.Lock()
	eng.cfg.RouterID = self
	eng.mu.Unlock()
	srWire.set(self, sr.SRConfig{Enabled: true, SRLB: []sr.LabelRange{{Base: 40000, Size: 4}}})
	m := &srAdjManager{
		fib: newSRFIB(bus, mplsSourceOSPFv3SR), store: srWire, self: self,
		labels: map[srAdjKey]srAdjRecord{},
	}
	eng.srAdj = m
	eng.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
		Name: "eth0", AreaID: types.BackboneArea, RouterID: self,
		NetworkType: types.NetworkPointToPoint, Options: types.OptionE, DeadInterval: 40, InterfaceMTU: 1500,
	})
	v6AdjDriveFull(t, eng, self, nbr)
	// The label becomes visible here only after its install emission completed.
	waitFor(t, func() bool {
		_, ok := m.adjFor("eth0", nbr)
		return ok
	})

	if len(bus.entries) != 1 {
		t.Fatalf("mpls-fib entries = %+v, want the one Adj-SID pop", bus.entries)
	}
	entry := bus.last()
	if entry.Action != mplsfibevents.ActionAdd || entry.Op != mplsfibevents.OpPop {
		t.Fatalf("mpls-fib entry = %+v, want an added pop", entry)
	}
	if want := netip.MustParseAddr("fe80::2%eth0"); entry.NextHop != want {
		t.Errorf("Adj-SID next hop = %v, want %v", entry.NextHop, want)
	}
}

// VALIDATES: the next hops the transit swap and pop entries are built from name their
// interface when they are link-local, and an IPv4 next hop is left as it is.
// PREVENTS: the Adjacency-SID defect in its sibling path: SPF keeps the interface beside
// an address with no zone, and the slim route view dropped the interface.
func TestSRRoutesLinkLocalNextHopNamesItsInterface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		set := twoAFViewSet(t)
		cases := []struct {
			af     addressFamily
			prefix string
			want   string
		}{
			{afIPv6Unicast, twoAFRouteIPv6, "fe80::2%eth0"},
			{afIPv4Unicast, twoAFRouteIPv4, "192.0.2.2"},
		}
		for _, c := range cases {
			prefix, found := netip.MustParsePrefix(c.prefix), false
			for _, route := range set.engines[c.af].srRoutes() {
				if route.Prefix != prefix {
					continue
				}
				found = true
				if len(route.NextHops) != 1 {
					t.Errorf("%s next hops = %+v, want one", prefix, route.NextHops)
					continue
				}
				if got := route.NextHops[0].Addr; got != netip.MustParseAddr(c.want) {
					t.Errorf("%s next hop = %v, want %s", prefix, got, c.want)
				}
			}
			if !found {
				t.Errorf("the %s engine computed no route for %s", c.af, prefix)
			}
		}
	})
}

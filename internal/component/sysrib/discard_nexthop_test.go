// Design: docs/architecture/rib/unified-locrib.md -- the forwarding entry of a route that discards
// Related: sysrib.go -- resolvedFibEntry answers a discard before it resolves a next hop
//
// VALIDATES: a discard route that names a next hop stays in the FIB when the way
// to that hop goes away.
// PREVENTS: the next-hop cascade withdrawing the local discard of a BGP
// aggregate while the aggregate is still advertised, which sends the traffic it
// must drop along a less specific route (RFC 9774 Section 6.3).

package sysrib

import (
	"net/netip"
	"testing"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

func TestDiscardStaysInstalledWhenItsNextHopStopsResolving(t *testing.T) {
	topo := startRFC4271RecursiveTopology(t)
	aggregate := netip.MustParsePrefix("192.168.0.0/16")
	topo.loc.Insert(family.IPv4Unicast, aggregate, locrib.Path{
		Source: redistevents.RegisterProtocol("bgp"), Instance: 1, NextHop: topo.bgpNH,
		AdminDistance: 200, IsBGP: true, RouteType: routetype.Blackhole,
	})

	added, ok := waitForEntry(t, topo.bus, func(e sysribevents.BestChangeEntry) bool {
		return e.Prefix == aggregate && e.Action == routeaction.Add
	})
	if !ok {
		t.Fatalf("no Add published for %v; entries=%+v", aggregate, bestChangeEntries(topo.bus))
	}
	if added.RouteType != routetype.Blackhole {
		t.Errorf("Add route type = %v, want blackhole", added.RouteType)
	}

	// The more specific BGP route resolves through the same next hop. Its
	// withdrawal shows the cascade ran.
	topo.loc.Remove(family.IPv4Unicast, topo.igpPrefix, topo.igpSource, 0)
	if _, ok := waitForEntry(t, topo.bus, func(e sysribevents.BestChangeEntry) bool {
		return e.Prefix == topo.bgpPrefix && e.Action.Verb() == routeaction.VerbRemove
	}); !ok {
		t.Fatalf("no Withdraw published for %v; entries=%+v", topo.bgpPrefix, topo.bgpEntries())
	}
	// One cascade answers for every prefix behind the hop, in no stated order.
	time.Sleep(200 * time.Millisecond)

	entries := bestChangeEntries(topo.bus)
	for i := range entries {
		if entries[i].Prefix != aggregate {
			continue
		}
		if entries[i].Action.Verb() == routeaction.VerbRemove {
			t.Errorf("the discard left the FIB with its next hop: %+v", entries[i])
		}
	}
}

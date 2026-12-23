// Design: docs/architecture/forked-route-install.md -- the entry carries the whole path
// Related: dispatch_route.go -- parseRouteInstall
//
// VALIDATES: a route a forked plugin marks as its own aggregate is selected over
// the other route the same plugin installed for the prefix.
// PREVENTS: the engine forwarding for a prefix the plugin discards for, because
// the mark was lost at the process boundary and the lower distance won.

package server

import (
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Fails when parseRouteInstall leaves LocalAggregate out of the path it builds:
// the learned route then wins at distance 20.
func TestRouteInstallEntryCarriesLocalAggregate(t *testing.T) {
	tables := locrib.NewTableSet()
	learned := rpc.RouteInstallEntry{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.93.0.0/16", NextHop: "192.0.2.1", DistanceOverride: distanceOf(20),
	}
	aggregate := learned
	aggregate.Instance = 1
	aggregate.DistanceOverride = distanceOf(200)
	aggregate.RouteType = uint8(routetype.Blackhole)
	aggregate.LocalAggregate = true

	if path := installOne(t, tables, learned); path.Instance != 0 {
		t.Fatalf("selected instance = %d before the aggregate, want 0", path.Instance)
	}
	path := installOne(t, tables, aggregate)
	if path.Instance != 1 {
		t.Errorf("selected instance = %d, want the aggregate's 1", path.Instance)
	}
	if !path.LocalAggregate {
		t.Error("the engine's path lost the aggregate mark")
	}
}

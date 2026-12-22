// VALIDATES: a forked plugin's route ranks at the declared distance of its
// protocol, or at its own override when it carries one (AC-17, A-5); and the
// route-install entry carries the forwarding action and the equal-cost next-hop
// set, each with its device and share (A-8).
// PREVENTS: `rib { distance { <protocol> N } }` staying inert for every FORKED
// producer, because the seam is process-global and never reaches a subprocess;
// and a forked plugin's blackhole or multipath arriving as a plain single-next-hop
// route because the RPC entry had nowhere to carry either.

package server

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribdistance "github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func init() {
	redistevents.RegisterProtocol("test-restamp")
}

// declareDistance publishes one protocol's distance on the seam for the duration
// of the test, the way sysrib's publishDistances does at configure time.
func declareDistance(t *testing.T, protocol string, d uint8) {
	t.Helper()
	ribdistance.Set(func(p string) (uint8, bool) {
		if p == protocol {
			return d, true
		}
		return 0, false
	})
	t.Cleanup(func() { ribdistance.Set(nil) })
}

// distanceOf returns a route's own distance for the wire.
func distanceOf(d uint8) *uint8 { return new(d) }

func installOne(t *testing.T, tables *locrib.TableSet, entry rpc.RouteInstallEntry) locrib.Path {
	t.Helper()
	if _, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{entry}}); err != nil {
		t.Fatalf("applyRouteInstall: %v", err)
	}
	group, ok := tables.Main().Lookup(v4u(), mustPfx(t, entry.Prefix))
	if !ok || group.Best < 0 {
		t.Fatalf("prefix %s is not in the engine Loc-RIB", entry.Prefix)
	}
	return group.Paths[group.Best]
}

// TestForkedRouteRanksAtTheDeclaredDistance is AC-17. A forked producer never
// sees the declaration and sends no distance; the engine's Loc-RIB ranks the
// route at the distance declared for its protocol all the same.
func TestForkedRouteRanksAtTheDeclaredDistance(t *testing.T) {
	declareDistance(t, "test-restamp", 5)
	path := installOne(t, locrib.NewTableSet(), rpc.RouteInstallEntry{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.90.0.0/24", NextHop: "192.0.2.1",
	})
	if path.AdminDistance != 5 {
		t.Errorf("AdminDistance = %d, want the declared 5", path.AdminDistance)
	}
}

// TestForkedRouteKeepsItsOwnOverride is R-8 under RIB-owned distance: a route
// that carries its own distance across the wire ranks at it, whatever its
// protocol declares, and a route with neither an override nor a declared
// protocol ranks last rather than at zero.
func TestForkedRouteKeepsItsOwnOverride(t *testing.T) {
	declareDistance(t, "test-restamp", 5)
	path := installOne(t, locrib.NewTableSet(), rpc.RouteInstallEntry{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.91.0.0/24", NextHop: "192.0.2.1", DistanceOverride: distanceOf(110),
	})
	if path.AdminDistance != 110 {
		t.Errorf("AdminDistance = %d, want the route's own 110 over the declared 5", path.AdminDistance)
	}

	declareDistance(t, "some-other-protocol", 5)
	path = installOne(t, locrib.NewTableSet(), rpc.RouteInstallEntry{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.91.0.0/24", NextHop: "192.0.2.1",
	})
	if path.AdminDistance != locrib.UndeclaredDistance {
		t.Errorf("AdminDistance = %d, want UndeclaredDistance for an undeclared protocol", path.AdminDistance)
	}
}

// TestRouteInstallEntryCarriesRouteTypeAndECMP is A-8: a forked plugin's discard
// route and its multipath both survive the process boundary.
func TestRouteInstallEntryCarriesRouteTypeAndECMP(t *testing.T) {
	path := installOne(t, locrib.NewTableSet(), rpc.RouteInstallEntry{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.92.0.0/24", NextHop: "192.0.2.1", Interface: "tun100", OnLink: true, Weight: 3,
		RouteType: uint8(routetype.Blackhole),
		ECMP: []rpc.RouteNextHop{
			{NextHop: "192.0.2.2", Interface: "tun100", OnLink: true, Weight: 1},
			{Interface: "tun101", Weight: 2},
		},
	})

	if path.RouteType != routetype.Blackhole {
		t.Errorf("RouteType = %v, want blackhole", path.RouteType)
	}
	if path.Interface != "tun100" || path.Weight != 3 {
		t.Errorf("primary device/share = %q/%d, want tun100/3", path.Interface, path.Weight)
	}
	if !path.OnLink {
		t.Error("RPC primary lost direct-link reachability")
	}
	if len(path.ECMP) != 2 {
		t.Fatalf("ECMP = %+v, want two members", path.ECMP)
	}
	if path.ECMP[0].Addr != netip.MustParseAddr("192.0.2.2") || path.ECMP[0].Weight != 1 {
		t.Errorf("ECMP[0] = %+v, want 192.0.2.2 at weight 1", path.ECMP[0])
	}
	if !path.ECMP[0].OnLink || path.ECMP[1].OnLink {
		t.Errorf("RPC members lost individual direct-link flags: %+v", path.ECMP)
	}
	if path.ECMP[1].Interface != "tun101" || path.ECMP[1].Weight != 2 {
		t.Errorf("ECMP[1] = %+v, want tun101 at weight 2", path.ECMP[1])
	}
}

// TestRouteInstallRejectsAnEmptyECMPMember is the fail-closed half: a member that
// names neither a gateway nor a device is malformed input and fails the batch,
// rather than entering the Loc-RIB as a next-hop to nowhere.
func TestRouteInstallRejectsAnEmptyECMPMember(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	_, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.93.0.0/24", NextHop: "192.0.2.1",
		ECMP: []rpc.RouteNextHop{{Weight: 1}},
	}}})
	if err == nil {
		t.Fatal("an ecmp member naming neither a next-hop nor an interface must be refused")
	}
	if _, ok := rib.Lookup(v4u(), mustPfx(t, "10.93.0.0/24")); ok {
		t.Error("a refused batch must apply nothing")
	}
}

// A malformed SID must reject the whole batch before an earlier route is
// installed. A valid SID must remain on the selected path for the FIB consumer.
func TestRouteInstallValidatesSRv6SIDBeforeApplyingBatch(t *testing.T) {
	valid := rpc.RouteInstallEntry{
		TableID: networkinstance.DefaultTableID, Protocol: "test-restamp", AFI: 1, SAFI: 1,
		Prefix: "10.94.0.0/24", NextHop: "2001:db8::1", SRv6SID: "2001:db8:100::1",
	}
	for _, sid := range []string{"broken", "192.0.2.1", "::ffff:192.0.2.1"} {
		tables := locrib.NewTableSet()
		rib := tables.Main()
		invalid := valid
		invalid.Prefix = "10.95.0.0/24"
		invalid.SRv6SID = sid
		if _, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{valid, invalid}}); err == nil {
			t.Fatalf("invalid SRv6 SID %q was accepted", sid)
		}
		if _, ok := rib.Lookup(v4u(), mustPfx(t, valid.Prefix)); ok {
			t.Fatal("a refused batch installed its first route")
		}
	}
	path := installOne(t, locrib.NewTableSet(), valid)
	if path.SRv6SID != netip.MustParseAddr(valid.SRv6SID) {
		t.Fatalf("selected route lost its service SID: %v", path.SRv6SID)
	}
}

// Both RPC transports must apply the operator's BGP class distances at the
// arbitration point, not the producer's bootstrap values or a "bgp" config key.
func TestRouteInstallRPCSelectsConfiguredBGPDistance(t *testing.T) {
	bgp := redistevents.RegisterProtocol("bgp")
	static := redistevents.RegisterProtocol("static")
	ribdistance.Set(func(protocol string) (uint8, bool) {
		switch protocol {
		case "ebgp":
			return 220, true
		case "ibgp":
			return 80, true
		case "static":
			return 120, true
		default:
			return 0, false
		}
	})
	t.Cleanup(func() { ribdistance.Set(nil) })
	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			client := stateRPCClient(t, direct)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			const prefix = "198.19.248.0/24"
			routes := []rpc.RouteInstallEntry{
				{TableID: networkinstance.DefaultTableID, Protocol: "static", AFI: 1, SAFI: 1, Prefix: prefix},
				{TableID: networkinstance.DefaultTableID, Protocol: "bgp", AFI: 1, SAFI: 1, Prefix: prefix, IsBGP: true, IsEBGP: true},
			}
			t.Cleanup(func() {
				cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
				defer done()
				if _, err := client.RouteRemove(cleanup, []rpc.RouteRemoveEntry{
					{TableID: networkinstance.DefaultTableID, Protocol: "static", AFI: 1, SAFI: 1, Prefix: prefix},
					{TableID: networkinstance.DefaultTableID, Protocol: "bgp", AFI: 1, SAFI: 1, Prefix: prefix},
				}); err != nil {
					t.Error(err)
				}
			})
			if _, err := client.RouteInstall(ctx, routes); err != nil {
				t.Fatal(err)
			}
			assertBest := func(want redistevents.ProtocolID) {
				t.Helper()
				group, found := locrib.Default().Lookup(v4u(), mustPfx(t, prefix))
				if !found || group.Best < 0 {
					t.Fatal("RPC-installed routes produced no selected path")
				}
				if got := group.Paths[group.Best].Source; got != want {
					t.Fatalf("selected protocol %v, want %v under configured class distances", got, want)
				}
			}
			assertBest(static)
			routes[1].IsEBGP = false
			if _, err := client.RouteInstall(ctx, routes[1:]); err != nil {
				t.Fatal(err)
			}
			assertBest(bgp)
		})
	}
}

// Design: docs/architecture/core-design.md -- System RIB plugin, administrative distance.
package sysrib

import (
	"maps"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribdistance "github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// Every distance table sysrib takes on re-ranks the paths already installed.
//
// Method: a static route and an eBGP route hold one prefix in the Loc-RIB under
// `static 5`. declareDistances, the one path the startup seed, stage-2
// configure, apply and rollback all take, then declares `static 250`: the
// installed eBGP route must win with no producer re-sending anything. Before
// stage-2 configure went through it, that site published without re-ranking, so
// a path inserted before it stayed ranked at the schema default.
func TestDeclareDistancesReranksInstalledPaths(t *testing.T) {
	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })
	t.Cleanup(func() { ribdistance.Set(nil) })
	s := newCandidateForwardingFixture(t, fixtureStampedRank)

	declared, err := parseAdminDistanceConfig("{}")
	if err != nil {
		t.Fatalf("schema defaults: %v", err)
	}
	low := maps.Clone(declared)
	low["static"] = 5
	s.acknowledgeDistances(low)

	prefix := netip.MustParsePrefix("10.0.0.0/8")
	static := redistevents.RegisterProtocol("static")
	bgp := redistevents.RegisterProtocol("bgp")
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: static, NextHop: netip.MustParseAddr("192.0.2.1")})
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: bgp, NextHop: netip.MustParseAddr("198.51.100.1"), IsBGP: true, IsEBGP: true})
	if best, _ := loc.Best(family.IPv4Unicast, prefix); best.Source != static {
		t.Fatalf("under static 5 the winner is %s, want static", redistevents.ProtocolName(best.Source))
	}

	high := maps.Clone(declared)
	high["static"] = 250
	s.acknowledgeDistances(high)
	best, ok := loc.Best(family.IPv4Unicast, prefix)
	if !ok {
		t.Fatal("the prefix has no best path")
	}
	if best.Source != bgp {
		t.Fatalf("after declaring static 250 the winner is %s, want bgp", redistevents.ProtocolName(best.Source))
	}
	if best.AdminDistance != 20 {
		t.Fatalf("the eBGP winner ranks at %d, want the declared 20", best.AdminDistance)
	}
}

// VALIDATES: AC-1, AC-7 -- rib/distance/rsvp-te defaults to 100 (matching the
// bootstrap table), beats ospf (110), isis (115), and ibgp (200), loses to
// static (10) and ebgp (20), and re-ranks installed routes when overridden.
// PREVENTS: RSVP-TE ingress LSPs ranking at UndeclaredDistance (255) or failing
// to re-rank on rib distance reload.
func TestRSVPTEAdminDistanceDefaultAndOverride(t *testing.T) {
	t.Cleanup(redistevents.PreserveForTest())
	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })
	t.Cleanup(func() { ribdistance.Set(nil) })
	s := newCandidateForwardingFixture(t, fixtureStampedRank)

	declared, err := parseAdminDistanceConfig("{}")
	if err != nil {
		t.Fatalf("schema defaults: %v", err)
	}
	if declared["rsvp-te"] != 100 {
		t.Fatalf("declared rsvp-te distance = %d, want 100", declared["rsvp-te"])
	}
	if boot := ribdistance.Bootstrap()["rsvp-te"]; boot != 100 {
		t.Fatalf("bootstrap rsvp-te distance = %d, want 100", boot)
	}
	s.acknowledgeDistances(declared)

	rsvpte := redistevents.RegisterProtocol("rsvp-te")
	ospf := redistevents.RegisterProtocol("ospf")
	isis := redistevents.RegisterProtocol("isis")
	bgp := redistevents.RegisterProtocol("bgp")
	staticProto := redistevents.RegisterProtocol("static")

	prefix := netip.MustParsePrefix("10.10.0.0/24")
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: ospf, NextHop: netip.MustParseAddr("192.0.2.1")})
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: isis, NextHop: netip.MustParseAddr("192.0.2.2")})
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: bgp, NextHop: netip.MustParseAddr("192.0.2.3"), IsBGP: true, IsEBGP: false})
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{Source: rsvpte, NextHop: netip.MustParseAddr("192.0.2.4"), Labels: []uint32{200}, PathMTU: 1400})

	best, ok := loc.Best(family.IPv4Unicast, prefix)
	if !ok || best.Source != rsvpte || best.AdminDistance != 100 {
		t.Fatalf("under defaults winner = (%s, %d), want (rsvp-te, 100)", redistevents.ProtocolName(best.Source), best.AdminDistance)
	}

	// eBGP (20) and static (10) beat RSVP-TE (100).
	ebgpPfx := netip.MustParsePrefix("10.11.0.0/24")
	loc.Insert(family.IPv4Unicast, ebgpPfx, locrib.Path{Source: rsvpte, NextHop: netip.MustParseAddr("192.0.2.4"), Labels: []uint32{200}})
	loc.Insert(family.IPv4Unicast, ebgpPfx, locrib.Path{Source: bgp, NextHop: netip.MustParseAddr("192.0.2.5"), IsBGP: true, IsEBGP: true})
	if got, _ := loc.Best(family.IPv4Unicast, ebgpPfx); got.Source != bgp || got.AdminDistance != 20 {
		t.Fatalf("ebgp vs rsvp-te winner = (%s, %d), want (bgp, 20)", redistevents.ProtocolName(got.Source), got.AdminDistance)
	}
	loc.Insert(family.IPv4Unicast, ebgpPfx, locrib.Path{Source: staticProto, NextHop: netip.MustParseAddr("192.0.2.6")})
	if got, _ := loc.Best(family.IPv4Unicast, ebgpPfx); got.Source != staticProto || got.AdminDistance != 10 {
		t.Fatalf("static vs ebgp/rsvp-te winner = (%s, %d), want (static, 10)", redistevents.ProtocolName(got.Source), got.AdminDistance)
	}

	// Overriding rib { distance { rsvp-te 120 } } re-ranks in favor of OSPF (110).
	overridden, err := parseAdminDistanceConfig(`{"rib":{"distance":{"rsvp-te":120}}}`)
	if err != nil {
		t.Fatalf("override rsvp-te distance: %v", err)
	}
	if overridden["rsvp-te"] != 120 {
		t.Fatalf("overridden rsvp-te distance = %d, want 120", overridden["rsvp-te"])
	}
	s.acknowledgeDistances(overridden)
	best, ok = loc.Best(family.IPv4Unicast, prefix)
	if !ok || best.Source != ospf || best.AdminDistance != 110 {
		t.Fatalf("after rsvp-te 120 winner = (%s, %d), want (ospf, 110)", redistevents.ProtocolName(best.Source), best.AdminDistance)
	}
}

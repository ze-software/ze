// VALIDATES: a MAIN-table static route becomes one locrib.Path carrying the
// declared administrative distance, the operator's next-hop set with its weights
// and devices, and the forwarding action; a NAMED-table route reaches the data
// plane directly and never enters the Loc-RIB.
// PREVENTS: `rib { distance { static N } }` staying inert because the producer
// stamps a constant; a weighted or device-named next-hop losing its weight or its
// device on the way to the FIB; and a named-table route competing with the
// main-table route for the same prefix.

package static

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribdistance "github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// declareStaticDistance publishes d as the operator's `rib { distance { static } }`
// for the duration of the test, the way sysrib's publishDistances does at
// configure time, and clears the seam afterwards so the next test starts unset.
func declareStaticDistance(t *testing.T, d uint8) {
	t.Helper()
	ribdistance.Set(func(protocol string) (uint8, bool) {
		if protocol == "static" {
			return d, true
		}
		return 0, false
	})
	t.Cleanup(func() { ribdistance.Set(nil) })
}

func TestStaticApplyInsertsAPathPerRoute(t *testing.T) {
	mb := &mockStaticBackend{}
	rm := newTestRouteManager(mb)

	if err := rm.applyRoutes([]staticRoute{
		fwd("10.0.0.0/8", "192.0.2.1"),
		{Prefix: netip.MustParsePrefix("198.51.100.0/24"), Action: actionBlackhole},
	}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}

	if len(mb.paths) != 2 {
		t.Fatalf("inserted %d Paths, want one per route", len(mb.paths))
	}
	if len(mb.applied) != 2 {
		t.Fatalf("installed %d routes, want 2", len(mb.applied))
	}
}

func TestStaticPathCarriesTheRegisteredSource(t *testing.T) {
	path, err := staticPath(fwd("10.0.0.0/8", "192.0.2.1"))
	if err != nil {
		t.Fatalf("staticPath: %v", err)
	}
	if path.Source != staticevents.ProtocolID {
		t.Errorf("Source = %d, want the registered static protocol id %d", path.Source, staticevents.ProtocolID)
	}
	if got := redistevents.ProtocolName(path.Source); got != "static" {
		t.Errorf("the Path's source resolves to %q, want \"static\"", got)
	}
}

// TestStaticPathCarriesNoProtocolDistance pins the RIB-owned design: a static
// route without its own `distance` leaf hands the Loc-RIB no distance, so the
// Loc-RIB ranks it at the declared static distance and re-ranks it on a reload.
func TestStaticPathCarriesNoProtocolDistance(t *testing.T) {
	path, err := staticPath(fwd("10.0.0.0/8", "192.0.2.1"))
	if err != nil {
		t.Fatalf("staticPath: %v", err)
	}
	if path.HasDistanceOverride {
		t.Errorf("a route with no distance leaf carries override %d", path.DistanceOverride)
	}
}

// TestStaticPathCarriesTheRouteOwnDistance is the producer half of the per-route
// override: a route whose config names `distance N` hands the Loc-RIB N, 0
// included, because 0 is the best distance rather than "unset".
func TestStaticPathCarriesTheRouteOwnDistance(t *testing.T) {
	for _, own := range []uint8{0, 3, 250} {
		route := fwd("10.0.0.0/8", "192.0.2.1")
		route.Distance, route.HasDistance = own, true
		path, err := staticPath(route)
		if err != nil {
			t.Fatalf("staticPath: %v", err)
		}
		if !path.HasDistanceOverride || path.DistanceOverride != own {
			t.Errorf("override = (%d,%v), want (%d,true)", path.DistanceOverride, path.HasDistanceOverride, own)
		}
	}
}

// TestStaticLosesToEBGPAtARaisedDistance drives the arbitration itself: with the
// static distance raised above eBGP's, the eBGP path is the one the Loc-RIB hands
// the FIB. This is AC-8 at the point the decision is made.
func TestStaticLosesToEBGPAtARaisedDistance(t *testing.T) {
	declareStaticDistance(t, 250)
	best := bestOfStaticAndEBGP(t, 20)
	if redistevents.ProtocolName(best.Source) != "bgp" {
		t.Errorf("best source = %q, want bgp: static at 250 must lose to eBGP at 20",
			redistevents.ProtocolName(best.Source))
	}
}

// TestStaticBeatsEBGPAtALoweredDistance is the reverse of the row above (AC-9).
func TestStaticBeatsEBGPAtALoweredDistance(t *testing.T) {
	declareStaticDistance(t, 5)
	best := bestOfStaticAndEBGP(t, 20)
	if redistevents.ProtocolName(best.Source) != "static" {
		t.Errorf("best source = %q, want static: static at 5 must beat eBGP at 20",
			redistevents.ProtocolName(best.Source))
	}
}

// bestOfStaticAndEBGP inserts a static and an eBGP path for one prefix into a
// fresh Loc-RIB and returns the winner.
func bestOfStaticAndEBGP(t *testing.T, ebgpDistance uint8) locrib.Path {
	t.Helper()
	pfx := netip.MustParsePrefix("10.0.0.0/8")
	rib := locrib.NewRIB()

	path, err := staticPath(fwd(pfx.String(), "192.0.2.1"))
	if err != nil {
		t.Fatalf("staticPath: %v", err)
	}
	rib.InsertForward(family.IPv4Unicast, pfx, path, nil)
	rib.InsertForward(family.IPv4Unicast, pfx, locrib.Path{
		Source:        redistevents.RegisterProtocol("bgp"),
		NextHop:       netip.MustParseAddr("198.51.100.1"),
		AdminDistance: ebgpDistance,
		IsEBGP:        true,
	}, nil)

	group, found := rib.Lookup(family.IPv4Unicast, pfx)
	if !found || group.Best < 0 {
		t.Fatal("the Loc-RIB holds no best path for the prefix")
	}
	return group.Paths[group.Best]
}

// TestNamedTableStaticRouteNeverReachesTheLocRIB guards the main-table boundary
// (AC-10, R-5). Static inserts into the Loc-RIB of the main table, so a named-table
// route inserted there would compete with the main-table route for the same prefix
// and one of the two would be lost.
func TestNamedTableStaticRouteNeverReachesTheLocRIB(t *testing.T) {
	mb := &mockStaticBackend{}
	rm := newTestRouteManager(mb)

	named := fwd("10.0.0.0/8", "192.0.2.1")
	named.Table = 100
	if err := rm.applyRoutes([]staticRoute{named}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}

	if len(mb.paths) != 0 {
		t.Errorf("a named-table route produced %d Loc-RIB Paths, want none", len(mb.paths))
	}
	if len(mb.applied) != 1 {
		t.Fatalf("the named-table route reached the data plane %d times, want 1", len(mb.applied))
	}
}

func TestStaticBlackholeCarriesTheRouteType(t *testing.T) {
	for _, tc := range []struct {
		action actionType
		want   routetype.Type
	}{
		{actionBlackhole, routetype.Blackhole},
		{actionReject, routetype.Unreachable},
		{actionForward, routetype.Unicast},
	} {
		route := fwd("10.0.0.0/8", "192.0.2.1")
		route.Action = tc.action
		path, err := staticPath(route)
		if err != nil {
			t.Fatalf("staticPath for %s: %v", tc.action, err)
		}
		if path.RouteType != tc.want {
			t.Errorf("%s: RouteType = %v, want %v", tc.action, path.RouteType, tc.want)
		}
		if tc.want.Discards() && path.NextHop.IsValid() {
			t.Errorf("%s: a discard route must name no next-hop, got %v", tc.action, path.NextHop)
		}
	}
}

// TestStaticPathCarriesWeightedNextHops is AC-12 at the producer: the route's own
// next-hop takes the first member's weight and the rest become the equal-cost
// group, each with its own.
func TestStaticPathCarriesWeightedNextHops(t *testing.T) {
	route := staticRoute{
		Prefix: netip.MustParsePrefix("10.0.0.0/8"),
		Action: actionForward,
		NextHops: []nextHop{
			{Address: netip.MustParseAddr("192.0.2.1"), Weight: 3},
			{Address: netip.MustParseAddr("192.0.2.2"), Weight: 1},
		},
	}
	path, err := staticPath(route)
	if err != nil {
		t.Fatalf("staticPath: %v", err)
	}
	if path.NextHop != netip.MustParseAddr("192.0.2.1") || path.Weight != 3 {
		t.Errorf("primary = %v weight %d, want 192.0.2.1 weight 3", path.NextHop, path.Weight)
	}
	want := []nexthop.NextHop{{Addr: netip.MustParseAddr("192.0.2.2"), Weight: 1}}
	if len(path.ECMP) != 1 || path.ECMP[0] != want[0] {
		t.Errorf("ECMP = %+v, want %+v", path.ECMP, want)
	}
}

// TestStaticWeightIsCappedAtWhatTheDataPlaneCanCarry pins the boundary: the YANG
// range runs to 65535, and both data planes carry a share in one octet.
func TestStaticWeightIsCappedAtWhatTheDataPlaneCanCarry(t *testing.T) {
	route := fwd("10.0.0.0/8", "192.0.2.1")
	route.NextHops[0].Weight = 65535
	path, err := staticPath(route)
	if err != nil {
		t.Fatalf("staticPath: %v", err)
	}
	if path.Weight != 255 {
		t.Errorf("Weight = %d, want 255: a larger share than a data plane can express is capped, not wrapped", path.Weight)
	}
}

// TestStaticRefusesAnUnresolvableNextHopBeforeInsert is AC-15 and A-6: a route
// the plugin cannot resolve is refused where the operator can still be told,
// before any Path exists.
func TestStaticRefusesAnUnresolvableNextHopBeforeInsert(t *testing.T) {
	if _, err := staticPath(ifaceNextHop("10.0.0.0/8")); err == nil {
		t.Fatal("a next-hop naming a device no backend can resolve must be refused")
	}
	route := fwd("10.0.0.0/8", "192.0.2.1")
	route.NextHops = []nextHop{{}}
	if _, err := staticPath(route); err == nil {
		t.Error("a next-hop naming neither an address nor a device must be refused")
	}
}

// TestStaticBFDDownReinsertsTheSurvivingNextHop is AC-18: a next-hop BFD reports
// down leaves the group, and the route is re-inserted with the survivor rather
// than withdrawn.
func TestStaticBFDDownReinsertsTheSurvivingNextHop(t *testing.T) {
	mb := &mockStaticBackend{}
	rm := newTestRouteManager(mb)

	route := staticRoute{
		Prefix: netip.MustParsePrefix("10.0.0.0/8"),
		Action: actionForward,
		NextHops: []nextHop{
			{Address: netip.MustParseAddr("192.0.2.1"), Weight: 1},
			{Address: netip.MustParseAddr("192.0.2.2"), Weight: 1},
		},
	}
	if err := rm.applyRoutes([]staticRoute{route}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}
	if len(mb.paths) != 1 || len(mb.paths[0].ECMP) != 1 {
		t.Fatalf("setup: want one Path with one equal-cost sibling, got %+v", mb.paths)
	}

	// The first next-hop goes down, the way watchBFD marks it.
	rm.mu.Lock()
	rs := rm.routes[routeKey{prefix: route.Prefix}]
	rs.nhStates[0].active = false
	err := rm.programRouteLocked(rs)
	rm.mu.Unlock()
	if err != nil {
		t.Fatalf("reprogram after BFD down: %v", err)
	}

	if len(mb.paths) != 2 {
		t.Fatalf("BFD down produced %d Paths in total, want a second one", len(mb.paths))
	}
	survivor := mb.paths[1]
	if survivor.NextHop != netip.MustParseAddr("192.0.2.2") {
		t.Errorf("re-inserted next-hop = %v, want the surviving 192.0.2.2", survivor.NextHop)
	}
	if len(survivor.ECMP) != 0 {
		t.Errorf("re-inserted ECMP = %+v, want none: only one next-hop survives", survivor.ECMP)
	}
}

// TestStaticWithNoInstallDestinationRefuses is the fail-closed half of the sink
// wiring: with neither a shared Loc-RIB nor a route-install channel the route has
// nowhere to go, and the manager says so instead of reporting a route it never
// installed.
func TestStaticWithNoInstallDestinationRefuses(t *testing.T) {
	rm := newRouteManager(&mockStaticBackend{})
	if err := rm.applyProgrammed(fwd("10.0.0.0/8", "192.0.2.1")); err == nil {
		t.Error("a main-table route with no install destination must be refused")
	}
}

// TestStaticWaitingMemberNotSkipped is AC-3 and AC-14 at the route manager: a
// member the candidate declared dynamic (nextHop.Dynamic) is inactive and held,
// never resolved and never a skip. Method, three routes: a main-table mixed
// ECMP group (gateway plus waiting interface) must reach the Loc-RIB through
// the gateway alone; a main-table route whose only member waits must insert
// nothing and stay held; and a named-table route whose only member waits must
// write nothing to the backend, and withdraw nothing when it is deleted,
// because nothing of it was installed.
// PREVENTS: a declared, absent device skipping its route (retried only by an
// unrelated reload), dropping the gateway member of its group, or a removal
// of a route that was never written failing on a device that does not resolve.
func TestStaticWaitingMemberNotSkipped(t *testing.T) {
	gateway := netip.MustParseAddr("192.0.2.1")
	waiting := nextHop{Interface: "pppoe0", Weight: 1, Dynamic: true}
	mixed := staticRoute{
		Prefix:   netip.MustParsePrefix("0.0.0.0/0"),
		Action:   actionForward,
		NextHops: []nextHop{{Address: gateway, Weight: 1}, waiting},
	}
	alone := staticRoute{
		Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
		Action:   actionForward,
		NextHops: []nextHop{waiting},
	}
	named := staticRoute{
		Prefix:   netip.MustParsePrefix("203.0.113.0/24"),
		Table:    100,
		Action:   actionForward,
		NextHops: []nextHop{waiting},
	}

	mb := &mockStaticBackend{}
	rm := newTestRouteManager(mb)
	if err := rm.applyRoutes([]staticRoute{mixed, alone, named}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}

	rm.mu.Lock()
	if len(rm.skipped) != 0 {
		t.Errorf("skipped = %+v, want none: a waiting member is never a skip", rm.skipped)
	}
	for _, r := range []staticRoute{mixed, alone, named} {
		rs, held := rm.routes[routeKey{table: r.Table, prefix: r.Prefix}]
		if !held {
			t.Errorf("route %v table %d not held, want it held with its member waiting", r.Prefix, r.Table)
			continue
		}
		for _, nhs := range rs.nhStates {
			if nhs.nh.Dynamic == nhs.active {
				t.Errorf("route %v member %+v active = %v, want active only for the gateway", r.Prefix, nhs.nh, nhs.active)
			}
		}
	}
	rm.mu.Unlock()

	if len(mb.paths) != 1 {
		t.Fatalf("inserted %d Paths, want one: the mixed group through its gateway", len(mb.paths))
	}
	if p := mb.paths[0]; p.NextHop != gateway || p.Interface != "" || len(p.ECMP) != 0 {
		t.Errorf("mixed group Path = next-hop %v interface %q ECMP %+v, want %v alone", p.NextHop, p.Interface, p.ECMP, gateway)
	}
	for _, r := range mb.applied {
		if r.Prefix != mixed.Prefix {
			t.Errorf("installed %v, want only the mixed group's prefix", r.Prefix)
		}
	}

	if err := rm.applyRoutes([]staticRoute{mixed, alone}); err != nil {
		t.Fatalf("applyRoutes deleting the named-table route: %v", err)
	}
	if len(mb.removed) != 0 {
		t.Errorf("removed %+v, want nothing: the deleted route was never installed", mb.removed)
	}
}

// mainOps indexes one event's Loc-RIB writes by prefix, failing the test when
// a prefix was written twice: each route owes one write per event.
func mainOps(t *testing.T, ops []*staticOp) map[netip.Prefix]*staticOp {
	t.Helper()
	byPrefix := make(map[netip.Prefix]*staticOp, len(ops))
	for _, op := range ops {
		if _, dup := byPrefix[op.route.Prefix]; dup {
			t.Fatalf("prefix %v written twice in one event: %+v", op.route.Prefix, ops)
		}
		byPrefix[op.route.Prefix] = op
	}
	return byPrefix
}

// requireGatewayAlone checks a Loc-RIB insert that carries the gateway as its
// only member.
func requireGatewayAlone(t *testing.T, step string, op *staticOp, gateway netip.Addr) {
	t.Helper()
	if op == nil {
		t.Fatalf("%s: the mixed route owed an insert and was not written", step)
	}
	if op.verb != "insert" {
		t.Fatalf("%s: mixed route verb = %q, want insert: a route with one active member is never withdrawn", step, op.verb)
	}
	if op.path.NextHop != gateway || op.path.Interface != "" || len(op.path.ECMP) != 0 {
		t.Fatalf("%s: mixed Path = next-hop %v interface %q ECMP %+v, want %v alone", step, op.path.NextHop, op.path.Interface, op.path.ECMP, gateway)
	}
}

// requireBothMembers checks a Loc-RIB insert of the mixed group with both
// members and their weights.
func requireBothMembers(t *testing.T, step string, op *staticOp, gateway netip.Addr, dev string) {
	t.Helper()
	if op == nil {
		t.Fatalf("%s: the mixed route owed an insert and was not written", step)
	}
	if op.verb != "insert" {
		t.Fatalf("%s: mixed route verb = %q, want insert", step, op.verb)
	}
	if op.path.NextHop != gateway || op.path.Weight != 1 {
		t.Fatalf("%s: mixed Path first member = %v weight %d, want %v weight 1", step, op.path.NextHop, op.path.Weight, gateway)
	}
	if len(op.path.ECMP) != 1 || op.path.ECMP[0].Interface != dev || op.path.ECMP[0].Weight != 3 {
		t.Fatalf("%s: mixed Path ECMP = %+v, want %s weight 3", step, op.path.ECMP, dev)
	}
}

// requireDeviceAlone checks a Loc-RIB insert of the route through the device
// alone.
func requireDeviceAlone(t *testing.T, step string, op *staticOp, dev string) {
	t.Helper()
	if op == nil {
		t.Fatalf("%s: the interface route owed an insert and was not written", step)
	}
	if op.verb != "insert" {
		t.Fatalf("%s: interface route verb = %q, want insert", step, op.verb)
	}
	if op.path.Interface != dev || op.path.NextHop.IsValid() || len(op.path.ECMP) != 0 {
		t.Fatalf("%s: interface Path = next-hop %v interface %q ECMP %+v, want %s alone", step, op.path.NextHop, op.path.Interface, op.path.ECMP, dev)
	}
}

// TestStaticMainTableFollowsDevice is AC-3 and AC-14 at the route manager:
// link events on a declared on-demand interface drive the main-table routes
// through the Loc-RIB. Method: a fake linkSource delivers the events, a
// recording sink reports each Loc-RIB write on a channel, and a fake iface
// backend answers the device so the insert-time resolvability check passes,
// as it does once the device exists. Two routes name the device: one alone
// (AC-3) and a mixed group with gateway 192.0.2.1 (AC-14). The device starts
// absent, comes up, is deleted and comes back.
// PREVENTS: a main-table route through a pppoe-client that never installs,
// stays in the Loc-RIB after the session drops, or is not re-inserted after
// the reconnect; a mixed group withdrawn while its gateway is active.
func TestStaticMainTableFollowsDevice(t *testing.T) {
	const dev = "zemainppp0" // unique: iface.Resolve caches per logical name
	loadLinkTestIfaceBackend(t, map[string]int{dev: 7})
	gateway := netip.MustParseAddr("192.0.2.1")
	waiting := nextHop{Interface: dev, Weight: 3, Dynamic: true}
	alone := staticRoute{
		Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
		Action:   actionForward,
		NextHops: []nextHop{waiting},
	}
	mixed := staticRoute{
		Prefix:   netip.MustParsePrefix("0.0.0.0/0"),
		Action:   actionForward,
		NextHops: []nextHop{{Address: gateway, Weight: 1}, waiting},
	}

	rec := newOpRecorder()
	links := newFakeLinks()
	mgr := newLinkTestManager(rec, links)

	if err := mgr.applyRoutes([]staticRoute{alone, mixed}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}
	ops := rec.next(t, 1)
	if ops[0].route.Prefix != mixed.Prefix {
		t.Fatalf("commit, device absent: wrote %v, want only the mixed route %v", ops[0].route.Prefix, mixed.Prefix)
	}
	requireGatewayAlone(t, "commit, device absent", ops[0], gateway)
	rec.none(t)
	mgr.mu.Lock()
	skipped := len(mgr.skipped)
	_, held := mgr.routes[routeKey{prefix: alone.Prefix}]
	mgr.mu.Unlock()
	if skipped != 0 {
		t.Fatalf("skipped %d routes, want none: a waiting member is never a skip", skipped)
	}
	if !held {
		t.Fatalf("route %v not held while its device is absent", alone.Prefix)
	}

	links.send(t, dev, iface.LinkUp, 7)
	byPrefix := mainOps(t, rec.next(t, 2))
	requireDeviceAlone(t, "device up", byPrefix[alone.Prefix], dev)
	requireBothMembers(t, "device up", byPrefix[mixed.Prefix], gateway, dev)

	links.send(t, dev, iface.LinkDown, 7)
	byPrefix = mainOps(t, rec.next(t, 2))
	if op := byPrefix[alone.Prefix]; op == nil || op.verb != "remove" {
		t.Fatalf("device deleted: interface route write = %+v, want its Loc-RIB path removed", op)
	}
	requireGatewayAlone(t, "device deleted", byPrefix[mixed.Prefix], gateway)

	links.send(t, dev, iface.LinkUp, 9)
	byPrefix = mainOps(t, rec.next(t, 2))
	requireDeviceAlone(t, "device recreated", byPrefix[alone.Prefix], dev)
	requireBothMembers(t, "device recreated", byPrefix[mixed.Prefix], gateway, dev)
	rec.none(t)

	mgr.shutdown()
	rec.next(t, 2)
	if got := links.cancels(dev); got != 1 {
		t.Errorf("%s subscription ended %d times at shutdown, want once", dev, got)
	}
}

// VALIDATES: AC-4 -- static next-table routes in default (next-table red ->
// table 1001) and in a named network instance (surfprotect table 1001
// next-table default -> table 254) lower into each owning table's Loc-RIB as
// unicast paths with NextHopTableID set, no NextHop/Interface, preserved
// DistanceOverride/Tag, and show rib static reporting forwarding-action
// "next-table" and next-table target name.
// PREVENTS: staticPath dropping NextHopTableID, putting surfprotect routes in
// the main table, or refusing targetless next-table paths.
func TestStaticNextTableLocRIBLowering(t *testing.T) {
	sections := []sdk.ConfigSection{
		{
			Root: "network",
			Data: `{"network":{"instance":{"surfprotect":{"table":"1001"},"red":{"table":"1002"}}}}`,
		},
		{
			Root: pluginName,
			Data: `{"static":{"table":{"default":{"route":{"10.2.0.0/24":{"next-table":"red","distance":15,"tag":77}}}}}}`,
		},
		{
			Root:            instanceRoot,
			NetworkInstance: "surfprotect",
			Table:           1001,
			Data:            `{"network":{"instance":{"surfprotect":{"static":{"route":{"192.0.2.0/24":{"next-table":"default"}}}}}}}`,
		},
	}

	routes, found, err := verifyCandidateStatic(sections)
	if err != nil {
		t.Fatalf("verifyCandidateStatic: %v", err)
	}
	if !found || len(routes) != 2 {
		t.Fatalf("verifyCandidateStatic found=%v len=%d, want true and 2", found, len(routes))
	}

	tables := locrib.NewTableSet()
	rm := newRouteManager(&mockStaticBackend{})
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))
	if err := rm.applyRoutes(routes); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}

	mainPath, ok := tables.Main().Best(family.IPv4Unicast, netip.MustParsePrefix("10.2.0.0/24"))
	if !ok {
		t.Fatal("default table missing 10.2.0.0/24 next-table route")
	}
	if mainPath.RouteType != routetype.Unicast {
		t.Errorf("main RouteType = %v, want Unicast", mainPath.RouteType)
	}
	if mainPath.NextHopTableID != 1002 {
		t.Errorf("main NextHopTableID = %d, want 1002", mainPath.NextHopTableID)
	}
	if mainPath.NextHop.IsValid() || mainPath.Interface != "" {
		t.Errorf("main next-table path carried unexpected target: nh=%v iface=%q", mainPath.NextHop, mainPath.Interface)
	}
	if !mainPath.HasDistanceOverride || mainPath.DistanceOverride != 15 {
		t.Errorf("main distance = (%d,%v), want (15,true)", mainPath.DistanceOverride, mainPath.HasDistanceOverride)
	}
	if !mainPath.HasTag || mainPath.Tag != 77 {
		t.Errorf("main tag = (%d,%v), want (77,true)", mainPath.Tag, mainPath.HasTag)
	}

	surfRIB, err := tables.Table(1001)
	if err != nil {
		t.Fatalf("tables.Table(1001): %v", err)
	}
	surfPath, ok := surfRIB.Best(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"))
	if !ok {
		t.Fatal("surfprotect table 1001 missing 192.0.2.0/24 next-table route")
	}
	if surfPath.RouteType != routetype.Unicast {
		t.Errorf("surfprotect RouteType = %v, want Unicast", surfPath.RouteType)
	}
	if surfPath.NextHopTableID != 254 {
		t.Errorf("surfprotect NextHopTableID = %d, want 254", surfPath.NextHopTableID)
	}

	var query ribrows.Query
	rows := rm.ribRows(&query)
	if len(rows) != 2 {
		t.Fatalf("show rib static rows = %d, want 2", len(rows))
	}
	if rows[0].Attributes.ForwardingAction != "next-table" || rows[0].Attributes.NextTable != "red" {
		t.Errorf("row[0] attrs = %+v, want forwarding-action=next-table next-table=red", rows[0].Attributes)
	}
	if rows[1].Attributes.ForwardingAction != "next-table" || rows[1].Attributes.NextTable != "default" {
		t.Errorf("row[1] attrs = %+v, want forwarding-action=next-table next-table=default", rows[1].Attributes)
	}
}

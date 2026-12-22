// VALIDATES: applyRouteInstall, and parseRouteRemove with removeRoutes, apply a
// forked plugin's route batch to the engine Loc-RIB, resolving the protocol NAME
// to this process's ProtocolID (AC-1/2/3/6/7).
// PREVENTS: a numeric ProtocolID trusted across processes misattributing routes;
// a malformed entry producing a zero-Source Path or a partial batch apply.

package server

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func v4u() family.Family { return family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast} }

func mustPfx(t *testing.T, s string) netip.Prefix {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		t.Fatalf("parse prefix %q: %v", s, err)
	}
	return p
}

func init() {
	// resolveProtocol now LOOKS UP the protocol (ProtocolIDOf) and rejects unknown
	// names, so the test protocol names must be registered in this process first --
	// mirroring how the engine binary registers in-tree protocols (e.g. "ospf") at
	// package init. Names not registered here exercise the reject-unknown path.
	for _, n := range []string{"test-proto-install", "test-proto-remove", "test-batch", "test-ecmp", "test-disconnect"} {
		redistevents.RegisterProtocol(n)
	}
}

// TestApplyRouteInstallRejectsUnknownProtocol: ISSUE 1 -- a protocol name the
// engine never registered is REJECTED (not registered-on-demand), so wire input
// cannot pollute or exhaust (panic) the process-global redistevents registry.
func TestApplyRouteInstallRejectsUnknownProtocol(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
		TableID: networkinstance.DefaultTableID, Protocol: "totally-unregistered-xyz", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.7.0.0/24", NextHop: "192.0.2.9", DistanceOverride: distanceOf(110),
	}}}
	keys, err := applyRouteInstall(tables, in)
	if err == nil {
		t.Fatal("expected error for an unknown (unregistered) protocol name")
	}
	if len(keys) != 0 {
		t.Errorf("installed %d routes; want 0 for unknown protocol", len(keys))
	}
	if _, ok := rib.Best(v4u(), mustPfx(t, "10.7.0.0/24")); ok {
		t.Error("route inserted despite unknown protocol")
	}
}

// TestApplyRouteInstallInsertsPath: AC-1 -- a route-install entry becomes a valid
// locrib.Path in the engine RIB with every field carried through.
func TestApplyRouteInstallInsertsPath(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
		TableID:          networkinstance.DefaultTableID,
		Protocol:         "test-proto-install",
		AFI:              uint16(family.AFIIPv4),
		SAFI:             uint8(family.SAFIUnicast),
		Prefix:           "10.1.0.0/24",
		Instance:         0,
		NextHop:          "192.0.2.1",
		DistanceOverride: distanceOf(110),
		Metric:           42,
	}}}
	n, err := applyRouteInstall(tables, in)
	if err != nil {
		t.Fatalf("applyRouteInstall: %v", err)
	}
	if len(n) != 1 {
		t.Fatalf("installed = %d, want 1", len(n))
	}
	best, ok := rib.Best(v4u(), mustPfx(t, "10.1.0.0/24"))
	if !ok {
		t.Fatal("route not present in Loc-RIB")
	}
	if best.NextHop != netip.MustParseAddr("192.0.2.1") {
		t.Errorf("next-hop = %v, want 192.0.2.1", best.NextHop)
	}
	if best.AdminDistance != 110 || best.Metric != 42 {
		t.Errorf("admin/metric = %d/%d, want 110/42", best.AdminDistance, best.Metric)
	}
}

// TestApplyRouteInstallResolvesProtocolByName: AC-2 -- the wire NAME is resolved
// to THIS process's ProtocolID; the numeric id is never trusted from the wire.
func TestApplyRouteInstallResolvesProtocolByName(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	const name = "test-proto-resolve"
	want := redistevents.RegisterProtocol(name) // this process's id for the name
	in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
		TableID: networkinstance.DefaultTableID, Protocol: name, AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.2.0.0/24", NextHop: "192.0.2.2", DistanceOverride: distanceOf(110),
	}}}
	if _, err := applyRouteInstall(tables, in); err != nil {
		t.Fatalf("applyRouteInstall: %v", err)
	}
	best, ok := rib.Best(v4u(), mustPfx(t, "10.2.0.0/24"))
	if !ok {
		t.Fatal("route not present")
	}
	if best.Source != want {
		t.Errorf("Source = %d, want %d (resolved from name %q)", best.Source, want, name)
	}
	if got := redistevents.ProtocolName(best.Source); got != name {
		t.Errorf("ProtocolName(Source) = %q, want %q", got, name)
	}
}

// TestApplyRouteRemoveWithdrawsPath: AC-3 -- remove withdraws exactly the named
// (Source, Instance) path.
func TestApplyRouteRemoveWithdrawsPath(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	const name = "test-proto-remove"
	install := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
		TableID: networkinstance.DefaultTableID, Protocol: name, AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.3.0.0/24", NextHop: "192.0.2.3", DistanceOverride: distanceOf(110),
	}}}
	if _, err := applyRouteInstall(tables, install); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, ok := rib.Best(v4u(), mustPfx(t, "10.3.0.0/24")); !ok {
		t.Fatal("precondition: route should be present after install")
	}
	remove := rpc.RouteRemoveInput{Routes: []rpc.RouteRemoveEntry{{
		TableID: networkinstance.DefaultTableID, Protocol: name, AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "10.3.0.0/24", Instance: 0,
	}}}
	n, err := parseRouteRemove(remove)
	if err != nil {
		t.Fatalf("parseRouteRemove: %v", err)
	}
	removeRoutes(tables, n)
	if len(n) != 1 {
		t.Fatalf("removed = %d, want 1", len(n))
	}
	if _, ok := rib.Best(v4u(), mustPfx(t, "10.3.0.0/24")); ok {
		t.Error("route still present after remove")
	}
}

// TestApplyRouteInstallRejectsBadProtocolName: AC-6 -- empty or over-long protocol
// names are rejected and nothing is inserted (never a zero-Source Path).
func TestApplyRouteInstallRejectsBadProtocolName(t *testing.T) {
	cases := map[string]string{
		"empty":     "",
		"oversized": string(make([]byte, maxProtocolNameLen+1)),
	}
	for label, name := range cases {
		t.Run(label, func(t *testing.T) {
			tables := locrib.NewTableSet()
			rib := tables.Main()
			in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
				TableID: networkinstance.DefaultTableID, Protocol: name, AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
				Prefix: "10.4.0.0/24", NextHop: "192.0.2.4", DistanceOverride: distanceOf(110),
			}}}
			n, err := applyRouteInstall(tables, in)
			if err == nil {
				t.Fatal("expected error for bad protocol name")
			}
			if len(n) != 0 {
				t.Errorf("installed = %d, want 0 on error", len(n))
			}
			if _, ok := rib.Best(v4u(), mustPfx(t, "10.4.0.0/24")); ok {
				t.Error("route inserted despite bad protocol name")
			}
		})
	}
}

// TestApplyRouteInstallBatchAtomicOnBadEntry: a malformed entry fails the whole
// batch before ANY partial apply (build-all-then-apply).
func TestApplyRouteInstallBatchAtomicOnBadEntry(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{
		{TableID: networkinstance.DefaultTableID, Protocol: "test-batch", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
			Prefix: "10.5.0.0/24", NextHop: "192.0.2.5", DistanceOverride: distanceOf(110)},
		{TableID: networkinstance.DefaultTableID, Protocol: "test-batch", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
			Prefix: "not-a-prefix", NextHop: "192.0.2.6", DistanceOverride: distanceOf(110)},
	}}
	if _, err := applyRouteInstall(tables, in); err == nil {
		t.Fatal("expected error for malformed prefix in batch")
	}
	if _, ok := rib.Best(v4u(), mustPfx(t, "10.5.0.0/24")); ok {
		t.Error("first (valid) entry applied despite batch error; want all-or-nothing")
	}
}

// TestApplyRouteInstallECMP: AC-7 -- two entries for one prefix with distinct
// Instances both land as distinct (Source, Instance) paths.
func TestApplyRouteInstallECMP(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	const name = "test-ecmp"
	in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{
		{TableID: networkinstance.DefaultTableID, Protocol: name, AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
			Prefix: "10.6.0.0/24", Instance: 0, NextHop: "192.0.2.7", DistanceOverride: distanceOf(110), Metric: 5},
		{TableID: networkinstance.DefaultTableID, Protocol: name, AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
			Prefix: "10.6.0.0/24", Instance: 1, NextHop: "192.0.2.8", DistanceOverride: distanceOf(110), Metric: 5},
	}}
	if _, err := applyRouteInstall(tables, in); err != nil {
		t.Fatalf("applyRouteInstall: %v", err)
	}
	g, ok := rib.Lookup(v4u(), mustPfx(t, "10.6.0.0/24"))
	if !ok {
		t.Fatal("prefix not present")
	}
	if len(g.Paths) != 2 {
		t.Fatalf("path count = %d, want 2 (distinct instances)", len(g.Paths))
	}
}

// TestWithdrawPluginRoutesOnDisconnect: AC-8 -- a forked plugin's routes are
// withdrawn from the engine Loc-RIB when it disconnects (no stale routes). Uses
// locrib.Default() (the engine singleton, non-nil in tests) with a TEST-NET prefix
// so it does not collide with other tests' entries.
func TestWithdrawPluginRoutesOnDisconnect(t *testing.T) {
	s := &Server{}
	tables := locrib.DefaultTables()
	rib := tables.Main()
	in := rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{{
		TableID: networkinstance.DefaultTableID, Protocol: "test-disconnect", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
		Prefix: "198.51.100.0/24", NextHop: "192.0.2.20", DistanceOverride: distanceOf(110),
	}}}
	keys, err := applyRouteInstall(tables, in)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	s.recordInstalled("ospf-disc", keys)
	if _, ok := rib.Best(v4u(), mustPfx(t, "198.51.100.0/24")); !ok {
		t.Fatal("precondition: route should be installed")
	}
	s.withdrawPluginRoutes("ospf-disc") // simulate disconnect
	if _, ok := rib.Best(v4u(), mustPfx(t, "198.51.100.0/24")); ok {
		t.Error("route still present after plugin disconnect; AC-8 stale-route cleanup failed")
	}
}

// TestUnrecordStopsWithdrawal: a route the plugin explicitly withdrew (unrecord) is
// no longer withdrawn again on disconnect (bookkeeping is exact).
func TestUnrecordStopsWithdrawal(t *testing.T) {
	s := &Server{}
	keys := []routeKey{{table: networkinstance.DefaultTableID, fam: v4u(), prefix: mustPfx(t, "203.0.113.0/24"), source: redistevents.RegisterProtocol("test-unrecord"), instance: 0}}
	s.recordInstalled("p", keys)
	s.unrecordInstalled("p", keys)
	s.routeMu.Lock()
	_, tracked := s.installedByPlugin["p"]
	s.routeMu.Unlock()
	if tracked {
		t.Error("plugin still tracked after all its routes were unrecorded")
	}
}

type captureRouteInstallClient struct {
	installed []rpc.RouteInstallEntry
}

func (c *captureRouteInstallClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	c.installed = append(c.installed, routes...)
	return uint32(len(routes)), nil
}

func (c *captureRouteInstallClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	return uint32(len(routes)), nil
}

func (c *captureRouteInstallClient) Close() error { return nil }

// TestPathMTUEqualAndRouteInstallRPC verifies that PathMTU survives the full
// forked route-install path (routeinstall.Sink -> JSON -> applyRouteInstall ->
// locrib) and that a PathMTU-only update triggers a Loc-RIB update without
// creating a second path entry.
//
// VALIDATES: AC-7 -- PathMTU round-trips across routeinstall.Sink and
// applyRouteInstall into locrib, and Path.Equal detects PathMTU-only changes.
// PREVENTS: forked RSVP-TE ingress LSPs dropping PathMTU on install or
// suppressing PathMTU updates across the RPC boundary.
func TestPathMTUEqualAndRouteInstallRPC(t *testing.T) {
	tables := locrib.NewTableSet()
	rib := tables.Main()
	src, ok := redistevents.ProtocolIDOf("test-proto-install")
	if !ok {
		t.Fatal("test-proto-install not registered")
	}
	pfx := mustPfx(t, "10.99.0.0/24")
	var changes []locrib.Change
	unsub := rib.OnChange(func(c locrib.Change) {
		changes = append(changes, c)
	})
	defer unsub()

	sendThroughWire := func(p locrib.Path) {
		t.Helper()
		cc := &captureRouteInstallClient{}
		sink := routeinstall.New(context.Background(), cc)
		sink.InsertForward(v4u(), pfx, p)
		sink.Flush()
		if len(cc.installed) != 1 {
			t.Fatalf("captured entries = %d, want 1", len(cc.installed))
		}
		wire, err := json.Marshal(rpc.RouteInstallInput{Routes: cc.installed})
		if err != nil {
			t.Fatalf("marshal RouteInstallInput: %v", err)
		}
		var in rpc.RouteInstallInput
		if err := json.Unmarshal(wire, &in); err != nil {
			t.Fatalf("unmarshal RouteInstallInput: %v", err)
		}
		if _, err := applyRouteInstall(tables, in); err != nil {
			t.Fatalf("applyRouteInstall: %v", err)
		}
	}

	initial := locrib.Path{
		Source:              src,
		Instance:            11,
		NextHop:             netip.MustParseAddr("192.0.2.99"),
		DistanceOverride:    100,
		HasDistanceOverride: true,
		Labels:              []uint32{200},
		PathMTU:             1400,
	}
	sendThroughWire(initial)

	best, ok := rib.Best(v4u(), pfx)
	if !ok {
		t.Fatal("route not installed in Loc-RIB")
	}
	if best.PathMTU != 1400 {
		t.Errorf("PathMTU = %d, want 1400", best.PathMTU)
	}
	if !slices.Equal(best.Labels, []uint32{200}) {
		t.Errorf("Labels = %v, want [200]", best.Labels)
	}
	if len(changes) != 1 || changes[0].Kind != locrib.ChangeAdd {
		t.Fatalf("changes after add = %+v, want 1 ChangeAdd", changes)
	}

	// Update only PathMTU: same key replaces in place and fires ChangeUpdate.
	updated := initial
	updated.PathMTU = 1380
	sendThroughWire(updated)

	best, ok = rib.Best(v4u(), pfx)
	if !ok {
		t.Fatal("route missing after PathMTU update")
	}
	if best.PathMTU != 1380 {
		t.Errorf("updated PathMTU = %d, want 1380", best.PathMTU)
	}
	group, ok := rib.Lookup(v4u(), pfx)
	if !ok || len(group.Paths) != 1 {
		t.Fatalf("path count after PathMTU update = %d, want 1", len(group.Paths))
	}
	if len(changes) != 2 || changes[1].Kind != locrib.ChangeUpdate {
		t.Fatalf("changes after PathMTU update = %+v, want 2 with ChangeUpdate", changes)
	}

	// Re-applying identical PathMTU emits no extra change.
	sendThroughWire(updated)
	if len(changes) != 2 {
		t.Errorf("changes after identical re-apply = %d, want 2", len(changes))
	}
}

// routeChain adapts a function into a ribpolicy.Chain for the gate tests.
type routeChain func(r ribpolicy.Route) ribpolicy.Verdict

func (f routeChain) Evaluate(r ribpolicy.Route) ribpolicy.Verdict { return f(r) } //nolint:gocritic // hugeParam: the Chain signature passes Route by value

// TestRouteInstallTagReachesGate: AC-11 forked and R-8. A forked producer's
// route-install entry carries tag, has-tag, level and ospf-route-type over
// the JSON wire, and the engine rebuilds them on the Path, so the Loc-RIB gate
// judges the tag the plugin sent: a central chain holding the compiled
// `match { action reject; tag [ 4242 ]; }` hides the tagged route. An entry
// that omits the fields (an older plugin) reaches the gate as a route that
// carries no tag, never as tag 0. A level or path type outside the numbering
// fails the batch.
func TestRouteInstallTagReachesGate(t *testing.T) {
	when4242, err := policy.CompileRouteWhen(map[string]any{"tag": []any{"4242"}}, nil)
	if err != nil {
		t.Fatalf("compile when: %v", err)
	}
	var seen []ribpolicy.Route
	var mu sync.Mutex
	rejectTag := routeChain(func(r ribpolicy.Route) ribpolicy.Verdict {
		mu.Lock()
		seen = append(seen, r)
		mu.Unlock()
		if matched, err := when4242.Matches(&r); err != nil || matched {
			return ribpolicy.Verdict{Action: ribpolicy.ActionReject}
		}
		return ribpolicy.Verdict{Action: ribpolicy.ActionAccept}
	})
	snap, err := ribpolicy.NewSnapshot(nil, rejectTag)
	if err != nil {
		t.Fatalf("NewSnapshot: %v", err)
	}
	ribpolicy.Set(snap)
	t.Cleanup(func() { ribpolicy.Set(nil) })

	// The entries cross the JSON wire, as from a forked plugin.
	wire, err := json.Marshal(rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{
		{TableID: networkinstance.DefaultTableID, Protocol: "test-proto-install", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
			Prefix: "10.42.0.0/24", NextHop: "192.0.2.1", Tag: 4242, HasTag: true, Level: 2, OSPFRouteType: 4},
		{TableID: networkinstance.DefaultTableID, Protocol: "test-proto-install", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast),
			Prefix: "10.43.0.0/24", NextHop: "192.0.2.1"},
	}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var in rpc.RouteInstallInput
	if err := json.Unmarshal(wire, &in); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	tables := locrib.NewTableSet()
	rib := tables.Main()
	if _, err := applyRouteInstall(tables, in); err != nil {
		t.Fatalf("applyRouteInstall: %v", err)
	}
	if best, ok := rib.Best(v4u(), mustPfx(t, "10.42.0.0/24")); ok {
		t.Fatalf("tagged route selected (%+v): the gate never saw tag 4242", best)
	}
	if _, ok := rib.Best(v4u(), mustPfx(t, "10.43.0.0/24")); !ok {
		t.Fatal("untagged route hidden: an omitted tag reached the gate as a tag")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("gate judged %d routes, want 2", len(seen))
	}
	tagged, untagged := seen[0], seen[1]
	if tagged.Prefix != mustPfx(t, "10.42.0.0/24") {
		tagged, untagged = untagged, tagged
	}
	if tagged.Level != ribpolicy.ISISLevel2 || tagged.OSPFRouteType != ribpolicy.OSPFExternal2 {
		t.Errorf("tagged route reached the gate at level %d route type %d, want 2 and 4", tagged.Level, tagged.OSPFRouteType)
	}
	if untagged.HasTag || untagged.Level != ribpolicy.ISISLevelUnspecified || untagged.OSPFRouteType != ribpolicy.OSPFRouteTypeUnspecified {
		t.Errorf("an entry omitting the fields reached the gate carrying them: %+v", untagged)
	}

	for _, bad := range []rpc.RouteInstallEntry{
		{TableID: networkinstance.DefaultTableID, Protocol: "test-proto-install", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast), Prefix: "10.44.0.0/24", NextHop: "192.0.2.1", Level: 3},
		{TableID: networkinstance.DefaultTableID, Protocol: "test-proto-install", AFI: uint16(family.AFIIPv4), SAFI: uint8(family.SAFIUnicast), Prefix: "10.44.0.0/24", NextHop: "192.0.2.1", OSPFRouteType: 7},
	} {
		if _, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{bad}}); err == nil {
			t.Errorf("entry with level %d route type %d accepted, want refused", bad.Level, bad.OSPFRouteType)
		}
	}
}

const (
	largeTablePlugin = "test-large-table"
	largeTableProto  = "test-disconnect"
)

func makeLargeRouteKeys(count int, protoID redistevents.ProtocolID) []routeKey {
	fam := v4u()
	keys := make([]routeKey, count)
	for i := range count {
		addr := netip.AddrFrom4([4]byte{100, byte(64 + (i >> 16)), byte(i >> 8), byte(i)})
		keys[i] = routeKey{
			table:    networkinstance.DefaultTableID,
			fam:      fam,
			prefix:   netip.PrefixFrom(addr, 32),
			source:   protoID,
			instance: 0,
		}
	}
	return keys
}

// TestWithdrawPluginRoutesLargeTableWithinGrace verifies that withdrawing a
// multi-shard, multi-chunk route table finishes well inside restartCleanupGrace
// (3 s) and leaves no tracked or Loc-RIB routes behind.
//
// VALIDATES: AC-8 chunked batch route withdrawal via withdrawPluginRoutes.
// PREVENTS: large-table plugin restarts expiring restartCleanupGrace (3 s).
func TestWithdrawPluginRoutesLargeTableWithinGrace(t *testing.T) {
	count := 50_000
	if testing.Short() {
		count = 10_000
	}
	protoID, ok := redistevents.ProtocolIDOf(largeTableProto)
	if !ok {
		t.Fatalf("protocol %q not registered", largeTableProto)
	}
	rib := locrib.Default()
	if rib == nil {
		t.Fatal("locrib.Default() returned nil in unit test")
	}

	reg := metrics.NewPrometheusRegistry()
	locrib.SetMetricsRegistry(reg)
	testRange := netip.MustParsePrefix("100.64.0.0/10")
	var removedEvents atomic.Int64
	unsub := rib.OnChange(func(c locrib.Change) {
		if c.Kind == locrib.ChangeRemove && testRange.Contains(c.Prefix.Addr()) {
			removedEvents.Add(1)
		}
	})
	s := &Server{}
	t.Cleanup(func() {
		s.withdrawPluginRoutes(largeTablePlugin)
		unsub()
		locrib.SetMetricsRegistry(nil)
	})

	keys := makeLargeRouteKeys(count, protoID)
	path := locrib.Path{
		Source:              protoID,
		Instance:            0,
		NextHop:             netip.MustParseAddr("192.0.2.20"),
		DistanceOverride:    110,
		HasDistanceOverride: true,
	}
	for i := range keys {
		rib.Insert(keys[i].fam, keys[i].prefix, path)
	}
	s.recordInstalled(largeTablePlugin, keys)

	start := time.Now()
	s.withdrawPluginRoutes(largeTablePlugin)
	elapsed := time.Since(start)

	if elapsed >= restartCleanupGrace {
		t.Fatalf("withdrawPluginRoutes(%d routes) took %s; want < %s", count, elapsed, restartCleanupGrace)
	}
	if got := removedEvents.Load(); got != int64(count) {
		t.Fatalf("ChangeRemove events = %d, want %d", got, count)
	}
	for _, idx := range []int{0, count / 2, count - 1} {
		if _, found := rib.Best(keys[idx].fam, keys[idx].prefix); found {
			t.Fatalf("prefix %s still present in Loc-RIB after withdrawal", keys[idx].prefix)
		}
	}
	s.routeMu.Lock()
	_, tracked := s.installedByPlugin[largeTablePlugin]
	s.routeMu.Unlock()
	if tracked {
		t.Fatal("plugin tracking entry remained after withdrawPluginRoutes")
	}
}

// BenchmarkWithdrawPluginRoutes measures withdrawPluginRoutes across 100k,
// 500k, and 1M installed routes against restartCleanupGrace (3 s).
func BenchmarkWithdrawPluginRoutes(b *testing.B) {
	protoID, ok := redistevents.ProtocolIDOf(largeTableProto)
	if !ok {
		b.Fatalf("protocol %q not registered", largeTableProto)
	}
	rib := locrib.Default()
	if rib == nil {
		b.Fatal("locrib.Default() returned nil in benchmark")
	}
	path := locrib.Path{
		Source:              protoID,
		Instance:            0,
		NextHop:             netip.MustParseAddr("192.0.2.20"),
		DistanceOverride:    110,
		HasDistanceOverride: true,
	}

	cases := []struct {
		name           string
		count          int
		withMetricsSub bool
	}{
		{name: "100k", count: 100_000, withMetricsSub: true},
		{name: "500k", count: 500_000, withMetricsSub: true},
		{name: "1M", count: 1_000_000, withMetricsSub: true},
		{name: "1M_nometa", count: 1_000_000, withMetricsSub: false},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			keys := makeLargeRouteKeys(tc.count, protoID)
			s := &Server{}
			var unsub func()
			if tc.withMetricsSub {
				locrib.SetMetricsRegistry(metrics.NewPrometheusRegistry())
				var seen atomic.Int64
				unsub = rib.OnChange(func(c locrib.Change) {
					if c.Kind == locrib.ChangeRemove {
						seen.Add(1)
					}
				})
			}
			b.Cleanup(func() {
				s.withdrawPluginRoutes(largeTablePlugin)
				if unsub != nil {
					unsub()
				}
				locrib.SetMetricsRegistry(nil)
			})

			b.ResetTimer()
			for range b.N {
				b.StopTimer()
				for i := range keys {
					rib.Insert(keys[i].fam, keys[i].prefix, path)
				}
				s.recordInstalled(largeTablePlugin, keys)
				b.StartTimer()
				s.withdrawPluginRoutes(largeTablePlugin)
			}
		})
	}
}

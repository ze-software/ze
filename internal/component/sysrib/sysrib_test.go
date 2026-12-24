package sysrib

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// testEvent records a single event emitted on the in-memory test EventBus.
type testEvent struct {
	Namespace string
	EventType string
	Payload   any
}

// testEventBus is a minimal ze.EventBus implementation for unit tests.
type testEventBus struct {
	mu       sync.Mutex
	events   []testEvent
	handlers map[string][]func(any)
}

func newTestEventBus() *testEventBus {
	return &testEventBus{
		handlers: make(map[string][]func(any)),
	}
}

func (b *testEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	b.events = append(b.events, testEvent{Namespace: namespace, EventType: eventType, Payload: payload})
	hs := append([]func(any){}, b.handlers[namespace+"/"+eventType]...)
	b.mu.Unlock()
	for _, h := range hs {
		h(payload)
	}
	return 0, nil
}

func (b *testEventBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if handler == nil {
		return func() {}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := namespace + "/" + eventType
	b.handlers[key] = append(b.handlers[key], handler)
	return func() {}
}

func (b *testEventBus) lastEvent() *testEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return nil
	}
	return &b.events[len(b.events)-1]
}

// makePayload builds a typed (bgp-rib, best-change) payload for tests. Returns
// a pointer because that is the shape the typed handle carries on the bus.
func makePayload(protocol string, fam family.Family, changes []incomingChange) *incomingBatch {
	return &incomingBatch{
		Protocol: protocol,
		Family:   fam,
		Changes:  changes,
	}
}

// VALIDATES: AC-4 -- System RIB receives (rib, best-change) for an eBGP route
// (priority 20) and installs it as the system best when no lower-priority
// route exists.
// PREVENTS: System RIB not selecting correct winner.
func TestSysRIBSelectByPriority(t *testing.T) {
	bus := newTestEventBus()
	useForwardingBus(t, bus)
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)

	// eBGP route arrives with priority 20.
	payload := makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20},
	})
	fam, changes := s.offerCandidates(payload)
	assert.Equal(t, family.IPv4Unicast, fam)

	require.Len(t, changes, 1)
	assert.Equal(t, routeaction.Add, changes[0].Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), changes[0].Prefix)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), changes[0].NextHop)
	assert.Equal(t, "bgp", changes[0].Protocol)
}

// VALIDATES: AC-5 -- System RIB has static (priority 10) and eBGP (priority 20)
// for same prefix. Static wins.
// PREVENTS: Higher-priority (lower number) route not winning.
func TestSysRIBStaticWinsOverBGP(t *testing.T) {
	bus := newTestEventBus()
	useForwardingBus(t, bus)
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)

	// BGP route first.
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20},
	}))

	// Static route arrives with lower priority (wins).
	_, changes := s.offerCandidates(makePayload("static", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("10.0.0.1"), Priority: 10},
	}))

	require.Len(t, changes, 1)
	assert.Equal(t, routeaction.Update, changes[0].Action)
	assert.Equal(t, netip.MustParseAddr("10.0.0.1"), changes[0].NextHop, "static next-hop should win")
	assert.Equal(t, "static", changes[0].Protocol)
}

// TestStaticWinnerLeavesNoFibVPPRoute offers a static and a BGP route for one
// prefix in each order, and keeps what a FIB writer such as fib-vpp holds after
// the changes the system RIB gives it.
//
// VALIDATES: A-6 of spec-bgp-netns -- the writer holds one route of the main
// table for the prefix, the static one, so its priority in VPP orders no static
// route against a learned one.
// PREVENTS: a BGP route that reaches VPP beside a better static route. Red when
// the system RIB publishes the route that lost.
func TestStaticWinnerLeavesNoFibVPPRoute(t *testing.T) {
	prefix := netip.MustParsePrefix("10.0.0.0/24")
	staticHop := netip.MustParseAddr("10.0.0.1")
	type offer struct {
		protocol string
		change   incomingChange
	}
	bgp := offer{"bgp", incomingChange{Action: routeaction.Add, Prefix: prefix, NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20}}
	bgpMoved := offer{"bgp", incomingChange{Action: routeaction.Update, Prefix: prefix, NextHop: netip.MustParseAddr("192.168.1.2"), Priority: 20}}
	static := offer{"static", incomingChange{Action: routeaction.Add, Prefix: prefix, NextHop: staticHop, Priority: 10}}

	type routeKey struct {
		table  uint32
		prefix netip.Prefix
	}
	type route struct {
		protocol string
		nextHop  netip.Addr
	}
	for name, offers := range map[string][]offer{
		"BGP first":           {bgp, static},
		"static first":        {static, bgp},
		"BGP moves afterward": {bgp, static, bgpMoved},
	} {
		t.Run(name, func(t *testing.T) {
			useForwardingBus(t, newTestEventBus())
			s := newCandidateForwardingFixture(t, fixtureRouteOverride)
			held := make(map[routeKey]route)
			for _, o := range offers {
				_, changes := s.offerCandidates(makePayload(o.protocol, family.IPv4Unicast, []incomingChange{o.change}))
				for i := range changes {
					key := routeKey{table: changes[i].TableID, prefix: changes[i].Prefix}
					if changes[i].Action == routeaction.Withdraw {
						delete(held, key)
						continue
					}
					held[key] = route{protocol: changes[i].Protocol, nextHop: changes[i].NextHop}
				}
			}
			assert.Equal(t, map[routeKey]route{
				{table: mainTable, prefix: prefix}: {protocol: "static", nextHop: staticHop},
			}, held)
		})
	}
}

// VALIDATES: AC-6 -- Static route withdrawn, BGP route still exists.
// BGP becomes system best with action "update".
// PREVENTS: Fallback to remaining protocol not working.
func TestSysRIBFallback(t *testing.T) {
	bus := newTestEventBus()
	useForwardingBus(t, bus)
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)

	// Install both routes.
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20},
	}))
	s.offerCandidates(makePayload("static", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("10.0.0.1"), Priority: 10},
	}))

	// Withdraw static.
	_, changes := s.offerCandidates(makePayload("static", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Withdraw, Prefix: netip.MustParsePrefix("10.0.0.0/24")},
	}))

	require.Len(t, changes, 1)
	assert.Equal(t, routeaction.Update, changes[0].Action)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), changes[0].NextHop, "BGP should become system best")
	assert.Equal(t, "bgp", changes[0].Protocol)
}

// VALIDATES: AC-7 -- All routes withdrawn for prefix. System RIB emits
// (sysrib, best-change) with action "withdraw".
// PREVENTS: Stale entries remaining in system RIB.
func TestSysRIBWithdrawAll(t *testing.T) {
	bus := newTestEventBus()
	useForwardingBus(t, bus)
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)

	// Install and then withdraw using IPv6 family.
	s.offerCandidates(makePayload("bgp", family.IPv6Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("2001:db8::/32"), NextHop: netip.MustParseAddr("fe80::1"), Priority: 20},
	}))

	_, changes := s.offerCandidates(makePayload("bgp", family.IPv6Unicast, []incomingChange{
		{Action: routeaction.Withdraw, Prefix: netip.MustParsePrefix("2001:db8::/32")},
	}))

	require.Len(t, changes, 1)
	assert.Equal(t, routeaction.Withdraw, changes[0].Action)
	assert.Equal(t, netip.MustParsePrefix("2001:db8::/32"), changes[0].Prefix)
}

// VALIDATES: Loc-RIB remove notifications carry no protocol name but still
// withdraw the whole prefix from sysrib.
// PREVENTS: Session teardown leaving stale FIB routes when the last BGP path
// disappears from the shared Loc-RIB.
func TestSysRIBWithdrawAllWithoutProtocol(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)
	pfx := netip.MustParsePrefix("10.0.0.0/24")

	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: pfx, NextHop: netip.MustParseAddr("192.0.2.1"), Priority: 20},
	}))

	_, changes := s.offerCandidates(makePayload("", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Withdraw, Prefix: pfx},
	}))

	require.Len(t, changes, 1)
	assert.Equal(t, routeaction.Withdraw, changes[0].Action)
	assert.Equal(t, pfx, changes[0].Prefix)
}

// VALIDATES: AC-4 -- System RIB emits (sysrib, best-change) on system best change.
// PREVENTS: EventBus events not being published.
// The change goes the way the worker sends it: ordered by orderForwarding, then
// handed to the daemon's routing-view output (routeViewAuthority.publish) on the
// fixture's own session, which emits it on the bus the server owns.
func TestSysRIBPublishChange(t *testing.T) {
	bus := newTestEventBus()
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)

	payload := makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20},
	})
	_, changes := s.offerCandidates(payload)
	require.Len(t, changes, 1)

	batches, err := orderForwarding(map[family.Family][]outgoingChange{family.IPv4Unicast: changes}, 0)
	require.NoError(t, err)
	require.Len(t, batches, 1)
	_, err = s.authority.publish(t.Context(), s.owner,
		routeViewPublication{Session: s.session, Operation: 1, Batch: batches[0]}, bus)
	require.NoError(t, err)

	evt := bus.lastEvent()
	require.NotNil(t, evt)
	assert.Equal(t, "system-rib", evt.Namespace)
	assert.Equal(t, sysribevents.EventBestChange, evt.EventType)

	batchPtr, ok := evt.Payload.(*outgoingBatch)
	require.True(t, ok, "expected *outgoingBatch payload, got %T", evt.Payload)
	batch := *batchPtr
	assert.Equal(t, family.IPv4Unicast, batch.Family)
	require.Len(t, batch.Changes, 1)
	assert.Equal(t, routeaction.Add, batch.Changes[0].Action)
	assert.Equal(t, "bgp", batch.Changes[0].Protocol)
}

// TestBroadcastReplayCharacterization pins A-1/AC-2: the current replay producer
// retains the useful live entry for the same authority-selected candidate and
// echoes the requested broadcast token.
func TestBroadcastReplayCharacterization(t *testing.T) {
	bus := newTestEventBus()
	useForwardingBus(t, bus)

	entry := []incomingChange{{
		Action:   routeaction.Add,
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:  netip.MustParseAddr("192.168.1.1"),
		Priority: 20,
	}}

	// Incremental incoming batch (token 0).
	sInc := newCandidateForwardingFixture(t, fixtureRouteOverride)
	famInc, changesInc := sInc.offerCandidates(makePayload("bgp", family.IPv4Unicast, entry))

	// Same batch, marked as a full-table replay (broadcast token). A fresh
	// sysrib so no state carries over from the incremental case.
	sRep := newCandidateForwardingFixture(t, fixtureRouteOverride)
	repBatch := makePayload("bgp", family.IPv4Unicast, entry)
	repBatch.ReplayID = replay.Broadcast
	require.True(t, repBatch.IsReplay(), "batch must report as a replay")
	sRep.offerCandidates(repBatch)
	replayed := sRep.orderedReplay(t, repBatch.ReplayID)
	require.Len(t, replayed, 1)
	require.Len(t, replayed[0].Changes, 1)
	require.Equal(t, repBatch.ReplayID, replayed[0].ReplayID)
	famRep, changesRep := replayed[0].Family, replayed[0].Changes

	assert.Equal(t, famInc, famRep, "family must not depend on the replay marker")
	assert.Equal(t, changesInc, changesRep, "consumer output must be identical for replay vs incremental")
}

// VALIDATES: AC-4 -- No change event when same route is re-announced.
// PREVENTS: Spurious system RIB events.
func TestSysRIBNoChangeOnSameRoute(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureRouteOverride)

	payload := makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20},
	})
	_, changes1 := s.offerCandidates(payload)
	require.Len(t, changes1, 1)

	// Same route again (update with identical data).
	_, changes2 := s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Update, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20},
	}))
	assert.Empty(t, changes2, "no change when same route is re-announced")
}

// VALIDATES: AC-1 -- Config rib { distance { ebgp 30; } }, eBGP route arrives.
// sysrib stores route with priority 30, not the incoming 20.
// PREVENTS: Configured admin distance not overriding incoming priority.
func TestSysRIBAdminDistanceOverride(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(map[string]int{"ebgp": 30, "ibgp": 200})

	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20, ProtocolType: routeaction.ProtocolEBGP},
	}))

	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	route := s.routes[key]["bgp"]
	s.mu.RUnlock()

	require.NotNil(t, route)
	assert.Equal(t, 30, route.priority, "sysrib must override incoming priority 20 with configured 30")
}

// VALIDATES: AC-2 -- Config with default distance, eBGP route arrives.
// sysrib uses default 20 from YANG default.
// PREVENTS: Default admin distances not being applied.
func TestSysRIBDefaultAdminDistance(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	// Simulate YANG defaults: when rib { distance { } } is present
	// but no leaves are overridden, YANG defaults apply.
	s.acknowledgeDistances(map[string]int{"connected": 0, "static": 10, "ebgp": 20, "ospf": 110, "isis": 115, "ibgp": 200})

	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20, ProtocolType: routeaction.ProtocolEBGP},
	}))

	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	route := s.routes[key]["bgp"]
	s.mu.RUnlock()

	require.NotNil(t, route)
	assert.Equal(t, 20, route.priority, "YANG default ebgp distance is 20")
}

// VALIDATES: AC-3 -- Config rib { distance { ibgp 150; } }, iBGP route arrives.
// sysrib stores route with priority 150.
// PREVENTS: iBGP admin distance override not working.
func TestSysRIBAdminDistanceOverrideIBGP(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(map[string]int{"ebgp": 20, "ibgp": 150})

	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 200, ProtocolType: routeaction.ProtocolIBGP},
	}))

	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	route := s.routes[key]["bgp"]
	s.mu.RUnlock()

	require.NotNil(t, route)
	assert.Equal(t, 150, route.priority, "sysrib must override incoming priority 200 with configured 150")
}

// VALIDATES: AC-4 -- Two protocols for same prefix: ebgp (distance 30) and static (distance 10).
// Lowest distance wins (static, 10 < 30).
// PREVENTS: Cross-protocol selection not using configured distances.
func TestSysRIBCrossProtocolSelection(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(map[string]int{"ebgp": 30, "static": 10})

	// eBGP route with configured distance 30.
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20, ProtocolType: routeaction.ProtocolEBGP},
	}))

	// Static route with configured distance 10.
	s.offerCandidates(makePayload("static", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("10.0.0.1"), Priority: 10, ProtocolType: routeaction.ProtocolUnspecified},
	}))

	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	best := s.best[key]
	s.mu.RUnlock()

	require.NotNil(t, best)
	assert.Equal(t, "static", best.protocol, "static (distance 10) must win over ebgp (distance 30)")
	assert.Equal(t, 10, best.priority)
}

// VALIDATES: AC-8 -- Unknown protocol in metadata with no configured distance.
// sysrib uses incoming priority as-is (no override).
// PREVENTS: Unknown protocols being incorrectly overridden.
func TestSysRIBUnknownProtocolNoOverride(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(map[string]int{"ebgp": 30, "ibgp": 150})

	s.offerCandidates(makePayload("ospf", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("10.0.0.1"), Priority: 110, ProtocolType: routeaction.ProtocolUnspecified},
	}))

	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	route := s.routes[key]["ospf"]
	s.mu.RUnlock()

	require.NotNil(t, route)
	assert.Equal(t, 110, route.priority, "unknown protocol must use incoming priority as-is")
}

// VALIDATES: AC-9 -- sysrib receives no sysrib config (no sysrib {} block).
// The acknowledged complete defaults remain effective with no rib block.
// PREVENTS: No-config case incorrectly overriding priorities.
func TestSysRIBNoConfigPassthrough(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	// The fixture acknowledges the same defaults used for an absent rib block.

	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20, ProtocolType: routeaction.ProtocolEBGP},
	}))

	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	route := s.routes[key]["bgp"]
	s.mu.RUnlock()

	require.NotNil(t, route)
	assert.Equal(t, 20, route.priority, "no config: incoming priority must pass through unchanged")
}

// VALIDATES: AC-5 -- Config changed at reload: ebgp 20 -> ebgp 50.
// Existing routes re-evaluated with new distance.
// PREVENTS: Config reload not affecting existing routes.
func TestSysRIBAdminDistanceReload(t *testing.T) {
	bus := newTestEventBus()
	useForwardingBus(t, bus)
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(map[string]int{"ebgp": 20, "static": 10})

	// Install eBGP route (distance 20) and static route (distance 10).
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("192.168.1.1"), Priority: 20, ProtocolType: routeaction.ProtocolEBGP},
	}))
	s.offerCandidates(makePayload("static", family.IPv4Unicast, []incomingChange{
		{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr("10.0.0.1"), Priority: 10, ProtocolType: routeaction.ProtocolUnspecified},
	}))

	// Static wins (10 < 20).
	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.mu.RLock()
	best := s.best[key]
	s.mu.RUnlock()
	require.NotNil(t, best)
	assert.Equal(t, "static", best.protocol, "before reload: static should win")

	// Reload: change ebgp distance to 5 (lower than static 10).
	changes := s.acknowledgeDistances(map[string]int{"ebgp": 5, "static": 10})

	// eBGP now wins (5 < 10).
	s.mu.RLock()
	best = s.best[key]
	s.mu.RUnlock()
	require.NotNil(t, best)
	assert.Equal(t, "bgp", best.protocol, "after reload: ebgp (distance 5) should win over static (10)")
	assert.Equal(t, 5, best.priority)

	// Should have produced an update change.
	require.Contains(t, changes, family.IPv4Unicast)
	require.Len(t, changes[family.IPv4Unicast], 1)
	assert.Equal(t, routeaction.Update, changes[family.IPv4Unicast][0].Action)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), changes[family.IPv4Unicast][0].NextHop)
}

// TestUnknownProtocolTypeIsLoggedNotZeroed covers AC-8 through the authority's
// documented undeclared rank. Declared sources use their accepted declaration;
// an unnamed source without an override receives the nonzero rank255.
func TestUnknownProtocolTypeIsLoggedNotZeroed(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(map[string]int{"ebgp": 20})
	declared := netip.MustParsePrefix("198.18.253.1/32")
	unknown := netip.MustParsePrefix("198.18.253.2/32")
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{{
		Action: routeaction.Add, Prefix: declared, Interface: "declared", Priority: 99, ProtocolType: routeaction.ProtocolEBGP,
	}}))
	require.Equal(t, 20, s.best[prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: declared}].priority,
		"a declared protocol ranks from the declaration rather than the historical stamp")
	input := makePayload("no-such-protocol", family.IPv4Unicast, []incomingChange{{
		Action: routeaction.Add, Prefix: unknown, Interface: "unknown", Priority: 99,
	}})
	s.offerCandidates(input)
	require.Equal(t, int(locrib.UndeclaredDistance), s.best[prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: unknown}].priority,
		"authority ranks an undeclared protocol at the documented nonzero fallback")
	before := s.rib.Revision()
	_, again := s.offerCandidates(input)
	require.Empty(t, again, "identical undeclared candidate must not emit duplicate output")
	require.Equal(t, before, s.rib.Revision())
}

// TestDistanceMapIsPopulatedWithoutAConfigBlock covers AC-1 of
// spec-fixit-bgp-distance-declaration.
//
// A distance an operator did not write is still a distance the daemon owes an
// answer for. Until this spec the map was EMPTY for a config carrying no `rib`
// section, and effectivePriority read that emptiness as permission to trust
// whatever the producing protocol stamped. Which declaration decided therefore
// depended on whether a block written for some other protocol happened to
// exist, and no log line marked the switch.
//
// The YANG defaults do not close this on their own: config.ApplyDefaults
// (internal/component/config/schema_defaults.go) is called from two sites, both
// on a peer entry, so a `default 20` on a rib leaf is schema metadata that
// never reaches this parser.
func TestDistanceMapIsPopulatedWithoutAConfigBlock(t *testing.T) {
	declared := map[string]int{
		"connected": 5,
		"static":    10,
		"ebgp":      20,
		"rsvp-te":   100,
		"ospf":      110,
		"isis":      115,
		"ibgp":      200,
	}

	for _, cfg := range []string{`{}`, `{"other":{}}`, `{"rib":{}}`} {
		got, err := parseAdminDistanceConfig(cfg)
		require.NoError(t, err)
		require.Equalf(t, declared, got,
			"config %s: every protocol owes a distance whether or not the operator wrote one", cfg)
	}
}

// TestDistancePartialBlockKeepsTheOtherDefaults covers AC-2. An operator who
// names one protocol has not disclaimed the other six.
func TestDistancePartialBlockKeepsTheOtherDefaults(t *testing.T) {
	got, err := parseAdminDistanceConfig(`{"rib":{"distance":{"ospf":90}}}`)
	require.NoError(t, err)
	require.Equal(t, 90, got["ospf"], "the operator's value wins")
	require.Equal(t, 20, got["ebgp"], "and the others keep their declared value")
	require.Equal(t, 100, got["rsvp-te"])
	require.Equal(t, 200, got["ibgp"])
	require.Len(t, got, 7, "naming one protocol does not drop the rest")
}

// VALIDATES: parseAdminDistanceConfig correctly parses JSON config tree.
// PREVENTS: Config parsing errors breaking admin distance override.
func TestParseAdminDistanceConfig(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected map[string]int
		wantErr  bool
	}{
		// Every case below returns all seven protocols. The map used to come
		// back holding only what the operator wrote, and empty for a config
		// with no block, which is what let effectivePriority silently change
		// which declaration decided (spec-fixit-bgp-distance-declaration).
		{
			name: "operator values win, the rest keep their declared value",
			json: `{"rib":{"distance":{"ebgp":30,"ibgp":150,"static":10}}}`,
			expected: map[string]int{
				"connected": 5, "static": 10, "ebgp": 30, "rsvp-te": 100, "ospf": 110, "isis": 115, "ibgp": 150,
			},
		},
		{
			name: "no distance block",
			json: `{"rib":{}}`,
			expected: map[string]int{
				"connected": 5, "static": 10, "ebgp": 20, "rsvp-te": 100, "ospf": 110, "isis": 115, "ibgp": 200,
			},
		},
		{
			name: "no sysrib block",
			json: `{"other":{}}`,
			expected: map[string]int{
				"connected": 5, "static": 10, "ebgp": 20, "rsvp-te": 100, "ospf": 110, "isis": 115, "ibgp": 200,
			},
		},
		{
			name:    "invalid json",
			json:    `{broken`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseAdminDistanceConfig(tt.json)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestSysribApplyJournal verifies that admin distance config applied via journal
// can be rolled back to restore previous distances.
//
// VALIDATES: AC-8 - sysrib config change: admin distance updated via journal, rollback restores.
// PREVENTS: Admin distance change without rollback capability.
func TestSysribApplyJournal(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	bus := newTestEventBus()
	useForwardingBus(t, bus)

	s.acknowledgeDistances(map[string]int{"ebgp": 20, "ibgp": 200})
	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{{
		Action: routeaction.Add, Prefix: key.prefix, NextHop: netip.MustParseAddr("192.0.2.1"),
		Priority: 20, ProtocolType: routeaction.ProtocolEBGP,
	}}))

	// Apply new admin distance via journal.
	newDist := map[string]int{"ebgp": 30, "ibgp": 150}
	oldDist := map[string]int{"ebgp": 20, "ibgp": 200}

	j := &testJournal{}
	err := j.Record(
		func() error {
			s.acknowledgeDistances(newDist)
			return nil
		},
		func() error {
			s.acknowledgeDistances(oldDist)
			return nil
		},
	)
	require.NoError(t, err)

	// Verify new distance applied.
	s.mu.RLock()
	assert.Equal(t, 30, s.adminDist["ebgp"], "ebgp distance should be updated")
	assert.Equal(t, 30, s.best[key].priority, "stored candidate must be re-ranked after apply")
	s.mu.RUnlock()

	// Rollback: should restore old distances.
	errs := j.Rollback()
	assert.Empty(t, errs)

	s.mu.RLock()
	assert.Equal(t, 20, s.adminDist["ebgp"], "ebgp distance should be restored after rollback")
	assert.Equal(t, 200, s.adminDist["ibgp"], "ibgp distance should be restored after rollback")
	assert.Equal(t, 20, s.best[key].priority, "stored candidate must be re-ranked after rollback")
	s.mu.RUnlock()
}

// testJournal is a minimal journal for testing.
type testJournal struct {
	entries []func() error
}

func (j *testJournal) Record(apply, undo func() error) error {
	if err := apply(); err != nil {
		return err
	}
	j.entries = append(j.entries, undo)
	return nil
}

func (j *testJournal) Rollback() []error {
	var errs []error
	for _, undo := range slices.Backward(j.entries) {
		if err := undo(); err != nil {
			errs = append(errs, err)
		}
	}
	j.entries = nil
	return errs
}

func (j *testJournal) Discard() {
	j.entries = nil
}

// TestSysRIBConsumesLocRIB drives the current SDK worker over a private real
// authority and checks its downstream FIB publication.
//
// VALIDATES: Loc-RIB Insert/Remove propagates through sysrib to the
// downstream (system-rib, best-change) event stream, with correct admin-
// distance and next-hop carried across the boundary.
// PREVENTS: sysrib silently ignoring Loc-RIB activity after the
// ribevents.BestChange subscription was removed in Phase 3d.
func TestSysRIBConsumesLocRIB(t *testing.T) {
	redistevents.ResetForTest()
	bgpID := redistevents.RegisterProtocol("bgp")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	// The current worker is already synchronized. No route has been offered
	// yet, so its useful initial state must have emitted no FIB entry.
	waitFor(t, 500*time.Millisecond, func() bool {
		_, ok := loc.Best(family.IPv4Unicast, netip.MustParsePrefix("10.0.0.0/24"))
		_ = ok
		return len(captureSysribEvents(bus)) == 0
	})

	pfx := netip.MustParsePrefix("10.0.0.0/24")
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{
		Source:        bgpID,
		Instance:      0,
		NextHop:       netip.MustParseAddr("192.0.2.1"),
		AdminDistance: 20,
		Metric:        50,
	})

	waitFor(t, 500*time.Millisecond, func() bool {
		return len(captureSysribEvents(bus)) > 0
	})

	events := captureSysribEvents(bus)
	require.NotEmpty(t, events, "sysrib should have published downstream")
	batch, ok := events[0].Payload.(*sysribevents.BestChangeBatch)
	require.True(t, ok, "payload must be *sysribevents.BestChangeBatch, got %T", events[0].Payload)
	require.Len(t, batch.Changes, 1)
	assert.Equal(t, routeaction.Add, batch.Changes[0].Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), batch.Changes[0].Prefix)
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), batch.Changes[0].NextHop)
	assert.Equal(t, "bgp", batch.Changes[0].Protocol)

	// Withdraw flows through the same path.
	loc.Remove(family.IPv4Unicast, pfx, bgpID, 0)
	waitFor(t, 500*time.Millisecond, func() bool {
		for _, e := range captureSysribEvents(bus) {
			if b, ok := e.Payload.(*sysribevents.BestChangeBatch); ok {
				for i := range b.Changes {
					c := &b.Changes[i]
					if c.Action == routeaction.Withdraw && c.Prefix == netip.MustParsePrefix("10.0.0.0/24") {
						return true
					}
				}
			}
		}
		return false
	})

	cancel()
	<-done
}

// TestSysRIBConsumesLocRIBECMPMembership validates that a Loc-RIB ECMP
// membership-only update reaches sysrib and is emitted as a changed multipath
// set even when the primary next-hop stays stable.
//
// VALIDATES: authority forwarding membership -> current local SDK worker ->
// BestChangeEntry.ECMPPaths for OSPF-shaped one-Path-per-next-hop sources.
// PREVENTS: OSPF/IS-IS ECMP routes installing only the first next-hop because
// later equal-cost sibling inserts did not change the primary best Path.
func TestSysRIBConsumesLocRIBECMPMembership(t *testing.T) {
	redistevents.ResetForTest()
	ospfID := redistevents.RegisterProtocol("ospf")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	pfx := netip.MustParsePrefix("10.60.0.0/24")
	nh1 := netip.MustParseAddr("192.0.2.1")
	nh2 := netip.MustParseAddr("192.0.2.2")
	path := func(instance uint32, nh netip.Addr) locrib.Path {
		return locrib.Path{Source: ospfID, Instance: instance, NextHop: nh, AdminDistance: 110, Metric: 20}
	}

	loc.Insert(family.IPv4Unicast, pfx, path(0, nh1))
	waitFor(t, 500*time.Millisecond, func() bool {
		for _, e := range captureSysribEvents(bus) {
			batch, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for _, c := range batch.Changes {
				if c.Action == routeaction.Add && c.Prefix == pfx && c.NextHop == nh1 && c.Protocol == "ospf" {
					return true
				}
			}
		}
		return false
	})

	seen := len(captureSysribEvents(bus))
	loc.Insert(family.IPv4Unicast, pfx, path(1, nh2))
	waitFor(t, 500*time.Millisecond, func() bool {
		events := captureSysribEvents(bus)
		for _, e := range events[seen:] {
			batch, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for _, c := range batch.Changes {
				if c.Action == routeaction.Update && c.Prefix == pfx && c.NextHop == nh1 &&
					len(c.ECMPPaths) == 1 && c.ECMPPaths[0].NextHop == nh2 {
					return true
				}
			}
		}
		return false
	})

	seen = len(captureSysribEvents(bus))
	loc.Remove(family.IPv4Unicast, pfx, ospfID, 1)
	waitFor(t, 500*time.Millisecond, func() bool {
		events := captureSysribEvents(bus)
		for _, e := range events[seen:] {
			batch, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for _, c := range batch.Changes {
				if c.Action == routeaction.Update && c.Prefix == pfx && c.NextHop == nh1 && len(c.ECMPPaths) == 0 {
					return true
				}
			}
		}
		return false
	})

	cancel()
	<-done
}

// TestSysRIBReplaysLocRIBECMPMembership validates the startup snapshot path:
// routes inserted before sysrib subscribes still carry Loc-RIB ECMP siblings.
//
// VALIDATES: Loc-RIB PathGroup replay -> Change.ECMP -> sysrib ECMPPaths.
// PREVENTS: OSPF/IS-IS ECMP routes that already exist at sysrib startup
// collapsing to only the primary next-hop until a later membership change.
func TestSysRIBReplaysLocRIBECMPMembership(t *testing.T) {
	redistevents.ResetForTest()
	ospfID := redistevents.RegisterProtocol("ospf")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	pfx := netip.MustParsePrefix("10.61.0.0/24")
	nh1 := netip.MustParseAddr("192.0.2.1")
	nh2 := netip.MustParseAddr("192.0.2.2")
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{Source: ospfID, Instance: 0, NextHop: nh1, AdminDistance: 110, Metric: 20})
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{Source: ospfID, Instance: 1, NextHop: nh2, AdminDistance: 110, Metric: 20})

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	waitForSysribBest(t, bus, 0, pfx, routeaction.Add, "ospf", nh1, []netip.Addr{nh2})

	cancel()
	<-done
}

// TestSysRIBOSPFLocRIBAdminDistanceArbitration drives static and OSPF through
// the shared Loc-RIB into sysrib, validating that the lower administrative
// distance source wins and that OSPF wins once the competing source is raised
// above distance 110.
//
// VALIDATES: OSPF's Loc-RIB Path{AdminDistance:110} participates in the real
// Loc-RIB -> sysrib arbitration path used by fibkernel, not the redistevents
// redistribution path.
// PREVENTS: OSPF route installation bypassing sysrib or ignoring lower-distance
// static/BGP sources.
func TestSysRIBOSPFLocRIBAdminDistanceArbitration(t *testing.T) {
	redistevents.ResetForTest()
	staticID := redistevents.RegisterProtocol("static")
	ospfID := redistevents.RegisterProtocol("ospf")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	pfx := netip.MustParsePrefix("10.61.0.0/24")
	ospfNH := netip.MustParseAddr("192.0.2.10")
	staticNH := netip.MustParseAddr("192.0.2.20")
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{
		Source:        ospfID,
		Instance:      0,
		NextHop:       ospfNH,
		AdminDistance: 110,
		Metric:        10,
	})
	waitForSysribBest(t, bus, 0, pfx, routeaction.Add, "ospf", ospfNH, nil)

	seen := len(captureSysribEvents(bus))
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{
		Source:              staticID,
		Instance:            0,
		NextHop:             staticNH,
		DistanceOverride:    1,
		HasDistanceOverride: true,
		Metric:              1,
	})
	waitForSysribBest(t, bus, seen, pfx, routeaction.Update, "static", staticNH, nil)

	seen = len(captureSysribEvents(bus))
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{
		Source:              staticID,
		Instance:            0,
		NextHop:             staticNH,
		DistanceOverride:    200,
		HasDistanceOverride: true,
		Metric:              1,
	})
	waitForSysribBest(t, bus, seen, pfx, routeaction.Update, "ospf", ospfNH, nil)

	cancel()
	<-done
}

func waitForSysribBest(t *testing.T, bus *testEventBus, start int, pfx netip.Prefix, action routeaction.Action, protocol string, nextHop netip.Addr, ecmp []netip.Addr) {
	t.Helper()
	waitFor(t, 500*time.Millisecond, func() bool {
		events := captureSysribEvents(bus)
		for _, e := range events[start:] {
			batch, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for i := range batch.Changes {
				c := &batch.Changes[i]
				if c.Action != action || c.Prefix != pfx || c.Protocol != protocol || c.NextHop != nextHop {
					continue
				}
				if ecmp == nil {
					return true
				}
				if len(c.ECMPPaths) != len(ecmp) {
					continue
				}
				have := make([]netip.Addr, 0, len(c.ECMPPaths))
				for _, path := range c.ECMPPaths {
					have = append(have, path.NextHop)
				}
				if assert.ObjectsAreEqualValues(ecmp, have) {
					return true
				}
			}
		}
		return false
	})
}

// waitFor polls cond until it returns true or timeout elapses.
func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

// VALIDATES: AC-1 -- NH becomes unreachable (covering prefix withdrawn).
// All routes using that NH withdrawn from FIB.
// PREVENTS: Stale FIB entries when a recursive NH loses reachability.
func TestNHCascadeWithdraw(t *testing.T) {
	redistevents.ResetForTest()
	bgpID := redistevents.RegisterProtocol("bgp")
	connID := redistevents.RegisterProtocol("connected")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	coverPfx := netip.MustParsePrefix("10.0.0.0/24")
	loc.Insert(family.IPv4Unicast, coverPfx, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 10,
	})

	bgpPfx := netip.MustParsePrefix("192.168.1.0/24")
	loc.Insert(family.IPv4Unicast, bgpPfx, locrib.Path{
		Source: bgpID, NextHop: netip.MustParseAddr("10.0.0.1"),
		AdminDistance: 20, Metric: 100,
	})

	waitFor(t, 500*time.Millisecond, func() bool {
		return countAdds(bus) >= 2
	})

	loc.Remove(family.IPv4Unicast, coverPfx, connID, 0)

	waitFor(t, time.Second, func() bool {
		return hasWithdraw(bus, bgpPfx)
	})

	cancel()
	<-done
}

// VALIDATES: AC-2 -- NH cost changes (covering prefix metric changes).
// Best-path re-evaluated for all prefixes using that NH.
// PREVENTS: Stale resolved NH when covering route metric changes.
func TestNHCascadeCostChange(t *testing.T) {
	redistevents.ResetForTest()
	bgpID := redistevents.RegisterProtocol("bgp")
	connID := redistevents.RegisterProtocol("connected")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	coverPfx := netip.MustParsePrefix("10.0.0.0/24")
	loc.Insert(family.IPv4Unicast, coverPfx, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 10,
	})

	bgpPfx := netip.MustParsePrefix("192.168.1.0/24")
	loc.Insert(family.IPv4Unicast, bgpPfx, locrib.Path{
		Source: bgpID, NextHop: netip.MustParseAddr("10.0.0.1"),
		AdminDistance: 20, Metric: 100,
	})

	waitFor(t, 500*time.Millisecond, func() bool {
		return countAdds(bus) >= 2
	})

	beforeCount := countSysribEvents(bus)

	loc.Insert(family.IPv4Unicast, coverPfx, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 999,
	})

	waitFor(t, time.Second, func() bool {
		return countSysribEvents(bus) > beforeCount
	})

	cancel()
	<-done
}

// VALIDATES: AC-3 -- One ECMP member's NH unreachable.
// ECMP group updated (member removed), not full withdrawal.
// PREVENTS: Complete route withdrawal when only one ECMP member fails.
func TestECMPMemberFail(t *testing.T) {
	redistevents.ResetForTest()
	connID := redistevents.RegisterProtocol("connected")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	cover1 := netip.MustParsePrefix("10.0.0.0/24")
	cover2 := netip.MustParsePrefix("10.1.0.0/24")
	loc.Insert(family.IPv4Unicast, cover1, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 10,
	})
	loc.Insert(family.IPv4Unicast, cover2, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 10,
	})

	waitFor(t, 500*time.Millisecond, func() bool {
		return countAdds(bus) >= 2
	})

	bgpPfx := netip.MustParsePrefix("192.168.1.0/24")
	loc.Insert(family.IPv4Unicast, bgpPfx, locrib.Path{
		Source: redistevents.RegisterProtocol("bgp-peer1"), NextHop: netip.MustParseAddr("10.0.0.1"),
		DistanceOverride: 20, HasDistanceOverride: true, Metric: 100,
	})
	loc.Insert(family.IPv4Unicast, bgpPfx, locrib.Path{
		Source: redistevents.RegisterProtocol("bgp-peer2"), NextHop: netip.MustParseAddr("10.1.0.1"),
		DistanceOverride: 20, HasDistanceOverride: true, Metric: 100,
	})
	waitFor(t, time.Second, func() bool {
		for _, change := range publishedChanges(t, bus) {
			if change.Prefix == bgpPfx && change.NextHop == netip.MustParseAddr("10.0.0.1") &&
				len(change.ECMPPaths) == 1 && change.ECMPPaths[0].NextHop == netip.MustParseAddr("10.1.0.1") {
				return true
			}
		}
		return false
	})
	seen := len(captureSysribEvents(bus))

	loc.Remove(family.IPv4Unicast, cover1, connID, 0)

	waitFor(t, time.Second, func() bool {
		for _, e := range captureSysribEvents(bus)[seen:] {
			b, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for i := range b.Changes {
				c := &b.Changes[i]
				if c.Prefix == bgpPfx && c.Action == routeaction.Update &&
					c.NextHop == netip.MustParseAddr("10.1.0.1") && len(c.ECMPPaths) == 0 {
					return true
				}
			}
		}
		return false
	})

	for _, e := range captureSysribEvents(bus) {
		b, ok := e.Payload.(*sysribevents.BestChangeBatch)
		if !ok {
			continue
		}
		for i := range b.Changes {
			c := &b.Changes[i]
			if c.Prefix == bgpPfx && c.Action == routeaction.Withdraw {
				t.Fatal("ECMP prefix should not be fully withdrawn when one member fails")
			}
		}
	}

	cancel()
	<-done
}

// VALIDATES: AC-4 -- NH restored after withdrawal.
// Dependent routes re-installed.
// PREVENTS: Routes staying withdrawn after NH becomes reachable again.
func TestNHCascadeRestore(t *testing.T) {
	redistevents.ResetForTest()
	bgpID := redistevents.RegisterProtocol("bgp")
	connID := redistevents.RegisterProtocol("connected")

	bus := newTestEventBus()
	useForwardingBus(t, bus)

	loc := locrib.NewRIB()
	SetLocRIB(loc)
	t.Cleanup(func() { SetLocRIB(nil) })

	s := newSysRIB()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := startCurrentSysRIB(t, ctx, loc, s, bus)
	done := client.worker.done

	coverPfx := netip.MustParsePrefix("10.0.0.0/24")
	loc.Insert(family.IPv4Unicast, coverPfx, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 10,
	})

	bgpPfx := netip.MustParsePrefix("192.168.1.0/24")
	loc.Insert(family.IPv4Unicast, bgpPfx, locrib.Path{
		Source: bgpID, NextHop: netip.MustParseAddr("10.0.0.1"),
		AdminDistance: 20, Metric: 100,
	})

	waitFor(t, 500*time.Millisecond, func() bool {
		return countAdds(bus) >= 2
	})

	loc.Remove(family.IPv4Unicast, coverPfx, connID, 0)
	waitFor(t, time.Second, func() bool {
		return hasWithdraw(bus, bgpPfx)
	})

	loc.Insert(family.IPv4Unicast, coverPfx, locrib.Path{
		Source: connID, Interface: "eth9", AdminDistance: 0, Metric: 10,
	})

	waitFor(t, time.Second, func() bool {
		for _, e := range captureSysribEvents(bus) {
			b, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for i := range b.Changes {
				c := &b.Changes[i]
				if c.Prefix == bgpPfx && c.Action == routeaction.Add {
					if hasWithdrawBefore(bus, bgpPfx, e) {
						return true
					}
				}
			}
		}
		return false
	})

	cancel()
	<-done
}

func countAdds(bus *testEventBus) int {
	count := 0
	for _, e := range captureSysribEvents(bus) {
		b, ok := e.Payload.(*sysribevents.BestChangeBatch)
		if !ok {
			continue
		}
		for i := range b.Changes {
			if b.Changes[i].Action == routeaction.Add {
				count++
			}
		}
	}
	return count
}

func countSysribEvents(bus *testEventBus) int {
	return len(captureSysribEvents(bus))
}

func hasWithdraw(bus *testEventBus, pfx netip.Prefix) bool {
	for _, e := range captureSysribEvents(bus) {
		b, ok := e.Payload.(*sysribevents.BestChangeBatch)
		if !ok {
			continue
		}
		for i := range b.Changes {
			c := &b.Changes[i]
			if c.Action == routeaction.Withdraw && c.Prefix == pfx {
				return true
			}
		}
	}
	return false
}

func hasWithdrawBefore(bus *testEventBus, pfx netip.Prefix, after testEvent) bool {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	withdrawSeen := false
	for _, e := range bus.events {
		if e.Namespace == sysribevents.Namespace {
			b, ok := e.Payload.(*sysribevents.BestChangeBatch)
			if !ok {
				continue
			}
			for i := range b.Changes {
				c := &b.Changes[i]
				if c.Action == routeaction.Withdraw && c.Prefix == pfx {
					withdrawSeen = true
				}
			}
		}
		if e.Namespace == after.Namespace && e.EventType == after.EventType && e.Payload == after.Payload {
			return withdrawSeen
		}
	}
	return false
}

// captureSysribEvents returns every sysrib-namespace event seen by bus.
func captureSysribEvents(bus *testEventBus) []testEvent {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	out := make([]testEvent, 0, len(bus.events))
	for _, e := range bus.events {
		if e.Namespace == sysribevents.Namespace {
			out = append(out, e)
		}
	}
	return out
}

// TestEffectivePriorityResolvesEveryProtocolType covers AC-1 and AC-8 together:
// every protocol the route layer can name must resolve from the declaration, or
// the fallback path is reachable in normal operation rather than only before
// configure.
func TestEffectivePriorityResolvesEveryProtocolType(t *testing.T) {
	dist, err := parseAdminDistanceConfig("{}")
	require.NoError(t, err)
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(dist)
	for index, protocol := range []string{"ebgp", "ibgp", "connected", "static", "ospf", "isis"} {
		producer, class := protocol, routeaction.ProtocolUnspecified
		if protocol == "ebgp" {
			producer, class = "bgp", routeaction.ProtocolEBGP
		}
		if protocol == "ibgp" {
			producer, class = "bgp", routeaction.ProtocolIBGP
		}
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, 254, byte(index)}), 32)
		s.offerCandidates(makePayload(producer, family.IPv4Unicast, []incomingChange{{
			Action: routeaction.Add, Prefix: prefix, Interface: protocol, Priority: 999, ProtocolType: class,
		}}))
		got := s.best[prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: prefix}]
		require.NotNil(t, got)
		require.Equal(t, dist[protocol], got.priority, "%s must resolve its exact declared value", protocol)
		require.NotEqual(t, 999, got.priority, "%s fell through to the historical stamp", protocol)
	}
}

// TestDistanceReloadRecomputesStoredRoutes covers AC-6, and
// TestDistanceRollbackRestoresThePreviousMap covers AC-7. Both matter more since
// publishDistances (register.go) pushes onto the shared seam: a reload that
// updated s.adminDist without the seam would move sysrib and leave every
// producer stamping the old value.
func TestDistanceReloadRecomputesStoredRoutes(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)

	first, err := parseAdminDistanceConfig(`{"rib":{"distance":{"ebgp":30}}}`)
	require.NoError(t, err)
	s.acknowledgeDistances(first)
	prefix := netip.MustParsePrefix("198.18.253.3/32")
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{{
		Action: routeaction.Add, Prefix: prefix, Interface: "bgp", Priority: 999, ProtocolType: routeaction.ProtocolEBGP,
	}}))
	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: prefix}
	require.Equal(t, 30, s.best[key].priority)

	second, err := parseAdminDistanceConfig(`{"rib":{"distance":{"ebgp":250}}}`)
	require.NoError(t, err)
	s.acknowledgeDistances(second)
	require.Equal(t, 250, s.best[key].priority,
		"a reload must change what subsequent routes resolve to")

	// A leaf the operator REMOVED reverts to the declared default rather than
	// lingering at its previous configured value.
	third, err := parseAdminDistanceConfig(`{"rib":{}}`)
	require.NoError(t, err)
	s.acknowledgeDistances(third)
	require.Equal(t, 20, s.best[key].priority,
		"dropping the leaf returns the schema default, not the last configured value")
}

func TestDistanceRollbackRestoresThePreviousMap(t *testing.T) {
	s := newCandidateForwardingFixture(t, fixtureStampedRank)

	previous, err := parseAdminDistanceConfig(`{"rib":{"distance":{"ebgp":30}}}`)
	require.NoError(t, err)
	s.acknowledgeDistances(previous)
	prefix := netip.MustParsePrefix("198.18.253.4/32")
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{{
		Action: routeaction.Add, Prefix: prefix, Interface: "bgp", Priority: 999, ProtocolType: routeaction.ProtocolEBGP,
	}}))
	key := prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: prefix}
	require.Equal(t, 30, s.best[key].priority)

	candidate, err := parseAdminDistanceConfig(`{"rib":{"distance":{"ebgp":250}}}`)
	require.NoError(t, err)
	s.acknowledgeDistances(candidate)
	require.Equal(t, 250, s.best[key].priority)

	s.acknowledgeDistances(previous)
	require.Equal(t, 30, s.best[key].priority,
		"rollback must restore the map the daemon was running before the failed apply")
}

// TestDeclaredDistancesApplyWithNoRibBlock preserves the complete schema values
// and proves their acknowledged authority rank against an arbitrary historical
// stamp. The separate startup test drives the actual plugin entry point.
func TestDeclaredDistancesApplyWithNoRibBlock(t *testing.T) {
	// The exact call runSysRIBPlugin makes before any config arrives.
	declared, err := parseAdminDistanceConfig("{}")
	require.NoError(t, err, "the declaration must resolve with no config at all")

	require.Equal(t, 20, declared["ebgp"], "eBGP must hold its declared value, not a producer constant")
	require.Equal(t, 100, declared["rsvp-te"])
	require.Equal(t, 110, declared["ospf"])
	require.Equal(t, 5, declared["connected"])
	require.Len(t, declared, 7, "every protocol the schema declares")

	// Apply the complete defaults through the real authority session before
	// offering a candidate whose historical stamp must not decide its rank.
	s := newCandidateForwardingFixture(t, fixtureStampedRank)
	s.acknowledgeDistances(declared)
	prefix := netip.MustParsePrefix("198.18.253.5/32")
	s.offerCandidates(makePayload("bgp", family.IPv4Unicast, []incomingChange{{
		Action: routeaction.Add, Prefix: prefix, Interface: "bgp", Priority: 999, ProtocolType: routeaction.ProtocolEBGP,
	}}))
	require.Equal(t, 20, s.best[prefixKey{table: mainTable, family: family.IPv4Unicast, prefix: prefix}].priority)
}

// TestPublishDistancesReachesTheSeam closes the last unproven claim in
// spec-fixit-bgp-distance-declaration: that the resolved table actually reaches
// the producers.
//
// Every other test for this feature stops before the seam. They call
// parseAdminDistanceConfig or assign s.adminDist by hand, so deleting
// publishDistances entirely leaves them all green while every producer silently
// falls back to its own constant. That is the exact defect a closure gate found
// in the first version of this work, and the second version's test for it had
// the same blind spot.
//
// This calls the real publishDistances and reads back through the real seam.
//
// PREVENTS: the seam being wired in the daemon and never asserted, so a future
// change that drops the publish call breaks cross-protocol selection with no
// test going red.
func TestPublishDistancesReachesTheSeam(t *testing.T) {
	t.Cleanup(func() { distance.Set(nil) })

	// Before any publish, the seam must refuse to answer rather than saying 0:
	// zero is the BEST distance and the one `connected` holds.
	distance.Set(nil)
	if _, ok := distance.Of("ebgp"); ok {
		t.Fatal("the seam answered before anything published to it")
	}

	declared, err := parseAdminDistanceConfig(`{"rib":{"distance":{"ebgp":250}}}`)
	require.NoError(t, err)

	publishDistances(declared)

	got, ok := distance.Of("ebgp")
	require.True(t, ok, "publishDistances did not reach the seam; every producer would use its own constant")
	require.Equal(t, uint8(250), got, "the operator's value must be what a producer stamps")

	// The rest of the declaration travels too, not just the leaf that was named.
	ospf, ok := distance.Of("ospf")
	require.True(t, ok)
	require.Equal(t, uint8(110), ospf)

	// A protocol the declaration does not name is refused, not zeroed.
	if _, ok := distance.Of("no-such-protocol"); ok {
		t.Error("an unnamed protocol was answered rather than refused")
	}
}

// TestRunSysRIBPluginSeedsTheDeclarationAtStart asserts the CALL SITE, which is
// the one step of this path every other test for the feature stopped short of.
//
// runSysRIBPlugin must acknowledge the complete default declaration at the
// daemon during configure, including when no rib section is delivered. The
// fixture drives that actual entry point through all five SDK stages over a
// socket, using a private authority, Loc-RIB and exact process owner. The
// configure response is the happens-before edge for reading the distance seam.
// Cleanup closes the engine and joins the actual entry point within ten seconds.
//
// PREVENTS: the declaration going back to reaching no producer on an ordinary
// configuration, a state no other test in this package can observe.
func TestRunSysRIBPluginSeedsTheDeclarationAtStart(t *testing.T) {
	t.Cleanup(func() { SetLocRIB(nil) })
	t.Cleanup(func() { distance.Set(nil) })

	distance.Set(nil)
	if _, ok := distance.Of("ebgp"); ok {
		t.Fatal("the seam answered before the daemon started")
	}

	startRouteViewDeclaration(t)

	got, ok := distance.Of("ebgp")
	require.True(t, ok,
		"the daemon start path published no declaration; every producer would keep its own constant")
	require.Equal(t, uint8(20), got, "eBGP must start on the declared value, not on a producer constant")

	ospf, ok := distance.Of("ospf")
	require.True(t, ok, "the whole declaration is seeded, not the one leaf a producer asks for first")
	require.Equal(t, uint8(110), ospf)
	if _, ok := distance.Of("no-such-protocol"); ok {
		t.Error("an unnamed protocol was answered rather than refused")
	}
}

// VALIDATES: sysrib carries the winning path's resolved administrative distance
// into BestChangeEntry.Distance for every programmed protocol even when Metric
// is zero, and emits an Update carrying the new Distance when it changes.
// PREVENTS: fib-kernel receiving Distance=0 for BGP routes with MED 0.
func TestSysRIBPublishesResolvedDistance(t *testing.T) {
	s := newSysRIB()
	bgpProto := redistevents.RegisterProtocol("bgp")
	ospfProto := redistevents.RegisterProtocol("ospf")
	staticProto := redistevents.RegisterProtocol("static")

	v6Default := netip.MustParsePrefix("::/0")
	ebgpOut, err := s.applySelected(&locrib.Change{
		TableID: mainTable,
		Family:  family.IPv6Unicast,
		Prefix:  v6Default,
		Kind:    locrib.ChangeAdd,
		Best: locrib.Path{
			Source:        bgpProto,
			NextHop:       netip.MustParseAddr("2001:db8:253:3::1"),
			AdminDistance: 20,
			Metric:        0,
			IsBGP:         true,
			IsEBGP:        true,
		},
	})
	require.NoError(t, err)
	require.Len(t, ebgpOut, 1)
	assert.Equal(t, routeaction.Add, ebgpOut[0].Action)
	assert.Equal(t, uint8(20), ebgpOut[0].Distance)
	assert.Equal(t, uint32(0), ebgpOut[0].Metric)

	// Changing only administrative distance must emit an Update with the new Distance.
	reRanked, err := s.applySelected(&locrib.Change{
		TableID: mainTable,
		Family:  family.IPv6Unicast,
		Prefix:  v6Default,
		Kind:    locrib.ChangeUpdate,
		Best: locrib.Path{
			Source:        bgpProto,
			NextHop:       netip.MustParseAddr("2001:db8:253:3::1"),
			AdminDistance: 25,
			Metric:        0,
			IsBGP:         true,
			IsEBGP:        true,
		},
	})
	require.NoError(t, err)
	require.Len(t, reRanked, 1)
	assert.Equal(t, routeaction.Update, reRanked[0].Action)
	assert.Equal(t, uint8(25), reRanked[0].Distance)

	// OSPF and static carry their own administrative distances alongside Metric.
	ospfOut, err := s.applySelected(&locrib.Change{
		TableID: mainTable,
		Family:  family.IPv4Unicast,
		Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
		Kind:    locrib.ChangeAdd,
		Best: locrib.Path{
			Source:        ospfProto,
			NextHop:       netip.MustParseAddr("192.0.2.1"),
			AdminDistance: 110,
			Metric:        15,
		},
	})
	require.NoError(t, err)
	require.Len(t, ospfOut, 1)
	assert.Equal(t, uint8(110), ospfOut[0].Distance)
	assert.Equal(t, uint32(15), ospfOut[0].Metric)

	staticOut, err := s.applySelected(&locrib.Change{
		TableID: mainTable,
		Family:  family.IPv4Unicast,
		Prefix:  netip.MustParsePrefix("203.0.113.0/24"),
		Kind:    locrib.ChangeAdd,
		Best: locrib.Path{
			Source:        staticProto,
			NextHop:       netip.MustParseAddr("192.0.2.2"),
			AdminDistance: 10,
			Metric:        0,
		},
	})
	require.NoError(t, err)
	require.Len(t, staticOut, 1)
	assert.Equal(t, uint8(10), staticOut[0].Distance)
}

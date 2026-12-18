// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- a preparation ends with its grace period.
// Related: gr_restarter.go -- prepareRestart, endRestart and discardRestart, the code these tests drive.
// Related: sr_live_engine_test.go -- srLive, the running engine.
// Related: rfc3623_prepare_fib_test.go -- rfc3623PendingEngine, the engine with one IP route.
//
// VALIDATES: a graceful restart that is prepared and does not take place ends when its grace
// period does, and the IP routes, label entries and Adj-SIDs it froze follow OSPF again. A
// reload that removes the engine, or OSPF itself, ends the preparation at once.
// PREVENTS: an operator who prepares a restart and changes their mind running for the rest of
// the daemon's life on a forwarding table nothing updates, and a removed engine whose saved
// restart fact makes a later one resume a restart that never was.
package ospf

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// prepare runs the operator's `request ospf graceful-restart` on the live engine. Grace timers
// fire only when the test asks.
func (l *srLive) prepare(t *testing.T) *grTimers {
	t.Helper()
	l.state = newFakeGRStore()
	l.gr.configure(grTestConfig())
	timers := grCaptureTimers(l.gr)
	if res := l.grPrepare(); !res.Prepared {
		t.Fatalf("precondition: the restart was not prepared: %+v", res)
	}
	return timers
}

// requireNoGracefulState fails when e still holds its forwarding table for a restart, or left a
// restart fact a later engine would resume from.
func requireNoGracefulState(t *testing.T, e *engine) {
	t.Helper()
	if e.gr.suppressInstall() {
		t.Fatal("the engine still holds its forwarding table for a restart")
	}
	fact, _, err := readRestartFact(context.Background(), e.state, e.grFactKey())
	if err != nil {
		t.Fatalf("read the restart fact: %v", err)
	}
	if fact.Restarting {
		t.Fatalf("restart fact = %+v, want none in force", fact)
	}
}

// TestPreparedRestartFreesLabelsAtGraceEnd loses the neighbor after the preparation, as a
// topology change does, and lets the grace period end in the engine that prepared it. Method:
// the neighbor's Adj-SID and a swap SPF no longer wants are kept until then, and withdrawn
// after. No exit is counted, because this router never was in a restart.
func TestPreparedRestartFreesLabelsAtGraceEnd(t *testing.T) {
	const adjLabel, ownLabel, swapLabel = uint32(15000), uint32(16200), uint32(16778)
	bus := &srCaptureBus{}
	l := newSRLive(t, bus, srLiveConfig)
	reg := newCountingRegistry()
	l.gr.setGRMetrics(reg)
	l.neighborFull(t)
	l.ownPrefixAdvertised(t)
	timers := l.prepare(t)
	// The swap of a route that is lost after the preparation, whose own SPF run would
	// withdraw it.
	l.srInstaller.fib.programSwap(swapLabel, 30778, netip.MustParseAddr(bfdTestPeerAddr))
	l.srInstaller.pass.Lock()
	l.srInstaller.active[swapLabel] = struct{}{}
	l.srInstaller.pass.Unlock()
	before := len(bus.entries)

	l.neighbors.NeighborDown(bfdTestIface, ownSIDPeer)
	l.spf.Run()
	if kept := bus.entries[before:]; len(kept) != 0 {
		t.Fatalf("precondition: the prepared engine emitted %+v, want nothing until the grace end", kept)
	}

	timers.fire(t, 0)
	l.spf.Run()

	requireNoGracefulState(t, l.engine)
	var removed []uint32
	for _, entry := range bus.entries[before:] {
		if entry.Action == mplsfibevents.ActionRemove {
			removed = append(removed, entry.InLabel)
		}
	}
	slices.Sort(removed)
	if want := []uint32{adjLabel, swapLabel}; !slices.Equal(removed, want) {
		t.Fatalf("labels withdrawn after the grace end = %v, want %v", removed, want)
	}
	if left := srWire.adjList(ownSIDSelf); len(left) != 0 {
		t.Fatalf("Adj-SIDs still advertised for a lost neighbor: %+v", left)
	}
	pops, swaps := ownSIDWanted(l.srInstaller.fib)
	if _, own := pops[ownLabel]; !own || len(pops) != 1 || len(swaps) != 0 {
		t.Fatalf("wanted pops %+v and swaps %+v, want the own pop alone", pops, swaps)
	}
	if n := reg.get("ze_ospf_gr_restarter_exits_total"); n != 0 {
		t.Fatalf("%d restarter exits counted for a restart that did not take place, want 0", n)
	}
}

// TestPreparedRestartMovesReturnedNeighborAtGraceEnd loses the neighbor after the preparation
// and brings it back at another address. Its label entry still names the old one, because the
// neighbor kept its Adj-SID, and must name the new one after the grace end.
func TestPreparedRestartMovesReturnedNeighborAtGraceEnd(t *testing.T) {
	moved := netip.MustParseAddr("192.0.2.9")
	l := newSRLive(t, &srCaptureBus{}, srLiveConfig)
	l.neighborFull(t)
	timers := l.prepare(t)
	nextHop := func() netip.Addr {
		t.Helper()
		adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer)
		if !ok {
			t.Fatal("the Full neighbor has no Adj-SID")
		}
		pops, _ := ownSIDWanted(l.srAdj.fib)
		return pops[adj.Label].NextHop
	}

	l.neighbors.NeighborDown(bfdTestIface, ownSIDPeer)
	driveNeighborFull(t, l.engine, ownSIDPeer, moved)
	if nh := nextHop(); nh != netip.MustParseAddr(bfdTestPeerAddr) {
		t.Fatalf("precondition: the kept Adj-SID points at %s, want the old address", nh)
	}

	timers.fire(t, 0)

	if nh := nextHop(); nh != moved {
		t.Fatalf("the Adj-SID points at %s after the grace end, want %s", nh, moved)
	}
}

// TestPreparedRestartFreesRoutesAtGraceEnd proves the same for an IP route: it is kept after
// the neighbor withdrew it, as a restart needs, and leaves the Loc-RIB once the grace period
// ended without one.
func TestPreparedRestartFreesRoutesAtGraceEnd(t *testing.T) {
	e := rfc3623PendingEngine(t)
	timers := grCaptureTimers(e.gr)
	if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
		t.Fatalf("prepareRestart: %v", err)
	}
	self, peer := types.RouterID{10, 0, 0, 1}, types.RouterID{10, 0, 0, 2}
	withdrawn := bgplsReachabilityRouter(peer, packet.RouterLink{Type: packet.RouterLinkTypeP2P,
		LinkID: types.LinkStateID(self), LinkData: [4]byte{10, 0, 0, 2}, Metric: 10})
	withdrawn.Header.Sequence++
	if !e.lsdb.Install(types.BackboneArea, withdrawn) {
		t.Fatal("install the peer router-LSA without the stub")
	}
	e.spf.Run()
	if !rfc3623RouteInstalled(t) {
		t.Fatalf("precondition: %s was withdrawn during the preparation", rfc3623PendingRoute)
	}

	timers.fire(t, 0)
	e.spf.Run()

	requireNoGracefulState(t, e)
	if rfc3623RouteInstalled(t) {
		t.Fatalf("%s is still in the Loc-RIB after the grace period ended with no restart", rfc3623PendingRoute)
	}
}

// TestPreparationReplacedByAnother proves the timer of a replaced preparation ends nothing, and
// the one of the preparation in force does. gr_prepared_again_test.go has the grace end itself.
func TestPreparationReplacedByAnother(t *testing.T) {
	e := grPrepareEngine(t, time.Unix(1_000_000, 0))
	timers := grCaptureTimers(e.gr)
	for range 2 {
		if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
			t.Fatalf("prepareRestart: %v", err)
		}
	}

	timers.fire(t, 0)
	if !e.gr.suppressInstall() {
		t.Fatal("the replaced grace timer ended the preparation in force")
	}
	timers.fire(t, 1)
	requireNoGracefulState(t, e)
}

// TestStoppedEngineRefusesPreparation proves an operator command that races the removal of an
// engine cannot make it keep its forwarding table, nor leave a restart fact behind.
func TestStoppedEngineRefusesPreparation(t *testing.T) {
	e := grPrepareEngine(t, time.Unix(1_000_000, 0))
	e.gr.stop()

	if _, err := e.gr.prepareRestart(grReasonReload); !errors.Is(err, errGREngineStopped) {
		t.Fatalf("prepareRestart on a stopped engine = %v, want %v", err, errGREngineStopped)
	}

	requireNoGracefulState(t, e)
}

// TestRemovedInstanceDropsPreparedRestart removes an OSPFv2 instance that has prepared a
// restart, through the instance manager, as a reload does. The same instance configured again
// must start cold.
func TestRemovedInstanceDropsPreparedRestart(t *testing.T) {
	parse := func(interfaces string) ospfConfig {
		t.Helper()
		cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}}`+interfaces+`}}`), nil)
		if err != nil {
			t.Fatalf("parseOSPFConfig: %v", err)
		}
		return cfg
	}
	mgr := newTestInstanceManager()
	t.Cleanup(mgr.shutdownAll)
	mgr.setConfig(parse(`,"interfaces":{"interface":{"eth0":{"area":"0","instance-id":"5"}}}`))
	e, ok := mgr.engineFor(5)
	if !ok {
		t.Fatal("precondition: no engine for Instance ID 5")
	}
	e.state = newFakeGRStore()
	e.gr.configure(grTestConfig())
	if res := e.grPrepare(); !res.Prepared {
		t.Fatalf("precondition: the restart was not prepared: %+v", res)
	}

	mgr.setConfig(parse(""))

	if _, still := mgr.engineFor(5); still {
		t.Fatal("precondition: the reload did not remove Instance ID 5")
	}
	requireNoGracefulState(t, e)
}

// TestRemovedOSPFDropsPreparedRestart removes the whole OSPF configuration from a base engine
// that has prepared a restart. The base engine outlives its configuration, so its labels have
// to leave through the next SPF run.
func TestRemovedOSPFDropsPreparedRestart(t *testing.T) {
	l := newSRLive(t, &srCaptureBus{}, srLiveConfig)
	l.neighborFull(t)
	l.ownPrefixAdvertised(t)
	l.spf.Run()
	l.prepare(t)
	if pops, _ := ownSIDWanted(l.srInstaller.fib); len(pops) != 2 {
		t.Fatalf("precondition: wanted pops = %+v, want the Adj-SID and the own pop", pops)
	}

	l.reconcile(ospfConfig{})

	requireNoGracefulState(t, l.engine)
	l.spf.Run()
	if pops, swaps := ownSIDWanted(l.srInstaller.fib); len(pops) != 0 || len(swaps) != 0 {
		t.Fatalf("wanted pops %+v and swaps %+v after OSPF was removed, want none", pops, swaps)
	}
}

// TestGraceLSAv6FlushedByItsOriginator proves an OSPFv3 engine flushes the Grace-LSA it
// originated itself, which has the body the flush asks for (RFC 3623 Section 2.3). The engine
// that prepared a restart is the one that ends it when the restart does not take place.
func TestGraceLSAv6FlushedByItsOriginator(t *testing.T) {
	e := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	router := types.RouterID{10, 0, 0, 1}
	e.lsdb.SetSelfRouterID(router)
	e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
	info := &ospflsdb.InterfaceInfo{Name: "eth0", InterfaceID: 5}
	originated, ok := e.v6OriginateGraceLSA(router, info, 120, grReasonReload, false)
	if !ok {
		t.Fatal("precondition: no Grace-LSA originated")
	}

	flushed, ok := e.v6OriginateGraceLSA(router, info, 120, grReasonReload, true)

	if !ok {
		t.Fatal("the Grace-LSA was not flushed")
	}
	if !flushed.Age.IsMaxAge() {
		t.Fatalf("flushed Grace-LSA age = %v, want MaxAge", flushed.Age)
	}
	if flushed.Sequence != originated.Sequence.Next() {
		t.Fatalf("flushed Grace-LSA sequence = %v, want the one after %v", flushed.Sequence, originated.Sequence)
	}
}

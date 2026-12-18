// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing MPLS label install.
// Related: sr_adjsid.go -- releaseSRLabels, the shutdown step these tests drive.
// Related: sr_fib.go -- release and reapply.
// Related: sr_live_engine_test.go -- srLive, the running engine of the graceful-restart tests.
// Related: register_multiaf.go -- v6EngineSet.apply, which stops a removed address family.
//
// VALIDATES: an OSPF engine that stops takes its Segment Routing labels out of the data
// plane, unless it stops for a graceful restart or another engine still wants the label.
// PREVENTS: a config reload that removes an OSPF address family leaving its labels
// forwarding in the kernel.
package ospf

import (
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

var releaseFEC = netip.MustParsePrefix("2001:db8:cafe::2/128")

// releaseEngine builds an OSPFv3 engine that has installed the pop of its own Prefix-SID
// of index, and returns the label of that pop.
func releaseEngine(t *testing.T, bus *srCaptureBus, index uint32) (*engine, uint32) {
	t.Helper()
	e := ownSIDEngineV6(t, bus)
	srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: releaseFEC, Index: index, NoPHP: true}))
	e.srInstallFromRoutes()
	label := 16000 + index
	requireOwnPop(t, bus.last(), label, releaseFEC)
	return e, label
}

// TestSRLabelsLeaveWithARemovedFamily removes the IPv6 address family as a reload does,
// and requires the removal of one entry of each kind: own pop, transit swap, Adj-SID pop.
// A family that has prepared a graceful restart leaves the same way: its removal is no restart.
func TestSRLabelsLeaveWithARemovedFamily(t *testing.T) {
	for _, tc := range []struct {
		name     string
		prepared bool
	}{
		{"running", false},
		{"restart prepared", true},
	} {
		t.Run(tc.name, func(t *testing.T) { requireRemovedFamilyTakesItsLabels(t, tc.prepared) })
	}
}

// requireRemovedFamilyTakesItsLabels is the body of TestSRLabelsLeaveWithARemovedFamily.
func requireRemovedFamilyTakesItsLabels(t *testing.T, prepared bool) {
	t.Helper()
	const swapLabel, adjLabel = uint32(16778), uint32(15700)
	bus := &srCaptureBus{}
	e, ownLabel := releaseEngine(t, bus, 777)
	e.srAdj.fib = e.srInstaller.fib // one srFIB per engine, as initSPFWithLocRIB wires it
	nh := netip.MustParseAddr("fe80::2%eth0")
	e.srInstaller.fib.programSwap(swapLabel, 30778, nh)
	e.srAdj.ensureAlloc(ownSIDSelf, []sr.LabelRange{{Base: adjLabel, Size: 10}})
	if !e.srAdj.neighborFull("eth0", ownSIDPeer, [4]byte(ownSIDPeer), nh, false, [4]byte(ownSIDPeer)) {
		t.Fatal("precondition: no Adj-SID allocated")
	}
	set := newV6EngineSet()
	set.engines[afIPv6Unicast] = e
	e.state = newFakeGRStore()
	e.gr.configure(grTestConfig())
	if prepared {
		if res := e.grPrepare(); !res.Prepared {
			t.Fatalf("precondition: the restart was not prepared: %+v", res)
		}
	}
	before := len(bus.entries)

	if err := set.apply(nil, false); err != nil {
		t.Fatalf("apply without the IPv6 family: %v", err)
	}

	requireNoGracefulState(t, e)
	want := map[uint32]mplsfibevents.Op{
		ownLabel: mplsfibevents.OpPop, swapLabel: mplsfibevents.OpSwap, adjLabel: mplsfibevents.OpPop,
	}
	removed := bus.entries[before:]
	if len(removed) != len(want) {
		t.Fatalf("the stopped engine emitted %+v, want the removal of %v", removed, want)
	}
	for _, entry := range removed {
		if op, known := want[entry.InLabel]; entry.Action != mplsfibevents.ActionRemove || !known || entry.Op != op {
			t.Fatalf("the stopped engine emitted %+v, want the removal of %v", entry, want)
		}
	}
	if left := srWire.adjList(ownSIDSelf); len(left) != 0 {
		t.Fatalf("Adj-SIDs still listed after the engine stopped: %+v", left)
	}
}

// TestSRLabelsStayForAGracefulRestart proves a stop prepared as a graceful restart withdraws
// no label entry, so the data plane forwards across the restart (RFC 3623 Section 2.1), and
// that an ordinary stop of the same engine withdraws them all. Method: an engine with a Full
// neighbor on an open interface, so that shutdown closes the interface and takes the
// neighbor down first, holding one entry of each kind. An SPF run between the preparation
// and the stop no longer finds the own prefix in the LSDB, as after a topology change.
func TestSRLabelsStayForAGracefulRestart(t *testing.T) {
	const adjLabel, ownLabel, swapLabel = uint32(15000), uint32(16200), uint32(16778)
	for _, tc := range []struct {
		name     string
		graceful bool
		removed  []uint32
	}{
		{"graceful restart", true, nil},
		{"ordinary stop", false, []uint32{adjLabel, ownLabel, swapLabel}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := &srCaptureBus{}
			l := newSRLive(t, bus, srLiveConfig)
			l.neighborFull(t)
			l.ownPrefixAdvertised(t)
			l.spf.Run()
			l.srInstaller.fib.programSwap(swapLabel, 30778, netip.MustParseAddr(bfdTestPeerAddr))
			pops, swaps := ownSIDWanted(l.srInstaller.fib)
			if len(pops) != 2 || len(swaps) != 1 {
				t.Fatalf("precondition: pops %+v and swaps %+v, want the Adj-SID, the own pop and the swap", pops, swaps)
			}
			before := len(bus.entries)
			if tc.graceful {
				l.gr.mu.Lock()
				l.gr.gracefulStop = true
				l.gr.mu.Unlock()
				l.lsdb.Delete(types.BackboneArea, types.LSAKey{
					Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(ownSIDSelf), AdvertisingRouter: ownSIDSelf,
				})
				l.spf.Run()
			}

			l.shutdown()

			var removed []uint32
			for _, entry := range bus.entries[before:] {
				if entry.Action != mplsfibevents.ActionRemove {
					t.Fatalf("the stop emitted %+v, want removals alone", entry)
				}
				removed = append(removed, entry.InLabel)
			}
			slices.Sort(removed)
			if !slices.Equal(removed, tc.removed) {
				t.Fatalf("the stop withdrew labels %v, want %v", removed, tc.removed)
			}
			if left := srWire.adjList(ownSIDSelf); len(left) != 0 {
				t.Fatalf("Adj-SIDs still listed after the engine stopped: %+v", left)
			}
		})
	}
}

// TestSRLabelsWaitForTheRestartExit proves the restarted engine installs no label entry
// until it leaves the graceful restart, and installs them then (RFC 3623 Sections 2 and
// 2.3). Method: the neighbor reaches Full and SPF runs during the restart, with a second
// expected neighbor still missing, then the restart ends.
func TestSRLabelsWaitForTheRestartExit(t *testing.T) {
	bus := &srCaptureBus{}
	l := newSRLive(t, bus, srLiveConfig)
	l.ownPrefixAdvertised(t)
	missing := types.RouterID{10, 0, 0, 9}
	l.gr.enterRestart(time.Now().Add(time.Hour), grReasonReload, []types.RouterID{ownSIDPeer, missing})

	l.neighborFull(t)
	l.spf.Run()

	if len(bus.entries) != 0 {
		t.Fatalf("the restarting engine emitted %+v, want nothing", bus.entries)
	}
	if adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer); ok {
		t.Fatalf("the restarting engine allocated Adj-SID %+v", adj)
	}

	l.gr.exitRestart(grExitGraceExpiry)
	l.spf.Run()

	if adj, ok := l.srAdj.adjFor(bfdTestIface, ownSIDPeer); !ok || adj.Label != 15000 {
		t.Fatalf("Adj-SID after the exit = %+v (present %v), want 15000", adj, ok)
	}
	pops, _ := ownSIDWanted(l.srInstaller.fib)
	if len(pops) != 2 {
		t.Fatalf("pops wanted after the exit = %+v, want the Adj-SID and the own pop", pops)
	}
	requireOwnPop(t, pops[16200], 16200, netip.MustParsePrefix("192.0.2.0/24"))
}

// TestSRPassAfterTheStopInstallsNothing proves an SPF pass that outlives its engine, as one
// an operator command started can, installs nothing behind the withdrawal. Method: the hook
// and each install of a stopped engine, whose config still asks for a pop.
func TestSRPassAfterTheStopInstallsNothing(t *testing.T) {
	bus := &srCaptureBus{}
	e, label := releaseEngine(t, bus, 774)
	e.shutdown()
	if last := bus.last(); last.Action != mplsfibevents.ActionRemove || last.InLabel != label {
		t.Fatalf("precondition: last entry = %+v, want the removal of %d", last, label)
	}
	before := len(bus.entries)
	nh := netip.MustParseAddr("fe80::2%eth0")

	e.srInstallFromRoutes()
	e.srInstaller.fib.programSwap(16778, 30778, nh)
	e.srInstaller.fib.programPop(16779, nh)
	e.srInstaller.fib.installAdjSID(15700, nh)

	if late := bus.entries[before:]; len(late) != 0 {
		t.Fatalf("the stopped engine emitted %+v, want nothing", late)
	}
	if pops, swaps := ownSIDWanted(e.srInstaller.fib); len(pops) != 0 || len(swaps) != 0 {
		t.Fatalf("the stopped engine wants pops %+v and swaps %+v, want none", pops, swaps)
	}
}

// TestSRPassesDoNotOverlap proves the SPF passes of the back-off timer and of an operator
// command share one view of the installed labels. Method: passes on two goroutines while the
// SID comes and goes, then one pass without it. The race detector reports an unguarded
// access, and a label lost from the view would stay wanted at the end.
func TestSRPassesDoNotOverlap(t *testing.T) {
	e, _ := releaseEngine(t, &srCaptureBus{}, 773)
	with, _ := srWire.get(ownSIDSelf)
	var passes sync.WaitGroup
	for range 2 {
		passes.Go(func() {
			for range 50 {
				e.srInstallFromRoutes()
			}
		})
	}
	for range 50 {
		srWire.set(ownSIDSelf, ownSIDConfig())
		srWire.set(ownSIDSelf, with)
	}
	passes.Wait()

	srWire.set(ownSIDSelf, ownSIDConfig())
	e.srInstallFromRoutes()

	if pops, _ := ownSIDWanted(e.srInstaller.fib); len(pops) != 0 {
		t.Fatalf("pops %+v still wanted after the SID was removed", pops)
	}
}

// TestSRLabelOfAnotherEngineStays stops one of two engines that want the same label, as
// two OSPFv3 address families of one router do, and requires the label to stay installed
// for the other, whose entry replaces it.
func TestSRLabelOfAnotherEngineStays(t *testing.T) {
	bus := &srCaptureBus{}
	staying, label := releaseEngine(t, bus, 775)
	leaving, _ := releaseEngine(t, bus, 775)
	t.Cleanup(srLabelSources.add(staying.srInstaller.fib))
	before := len(bus.entries)

	leaving.shutdown()

	emitted := bus.entries[before:]
	if len(emitted) != 1 {
		t.Fatalf("the stopped engine caused %+v, want the other engine's entry alone", emitted)
	}
	requireOwnPop(t, emitted[0], label, releaseFEC)
	if pops, _ := ownSIDWanted(staying.srInstaller.fib); len(pops) != 1 {
		t.Fatalf("the running engine wants %+v, want its own pop", pops)
	}
}

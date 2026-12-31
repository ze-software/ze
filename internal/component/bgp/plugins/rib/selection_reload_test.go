// Design: docs/architecture/plugin/rib-storage-design.md -- a configuration change while a hold runs
// Related: selection_deferral.go -- keepExpected, settleOwed, stop, remaining, resume, configuredPeers
// Related: rib_vrf_runtime.go -- retireManager, resumeHold, handleConfigComplete
// Related: selection_completion_test.go -- deferralSpec, deferralSections, startDeferralBGP, selectionLog

package rib

import (
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// watchedClock is a fake clock that calls onNow, once set, at each reading.
type watchedClock struct {
	*sim.FakeClock
	onNow atomic.Pointer[func()]
}

func (c *watchedClock) Now() time.Time {
	if watch := c.onNow.Load(); watch != nil {
		(*watch)()
	}
	return c.FakeClock.Now()
}

// reloadRig is a bgp-rib that started BGP on a fake clock, with the
// configuration transaction that reloads it.
type reloadRig struct {
	rp  *ribPlugin
	tx  *sdk.ConfigTx[ribPluginConfig]
	clk *watchedClock
}

func newReloadRig(t *testing.T, defaultSpec deferralSpec, named map[string]deferralSpec) *reloadRig {
	t.Helper()
	sections := deferralSections(t, defaultSpec, named)
	previousPlugin, previousManager := activePlugin.Load(), activeManager.Load()
	t.Cleanup(func() {
		activePlugin.Store(previousPlugin)
		activeManager.Store(previousManager)
	})
	clk := &watchedClock{FakeClock: sim.NewFakeClock(time.Unix(1_700_000_000, 0))}
	rp := newRIBPlugin(t.Context(), nil, false)
	// Before the first RIB exists: its workers read the clock.
	rp.deferClk = clk
	require.NoError(t, rp.initRuntime())
	t.Cleanup(rp.shutdown)
	rig := &reloadRig{rp: rp, tx: rp.newConfigTx(), clk: clk}
	require.NoError(t, rig.tx.Configure(sections))
	require.NoError(t, rp.startWorkers(t.Context()))
	startDeferralBGP(t, rp, defaultSpec, named)
	return rig
}

func (rig *reloadRig) apply(t *testing.T, sections []sdk.ConfigSection) {
	t.Helper()
	require.NoError(t, rig.tx.Verify(sections))
	require.NoError(t, rig.rp.applyConfigTx(rig.tx))
}

func (rig *reloadRig) complete(t *testing.T, accepted bool) {
	t.Helper()
	require.NoError(t, rig.rp.handleConfigComplete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "tx", Accepted: accepted}))
}

// refuse undoes what apply did, as a later participant's refusal does.
func (rig *reloadRig) refuse(t *testing.T) {
	t.Helper()
	require.NoError(t, rig.tx.Rollback())
	rig.complete(t, false)
}

// retire sends the operation that removes the RIB of instance blue before its VRF
// device goes.
func (rig *reloadRig) retire(t *testing.T) {
	t.Helper()
	const instance = "blue"
	_, err := rig.rp.handleConfigOperationApply(&sdk.ConfigOperationApplyInput{Operation: rpc.ConfigOperation{
		Root: instanceRootBGP, Type: rpc.OperationSectionRetire, NetworkInstance: instance,
	}})
	require.NoError(t, err)
	_, exists := rig.rp.ribForInstance(instance)
	require.False(t, exists)
}

// withoutBGP is the configuration in which instance blue has no bgp block left.
func withoutBGP(t *testing.T, defaultSpec deferralSpec) []sdk.ConfigSection {
	t.Helper()
	return append(deferralSections(t, defaultSpec, nil),
		sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: "blue", Data: "{}"})
}

func convergePeer(t *testing.T, mgr *RIBManager, peer netip.Addr) {
	t.Helper()
	mgr.selectionDefer.onPeerNegotiated(1, peer, true, false, []family.Family{family.IPv4Unicast})
	mgr.selectionDefer.onPeerEOR(1, peer, family.IPv4Unicast)
	awaitReleases(t, &mgr.selectionDefer)
}

// countReselections counts the families that the running hold of mgr reselects from
// now on. The Loc-RIB cannot tell a test that none was: the worker of
// runAIGPSelection elects in a released family too, at any moment. The caller MUST
// read the count only when no release runs.
func countReselections(mgr *RIBManager) *int {
	mgr.selectionDefer.mu.Lock()
	defer mgr.selectionDefer.mu.Unlock()
	count := new(int)
	reselect := mgr.selectionDefer.onRelease
	mgr.selectionDefer.onRelease = func(fam family.Family) {
		*count++
		reselect(fam)
	}
	return count
}

// TestReloadDropsRemovedPeerFromDeferral proves which neighbors a running hold
// waits for after a reload.
//
// VALIDATES: a neighbor that an accepted reload removes, or shuts down, is not
// awaited any more; one that stays configured is; one that the reload adds never
// is; and a refused reload changes nothing. When the reload ends the hold, the
// callback of the daemon returns with no route elected and nothing announced, and
// both follow on the goroutine of the clock.
//
// PREVENTS: an operator who removes a dead neighbor to end the wait, and whose
// router selects no route until the bound all the same; and a commit that fails
// because bgp-rib elected a whole table while the daemon waited for it.
func TestReloadDropsRemovedPeerFromDeferral(t *testing.T) {
	peerA, peerB, peerC := netip.MustParseAddr("192.0.2.61"), netip.MustParseAddr("192.0.2.62"), netip.MustParseAddr("192.0.2.63")
	hop := netip.MustParseAddr("198.51.161.1")
	prefix := netip.MustParsePrefix("10.161.0.0/24")
	with := func(more map[string]any) deferralSpec {
		return deferralSpec{maxDelay: "120", peer: peerA.String(), more: more}
	}
	both := with(map[string]any{"b": deferralPeer(peerB.String())})
	shut := deferralPeer(peerB.String())
	shut["shutdown"] = map[string]any{}
	changed := deferralPeer(peerB.String())
	changed["description"] = "replaced"

	start := func(t *testing.T) (*reloadRig, *RIBManager, *selectionLog) {
		t.Helper()
		log := newSelectionLog(t)
		rig := newReloadRig(t, both, nil)
		main := deferralManager(t, rig.rp, "")
		convergePeer(t, main, peerA)
		require.True(t, main.selectionDefer.isHolding(), "peer B is awaited")
		log.take()
		return rig, main, log
	}
	ended := []string{"family default ipv4/unicast", "complete default"}

	for name, next := range map[string]deferralSpec{
		"removed":                with(nil),
		"shut down":              with(map[string]any{"b": shut}),
		"every neighbor removed": {maxDelay: "120", peer: peerC.String()},
	} {
		t.Run(name, func(t *testing.T) {
			loc := deferralTable(t, ni.DefaultTableID, netip.MustParsePrefix("198.51.161.0/24"), prefix)
			rig, main, log := start(t)
			deferralPeerUp(rig.rp, "", 1, peerA)
			rig.rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerA, hop, prefix))
			reselections := countReselections(main)
			rig.apply(t, deferralSections(t, next, nil))
			require.True(t, main.selectionDefer.isHolding(), "the reload is not accepted yet")
			rig.complete(t, true)
			assert.False(t, main.selectionDefer.isHolding(), "the hold is over once the callback returned")
			assert.Zero(t, *reselections, "the callback elected the family")
			assert.Empty(t, log.take(), "nothing is complete before its election")

			// The end of the hold at its bound falls due too, and adds nothing.
			rig.clk.Add(120 * time.Second)
			assert.Equal(t, 1, *reselections)
			assert.True(t, hasIPv4Route(loc, prefix), "the release elects what was stored")
			assert.Equal(t, ended, log.take())
		})
	}
	t.Run("changed", func(t *testing.T) {
		rig, main, _ := start(t)
		rig.apply(t, deferralSections(t, with(map[string]any{"b": changed}), nil))
		rig.complete(t, true)
		require.True(t, main.selectionDefer.isHolding())
		convergePeer(t, main, peerB)
		assert.False(t, main.selectionDefer.isHolding())
	})
	t.Run("removed, then added again", func(t *testing.T) {
		rig, main, _ := start(t)
		main.selectionDefer.onPeerDown(1, peerA)
		rig.apply(t, deferralSections(t, with(nil), nil))
		rig.complete(t, true)
		require.True(t, main.selectionDefer.isHolding(), "peer A is down again")
		rig.apply(t, deferralSections(t, both, nil))
		rig.complete(t, true)
		convergePeer(t, main, peerA)
		require.True(t, main.selectionDefer.isHolding(), "peer B is configured again")
		convergePeer(t, main, peerB)
		assert.False(t, main.selectionDefer.isHolding())
	})
	t.Run("refused", func(t *testing.T) {
		rig, main, log := start(t)
		rig.apply(t, deferralSections(t, with(nil), nil))
		rig.refuse(t)
		require.True(t, main.selectionDefer.isHolding())
		assert.Empty(t, log.take())
		convergePeer(t, main, peerB)
		assert.False(t, main.selectionDefer.isHolding())
	})
	t.Run("another one added", func(t *testing.T) {
		rig, main, _ := start(t)
		rig.apply(t, deferralSections(t, with(map[string]any{
			"b": deferralPeer(peerB.String()), "c": deferralPeer(peerC.String()),
		}), nil))
		rig.complete(t, true)
		require.True(t, main.selectionDefer.isHolding())
		convergePeer(t, main, peerB)
		assert.False(t, main.selectionDefer.isHolding(), "peer C is new, so nothing waits for it")
	})
}

// TestPeerBackBeforeItsReloadIsAccepted proves that a neighbor which a reload brings
// back counts from its negotiation, also when that comes before bgp-rib hears that the
// reload is accepted. Method: neighbor A is up and owes its End-of-RIB. One reload
// removes B and the next one brings it back. B acts between the apply of the second
// one and its acceptance.
//
// VALIDATES: child 1 AC-34.
//
// PREVENTS: a hold that waits for its bound, although each neighbor sent its
// End-of-RIB, because the hold did not know that B was up.
func TestPeerBackBeforeItsReloadIsAccepted(t *testing.T) {
	const ownerA, ownerB, ownerBackB = uint64(1), uint64(2), uint64(3)
	peerA, peerB := netip.MustParseAddr("192.0.2.66"), netip.MustParseAddr("192.0.2.67")
	unicast := []family.Family{family.IPv4Unicast}
	alone := deferralSpec{maxDelay: "120", peer: peerA.String()}
	both := alone
	both.more = map[string]any{"b": deferralPeer(peerB.String())}

	for _, tc := range []struct {
		name string
		// early is what B does before the acceptance, and late what ends the wait for
		// it after that. late is nil when nothing waits for B any more.
		early, late func(d *selectionDeferral)
	}{
		{
			name: "it sent its End-of-RIB",
			early: func(d *selectionDeferral) {
				d.onPeerNegotiated(ownerBackB, peerB, true, false, unicast)
				d.onPeerEOR(ownerBackB, peerB, family.IPv4Unicast)
			},
		},
		{
			name:  "it owes its End-of-RIB",
			early: func(d *selectionDeferral) { d.onPeerNegotiated(ownerBackB, peerB, true, false, unicast) },
			late:  func(d *selectionDeferral) { d.onPeerEOR(ownerBackB, peerB, family.IPv4Unicast) },
		},
		{
			name:  "it restarts too",
			early: func(d *selectionDeferral) { d.onPeerNegotiated(ownerBackB, peerB, true, true, unicast) },
		},
		{
			name: "it went down again",
			early: func(d *selectionDeferral) {
				d.onPeerNegotiated(ownerBackB, peerB, true, false, unicast)
				d.onPeerEOR(ownerBackB, peerB, family.IPv4Unicast)
				d.onPeerDown(ownerBackB, peerB)
			},
			late: func(d *selectionDeferral) {
				d.onPeerNegotiated(ownerBackB, peerB, true, false, unicast)
				d.onPeerEOR(ownerBackB, peerB, family.IPv4Unicast)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newSelectionLog(t)
			rig := newReloadRig(t, both, nil)
			d := &deferralManager(t, rig.rp, "").selectionDefer
			d.onPeerNegotiated(ownerA, peerA, true, false, unicast)
			d.onPeerNegotiated(ownerB, peerB, true, false, unicast)
			d.onPeerDown(ownerB, peerB)
			rig.apply(t, deferralSections(t, alone, nil))
			rig.complete(t, true)
			require.True(t, d.isHolding(), "peer A owes its End-of-RIB")

			rig.apply(t, deferralSections(t, both, nil))
			tc.early(d)
			rig.complete(t, true)
			require.True(t, d.isHolding(), "peer A still owes its End-of-RIB")
			d.onPeerEOR(ownerA, peerA, family.IPv4Unicast)
			if tc.late != nil {
				require.True(t, d.isHolding(), "peer B is awaited again")
				tc.late(d)
			}
			assert.False(t, d.isHolding(), "each neighbor that Ze waits for is done")
		})
	}
}

// TestSecondReloadBeforeReleaseRuns proves what a reload changes when the release
// that an earlier reload decided did not run yet.
//
// VALIDATES: a neighbor that the second reload brings back finds the hold over
// when the first one ended it, and is awaited again for each family that the first
// one did not release. Each family is announced once.
//
// PREVENTS: a hold that is over for the elections and still waits for a neighbor,
// so that its instance is never complete.
func TestSecondReloadBeforeReleaseRuns(t *testing.T) {
	peerA, peerB := netip.MustParseAddr("192.0.2.64"), netip.MustParseAddr("192.0.2.65")
	alone := deferralSpec{maxDelay: "120", peer: peerA.String()}
	both := alone
	both.more = map[string]any{"b": deferralPeer(peerB.String())}
	reload := func(t *testing.T, rig *reloadRig, next deferralSpec) {
		t.Helper()
		rig.apply(t, deferralSections(t, next, nil))
		rig.complete(t, true)
	}

	t.Run("the hold is over", func(t *testing.T) {
		log := newSelectionLog(t)
		rig := newReloadRig(t, both, nil)
		main := deferralManager(t, rig.rp, "")
		convergePeer(t, main, peerA)
		log.take()

		reload(t, rig, alone)
		reload(t, rig, both)
		assert.False(t, main.selectionDefer.isHolding(), "nothing waits for peer B again")
		require.Empty(t, log.take())
		rig.clk.Add(time.Second)
		assert.Equal(t, []string{"family default ipv4/unicast", "complete default"}, log.take())
	})
	t.Run("one family is released", func(t *testing.T) {
		log := newSelectionLog(t)
		rig := newReloadRig(t, both, nil)
		main := deferralManager(t, rig.rp, "")
		families := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
		main.selectionDefer.onPeerNegotiated(1, peerA, true, false, families)
		main.selectionDefer.onPeerEOR(1, peerA, family.IPv4Unicast)
		awaitReleases(t, &main.selectionDefer)
		log.take()

		reload(t, rig, alone)
		reload(t, rig, both)
		require.Empty(t, log.take())
		rig.clk.Add(time.Second)
		require.Equal(t, []string{"family default ipv4/unicast"}, log.take())

		main.selectionDefer.onPeerEOR(1, peerA, family.IPv6Unicast)
		awaitReleases(t, &main.selectionDefer)
		require.True(t, main.selectionDefer.isHolding(), "ipv6/unicast waits for peer B again")
		main.selectionDefer.onPeerNegotiated(1, peerB, true, false, families)
		require.Empty(t, log.take())
		main.selectionDefer.onPeerEOR(1, peerB, family.IPv6Unicast)
		awaitReleases(t, &main.selectionDefer)
		assert.Equal(t, []string{"family default ipv6/unicast", "complete default"}, log.take())
	})
}

// TestReleaseOfAnEarlierStartStillReselects proves that a new start of BGP loses
// no route whose election the earlier start refused.
//
// VALIDATES: when BGP starts again before the release of a reload ran, that
// release still reselects each of its families, and reports nothing.
//
// PREVENTS: a route that is stored and never selected, because the new hold does
// not know that the old one refused its election.
func TestReleaseOfAnEarlierStartStillReselects(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.66")
	clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
	var reselected []family.Family
	var completed int
	arm := func(d *selectionDeferral) bool {
		return d.arm(clk, 60*time.Second, []netip.Addr{peer},
			func(fam family.Family) { reselected = append(reselected, fam) }, func() { completed++ })
	}

	var d selectionDeferral
	t.Cleanup(d.stop)
	require.True(t, arm(&d))
	require.True(t, d.isDeferred(family.IPv4Unicast))
	require.True(t, d.isDeferred(family.IPv6Unicast))
	d.keepExpected(nil)
	require.True(t, d.reset(), "the release did not run yet")
	require.True(t, arm(&d))
	require.Empty(t, reselected)

	clk.Add(time.Second)
	assert.ElementsMatch(t, []family.Family{family.IPv4Unicast, family.IPv6Unicast}, reselected)
	assert.Zero(t, completed)
	assert.True(t, d.isHolding(), "the hold of the new start goes on")
}

// TestStopEndsTheReleaseOfAReload proves that nothing of a hold outlives the RIB.
//
// VALIDATES: stop drops a release that did not start, waits for one that runs, and
// lets no hold start after it.
//
// PREVENTS: a goroutine that puts the routes of a removed network instance back in
// its table after the instance withdrew them.
func TestStopEndsTheReleaseOfAReload(t *testing.T) {
	peers := []netip.Addr{netip.MustParseAddr("192.0.2.67")}

	t.Run("not started", func(t *testing.T) {
		clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
		reselected := false
		reselect := func(family.Family) { reselected = true }
		var d selectionDeferral
		require.True(t, d.arm(clk, 60*time.Second, peers, reselect, func() {}))
		require.True(t, d.isDeferred(family.IPv4Unicast))
		d.keepExpected(nil)
		d.stop()
		clk.Add(120 * time.Second)
		assert.False(t, reselected)

		d.reset()
		assert.False(t, d.arm(clk, 60*time.Second, peers, reselect, func() {}), "no hold starts after stop")
	})
	t.Run("running", func(t *testing.T) {
		reselecting, resume := make(chan struct{}), make(chan struct{})
		var ended atomic.Bool
		var d selectionDeferral
		require.True(t, d.arm(clock.RealClock{}, time.Hour, peers, func(family.Family) {
			close(reselecting)
			<-resume
			ended.Store(true)
		}, func() {}))
		require.True(t, d.isDeferred(family.IPv4Unicast))
		// It returns although the reselection cannot end yet.
		d.keepExpected(nil)
		<-reselecting

		stopped := make(chan bool, 1)
		go func() {
			d.stop()
			stopped <- ended.Load()
		}()
		select {
		case <-stopped:
			t.Error("stop returned while the reselection was running")
		case <-time.After(50 * time.Millisecond):
		}
		close(resume)
		if !t.Failed() {
			assert.True(t, <-stopped, "stop returns after the reselection")
		}
	})
}

// interruptedBlue is the configuration of the tests that take instance blue
// away during its hold.
func interruptedBlue(table uint32, peer netip.Addr, more map[string]any) (main, blue deferralSpec) {
	return deferralSpec{peer: "192.0.2.70"}, deferralSpec{table: table, bgp: true, maxDelay: "120", peer: peer.String(), more: more}
}

// TestInstanceAddedAgainDefersForWhatIsLeft proves that a network instance that
// is gone for a part of its hold waits for the rest of it.
//
// VALIDATES: the hold of 120 seconds ends 120 seconds after the start of BGP,
// whatever took the RIB away and brought it back, and at the End-of-RIB of each
// neighbor before that, one that was done before the RIB went included.
//
// PREVENTS: a VRF whose table an operator corrects after a restart selecting
// its routes before its neighbors sent them.
func TestInstanceAddedAgainDefersForWhatIsLeft(t *testing.T) {
	const table, otherTable = 1161, 1162
	peerA, peerB := netip.MustParseAddr("192.0.2.71"), netip.MustParseAddr("192.0.2.72")
	main, blue := interruptedBlue(table, peerA, map[string]any{"b": deferralPeer(peerB.String())})
	moved := blue
	moved.table = otherTable
	whole := func(t *testing.T) []sdk.ConfigSection {
		return deferralSections(t, main, map[string]deferralSpec{"blue": blue})
	}

	ways := map[string]struct {
		away, back func(t *testing.T, rig *reloadRig)
	}{
		"removed and added": {
			away: func(t *testing.T, rig *reloadRig) {
				rig.apply(t, withoutBGP(t, main))
				rig.complete(t, true)
			},
			back: func(t *testing.T, rig *reloadRig) {
				rig.apply(t, whole(t))
				rig.complete(t, true)
			},
		},
		"a removal undone": {
			away: func(t *testing.T, rig *reloadRig) { rig.apply(t, withoutBGP(t, main)) },
			back: func(t *testing.T, rig *reloadRig) { rig.refuse(t) },
		},
		"another table": {
			away: func(*testing.T, *reloadRig) {},
			back: func(t *testing.T, rig *reloadRig) {
				rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": moved}))
				rig.complete(t, true)
			},
		},
		"retired and bound again": {
			away: func(t *testing.T, rig *reloadRig) { rig.retire(t) },
			back: func(t *testing.T, rig *reloadRig) {
				rig.apply(t, whole(t))
				rig.complete(t, true)
			},
		},
		"a retirement undone": {
			away: func(t *testing.T, rig *reloadRig) { rig.retire(t) },
			back: func(t *testing.T, rig *reloadRig) {
				require.NoError(t, rig.rp.handleConfigOperationRollback(sdk.ConfigOperationRollbackInput{}))
				rig.complete(t, false)
			},
		},
	}
	for name, way := range ways {
		interrupted := func(t *testing.T) (*reloadRig, *RIBManager) {
			t.Helper()
			rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})
			first := deferralManager(t, rig.rp, "blue")
			convergePeer(t, first, peerA)
			rig.clk.Add(50 * time.Second)
			way.away(t, rig)
			rig.clk.Add(10 * time.Second)
			way.back(t, rig)
			again := deferralManager(t, rig.rp, "blue")
			require.NotSame(t, first, again)
			require.True(t, again.selectionDefer.isHolding())
			return rig, again
		}
		t.Run(name+", to the bound", func(t *testing.T) {
			newSelectionLog(t)
			rig, again := interrupted(t)
			rig.clk.Add(59 * time.Second)
			require.True(t, again.selectionDefer.isHolding(), "119 seconds after the start")
			rig.clk.Add(time.Second)
			assert.False(t, again.selectionDefer.isHolding(), "120 seconds after the start")
		})
		t.Run(name+", to the last End-of-RIB", func(t *testing.T) {
			log := newSelectionLog(t)
			_, again := interrupted(t)
			log.take()
			convergePeer(t, again, peerB)
			require.True(t, again.selectionDefer.isHolding(), "peer A has a new session, so it owes a new marker")
			convergePeer(t, again, peerA)
			assert.False(t, again.selectionDefer.isHolding())
			assert.Equal(t, []string{"family blue ipv4/unicast", "complete blue"}, log.take())
		})
	}
	t.Run("the daemon is told again", func(t *testing.T) {
		log := newSelectionLog(t)
		rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})
		rig.clk.Add(50 * time.Second)
		ways["removed and added"].away(t, rig)
		log.take()
		rig.clk.Add(10 * time.Second)
		ways["removed and added"].back(t, rig)
		assert.Equal(t, []string{"deferred blue 1m30s"}, log.take(), "60 seconds are left, plus the margin of 30")
	})
}

// TestResumedHoldElectsNothingBeforeItIsArmed proves the order in which a RIB
// that comes back is published.
//
// VALIDATES: no event reaches the RIB before its hold runs, so the first route
// a neighbor sends is stored and not elected.
//
// PREVENTS: a route elected in the moment between the two.
func TestResumedHoldElectsNothingBeforeItIsArmed(t *testing.T) {
	const table = 1163
	peer := netip.MustParseAddr("192.0.2.73")
	hop := netip.MustParseAddr("198.51.163.1")
	prefix := netip.MustParsePrefix("10.163.0.0/24")
	newSelectionLog(t)
	loc := deferralTable(t, table, netip.MustParsePrefix("198.51.163.0/24"), prefix)
	main, blue := interruptedBlue(table, peer, nil)
	rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})
	rig.clk.Add(50 * time.Second)
	rig.retire(t)

	// resumeHold reads the clock to know what is left. An event could reach the
	// RIB then if it were published already.
	var early atomic.Bool
	watch := func() {
		mgr, published := rig.rp.ribForInstance("blue")
		if !published {
			return
		}
		if !mgr.selectionDefer.isHolding() {
			early.Store(true)
		}
	}
	rig.clk.onNow.Store(&watch)
	rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": blue}))
	rig.clk.onNow.Store(nil)
	assert.False(t, early.Load(), "the RIB of blue was reachable with no hold")

	deferralPeerUp(rig.rp, "blue", 1, peer)
	rig.rp.dispatchStructured(vrfLeakUpdateEvent(t, "blue", 1, 1, peer, hop, prefix))
	require.False(t, hasIPv4Route(loc, prefix))
	convergePeer(t, deferralManager(t, rig.rp, "blue"), peer)
	assert.True(t, hasIPv4Route(loc, prefix), "the release elects what was stored")
}

// TestInstanceAddedAfterItsHoldEndedDefersNothing proves that a hold that ended
// does not come back.
//
// VALIDATES: an instance whose hold had ended before it went, and one whose
// bound passed while it was gone, select at once.
//
// PREVENTS: a commit in the middle of a run that stops route selection again.
func TestInstanceAddedAfterItsHoldEndedDefersNothing(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.74")
	main, blue := interruptedBlue(1164, peer, nil)
	for name, test := range map[string]struct {
		converged bool
		gone      time.Duration
	}{
		"ended before":           {converged: true, gone: 10 * time.Second},
		"ended while it is gone": {gone: 70 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			newSelectionLog(t)
			rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})
			if test.converged {
				convergePeer(t, deferralManager(t, rig.rp, "blue"), peer)
			}
			rig.clk.Add(50 * time.Second)
			rig.apply(t, withoutBGP(t, main))
			rig.complete(t, true)
			rig.clk.Add(test.gone)
			rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": blue}))
			rig.complete(t, true)
			assert.False(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())
		})
	}
}

// TestNewInstanceDefersNothing proves that a configuration arms no hold of its
// own.
//
// VALIDATES: an instance that this start of BGP did not know selects at once,
// one that takes the name of a removed instance with other neighbors included,
// and the old neighbors get no wait after that instance ran.
//
// PREVENTS: a VRF added during a hold waiting for neighbors that never ran.
func TestNewInstanceDefersNothing(t *testing.T) {
	old, other := netip.MustParseAddr("192.0.2.75"), netip.MustParseAddr("192.0.2.76")
	main, blue := interruptedBlue(1165, old, nil)
	reused := blue
	reused.peer = other.String()
	newSelectionLog(t)
	rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})

	rig.apply(t, deferralSections(t, main, map[string]deferralSpec{
		"blue": blue, "red": {table: 1166, bgp: true, maxDelay: "120", peer: other.String()},
	}))
	rig.complete(t, true)
	require.False(t, deferralManager(t, rig.rp, "red").selectionDefer.isHolding())
	require.True(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())

	rig.retire(t)
	rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": reused}))
	require.False(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())
	rig.complete(t, true)

	rig.retire(t)
	rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": blue}))
	rig.complete(t, true)
	assert.False(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())
}

// TestInstanceBackWithoutItsHoldIsComplete proves that the daemon is told when an
// instance with a bound defers nothing, also while no other instance defers.
//
// VALIDATES: child 2 AC-10 and invariant 12: selection-complete comes once, when the
// reload that brings blue back is accepted, whether blue has other neighbors only,
// its bound passed, or its hold had ended before. A reload that is undone goes on
// with the hold and announces no completion. An instance with a bound and no RIB is
// complete at the start.
//
// PREVENTS: the peers of blue getting no route until the longest bound of all
// instances passed, because the reactor waits for a selection that bgp-rib ended.
func TestInstanceBackWithoutItsHoldIsComplete(t *testing.T) {
	const table, otherTable = 1171, 1172
	old, other := netip.MustParseAddr("192.0.2.81"), netip.MustParseAddr("192.0.2.82")
	main, blue := interruptedBlue(table, old, nil)
	reused := blue
	reused.peer = other.String()
	start := func(t *testing.T) (*reloadRig, *selectionLog) {
		t.Helper()
		log := newSelectionLog(t)
		rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})
		log.take()
		return rig, log
	}
	// back brings blue back as spec, and requires one completion, at the acceptance.
	back := func(t *testing.T, rig *reloadRig, log *selectionLog, spec deferralSpec) {
		t.Helper()
		require.Empty(t, log.take(), "nothing is complete while blue is away")
		sections := deferralSections(t, main, map[string]deferralSpec{"blue": spec})
		rig.apply(t, sections)
		require.False(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())
		require.Empty(t, log.take(), "the reload can still be undone")
		rig.complete(t, true)
		require.Equal(t, []string{"complete blue"}, log.take())
		rig.apply(t, sections)
		rig.complete(t, true)
		assert.Empty(t, log.take(), "a later reload completes nothing again")
	}

	t.Run("other neighbors, one reload", func(t *testing.T) {
		rig, log := start(t)
		rig.clk.Add(50 * time.Second)
		rig.retire(t)
		back(t, rig, log, reused)
	})
	t.Run("other neighbors, a later reload", func(t *testing.T) {
		rig, log := start(t)
		rig.apply(t, withoutBGP(t, main))
		rig.complete(t, true)
		rig.clk.Add(50 * time.Second)
		back(t, rig, log, reused)
	})
	t.Run("the bound passed", func(t *testing.T) {
		rig, log := start(t)
		rig.apply(t, withoutBGP(t, main))
		rig.complete(t, true)
		rig.clk.Add(130 * time.Second)
		back(t, rig, log, blue)
	})
	t.Run("the hold had ended", func(t *testing.T) {
		rig, log := start(t)
		convergePeer(t, deferralManager(t, rig.rp, "blue"), old)
		require.Equal(t, []string{"family blue ipv4/unicast", "complete blue"}, log.take())
		rig.retire(t)
		back(t, rig, log, blue)
	})
	t.Run("the reload is undone", func(t *testing.T) {
		rig, log := start(t)
		rig.clk.Add(50 * time.Second)
		moved := reused
		moved.table = otherTable
		rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": moved}))
		require.Empty(t, log.take())
		rig.refuse(t)
		assert.Equal(t, []string{"deferred blue 1m40s"}, log.take(), "70 seconds are left, plus the margin of 30")
		assert.True(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())
	})
	t.Run("no RIB at the start", func(t *testing.T) {
		rig, log := start(t)
		// End the hold of blue, so that no instance defers at the next start.
		convergePeer(t, deferralManager(t, rig.rp, "blue"), old)
		log.take()
		startDeferralBGP(t, rig.rp, main, map[string]deferralSpec{"green": {maxDelay: "120"}})
		assert.Equal(t, []string{"complete green"}, log.take())
	})
}

// TestStartOfBGPForgetsInterruptedHolds proves that each start of BGP decides
// every wait again.
//
// VALIDATES: a hold interrupted under an earlier start does not go on after a
// start whose bound is zero.
//
// PREVENTS: a cold start of BGP that leaves one VRF waiting.
func TestStartOfBGPForgetsInterruptedHolds(t *testing.T) {
	main, blue := interruptedBlue(1167, netip.MustParseAddr("192.0.2.77"), nil)
	newSelectionLog(t)
	rig := newReloadRig(t, main, map[string]deferralSpec{"blue": blue})
	rig.apply(t, withoutBGP(t, main))
	rig.complete(t, true)
	startDeferralBGP(t, rig.rp, main, nil)
	rig.apply(t, deferralSections(t, main, map[string]deferralSpec{"blue": blue}))
	rig.complete(t, true)
	assert.False(t, deferralManager(t, rig.rp, "blue").selectionDefer.isHolding())
}

// TestDeferralThatDoesNotStartEndsTheWait proves that an instance whose hold
// does not start is complete.
//
// VALIDATES: when the hold of an earlier start ends while a new start is being
// read, the instance is announced as complete, and not before that hold
// published its last reselection.
//
// PREVENTS: retained routes that stay in the kernel until the timer of their
// reader, because nothing ends the wait of the instance.
func TestDeferralThatDoesNotStartEndsTheWait(t *testing.T) {
	const bound = 120 * time.Second
	peer := netip.MustParseAddr("192.0.2.78")
	log := newSelectionLog(t)
	rig := newReloadRig(t, deferralSpec{maxDelay: "120", peer: peer.String()}, nil)
	main := deferralManager(t, rig.rp, "")

	var duringRelease bool
	log.onFamily = func(*ribevents.FamilySelectionCompleteEvent) {
		duringRelease = main.armSelectionDeferral(bound)
	}
	convergePeer(t, main, peer)
	assert.True(t, duringRelease, "the hold still publishes")
	require.Equal(t, []string{"deferred default 2m30s", "family default ipv4/unicast", "complete default"}, log.take())

	rig.rp.completion.begin(map[string]time.Duration{"": bound})
	require.Equal(t, []string{"deferred default 2m30s"}, log.take())
	rig.rp.startHold(main, bound)
	assert.Equal(t, []string{"complete default"}, log.take())
}

// pluginHeldPeer is a peer that the test plugin of registerPeerHolder holds.
const pluginHeldPeer = "held-by-the-deferral-test"

var registerPeerHolder = sync.OnceValue(func() error {
	return configjson.RegisterPeerHolds("deferral-test",
		func(sections []sdk.ConfigSection) ([]configjson.PeerHold, error) {
			for _, section := range sections {
				if strings.Contains(section.Data, pluginHeldPeer) {
					return []configjson.PeerHold{{Peer: pluginHeldPeer, Reason: "test"}}, nil
				}
			}
			return nil, nil
		},
		func(*slog.Logger, configjson.PeerHold) {})
})

// TestNeighborKeptDownIsNotAwaited proves that a hold waits only for neighbors
// that open a session.
//
// VALIDATES: a neighbor with `shutdown` on itself or on its group, and one that
// a plugin keeps down, are left out of the peers a hold waits for.
//
// PREVENTS: one neighbor under maintenance that keeps the router from selecting
// any route for the whole bound of every restart.
func TestNeighborKeptDownIsNotAwaited(t *testing.T) {
	require.NoError(t, registerPeerHolder())
	peer := netip.MustParseAddr("192.0.2.81")
	shut := deferralPeer("192.0.2.82")
	shut["shutdown"] = map[string]any{"message": "maintenance"}

	assert.Equal(t, []netip.Addr{peer}, configuredPeers(map[string]any{
		"peer": map[string]any{"p": deferralPeer(peer.String()), "shut": shut},
		"group": map[string]any{"g": map[string]any{
			"shutdown": map[string]any{},
			"peer":     map[string]any{"member": deferralPeer("192.0.2.83")},
		}},
	}, nil))

	newSelectionLog(t)
	rig := newReloadRig(t, deferralSpec{maxDelay: "120", peer: peer.String(), more: map[string]any{
		"shut": shut, pluginHeldPeer: deferralPeer("192.0.2.84"),
	}}, nil)
	main := deferralManager(t, rig.rp, ni.DefaultName)
	require.True(t, main.selectionDefer.isHolding())
	convergePeer(t, main, peer)
	assert.False(t, main.selectionDefer.isHolding())
}

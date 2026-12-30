// Design: docs/architecture/behavior/peer-lifecycle.md -- the startup convergence hold, which also waits for the route selection
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the End-of-RIB of a Restarting Speaker follows its route selection
// Related: update_delay.go -- meetRuleLocked, selectionComplete, awaitSelection, boundPassed
// Related: deferral_bound.go -- deferAtStart, onSelectionComplete
// Related: startup_hold_reload_test.go -- holdLab
// Related: deferral_bound_test.go -- deferralLab

package reactor

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// selectionBus is an event bus on which receivers processes take the
// deferral-bound event. It hands any other event to the engine subscribers, as the
// plugin server does for an internal and for a forked sender.
type selectionBus struct {
	receivers int

	mu       sync.Mutex
	handlers map[string][]func(any)
}

func newSelectionBus(receivers int) *selectionBus {
	return &selectionBus{receivers: receivers, handlers: make(map[string][]func(any))}
}

func (b *selectionBus) Emit(namespace, event string, payload any) (int, error) {
	if namespace == bgpevents.Namespace && event == bgpevents.EventDeferralBound {
		return b.receivers, nil
	}
	b.mu.Lock()
	handlers := slices.Clone(b.handlers[namespace+":"+event])
	b.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
	return 0, nil
}

func (b *selectionBus) Subscribe(namespace, event string, handler func(any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers[namespace+":"+event] = append(b.handlers[namespace+":"+event], handler)
	return func() {}
}

// reportSelected says that the routes of instance are selected, as bgp-rib does.
func (b *selectionBus) reportSelected(t *testing.T, instance string) {
	t.Helper()
	_, err := ribevents.SelectionComplete.Emit(b, &ribevents.SelectionCompleteEvent{NetworkInstance: instance})
	require.NoError(t, err)
}

// attach gives r the bus and the subscription of StartWithContext.
func (b *selectionBus) attach(r *Reactor) {
	r.SetEventBus(b)
	r.subscribeSelectionComplete()
}

// newSelectionLab is a holdLab whose deferral-bound event reaches receivers
// processes. Its hold is not armed yet.
func newSelectionLab(t *testing.T, instance string, receivers int, addrs ...string) (*holdLab, *selectionBus) {
	t.Helper()
	lab := newHoldLab(t, instance, addrs...)
	bus := newSelectionBus(receivers)
	bus.attach(lab.r)
	return lab, bus
}

// TestRestartHoldEndsAfterSelectionComplete proves on the wire that the End-of-RIB
// of a hold waits for the route selection, whatever rule of the hold was met.
//
// RFC requirement: RFC4724-4.1-7 positive -- once the hold's rule was met and the
// route selection is reported, one IPv4 unicast End-of-RIB is written.
// RFC requirement: RFC4724-4.1-7 negative -- after the last End-of-RIB of the
// neighbors, and after the bound, no End-of-RIB is written while the route selection
// is not reported.
//
// VALIDATES: AC-5 (a), (b) and AC-6 (c): between the rule and the selection, `show
// bgp update-delay` says that Ze holds, and then the reason is the rule.
// PREVENTS: a marker that leaves before Ze selected its routes, at which a helper
// drops the routes it kept.
func TestRestartHoldEndsAfterSelectionComplete(t *testing.T) {
	for _, tc := range []struct {
		name      string
		meet      func(second *Peer, passBound func())
		converged int
		reason    string
	}{
		{name: "every End-of-RIB", converged: 2, reason: "converged",
			meet: func(second *Peer, _ func()) { second.updateDelayEndOfRIB(family.IPv4Unicast) }},
		{name: "the bound", converged: 1, reason: "max-delay",
			meet: func(_ *Peer, passBound func()) { passBound() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, dst, conn, _ := newSyncOrderRail(t)
			negotiated := *dst.negotiated.Load()
			negotiated.GracefulRestart = &capability.GracefulRestart{RestartTime: 120}
			dst.negotiated.Store(&negotiated)
			second := updateDelayGRPeer(r, 1)
			bus := newSelectionBus(1)
			bus.attach(r)

			clk := updateDelayClock()
			require.True(t, r.updateDelay.arm(context.Background(), clk, UpdateDelay{MaxDelay: 30 * time.Second}, []*Peer{dst, second}))
			r.updateDelay.awaitSelection(clk, 60*time.Second)
			session := oweFirstRoutes(dst)
			dst.startInitialRoutes(session)
			second.startInitialRoutes(second.testInitialSync())
			dst.updateDelayEndOfRIB(family.IPv4Unicast)
			tc.meet(second, func() { clk.Add(30 * time.Second) })

			status := r.UpdateDelayStatus()
			require.True(t, status.Holding, "the routes are not selected yet")
			require.False(t, status.Released)
			require.Equal(t, "not-released", status.Reason)
			require.Equal(t, 2, status.ExpectedPeers)
			require.Equal(t, tc.converged, status.PeersConverged)
			require.Empty(t, conn.written(), "no End-of-RIB before the selection")

			bus.reportSelected(t, "")
			require.False(t, updateDelayHolding(r))
			require.Equal(t, tc.reason, updateDelayReason(r))
			requireWire(t, conn, "end-of-rib")
		})
	}
}

// TestSelectionCompleteAloneDoesNotEndTheHold proves that the hold needs both facts,
// takes them in either order and reports the rule that was met first.
//
// VALIDATES: AC-5 (a), (b), AC-6 (c) and AC-10 (a): the selection first, the rule
// first, and two rules before the selection. A report that came before the hold was
// armed, or that is about another instance, does not count, and a second one or a
// late one changes nothing. A reload that leaves nobody to wait for meets the rule.
// PREVENTS: an advertisement before the neighbors sent their routes, or before Ze
// selected them, and a reason that names the last event instead of the rule.
func TestSelectionCompleteAloneDoesNotEndTheHold(t *testing.T) {
	inEachInstance(t, func(t *testing.T, instance string) {
		t.Run("the selection first", func(t *testing.T) {
			lab, bus := newSelectionLab(t, instance, 1, holdPeerA, holdPeerB)
			lab.start()
			lab.comesUp(holdPeerA)
			bus.reportSelected(t, instance)
			require.True(t, lab.status().Holding, "B is still awaited")
			lab.comesUp(holdPeerB)
			assert.Equal(t, "converged", lab.status().Reason)
			bus.reportSelected(t, instance)
			assert.Equal(t, "converged", lab.status().Reason, "a report after the end changes nothing")
		})
		t.Run("the selection, then the bound", func(t *testing.T) {
			lab, bus := newSelectionLab(t, instance, 1, holdPeerA, holdPeerB)
			lab.start()
			bus.reportSelected(t, instance)
			bus.reportSelected(t, instance)
			lab.clk.Add(119 * time.Second)
			require.True(t, lab.status().Holding)
			lab.clk.Add(time.Second)
			assert.Equal(t, "max-delay", lab.status().Reason)
		})
		t.Run("two rules, then the selection", func(t *testing.T) {
			lab, bus := newSelectionLab(t, instance, 1, holdPeerA, holdPeerB)
			lab.start()
			lab.comesUp(holdPeerA)
			lab.clk.Add(120 * time.Second)
			lab.comesUp(holdPeerB)
			require.True(t, lab.status().Holding, "nobody reported the selection")
			bus.reportSelected(t, instance)
			assert.Equal(t, "max-delay", lab.status().Reason, "the bound passed before the last neighbor was done")
		})
		t.Run("a reload that leaves nobody", func(t *testing.T) {
			lab, bus := newSelectionLab(t, instance, 1, holdPeerA)
			lab.start()
			lab.remove(holdPeerA)
			lab.accept()
			require.True(t, lab.status().Holding, "nobody reported the selection")
			bus.reportSelected(t, instance)
			assert.Equal(t, "converged", lab.status().Reason)
		})
		t.Run("a report that does not count", func(t *testing.T) {
			lab, bus := newSelectionLab(t, instance, 1, holdPeerA)
			bus.reportSelected(t, instance)
			lab.start()
			lab.comesUp(holdPeerA)
			require.True(t, lab.status().Holding, "the report came before this start decided its bounds")
			bus.reportSelected(t, "green")
			require.True(t, lab.status().Holding, "the report is about another instance")
			bus.reportSelected(t, instance)
			assert.Equal(t, "converged", lab.status().Reason)
		})
	})
	t.Run("Ze stops", func(t *testing.T) {
		lab, bus := newSelectionLab(t, "", 1, holdPeerA)
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		lab.r.ctx = ctx
		lab.start()
		lab.comesUp(holdPeerA)
		stop()
		bus.reportSelected(t, "")
		assert.True(t, lab.status().Holding, "a stop ends the wait without an advertisement")
	})
}

// TestReportForARemovedInstanceDoesNotCount proves what a hold makes of the reports
// around a reload that removes its instance and one that brings it back.
//
// VALIDATES: AC-10: bgp-rib reports a removed instance as complete at once. That
// report does not end the hold, before or after the return: the hold then needs the
// report of the new wait. A report from before the removal still counts, and a
// second one after the return changes nothing.
// PREVENTS: an instance that advertises, and sends its End-of-RIB, before its routes
// are selected, because an operator removed it and added it again during the hold.
func TestReportForARemovedInstanceDoesNotCount(t *testing.T) {
	for _, tc := range []struct {
		name     string
		before   []string // The neighbors that are done before the removal.
		selected bool     // The selection was reported before the removal.
	}{
		{name: "a neighbor was awaited", before: []string{holdPeerA}},
		{name: "only the selection was awaited", before: []string{holdPeerA, holdPeerB}},
		{name: "the selection had ended", before: []string{holdPeerA}, selected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab, bus := newSelectionLab(t, "blue", 1, holdPeerA, holdPeerB)
			lab.start()
			for _, addr := range tc.before {
				lab.comesUp(addr)
			}
			if tc.selected {
				bus.reportSelected(t, "blue")
			}
			require.NoError(t, lab.r.RemoveInstance("blue"))
			bus.reportSelected(t, "blue")
			lab.accept()
			require.True(t, lab.r.updateDelayOf("blue").running(), "the instance can come back during its hold")

			lab.configureInstance()
			lab.add(holdPeerA)
			lab.add(holdPeerB)
			lab.accept()
			lab.comesUp(holdPeerA)
			require.True(t, lab.status().Holding, "B is awaited again")
			lab.comesUp(holdPeerB)
			require.Equal(t, !tc.selected, lab.status().Holding, "the report of the new wait is needed, unless the first one had ended")
			bus.reportSelected(t, "blue")
			assert.Equal(t, "converged", lab.status().Reason)
		})
	}
}

// TestRestartHoldGivesUpOnSelection proves the limit of the wait for the selection.
//
// VALIDATES: AC-6 (b): with the bounds 120 and 10, both holds end 150 seconds after
// the start and not earlier, each with one warning that has its instance, the time
// and the command that shows the hold.
// PREVENTS: a Ze that never advertises because bgp-rib stopped during the hold, and
// an instance with a short bound that gives up before the instance that feeds it
// can have selected.
func TestRestartHoldGivesUpOnSelection(t *testing.T) {
	log := captureReactorLog(t)
	lab := newDeferralLab(t, UpdateDelay{MaxDelay: 120 * time.Second}, UpdateDelay{MaxDelay: 10 * time.Second})
	bus := newSelectionBus(1)
	bus.attach(lab.r)
	lab.r.deferAtStart(lab.configured)
	lab.establish()

	lab.clk.Add(149 * time.Second)
	require.True(t, lab.r.UpdateDelayStatus().Holding)
	require.True(t, lab.r.UpdateDelayStatusInInstance("blue").Holding)
	require.NotContains(t, log.String(), CodeDoctorBGPSelectionNotReported)

	lab.clk.Add(time.Second)
	require.Equal(t, "selection-not-reported", lab.r.UpdateDelayStatus().Reason)
	require.Equal(t, "selection-not-reported", lab.r.UpdateDelayStatusInInstance("blue").Reason)
	requireInitialUpdateRan(t, lab.main, "the limit starts the advertisement")
	requireInitialUpdateRan(t, lab.blue, "and the one of blue")
	require.Equal(t, 2, strings.Count(log.String(), CodeDoctorBGPSelectionNotReported), "one warning for each hold")
	for _, want := range []string{"waited=2m30s", "network-instance=blue",
		"ze show bgp update-delay", "ze show network instance blue bgp update-delay"} {
		require.Contains(t, log.String(), want)
	}

	bus.reportSelected(t, "")
	lab.clk.Add(time.Hour)
	require.Equal(t, "selection-not-reported", lab.r.UpdateDelayStatus().Reason, "a late report changes nothing")
	require.Equal(t, 2, strings.Count(log.String(), CodeDoctorBGPSelectionNotReported))
}

// TestHoldWithoutReceiverEndsAsToday proves that the hold waits for no report that
// nobody can make.
//
// VALIDATES: AC-6 (a): with no process that takes the deferral-bound event, the rule
// alone ends the hold. Invariant 11: so it does for an instance that is not
// configured when its bound passes, also when its rule was met before.
// PREVENTS: a start without bgp-rib, or a removed instance, that waits 30 seconds
// longer than the bound and warns.
func TestHoldWithoutReceiverEndsAsToday(t *testing.T) {
	log := captureReactorLog(t)
	inEachInstance(t, func(t *testing.T, instance string) {
		t.Run("the neighbors are done", func(t *testing.T) {
			lab, _ := newSelectionLab(t, instance, 0, holdPeerA)
			lab.start()
			require.True(t, lab.status().Holding)
			lab.comesUp(holdPeerA)
			assert.Equal(t, "converged", lab.status().Reason)
		})
		t.Run("the bound", func(t *testing.T) {
			lab, _ := newSelectionLab(t, instance, 0, holdPeerA)
			lab.start()
			lab.clk.Add(120 * time.Second)
			assert.Equal(t, "max-delay", lab.status().Reason)
		})
	})
	for _, tc := range []struct {
		name   string
		done   bool
		reason string
	}{
		{"the instance is gone", false, "max-delay"},
		{"the instance is gone after its rule was met", true, "converged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab, _ := newSelectionLab(t, "blue", 1, holdPeerA)
			lab.start()
			hold := lab.r.updateDelayOf("blue")
			if tc.done {
				lab.comesUp(holdPeerA)
			}
			require.NoError(t, lab.r.RemoveInstance("blue"))
			lab.accept()
			lab.clk.Add(119 * time.Second)
			require.True(t, hold.running())
			lab.clk.Add(time.Second)
			assert.Equal(t, tc.reason, hold.report(UpdateDelay{}).Reason)
		})
	}
	require.NotContains(t, log.String(), CodeDoctorBGPSelectionNotReported)
}

// TestEstablishWaitEndsTheHoldAlone proves that the early start an operator wrote
// for a cold start does not wait for the selection.
//
// VALIDATES: AC-6 (d): with `establish-wait 10` the hold ends at 10 seconds with
// that reason, while a neighbor is not done and also when only the selection is
// missing.
// PREVENTS: an `establish-wait` that has no effect until every route is selected.
func TestEstablishWaitEndsTheHoldAlone(t *testing.T) {
	for _, tc := range []struct {
		name string
		up   []string
	}{
		{"a neighbor is not done", []string{holdPeerA}},
		{"only the selection is missing", []string{holdPeerA, holdPeerB}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab, _ := newSelectionLab(t, "", 1, holdPeerA, holdPeerB)
			lab.r.config.UpdateDelay = UpdateDelay{MaxDelay: 30 * time.Second, EstablishWait: 10 * time.Second}
			lab.start()
			for _, addr := range tc.up {
				lab.comesUp(addr)
			}
			lab.clk.Add(9 * time.Second)
			require.True(t, lab.status().Holding)
			lab.clk.Add(time.Second)
			assert.Equal(t, "establish-wait", lab.status().Reason)
		})
	}
}

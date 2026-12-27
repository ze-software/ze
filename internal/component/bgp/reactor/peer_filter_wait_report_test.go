// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: peer_readiness.go -- reportFilterWait, filterWaitFinding
// Related: reactor_metrics.go -- bindPeerGauges, deletePeerGauges
// Related: peer_wait_test.go -- peerWait, the peer these tests run

package reactor

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// listenRangeWait makes the peer a listen-range member whose filter is named by
// the AS number its OPEN gives.
func listenRangeWait(t *testing.T) func(*PeerSettings, *Reactor, *scriptedReadiness) {
	t.Helper()
	return func(settings *PeerSettings, _ *Reactor, source *scriptedReadiness) {
		settings.IsDynamic, settings.PeerAS = true, 0
		settings.ImportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "lists:AS$remote_as"}}, routepolicy.FinalAccept).
			WithTemplated(waitTemplated{policy: compiledPolicy(t, routepolicy.Ref{Name: "lists:AS65001"})})
		source.peersWait = true
	}
}

// addPeer puts w's peer in its reactor, which show doctor and /metrics read.
func (w *peerWait) addPeer(t *testing.T) *Reactor {
	t.Helper()
	r := w.peer.reactor
	r.mu.Lock()
	r.putPeerLocked(w.peer.settings.PeerKey(), w.peer)
	r.mu.Unlock()
	return r
}

// removePeer takes w's peer out of its reactor.
func (w *peerWait) removePeer(r *Reactor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropPeerLocked(w.peer.settings.PeerKey())
}

// awaitHeldSince returns once a plugin's wait is on record for the finding.
func (w *peerWait) awaitHeldSince(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		w.peer.mu.RLock()
		defer w.peer.mu.RUnlock()
		return !w.peer.filterHeld.since.IsZero()
	}, peerWaitBound, time.Millisecond, "the plugin's wait is recorded")
}

// filterWaitRows answers the waiting-peer rows of show doctor.
func filterWaitRows(t *testing.T) []diagnostic.Diagnostic {
	t.Helper()
	var rows []diagnostic.Diagnostic
	findings := showDoctorTestFindings(t)
	for i := range findings {
		if findings[i].Code == codeDoctorBGPPeerAwaitsFilterData {
			rows = append(rows, findings[i])
		}
	}
	return rows
}

// gaugeSeriesValue answers the value a scrape gives series, empty when the
// scrape holds no such series. series ends with the space before the value.
func gaugeSeriesValue(scrape, series string) string {
	_, rest, found := strings.Cut(scrape, series)
	if !found {
		return ""
	}
	value, _, _ := strings.Cut(rest, "\n")
	return value
}

// TestDynamicPeerUndeclaredPluginWaits runs a listen-range peer whose filter is
// named by its AS number, with a plugin that never declared a filter.
//
// VALIDATES: the peer waits, with a reason naming the plugin and the command
// that restarts it, and its connection carries no OPEN of Ze's. Once the plugin
// declares filters that hold nobody back, the peer starts.
// PREVENTS: a plugin Ze knows nothing about read as one that asked for no wait.
func TestDynamicPeerUndeclaredPluginWaits(t *testing.T) {
	const reason = "filter plugin lists has declared no filter, so Ze cannot tell whether this peer may start"
	w := startPeerWait(t, listenRangeWait(t), func(_ *PeerSettings, _ *Reactor, source *scriptedReadiness) {
		source.declare(false, false)
	})
	awaitPeerState(t, w.peer, PeerStateIdleHold)
	info := onlyPeerReason(t, peerReasonAdapter(w.peer))
	assert.Equal(t, plugin.PeerStateReasonFilterDataWait, info.StateReason)
	assert.Equal(t, reason+"; fix: ze request plugin restart lists", info.ReasonDetail)

	far := w.connect(t)
	w.awaitHeld(t, nil, false)
	delayOpenNoBytes(t, far)
	assert.Empty(t, w.source.questions(), "the filter has no name yet, so no plugin is asked")

	w.source.declare(false, true)
	assert.False(t, w.peer.holdsForFilterData(false), "a plugin that asked for no wait holds nobody")
	w.peer.wakeReadiness()
	delayOpenReadType(t, far, 1)
}

// TestPeerAwaitsFilterDataFinding reads show doctor while a peer waits.
//
// VALIDATES: AC-16: no finding for the first minute, then one warning with the
// peer, the plugin's reason and its fix, which goes when the peer starts, is
// disabled, stops or is removed.
// PREVENTS: a warning at every first start, and one that outlives the wait.
func TestPeerAwaitsFilterDataFinding(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *peerWait, *Reactor, func()){
		"starts": func(_ *testing.T, w *peerWait, _ *Reactor, _ func()) { w.ready() },
		"disabled": func(t *testing.T, w *peerWait, _ *Reactor, _ func()) {
			require.NoError(t, w.peer.Disable("maintenance"))
		},
		"stops":   func(_ *testing.T, _ *peerWait, _ *Reactor, stop func()) { stop() },
		"removed": func(_ *testing.T, w *peerWait, r *Reactor, _ func()) { w.removePeer(r) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newPeerWait(t)
			r := w.addPeer(t)
			doctorReactors.publish(r)
			t.Cleanup(func() { doctorReactors.withdraw(r) })
			stop := startAndStop(t, w.peer)
			t.Cleanup(stop)
			w.awaitHeldSince(t)

			w.clock.Add(filterWaitReportAfter)
			require.Empty(t, filterWaitRows(t), "one minute is a normal first start")
			w.clock.Add(time.Second)
			rows := filterWaitRows(t)
			require.Len(t, rows, 1)
			assert.Equal(t, diagnostic.SeverityWarning, rows[0].Severity)
			assert.Contains(t, rows[0].Message, "BGP peer 127.0.0.1 (edge1) has waited since ")
			assert.Contains(t, rows[0].Message, testFilterWaitReason)
			assert.Equal(t, testFilterWaitFix, rows[0].Fix)

			end(t, w, r, stop)
			require.Eventually(t, func() bool { return len(filterWaitRows(t)) == 0 },
				peerWaitBound, 10*time.Millisecond, "the finding ends with the wait")
		})
	}
}

// TestPeerAwaitsFilterDataFindingSpansConnections runs a listen-range member
// that waits 30 seconds on each of three connections.
//
// VALIDATES: the minute counts from the first wait, the finding stays between
// two connections, and it goes when the filters have their data.
// PREVENTS: a member that is never reported because no connection of it waits a
// whole minute.
func TestPeerAwaitsFilterDataFindingSpansConnections(t *testing.T) {
	w := newPeerWait(t, listenRangeWait(t))
	r := w.addPeer(t)
	doctorReactors.publish(r)
	t.Cleanup(func() { doctorReactors.withdraw(r) })
	t.Cleanup(startAndStop(t, w.peer))

	var session *Session
	for connection := range 3 {
		require.Empty(t, filterWaitRows(t))
		far := w.connect(t)
		delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
		session = w.awaitHeld(t, session, true)
		// The question about the AS number comes after the bound was armed.
		require.Eventually(t, func() bool { return len(w.source.questions()) > connection }, peerWaitBound, time.Millisecond)
		w.awaitHeldSince(t)
		w.requireSilentCloseAfter(t, far, filterHoldMax)
		// The wait owes no backoff, so the session for the next connection is there
		// at once.
		delayOpenAwait(t, func() bool {
			next := w.peer.currentSession()
			return next != nil && next != session
		})
	}
	rows := filterWaitRows(t)
	require.Len(t, rows, 1, "the member waited 90 seconds in all")
	assert.Contains(t, rows[0].Message, testFilterWaitReason)

	far := w.connect(t)
	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	session = w.awaitHeld(t, session, true)
	w.ready()
	w.requireAnswered(t, far, session)
	assert.Empty(t, filterWaitRows(t))
}

// TestPeerFilterDataWaitGauge scrapes ze_peer_filter_data_wait while a peer
// waits before its dial, and while one holds Ze's OPEN.
//
// VALIDATES: AC-16: 1 during each wait and 0 once the filters have their data,
// under the peer's endpoint. A removed peer leaves no series, and a wait it
// still reports creates none.
// PREVENTS: a wait only show bgp peer tells, and a series that outlives its
// peer.
func TestPeerFilterDataWaitGauge(t *testing.T) {
	const series = `ze_peer_filter_data_wait{network_instance="default",peer="127.0.0.1:179"} `
	start := func(t *testing.T, configure ...func(*PeerSettings, *Reactor, *scriptedReadiness)) (*peerWait, *Reactor, func(string)) {
		t.Helper()
		reg := metrics.NewPrometheusRegistry()
		w := newPeerWait(t, append(configure, func(_ *PeerSettings, r *Reactor, _ *scriptedReadiness) {
			r.rmetrics = initReactorMetrics(reg, "test", "1.2.3.4", "65000")
		})...)
		r := w.addPeer(t)
		reads := func(value string) {
			t.Helper()
			require.Eventually(t, func() bool {
				return gaugeSeriesValue(scrapePromMetrics(t, reg), series) == value
			}, peerWaitBound, 5*time.Millisecond, "the gauge reads %q", value)
		}
		reads("0")
		t.Cleanup(startAndStop(t, w.peer))
		return w, r, reads
	}

	t.Run("before the dial", func(t *testing.T) {
		w, r, reads := start(t)
		reads("1")
		w.ready()
		reads("0")
		delayOpenAwait(t, func() bool { return w.peer.currentSession() != nil })
		w.removePeer(r)
		reads("")
		w.peer.reportFilterWait(&bgpserver.PeerReadiness{
			Answer: rpc.PeerReadyWait, Plugin: "lists", Reason: testFilterWaitReason, Fix: testFilterWaitFix,
		}, w.peer.currentSession())
		assert.Equal(t, plugin.PeerStateReasonFilterDataWait, onlyPeerReason(t, peerReasonAdapter(w.peer)).StateReason)
		reads("")
	})
	t.Run("before Ze's OPEN", func(t *testing.T) {
		w, r, reads := start(t, listenRangeWait(t))
		awaitPeerState(t, w.peer, PeerStatePassive)
		reads("0")
		far := w.connect(t)
		delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
		session := w.awaitHeld(t, nil, true)
		reads("1")
		w.ready()
		w.requireAnswered(t, far, session)
		reads("0")
		w.removePeer(r)
		reads("")
	})
}

// Design: docs/architecture/update-building.md -- what an operator sees of a suppressed, withheld or held-back route
// Related: adj_rib_out.go -- the per-peer counts under test
// Related: reactor_metrics.go -- exportAdjRIBOutCounters, the refresh that publishes them
// Related: reactor_peers.go -- removePeerLocked, which deletes them with the peer

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// adjOutMetricsReactor gives r a real Prometheus registry and the fields
// updatePeriodicMetrics reads, so a test scrapes what an operator scrapes.
func adjOutMetricsReactor(r *Reactor) *metrics.PrometheusRegistry {
	reg := metrics.NewPrometheusRegistry()
	r.rmetrics = initReactorMetrics(reg, "1.0.0", "1.2.3.4", "65000")
	r.clock = clock.RealClock{}
	r.startTime = time.Now()
	r.recentUpdates = newRecentUpdateCache(16)
	return reg
}

// adjOutCounterNames are the three per-peer Adj-RIB-Out counters
// exportAdjRIBOutCounters publishes.
var adjOutCounterNames = []string{
	"ze_bgp_adj_rib_out_suppressed_total",
	"ze_bgp_adj_rib_out_withheld_total",
	"ze_bgp_adj_rib_out_held_for_rib_total",
}

// adjOutSeriesName is the name and label set of one per-peer Adj-RIB-Out
// counter, as the exposition line starts.
func adjOutSeriesName(name, peer string) string {
	return name + `{network_instance="default",peer="` + peer + `"}`
}

// adjOutSeries is the exposition line of one per-peer Adj-RIB-Out counter.
func adjOutSeries(name, peer, value string) string {
	return adjOutSeriesName(name, peer) + " " + value + "\n"
}

// TestAdjRIBOutSuppressedAndWithheldScraped drives a withheld withdrawal and a
// suppressed duplicate announcement through the API rail, then reads both
// counts from a /metrics scrape.
//
// VALIDATES: ze_bgp_adj_rib_out_suppressed_total and
// ze_bgp_adj_rib_out_withheld_total carry the peer's own counts, a refresh with
// nothing new adds nothing, and a later suppression adds only itself.
// PREVENTS: the counts the writer keeps never reaching the operator, which is
// what docs/architecture/update-building.md promised and nothing delivered;
// and a refresh that adds the whole count again instead of what arrived since.
func TestAdjRIBOutSuppressedAndWithheldScraped(t *testing.T) {
	peer, _ := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
	adapter := groupUpdatesReactor([]*Peer{peer}, false)
	reg := adjOutMetricsReactor(adapter.r)
	label := peer.peerAddrLabel()

	err := adapter.WithdrawNLRIBatch(t.Context(), selector.All(), adjOutBatch("1.1.0.0/24", "1.1.1.1"), plugin.OperatorSender())
	require.ErrorIs(t, err, route.ErrWithdrawWithheld)
	require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), adjOutBatch("2.2.0.1/32", "1.1.1.1"), plugin.OperatorSender()))
	require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), adjOutBatch("2.2.0.1/32", "1.1.1.1"), plugin.OperatorSender()))
	require.Equal(t, uint64(1), peer.adjOut.suppressedCount())
	require.Equal(t, uint64(1), peer.adjOut.withheldCount())

	adapter.r.updatePeriodicMetrics()
	body := scrapePromMetrics(t, reg)
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_suppressed_total", label, "1"))
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_withheld_total", label, "1"))
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_held_for_rib_total", label, "0"),
		"a peer with nothing held for the RIB reads a measured zero")

	adapter.r.updatePeriodicMetrics()
	body = scrapePromMetrics(t, reg)
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_suppressed_total", label, "1"),
		"a refresh with no new suppression adds nothing")
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_withheld_total", label, "1"))

	require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), adjOutBatch("2.2.0.1/32", "1.1.1.1"), plugin.OperatorSender()))
	adapter.r.updatePeriodicMetrics()
	body = scrapePromMetrics(t, reg)
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_suppressed_total", label, "2"),
		"the second suppression adds one, not the whole count again")
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_withheld_total", label, "1"))
}

// TestAdjRIBOutHeldForRIBScraped holds a direct withdrawal back because the
// RIB's selected route holds the slot, then reads the count from a /metrics
// scrape.
//
// VALIDATES: ze_bgp_adj_rib_out_held_for_rib_total carries the peer's count,
// and the held-back withdrawal is not also published as withheld.
// PREVENTS: the held-for-RIB outcome staying invisible to an operator, or the
// two silences being read off one series.
func TestAdjRIBOutHeldForRIBScraped(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	reg := adjOutMetricsReactor(f.api.r)
	label := f.peer.peerAddrLabel()

	ribRoute, _ := f.issue(t, selectedOriginBuildInput(), 1)
	ans, err := f.send(t, t.Context(), ribRoute)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, ans.Results[0].Outcome)

	inet := nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("198.18.7.0/24"), 0, false)
	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{inet}}
	var out rpc.UpdateRouteOutput
	err = f.api.writeWithdrawNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(), &out)
	require.ErrorIs(t, err, route.ErrWithdrawHeldForRIB)
	require.Equal(t, uint64(1), f.peer.adjOut.HeldForRIBCount())

	f.api.r.updatePeriodicMetrics()
	body := scrapePromMetrics(t, reg)
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_held_for_rib_total", label, "1"))
	assert.Contains(t, body, adjOutSeries("ze_bgp_adj_rib_out_withheld_total", label, "0"),
		"a withdrawal held for the RIB is not a withheld one")
}

// TestAdjRIBOutSeriesRemovedWithPeer publishes the three per-peer Adj-RIB-Out
// series of two peers, removes one through RemovePeer, and scrapes again.
//
// VALIDATES: removePeerLocked deletes the removed peer's
// ze_bgp_adj_rib_out_suppressed_total, _withheld_total and
// _held_for_rib_total series, the next refresh does not bring them back, and
// the peer that stays keeps its own three.
// PREVENTS: a removed peer's counts lingering in /metrics under a `peer` label
// the next peer at that address inherits, which docs/guide/monitoring.md says
// does not happen.
func TestAdjRIBOutSeriesRemovedWithPeer(t *testing.T) {
	r := newRemovalTestReactor()
	reg := adjOutMetricsReactor(r)
	gone := netip.MustParseAddr("192.0.2.31")
	kept := netip.MustParseAddr("192.0.2.32")
	insertTestPeer(r, gone)
	insertTestPeer(r, kept)
	goneLabel := r.peers[peerKeyFromAddrPort(gone, DefaultBGPPort)].peerAddrLabel()
	keptLabel := r.peers[peerKeyFromAddrPort(kept, DefaultBGPPort)].peerAddrLabel()

	r.updatePeriodicMetrics()
	body := scrapePromMetrics(t, reg)
	for _, name := range adjOutCounterNames {
		require.Contains(t, body, adjOutSeries(name, goneLabel, "0"),
			"%s must hold the peer's series before its removal", name)
		require.Contains(t, body, adjOutSeries(name, keptLabel, "0"))
	}

	require.NoError(t, r.RemovePeer(gone))
	body = scrapePromMetrics(t, reg)
	for _, name := range adjOutCounterNames {
		assert.NotContains(t, body, adjOutSeriesName(name, goneLabel),
			"%s must not outlive the removed peer", name)
		assert.Contains(t, body, adjOutSeries(name, keptLabel, "0"),
			"%s of the peer that stays survives the removal", name)
	}

	r.updatePeriodicMetrics()
	body = scrapePromMetrics(t, reg)
	for _, name := range adjOutCounterNames {
		assert.NotContains(t, body, adjOutSeriesName(name, goneLabel),
			"the refresh after the removal must not recreate %s", name)
	}
}

// Design: docs/guide/graceful-restart.md -- releasing the retained GR cycle once all families complete
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, Procedures for the Receiving Speaker
// Overview: gr.go -- handleEOREvent and handleStructuredState dispatch release-routes on cycle completion
// Related: real_rib_test.go -- the registered RIB engine these tests inspect via request bgp rib query-routes | status
// Related: rfc9494_llgr_consecutive_rib_test.go -- shared real-RIB freshness assertions and route fixtures

package gr

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// realRIBStatus queries the real RIB engine's status view and decodes the JSON map.
func realRIBStatus(t *testing.T, rib *realGRRIB) map[string]any {
	t.Helper()
	raw, err := rib.engine.ExecutePeerPipe(rib.ctx, "request bgp rib query-routes", nil, "*", []rpc.PipeOperation{{Name: "status"}})
	require.NoError(t, err)
	var status map[string]any
	require.NoError(t, json.Unmarshal(raw, &status))
	return status
}

// realRIBReleasedPeers runs the operator release-routes command against the real RIB
// and returns how many entries were still present in r.retainedPeers. When retainedPeers
// is already empty, the command leaves all live routes untouched and answers 0.
func realRIBReleasedPeers(t *testing.T, rib *realGRRIB) int {
	t.Helper()
	raw := rib.command("request bgp rib release-routes", testPeer)
	var result struct {
		ReleasedPeers int `json:"released-peers"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	return result.ReleasedPeers
}

// deliverEmptyOpen delivers an OPEN without a Graceful Restart capability on both
// directions of source through handleStructuredEvent so connectionCurrentLocked accepts
// the subsequent UP event and forgetGRCapability drops the prior session's capability.
func deliverEmptyOpen(t *testing.T, gp *grPlugin, source grSource) {
	t.Helper()
	body := buildOpenBody(nil)
	for _, direction := range []rpc.MessageDirection{rpc.DirectionSent, rpc.DirectionReceived} {
		require.NoError(t, gp.handleStructuredEvent(&rpc.StructuredEvent{
			EventType: rpc.EventKindOpen, PeerAddress: source.peer(), PeerOwner: source.owner,
			ConnectionID: source.connectionID, Direction: direction,
			RawMessage: &bgptypes.RawMessage{RawBytes: body},
		}))
	}
}

// TestEORCompletionReleasesRetainedCycleInRealRIB drops connection 41 into GR with three
// routes, reconnects connection 42, refreshes two routes, and delivers IPv4 End-of-RIB.
//
// VALIDATES: RFC 4724 Section 4.2 -- once the final retained address family receives
// End-of-RIB, handleEOREvent purges unrefreshed stale routes AND releases the retained
// original cycle so bgp-rib clears its gr-state, safety timer, and retainedPeers entry
// while preserving the successor connection's refreshed routes.
// PREVENTS: purge-stale leaving r.grState, its 120s safety timer, r.retainedPeers, and
// gp.earlierRetained alive after GR has already completed via End-of-RIB.
func TestEORCompletionReleasesRetainedCycleInRealRIB(t *testing.T) {
	gp, rib := newGRWithRealRIB(t)
	first := rib.source
	rfc4724OpenSource(t, gp, first, testCap(120, famIPv4))
	rib.received("18c6336418c6336518c63366", grReceivedAttrs)

	gp.handleStateEvent(first, map[string]any{"state": "down", "reason": rpc.ReasonTCPFailure})
	rib.down()
	for _, prefix := range llgrConsecutiveRoutes {
		rib.requireStale(prefix, 1)
	}
	require.Contains(t, realRIBStatus(t, rib), "gr-state", "GR down must establish gr-state in real RIB")

	second := grFixtureSource(t, testPeer, first.owner, 42)
	rfc4724OpenSource(t, gp, second, testCap(120, famIPv4))
	gp.handleStateEvent(second, map[string]any{"state": "up"})
	rib.reconnect(second, 142)

	// Refresh two of the three routes on connection 42; the first remains stale on connection 41.
	rib.received("18c6336518c63366", grReceivedAttrs)
	rib.requireStale(llgrRouteOfFirst, 1)
	requireFresh(t, rib, llgrRouteOfSecond)
	requireFresh(t, rib, llgrRouteOfEvery)
	require.Contains(t, realRIBStatus(t, rib), "gr-state", "gr-state must stay active until End-of-RIB completes")

	gp.handleEOREvent(second, rfc4724EOR(family.IPv4Unicast))

	require.Empty(t, rib.routes(llgrRouteOfFirst), "unrefreshed route from connection 41 must be purged on EOR")
	requireFresh(t, rib, llgrRouteOfSecond)
	requireFresh(t, rib, llgrRouteOfEvery)
	assert.False(t, gp.state.peerActive(second), "GR state must be cleared once the last family receives EOR")

	status := realRIBStatus(t, rib)
	assert.NotContains(t, status, "gr-state", "real RIB must clear gr-state when EOR completes the GR cycle")
	assert.Equal(t, float64(0), status["stale-routes"], "no stale routes may remain after EOR completion")
	assert.Equal(t, 0, realRIBReleasedPeers(t, rib), "retainedPeers must be empty after EOR completion")

	// Confirm the release-routes probe above did not disturb connection 42's fresh routes.
	requireFresh(t, rib, llgrRouteOfSecond)
	requireFresh(t, rib, llgrRouteOfEvery)

	gp.mu.Lock()
	assert.Empty(t, gp.earlierRetained, "earlierRetained must be empty after EOR completion")
	gp.mu.Unlock()
}

// TestPartialEORLeavesRetainedCycleActive retains IPv4 and IPv6 unicast and delivers
// IPv4 End-of-RIB before IPv6 End-of-RIB.
//
// VALIDATES: RFC 4724 Section 4.2 -- receiving End-of-RIB for one of several retained
// families dispatches only purge-stale for that family and keeps the retained cycle active;
// release-routes is dispatched only when the final family completes.
// PREVENTS: releasing the retained cycle on the first family's End-of-RIB, which would
// wipe still-retained families before their End-of-RIB arrives.
func TestPartialEORLeavesRetainedCycleActive(t *testing.T) {
	gp, sent := rfc4724RetainingPlugin(t, testCap(120, famIPv4, famIPv6))
	successor := rfc4724ReconnectSource(t, gp, testCap(120, famIPv4, famIPv6))

	purgeIPv4 := "request bgp rib source purge-stale owner 701 connection 41 family " + family.IPv4Unicast.String()
	purgeIPv6 := "request bgp rib source purge-stale owner 701 connection 41 family " + family.IPv6Unicast.String()
	releaseAll := "request bgp rib source release-routes owner 701 connection 41"

	gp.handleEOREvent(successor, rfc4724EOR(family.IPv4Unicast))
	marks := []string{waitMark(360, "ipv4/unicast"), waitMark(360, "ipv6/unicast")}
	assert.Equal(t, append(marks, purgeIPv4), sent(), "partial EOR must dispatch only per-family purge-stale, never release-routes")
	assert.True(t, gp.state.peerActive(successor), "GR state must remain active while IPv6 still awaits EOR")

	gp.handleEOREvent(successor, rfc4724EOR(family.IPv6Unicast))
	assert.Equal(t, append(marks, purgeIPv4, purgeIPv6, releaseAll), sent(), "final EOR must dispatch its purge-stale followed by release-routes")
	assert.False(t, gp.state.peerActive(successor), "GR state must clear once the final retained family receives EOR")
}

// TestReconnectDroppingAllFamiliesReleasesRetainedCycleInRealRIB retains IPv4 on
// connection 41, then reconnects connection 42 without any Graceful Restart capability.
//
// VALIDATES: RFC 4724 Section 4.2 -- re-establishment that purges every remaining
// retained family dispatches release-routes so bgp-rib clears its gr-state, safety timer,
// and retainedPeers entry immediately while the successor connection stays clean.
// PREVENTS: stale routes being purged on reconnect while gr-state and retainedPeers leak
// in bgp-rib until the safety timer expires.
func TestReconnectDroppingAllFamiliesReleasesRetainedCycleInRealRIB(t *testing.T) {
	gp, rib := newGRWithRealRIB(t)
	first := rib.source
	rfc4724OpenSource(t, gp, first, testCap(120, famIPv4))
	rib.received("18c6336418c63365", grReceivedAttrs)

	gp.handleStateEvent(first, map[string]any{"state": "down", "reason": rpc.ReasonTCPFailure})
	rib.down()
	rib.requireStale(llgrRouteOfFirst, 1)
	rib.requireStale(llgrRouteOfSecond, 1)
	require.Contains(t, realRIBStatus(t, rib), "gr-state", "GR down must establish gr-state in real RIB")

	second := grFixtureSource(t, testPeer, first.owner, 42)
	deliverEmptyOpen(t, gp, second)
	gp.handleStateEvent(second, map[string]any{"state": "up"})

	// Verify cleanup before rib.reconnect runs (matching bgp-gr-before-bgp-rib ordering):
	// release-routes itself must clear gr-state and retainedPeers in bgp-rib.
	require.Empty(t, rib.routes(llgrRouteOfFirst), "stale route from connection 41 must be purged when GR capability is absent")
	require.Empty(t, rib.routes(llgrRouteOfSecond), "stale route from connection 41 must be purged when GR capability is absent")
	assert.False(t, gp.state.peerActive(second), "GR state must clear when reconnect drops all retained families")

	status := realRIBStatus(t, rib)
	assert.NotContains(t, status, "gr-state", "real RIB must clear gr-state when reconnect drops all retained families")
	assert.Equal(t, float64(0), status["stale-routes"], "no stale routes may remain after full reconnect purge")
	assert.Equal(t, 0, realRIBReleasedPeers(t, rib), "retainedPeers must already be cleared by release-routes")

	gp.mu.Lock()
	assert.Empty(t, gp.earlierRetained, "earlierRetained must be empty after reconnect completes the cycle")
	gp.mu.Unlock()

	// Bring connection 42 up in the real RIB and verify it operates cleanly with fresh routes.
	rib.reconnect(second, 142)
	rib.received("18c63366", grReceivedAttrs)
	requireFresh(t, rib, llgrRouteOfEvery)
	assert.NotContains(t, realRIBStatus(t, rib), "gr-state", "successor connection must stay free of leftover gr-state")
}

// Design: docs/guide/graceful-restart.md -- a commit takes families off `long-lived`
// Related: retention_ended.go -- endLongLivedPeriod
// Related: retention_ended_test.go -- newEndedCycle, retentionEndedText

package gr

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// longLivedWithdrawnText is the event of a commit that takes families off setting.
func longLivedWithdrawnText(t *testing.T, setting string, families ...family.Family) string {
	t.Helper()
	payload, err := retention.EncodeWithdrawn(701, removalTestPeer, retention.Scope{
		Setting: setting, StaleLevel: llgrStaleLevel, Families: families,
	})
	require.NoError(t, err)
	text, err := json.Marshal(rpc.EventEnvelope{
		Namespace: retention.Namespace, Event: retention.EndedEventType, Payload: json.RawMessage(payload),
	})
	require.NoError(t, err)
	return string(text)
}

// TestLongLivedWithdrawnEndsThePeriod takes the one family off `long-lived` while its
// long-lived period runs.
//
// VALIDATES: the cycle and its timer are gone, the cleanup of the connection goes out
// once, and bgp-gr leaves the purge to the engine. The event of another plugin's
// setting, or of a family that has no period, changes nothing.
// PREVENTS: a Long-Lived Stale Time timer that goes on for routes the configuration
// no longer lets Ze keep.
// MUTATION: endLongLived without the delete from state.llgrFamilies.
func TestLongLivedWithdrawnEndsThePeriod(t *testing.T) {
	cycle, ended := newEndedCycle(t, true)
	gp := cycle.gp
	before, cleaned := cycle.sent(), len(cycle.cleaned())

	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, "session capability other", family.IPv4Unicast)))
	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, llgrRetention.Name(), family.IPv6Unicast)))
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	require.True(t, gp.state.llgrFamilyActive(ended, family.IPv4Unicast))
	require.Len(t, cycle.cleaned(), cleaned)

	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, llgrRetention.Name(), family.IPv4Unicast)))
	assert.False(t, gp.state.peerActive(ended))
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	assert.Equal(t, []uint64{41}, cycle.cleaned()[cleaned:])
	assert.Equal(t, before, cycle.sent(), "the engine purges the RIB itself")
	assert.Empty(t, gp.endedRetention)
}

// TestLongLivedWithdrawnInTheRestartTime takes the family off `long-lived` while the
// routes are still in the ordinary restart time.
//
// VALIDATES: the restart time goes on, and at its end the routes are released. No
// long-lived period begins.
// PREVENTS: a period entered from the capability of the ended session. RFC 9494
// Section 5: "They MUST require affirmative configuration per AFI/SAFI in order to
// enable them."
// MUTATION: endLongLived without the write to state.llgrCap.
func TestLongLivedWithdrawnInTheRestartTime(t *testing.T) {
	cycle, ended := newEndedCycle(t, false)
	gp := cycle.gp
	gp.state.mu.Lock()
	state := gp.state.peers[ended.owner]
	state.llgrCap = &llgrPeerCap{connectionID: 41, Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 600}}}
	gp.state.mu.Unlock()
	cleaned := len(cycle.cleaned())

	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, llgrRetention.Name(), family.IPv4Unicast)))
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	require.True(t, gp.state.familyRetained(ended, family.IPv4Unicast), "the ordinary restart time ended")
	require.Len(t, cycle.cleaned(), cleaned)

	gp.state.handleTimerExpired(ended, state)
	assert.False(t, gp.state.peerActive(ended))
	assert.Contains(t, cycle.sent(), "request bgp rib source release-routes")
	assert.NotContains(t, cycle.sent(), "request bgp rib source attach-community")
}

// TestLongLivedWithdrawnLeavesTheOtherFamily takes one of two families off
// `long-lived` in their long-lived period.
//
// VALIDATES: the other family keeps its timer, and the cleanup is limited to the one
// that left.
// PREVENTS: an edit of one family that ends the retention of the others.
// MUTATION: endLongLivedPeriod records nil families.
func TestLongLivedWithdrawnLeavesTheOtherFamily(t *testing.T) {
	cycle, ended := newEndedCycle(t, true)
	gp := cycle.gp
	gp.state.mu.Lock()
	state := gp.state.peers[ended.owner]
	state.llgrFamilies[family.IPv6Unicast] = &llgrTimer{
		Timer:    time.AfterFunc(time.Hour, func() {}),
		deadline: time.Now().Add(time.Hour),
	}
	state.staleFamilies[family.IPv6Unicast] = true
	gp.state.mu.Unlock()
	var cleanups []retention.Cleanup
	gp.cleanupHook = func(payload string) {
		cleanup, err := retention.DecodeCleanup(rpc.EventEnvelope{Payload: json.RawMessage(payload)})
		require.NoError(t, err)
		cleanups = append(cleanups, cleanup)
	}

	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, llgrRetention.Name(), family.IPv4Unicast)))
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	assert.False(t, gp.state.llgrFamilyActive(ended, family.IPv4Unicast))
	assert.True(t, gp.state.llgrFamilyActive(ended, family.IPv6Unicast))
	require.Len(t, cleanups, 1)
	assert.True(t, cleanups[0].MatchesFamily(family.IPv4Unicast))
	assert.False(t, cleanups[0].MatchesFamily(family.IPv6Unicast))
}

// TestLongLivedWithdrawnDuringTheEntry takes the family off `long-lived` while the
// entry of its long-lived period still sends its commands.
//
// VALIDATES: the settlement purges the family of that connection whatever its stale
// level, once the entry is over.
// PREVENTS: a route the entry had not marked yet, left at stale level 1 with no timer
// and below the level the engine purges.
// MUTATION: settleEndedPeer without the dispatch for an unmarked connection.
func TestLongLivedWithdrawnDuringTheEntry(t *testing.T) {
	cycle, ended := newEndedCycle(t, true)
	gp := cycle.gp
	gp.state.mu.Lock()
	finish := gp.state.beginExpiryLocked(ended.owner)
	gp.state.mu.Unlock()
	before := len(cycle.sent())
	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, llgrRetention.Name(), family.IPv4Unicast)))
	require.Len(t, cycle.sent(), before)
	finish()
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	assert.Equal(t, []string{"request bgp rib source purge-stale"}, cycle.sent()[before:])
}

// TestLongLivedWithdrawnPurgeFailureIsReported fails the purge that the settlement
// owes a connection whose long-lived marks were still being sent.
//
// VALIDATES: the settlement answers the failure, which refuses the commit, and the
// connection stays owed for the next settlement.
// PREVENTS: an accepted commit that leaves a route which no timer purges.
// MUTATION: settleEndedPeer that ignores the answer of the purge.
func TestLongLivedWithdrawnPurgeFailureIsReported(t *testing.T) {
	cycle, ended := newEndedCycle(t, true)
	gp := cycle.gp
	gp.state.mu.Lock()
	finish := gp.state.beginExpiryLocked(ended.owner)
	gp.state.mu.Unlock()
	require.NoError(t, gp.handleEvent(longLivedWithdrawnText(t, llgrRetention.Name(), family.IPv4Unicast)))
	finish()
	hook := gp.dispatchHook
	gp.dispatchHook = nil // Without the hook no command is applied.
	require.ErrorContains(t, gp.settleRetentionEnded(t.Context()), errGRSourceCommandRefused.Error())

	gp.dispatchHook = hook
	before := len(cycle.sent())
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	assert.Equal(t, []string{"request bgp rib source purge-stale"}, cycle.sent()[before:])
}

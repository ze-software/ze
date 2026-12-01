// Design: docs/guide/configuration.md -- the per-peer operation queue during startup.
package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

func queueSettingsFromTree(t *testing.T, limit string) *PeerSettings {
	t.Helper()
	tree := map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.64"}, "local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65002"}},
	}
	if limit != "" {
		tree["behavior"] = map[string]any{"op-queue-size": limit}
	}
	peers, err := PeersFromTree(map[string]any{
		"router-id": "1.2.3.4",
		"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
		"peer":      map[string]any{"edge": tree},
	})
	require.NoError(t, err)
	require.Len(t, peers, 1)
	return peers[0]
}

// On a busy peer, shrinking a queue preserves accepted work and immediately
// enforces the new limit. Growing it admits new work without replacing the
// session. Undo restores the previous limit and keeps the same queue.
func TestConfiguredOperationQueueReload(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	r := New(&Config{})
	start := queueSettingsFromTree(t, "2")
	require.NoError(t, r.AddPeer(start))
	peer := r.peers[start.PeerKey()]
	require.NotNil(t, peer)
	session := NewSession(start)
	peer.session = session
	session.sendingInitialRoutes.Store(1)
	require.NoError(t, peer.Teardown(4, "first"))
	require.NoError(t, peer.Teardown(4, "second"))
	require.ErrorIs(t, peer.Teardown(4, "third"), ErrOpQueueFull)
	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	require.Equal(t, "set bgp peer edge behavior op-queue-size 4", warnings[0].Fix)

	swap := func(limit string) *testJournal {
		next := queueSettingsFromTree(t, limit)
		copyFields, reason := peerSettingsSwapPlan(peer.settingsSnapshot(), next, session)
		require.Empty(t, reason, "changing a queue limit must keep the negotiated session")
		journal := &testJournal{}
		adapter := &reactorAPIAdapter{r: r}
		require.NoError(t, adapter.swapPeerJournaled(peer, next, copyFields, false, journal))
		require.Same(t, session, peer.currentSession())
		return journal
	}
	swap("1")
	require.Len(t, peer.opQueue, 2)
	require.ErrorIs(t, peer.Teardown(4, "still full"), ErrOpQueueFull)
	warnings = report.Warnings()
	require.Len(t, warnings, 1)
	require.Equal(t, "set bgp peer edge behavior op-queue-size 3", warnings[0].Fix)
	require.Contains(t, warnings[0].Message, "2 entries with a limit of 1")
	journal := swap("3")
	require.NoError(t, peer.Teardown(4, "third"))
	require.ErrorIs(t, peer.Teardown(4, "fourth"), ErrOpQueueFull)
	require.Empty(t, journal.Rollback())
	require.Equal(t, 1, peer.opQueueMax)
	require.Len(t, peer.opQueue, 3)
	require.ErrorIs(t, peer.Teardown(4, "after undo"), ErrOpQueueFull)
	swap("")
	require.Equal(t, DefaultOpQueueSize, peer.opQueueMax)
	require.NoError(t, peer.Teardown(4, "after deleting the limit"))
}

// Peers that omit the knob retain the historical prefix-based default.
// Explicit limits take precedence, including a value below the prefix limit.
func TestConfiguredOperationQueueDefault(t *testing.T) {
	automatic := queueSettingsFromTree(t, "")
	automatic.PrefixMaximum = map[string]uint32{"ipv4/unicast": 30000}
	require.Equal(t, 30000, NewPeer(automatic).opQueueMax)
	automatic.PrefixMaximum["ipv4/unicast"] = 3_000_000
	require.Equal(t, 2_000_000, NewPeer(automatic).opQueueMax)
	explicit := queueSettingsFromTree(t, "17")
	explicit.PrefixMaximum = automatic.PrefixMaximum
	require.Equal(t, 17, NewPeer(explicit).opQueueMax)
	biggest := queueSettingsFromTree(t, "2000000")
	require.Equal(t, 2_000_000, NewPeer(biggest).opQueueMax)
}

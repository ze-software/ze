// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: replay_sources.go -- the wait under test.
package rr

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a reflector replay that waits out its bound reads no page, and its
// event and its doctor row name the source that is behind and the command that
// resets it.
// PREVENTS: a report that sends the operator back to the command that printed it.
func TestReplayNamesTheSourceTheStoreIsBehindFor(t *testing.T) {
	source, err := newPeerIdentity("192.0.2.1", 701, 41)
	require.NoError(t, err)
	client, err := newPeerIdentity("192.0.2.2", 702, 42)
	require.NoError(t, err)
	rr := &routeReflector{withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo), peers: map[peerIdentity]*peerState{
		source: {Address: "192.0.2.1", Identity: source, Up: true, Internal: true, RRClient: true, processedMsgID: 80, DestinationSession: 141},
		client: {Address: "192.0.2.2", Identity: client, Up: true, Internal: true, RRClient: true, DestinationSession: 142, ReplayGen: 1},
	}}
	published, queue := startRRDoctorQueue(t, rr)
	asked := 0
	rr.dispatchCommandHook = func(context.Context, string, []string) (string, json.RawMessage, error) {
		asked++
		return statusDone, json.RawMessage(`{"covered":false,"behind":[0]}`), nil
	}
	target := peerTarget{identity: client, session: 142, generation: 1}
	rr.captureReplaySources(target)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	waitErr := rr.waitReplaySources(ctx, target, rr.peers[client].replaySources)
	require.ErrorIs(t, waitErr, context.DeadlineExceeded)
	require.Greater(t, asked, 1, "the wait asks again while the store is behind")
	rr.rememberReplay(target, 17, waitErr)
	queue.Flush()

	const reset = "ze request peer 192.0.2.1 teardown 4"
	issues := published.snapshot()
	require.Len(t, issues, 1)
	require.Equal(t, "192.0.2.2", issues[0].Subject)
	require.Contains(t, issues[0].Message, "the receive store has not confirmed the last UPDATE of 192.0.2.1")
	require.Contains(t, issues[0].Message, "was sent no reflected route")
	require.Equal(t, reset, issues[0].Fix)
	rows, err := rr.replayDoctorCheck(replayDoctorName)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, reset, rows[0].Fix)

	rr.peers[source].Up = false
	require.NoError(t, rr.waitReplaySources(t.Context(), target, rr.peers[client].replaySources), "a source that ended is not waited for")
}

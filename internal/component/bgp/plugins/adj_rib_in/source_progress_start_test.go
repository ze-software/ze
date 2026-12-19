// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: source_state.go -- where the count of a source starts.
// Related: replay_sources_test.go -- the count once the source is up.
package adj_rib_in

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/format"
	pluginapi "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// attached delivers the up a reload sends when it attaches the store to a
// running session, through the encoding of the producer's rail.
func (p *adjOwnerProducer) attached(owner, connection, after uint64) {
	p.t.Helper()
	info := pluginapi.PeerInfo{Address: p.address, AddressStr: p.address.String(), PeerOwner: owner, ConnectionID: connection,
		PeerAS: rpc.RemoteASOf(65000), LocalAS: 65000, AttachedAfter: after}
	if p.json {
		event, err := bgp.ParseEvent(format.AppendStateChange(nil, &info, rpc.SessionStateUp, rpc.ReasonAttached, nil, pluginapi.EncodingJSON))
		require.NoError(p.t, err)
		p.r.handleState(event)
		return
	}
	p.r.handleStructuredState(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: p.address.String(),
		PeerOwner: owner, ConnectionID: connection, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached, AttachedAfter: after})
}

// covers asks the store whether it has taken in UPDATE msgID of one source.
func (p *adjOwnerProducer) covers(owner, connection, msgID uint64) bool {
	p.t.Helper()
	payload, err := json.Marshal([]ribevents.ReplaySource{{Address: p.address, PeerOwner: owner, ConnectionID: connection, MessageID: msgID}})
	require.NoError(p.t, err)
	_, raw, err := p.r.replayRoutesCommand([]string{"192.0.2.2", "0", ribevents.ReplaySourceProgressArgument, string(payload)})
	require.NoError(p.t, err)
	answer, ok := raw.(ribevents.ReplaySourceProgress)
	require.True(p.t, ok)
	require.NotNil(p.t, answer.Covered)
	if *answer.Covered {
		require.Empty(p.t, answer.Behind)
	} else {
		require.Equal(p.t, []int{0}, answer.Behind, "the answer names the source that is behind")
	}
	return *answer.Covered
}

func bothStoreRails(t *testing.T, run func(t *testing.T, store *adjOwnerProducer)) {
	t.Helper()
	for _, jsonRail := range []bool{false, true} {
		t.Run(map[bool]string{false: "typed", true: "full-json"}[jsonRail], func(t *testing.T) {
			run(t, newAdjOwnerProducer(t, jsonRail))
		})
	}
}

// VALIDATES: a store that a reload attaches to a running session counts from the
// last UPDATE the session had carried, and a repeated attached up moves the count
// forward only.
// PREVENTS: every later client waiting two minutes and failing because a quiet
// source sent its only UPDATE before the store was attached.
func TestAttachedStoreCountsFromWhereItsFeedStarts(t *testing.T) {
	bothStoreRails(t, func(t *testing.T, store *adjOwnerProducer) {
		store.attached(1701, 41, 80)
		require.True(t, store.covers(1701, 41, 80), "no UPDATE up to the attach will ever come")
		require.False(t, store.covers(1701, 41, 81), "the store still owes what follows the attach")
		store.attached(1701, 41, 82)
		require.True(t, store.covers(1701, 41, 82), "UPDATE 82 left before the store was fed")
		store.attached(1701, 41, 80)
		require.True(t, store.covers(1701, 41, 82), "a lower number does not move the count back")
	})
}

// VALIDATES: an UPDATE that reaches the store before the state-up event of its
// connection counts, before that event and after it. It counts for that
// connection alone, and the end of the source forgets it.
// PREVENTS: every later client waiting two minutes and failing because an
// update-delay release delivered the up after the source's last UPDATE.
func TestUpdateAheadOfItsStateUpCounts(t *testing.T) {
	bothStoreRails(t, func(t *testing.T, store *adjOwnerProducer) {
		store.receive(1701, 41, 80, 1)
		require.True(t, store.covers(1701, 41, 80), "taken in before the up")
		store.state(1701, 41, true)
		require.True(t, store.covers(1701, 41, 80), "the up keeps what was taken in before it")
		require.False(t, store.covers(1701, 41, 81))

		store.receive(1701, 43, 90, 2)
		require.True(t, store.covers(1701, 43, 90), "the next connection's UPDATE can also be ahead of its up")
		require.False(t, store.covers(1701, 41, 90), "it says nothing about the connection before")
		store.state(1701, 43, true)
		require.True(t, store.covers(1701, 43, 90))

		store.receive(1702, 42, 85, 3)
		store.state(1702, 44, true)
		require.False(t, store.covers(1702, 44, 85), "an UPDATE of another connection does not count")
		store.receive(1703, 45, 95, 4)
		store.r.endSourceOwner(1703)
		require.False(t, store.covers(1703, 45, 95), "a removed peer leaves nothing behind")
		require.Empty(t, store.r.earlyProgress)
	})
}

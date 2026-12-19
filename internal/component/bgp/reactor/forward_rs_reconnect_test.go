// Design: docs/architecture/bgp/structural-forwarding.md -- a fast-path handback names the client's connection.
// Related: forward_rs.go -- reactorForwardRSSectionResult captures each client's connection.
// Related: forward_replay_fence_test.go -- the fence raised between selection and dispatch.
package reactor

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/types"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRSFastPathHandbackNamesTheReconnectedClient proves that the fast path's
// skip receipt names a connection for a client that reconnects while the pass
// builds its item.
//
// VALIDATES: a client with no connection at the first read, and with forward
// facts at the second, is handed back with the connection its facts were built
// for, and a forked route server can parse the receipt that carries it.
// PREVENTS: a handback with session 0, for which types.ParseUpdateReceipt
// refuses the whole receipt, so that every client still owed the UPDATE by a
// forked route server loses it.
//
// Method: the facts are built with the connection, which the peer then no longer
// shows. That is the state between the two reads, held still. The client's
// export filter raises its replay fence, so the dispatch hands it back.
func TestRSFastPathHandbackNamesTheReconnectedClient(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	encoding := bgpctx.Registry.Get(ctxID)
	source := makeRSPeer(t, "10.0.0.1", 65001, encoding, ctxID)
	dst := makeRSPeer(t, "10.0.0.2", 65002, encoding, ctxID)
	// ORIGIN IGP, AS_PATH 65001, NEXT_HOP 10.0.0.1, and the route 10.4.0.0/24.
	payload := buildUpdatePayload(mixedAttrs([]byte{0x40, 3, 4, 10, 0, 0, 1}), []byte{24, 10, 4, 0})

	cache := newRecentUpdateCache(100)
	update, id := newLeakTestUpdate(t, cache, payload, ctxID)
	update.SourcePeerIP = source.Settings().Address
	pool := newFwdPool(func(fwdKey, []fwdItem) {}, fwdPoolConfig{chanSize: 64, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	pool.registerOutgoingPool(fwdKey{peerAddr: dst.Settings().PeerKey()}, 4096)
	r := &Reactor{
		attrModHandlers: attrModHandlersWithDefaults(),
		recentUpdates:   cache,
		peers: map[netip.AddrPort]*Peer{
			dst.Settings().PeerKey():    dst,
			source.Settings().PeerKey(): source,
		},
		fwdPool:             pool,
		rsForwardingEnabled: true,
	}
	raised := false
	exportLibraryAnswer(t, r, func(string) rpc.FilterUpdateOutput {
		raised = true
		raiseTestReplayFence(dst, replayFenceOwner)
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}, dst)

	want := fixtureForwardTarget(t, dst)
	dst.mu.Lock()
	dst.session = nil
	dst.mu.Unlock()

	skipped, dispatched := reactorForwardRS(r, update, id, source.Settings().Address, source)
	require.True(t, raised, "the pass must have built an item for the client")
	require.Zero(t, dispatched)
	require.Equal(t, []rpc.ForwardTarget{want}, skipped)

	receipt, err := json.Marshal(types.UpdateReceipt{Peer: source.Settings().Address, PeerOwner: source.sourceOwner,
		MessageID: id, SourcePolicyEpoch: 1, SourceReceipt: 3, ReactorForwarded: true, FastPathSkipped: skipped})
	require.NoError(t, err)
	parsed, err := types.ParseUpdateReceipt(receipt)
	require.NoError(t, err, "a forked route server must be able to read the receipt")
	require.Equal(t, skipped, parsed.FastPathSkipped)
}

// Design: docs/architecture/bgp/structural-forwarding.md -- route refusal accounting.
package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

const forwardDeliveryTestFix = "ze show bgp peer | limit peer 10.0.0.2 | extensive"

// VALIDATES: AC-6 and AC-38. Both ordinary overflow branches count the exact
// routes refused by a stopped pool after the same forwarding path had worked.
// PREVENTS: counting a refused UPDATE once regardless of how many routes it carried.
func TestBGPRuntimeStoppedForwardDelivery(t *testing.T) {
	for _, tc := range []struct {
		name string
		hold bool
	}{
		{name: "channel fallback"},
		{name: "initial order hold", hold: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := reflectionFixture(t)
			dst, ok := env.r.findPeerByAddr(netip.MustParseAddr("10.0.0.2"))
			require.True(t, ok)
			clock := newTestClock()
			dst.SetClock(clock)
			sel := selector.Addr(dst.Settings().Address)
			cacheForwardDeliveryTestUpdate(t, env, 901)
			require.NoError(t, env.api.ForwardUpdate(sel, 901, "", plugin.OperatorSender()))
			select {
			case <-env.saw:
			case <-time.After(2 * time.Second):
				t.Fatal("the live pool did not receive the UPDATE")
			}
			sent := env.items()
			require.Len(t, sent, 1)
			require.Len(t, sent[0].rawBodies, 1)
			update, err := message.UnpackUpdate(sent[0].rawBodies[0])
			require.NoError(t, err)
			assert.Equal(t, forwardDeliveryTestNLRI, update.NLRI)
			_, found := refusalFinding(dst, codeDoctorBGPForwardSuppressed)
			require.False(t, found, "successful dispatch records no refusal")

			env.r.fwdPool.Stop()
			dst.initialUpdateOwed.Store(tc.hold)
			require.Equal(t, tc.hold, dst.forwardOrderHold(false))
			cacheForwardDeliveryTestUpdate(t, env, 902)
			require.ErrorIs(t, env.api.ForwardUpdate(sel, 902, "", plugin.OperatorSender()), errNoEstablishedPeersToForwardTo)
			refusedAt := clock.Now().UTC().Format(time.RFC3339Nano)
			clock.Add(time.Minute)
			row, found := refusalFinding(dst, codeDoctorBGPForwardSuppressed)
			require.True(t, found, "stopped overflow discarded both routes")
			assert.Contains(t, row.Message, "not delivered: 2")
			assert.Contains(t, row.Message, "Last at "+refusedAt+": not delivered")
			assert.Equal(t, forwardDeliveryTestFix, row.Fix)
		})
	}
}

var forwardDeliveryTestNLRI = []byte{24, 10, 0, 0, 24, 10, 0, 1}

var forwardDeliveryTestAttrs = []byte{
	0x40, 1, 1, 0, // ORIGIN IGP
	0x40, 3, 4, 192, 0, 2, 3, // NEXT_HOP
	0x40, 5, 4, 0, 0, 0, 100, // LOCAL_PREF
}

func cacheForwardDeliveryTestUpdate(t *testing.T, env *reflectionEnv, id uint64) {
	t.Helper()
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wire := wireu.NewWireUpdate(makeUpdateBody(nil, forwardDeliveryTestAttrs, forwardDeliveryTestNLRI), ctxID)
	wire.SetMessageID(id)
	update := &ReceivedUpdate{WireUpdate: wire, SourcePeerIP: env.src.Settings().Address, ReceivedAt: time.Now()}
	fixtureForwardOrigin(t, update, env.src, env.srcSession)
	env.cache.Add(update)
	env.cache.Activate(id, 1)
}

// VALIDATES: AC-6 and AC-38. A worker counts every route it discards before
// any write because an accepted item's destination is no longer writable.
// PREVENTS: losing queued routes without a destination refusal or counting a sentinel.
func TestBGPRuntimeForwardWorkerDestinationUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refuse func(*Peer, *Session)
	}{
		{name: "live session"},
		{name: "missing session", refuse: func(peer *Peer, _ *Session) {
			peer.mu.Lock()
			defer peer.mu.Unlock()
			peer.session = nil
		}},
		{name: "session outside Established", refuse: func(peer *Peer, session *Session) {
			session.mu.Lock()
			defer session.mu.Unlock()
			session.fsm = NewSession(peer.Settings()).fsm
		}},
		{name: "missing connection", refuse: func(_ *Peer, session *Session) {
			session.mu.Lock()
			defer session.mu.Unlock()
			session.conn = nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, conn, source := ownershipWriterPeer(t)
			session := peer.currentSession()
			require.NotNil(t, session)
			key := fwdKey{peerAddr: peer.Settings().PeerKey()}
			raw := makeUpdateBody(nil, forwardDeliveryTestAttrs, forwardDeliveryTestNLRI)
			parsed := &message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: []byte{24, 10, 0, 2}}
			rawItem := deliveryTestForwardItem(peer, session, source)
			rawItem.rawBodies = [][]byte{raw}
			parsedItem := deliveryTestForwardItem(peer, session, source)
			parsedItem.updates = []*message.Update{parsed}
			items := []fwdItem{{}, rawItem, parsedItem}
			if tc.refuse != nil {
				tc.refuse(peer, session)
			}
			fwdBatchHandler(key, items)
			row, found := refusalFinding(peer, codeDoctorBGPForwardSuppressed)
			if tc.refuse == nil {
				bodies := updateBodies(t, conn.written())
				require.Len(t, bodies, 2)
				update, err := message.UnpackUpdate(bodies[0])
				require.NoError(t, err)
				assert.Equal(t, forwardDeliveryTestNLRI, update.NLRI)
				update, err = message.UnpackUpdate(bodies[1])
				require.NoError(t, err)
				assert.Equal(t, parsed.NLRI, update.NLRI)
				assert.False(t, found, "successful writes record no refusal")
				return
			}
			assert.Empty(t, conn.written())
			require.True(t, found, "the worker discarded three unsent routes")
			assert.Contains(t, row.Message, "not delivered: 3")
			assert.Equal(t, forwardDeliveryTestFix, row.Fix)
		})
	}
}

// VALIDATES: AC-6 and AC-38. Queued routes for a replaced session are counted
// under its original ADD-PATH framing. The replacement still sends fresh work.
// PREVENTS: parsing the refused routes with the new session's encoding.
func TestBGPRuntimeForwardWorkerReplacedDestination(t *testing.T) {
	peer, oldConn, source := ownershipWriterPeer(t)
	old := peer.currentSession()
	require.NotNil(t, old)
	ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)
	old.wireWriter = &observedBGPWriter{writer: oldConn, session: old}
	old.setSendCtxID(ctxID)

	replaced, conn := newAttachedPeer(t, peer.Settings().Address.String())
	live := replaced.currentSession()
	require.NotNil(t, live)
	peer.mu.Lock()
	peer.session = live
	peer.mu.Unlock()
	key := fwdKey{peerAddr: peer.Settings().PeerKey()}
	oldNLRI := []byte{0, 0, 0, 1, 24, 10, 0, 3, 0, 0, 0, 2, 24, 10, 0, 4}
	oldBody := makeUpdateBody(nil, forwardDeliveryTestAttrs, oldNLRI)
	liveBody := makeUpdateBody(nil, forwardDeliveryTestAttrs, forwardDeliveryTestNLRI)
	oldItem := deliveryTestForwardItem(peer, old, source)
	oldItem.rawBodies = [][]byte{oldBody}
	liveItem := deliveryTestForwardItem(peer, live, source)
	liveItem.rawBodies = [][]byte{liveBody}
	items := []fwdItem{oldItem, liveItem}
	fwdBatchHandler(key, items)
	assert.Empty(t, oldConn.written())
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1, "the replacement only sends its own work")
	update, err := message.UnpackUpdate(bodies[0])
	require.NoError(t, err)
	assert.Equal(t, forwardDeliveryTestNLRI, update.NLRI)
	row, found := refusalFinding(peer, codeDoctorBGPForwardSuppressed)
	require.True(t, found, "the old session's routes never reached either connection")
	assert.Contains(t, row.Message, "not delivered: 2")
	assert.Equal(t, forwardDeliveryTestFix, row.Fix)
}

func deliveryTestForwardItem(peer *Peer, session *Session, source *Peer) fwdItem {
	return fwdItem{
		peer: peer, session: session, authority: adjOutForwarded, receivedPeer: source,
		receivedGeneration: source.forwardGeneration.Load(), sourcePolicyEpoch: source.sourcePolicyEpoch.Load(),
	}
}

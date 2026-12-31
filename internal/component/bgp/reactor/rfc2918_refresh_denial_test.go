// Design: docs/architecture/api/process-protocol.md -- a refresh of a held route that export policy now denies
// RFC: standards/rfc/short/rfc2918.md -- Section 4, the answer follows the outbound route filtering policy
// Related: replay_transition_test.go -- setupReplayTestPeer, captureReplaySentEvents, singleRouteBatch
// Related: rfc2918_refresh_policy_change_test.go -- the same question for a `rib from disable` peer

package reactor

import (
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestOrdinaryRefreshDenialWithdrawsHeldRoute proves AC-7 ordinary refresh
// denial on both the originate rail and the forward rail: a held route denied
// by current export policy emits ONE bare withdrawal with writer-owned
// ReplayTransition ("policy-withdrawn") and ReplayPriorReceipt (S), spares
// unheld or replaced/foreign-owned keys, and emits nothing on repeated denial.
//
// VALIDATES: RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound
// route filtering policy."
// PREVENTS: a replay of bgp-rib that leaves the peer with a route the policy now denies.
//
// RFC requirement: RFC2918-4-3 negative -- a refresh replay that names the sent message of a route the peer holds, made directly on the reactor API with no ROUTE-REFRESH received, after the export policy starts to reject the route, writes one UPDATE marked as a policy withdrawal of that message, for a route Ze originates and for a received route; for the originated route that UPDATE withdraws and announces nothing; the same replay again writes nothing.
func TestOrdinaryRefreshDenialWithdrawsHeldRoute(t *testing.T) {
	t.Run("originate rail local held route", func(t *testing.T) {
		peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)

		var deny atomic.Bool
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if deny.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		// Announce route 192.0.2.0/24 -> capture held receipt S.
		batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false), "192.0.2.1")
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
		require.Len(t, *sent, 1)
		heldS := (*sent)[0].msgID
		require.NotZero(t, heldS)
		require.Empty(t, (*sent)[0].transition)

		// Flip policy to deny and send an ordinary held refresh.
		deny.Store(true)
		refresh := batch
		refresh.Replay = bgptypes.ReplayRefresh
		refresh.SentOwnerMessage = heldS
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refresh, plugin.OperatorSender()))

		require.Len(t, *sent, 2, "expected one bare withdrawal on policy denial")
		wd := (*sent)[1]
		require.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, wd.transition)
		require.Equal(t, heldS, wd.prior)
		sec, err := wire.ParseUpdateSections(wd.body)
		require.NoError(t, err)
		require.NotEmpty(t, sec.Withdrawn(wd.body), "expected withdrawn IPv4 prefix")
		require.Empty(t, sec.NLRI(wd.body), "bare withdrawal must announce nothing")

		// Repeat denial with same S: already absent, must emit nothing.
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refresh, plugin.OperatorSender()))
		require.Len(t, *sent, 2, "repeated denial on absent route must write nothing")

		// Unheld prefix with S: must emit nothing.
		unheld := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, "198.51.100.0/24", 0, false), "192.0.2.1")
		unheld.Replay = bgptypes.ReplayRefresh
		unheld.SentOwnerMessage = heldS
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), unheld, plugin.OperatorSender()))
		require.Len(t, *sent, 2, "unheld key must write nothing")

		// Re-announce prefix under a new receipt S2, then deny using stale old S -> must spare S2!
		deny.Store(false)
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
		require.Len(t, *sent, 3)
		newS2 := (*sent)[2].msgID
		require.NotEqual(t, heldS, newS2)

		deny.Store(true)
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refresh, plugin.OperatorSender()))
		require.Len(t, *sent, 3, "stale receipt S must spare newer replacement S2")
	})

	t.Run("forward rail received held route", func(t *testing.T) {
		destPeer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
		destSession := destPeer.currentSession()
		sent := captureReplaySentEvents(destSession)

		srcSettings := NewPeerSettings(netip.MustParseAddr("10.0.0.1"), 65001, 65003, 0x0a000001)
		srcPeer := NewPeer(srcSettings)
		srcPeer.reactor = api.r
		srcPeer.state.Store(int32(PeerStateEstablished))
		srcPeer.forwardGeneration.Store(1)
		srcPeer.sourcePolicyEpoch.Store(1)
		srcCaps := []capability.Capability{capIPv4(), &capability.ASN4{ASN: 65001}}
		srcNeg := capability.Negotiate(srcCaps, srcCaps, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65003})
		srcPeer.negotiated.Store(NewNegotiatedCapabilities(srcNeg))
		srcPeer.setEncodingContexts(srcNeg)
		srcSession := srcPeer.newSession()
		srcPeer.session = srcSession
		srcPeer.refreshForwardFacts()
		api.r.peers[srcPeer.settings.PeerKey()] = srcPeer
		destPeer.settings.Bus = testBusBlockForGrants(sendUpdateOnly("rib"))
		publishTestBusGraph(t, api.r)

		srcRelay := relaySourceForPeer(srcPeer, fwdContextIDWithASN4(srcPeer.recvContextID(), true), false)
		facts, err := newSourceReceiptFacts(&srcRelay, srcSession.connectionID)
		require.NoError(t, err)
		liveReceipt, err := sourceReceipts.issue(facts)
		require.NoError(t, err)
		defer liveReceipt.close()

		var deny atomic.Bool
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if deny.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, destPeer)

		// Build a realistic received IPv4 UPDATE body (ORIGIN=IGP, AS_PATH=[65003], NEXT_HOP=10.0.0.1, NLRI=192.0.2.0/24).
		ab := attribute.NewBuilder()
		ab.SetOrigin(uint8(attribute.OriginIGP))
		ab.SetASPath([]uint32{65003})
		ab.SetNextHopAddr(netip.MustParseAddr("10.0.0.1"))
		attrBytes := ab.Build()

		pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
		nlriBytes := make([]byte, pfx.Len())
		pfx.WriteTo(nlriBytes, 0)
		// Install held received route directly into destSession via normal writeRawUpdateBody under forward ownership.
		firstUpd := &message.Update{PathAttributes: attrBytes, NLRI: nlriBytes}
		firstOwner := fwdItem{
			peer: destPeer, session: destSession, authority: adjOutForwarded,
			receivedPeer: srcPeer, receivedGeneration: 1, sourcePolicyEpoch: 1,
			sourceReceipt: liveReceipt.ID(), sourceMessageID: 55, sourcePeerStr: srcPeer.addrString,
		}
		require.NoError(t, destSession.sendUpdateCounted(t.Context(), firstUpd, nil, bgptypes.ReplayNone, &firstOwner, (*Session).writeUpdatePreFiltered))
		require.Len(t, *sent, 1)
		heldS := (*sent)[0].msgID
		require.NotZero(t, heldS)

		// Now flip export policy to DENY and invoke forward-rail ordinary refresh via AnnounceNLRIBatch.
		deny.Store(true)
		refresh := bgptypes.NLRIBatch{
			Family:            family.IPv4Unicast,
			NLRIs:             []nlri.NLRI{pfx},
			Replay:            bgptypes.ReplayRefresh,
			SentOwnerMessage:  heldS,
			SourcePolicyEpoch: 1,
			DestinationOwner:  destPeer.sourceOwner,
			PrePolicy: wireu.PrePolicyInput{
				Rail:               wireu.PrePolicyRailForward,
				ASN4:               true,
				AttributesDistinct: true,
				Attributes:         attrBytes,
			},
			ReplaySource: bgptypes.ReplaySource{
				Peer:         srcPeer.addrString,
				Owner:        srcPeer.sourceOwner,
				ConnectionID: srcSession.connectionID,
				Message:      55,
			},
		}

		// Use bound sender so relayRoutesToPeers runs synchronously through bound stage!
		ctx := t.Context()
		owner, err := plugin.NewSelectedOwner(plugin.SenderOf("rib"), ctx.Done(), ctx.Done())
		require.NoError(t, err)
		ctx = plugin.WithOriginProducerContext(ctx, owner, nil)
		boundSender, err := plugin.SenderOf("rib").WithDestination(destPeer.sourceOwner, destSession.connectionID)
		require.NoError(t, err)
		require.NoError(t, api.AnnounceNLRIBatch(ctx, selector.All(), refresh, boundSender))

		require.Len(t, *sent, 2, "forward-rail refresh denial must withdraw held route once")
		require.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, (*sent)[1].transition)
		require.Equal(t, heldS, (*sent)[1].prior)

		// Second denial emits nothing.
		require.NoError(t, api.AnnounceNLRIBatch(ctx, selector.All(), refresh, boundSender))
		require.Len(t, *sent, 2, "second forward-rail denial must write nothing")
	})
}

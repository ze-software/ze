// Design: docs/architecture/api/process-protocol.md -- AC-7 ordinary refresh denial withdrawal, output cut fence, W certificate, fixed settlement register, and replay-action controls.
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type capturedReplaySent struct {
	msgID      uint64
	body       []byte
	transition string
	prior      uint64
}

func captureReplaySentEvents(session *Session) *[]capturedReplaySent {
	var records []capturedReplaySent
	session.onMessageReceived = func(_ *Session, _ netip.Addr, typ msgtype.MessageType, body []byte, wu *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		if typ != msgtype.TypeUPDATE || direction != rpc.DirectionSent || wu == nil {
			return false
		}
		var tr string
		var prior uint64
		if origin := wu.SentOrigin(); origin != nil {
			tr = origin.ReplayTransition
			prior = origin.ReplayPriorReceipt
		}
		records = append(records, capturedReplaySent{
			msgID:      wu.MessageID(),
			body:       bytes.Clone(body),
			transition: tr,
			prior:      prior,
		})
		return false
	}
	return &records
}

func setupReplayTestPeer(t *testing.T, addPathIPv4 bool, fams ...family.Family) (*Peer, *reactorAPIAdapter) {
	t.Helper()
	peer, _ := newInitialSyncPeer(t, true, fams...)
	caps := make([]capability.Capability, 0, len(fams)+2)
	for _, fam := range fams {
		switch fam {
		case family.IPv4Unicast:
			caps = append(caps, capIPv4())
		case family.IPv6Unicast:
			caps = append(caps, capIPv6())
		}
	}
	caps = append(caps, &capability.ASN4{ASN: peer.settings.LocalAS})
	if addPathIPv4 {
		caps = append(caps, capAddPathIPv4Both())
	}
	neg := capability.Negotiate(caps, caps, capability.PeerIdentity{
		LocalASN: peer.settings.LocalAS,
		PeerASN:  peer.settings.PeerAS,
		Internal: peer.settings.IsIBGP(),
	})
	peer.session.negotiated = neg
	peer.negotiated.Store(NewNegotiatedCapabilities(neg))
	peer.setEncodingContexts(neg)
	peer.runInitialSyncNow()

	api := newSendPermissionReactor(t, peer)
	api.r.recentUpdates = newRecentUpdateCache(1024)
	api.r.attrModHandlers = attrModHandlersWithDefaults()
	peer.session.egressGatePeer = peer
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.refreshForwardFacts()
	return peer, api
}

func boundOperatorSender(t *testing.T, peer *Peer) plugin.Sender {
	t.Helper()
	s, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, peer.currentSession().connectionID)
	require.NoError(t, err)
	return s
}

func ipv4PrefixNLRI(t *testing.T, prefix string, pathID uint32, hasPathID bool) nlri.NLRI {
	t.Helper()
	return nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(prefix), pathID, hasPathID)
}

func ipv6PrefixNLRI(t *testing.T, prefix string) nlri.NLRI {
	t.Helper()
	return nlri.NewINET(family.IPv6Unicast, netip.MustParsePrefix(prefix), 0, false)
}

func singleRouteBatch(fam family.Family, item nlri.NLRI, nh string) bgptypes.NLRIBatch {
	b := attribute.NewBuilder()
	b.SetOrigin(uint8(attribute.OriginIGP))
	return bgptypes.NLRIBatch{
		Family:  fam,
		NLRIs:   []nlri.NLRI{item},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(nh)),
		Attrs:   b,
	}
}

func decodeMEDValue(payload []byte) (uint32, bool) {
	m := payloadMED(payload)
	if !m.present || len(m.raw) != 4 {
		return 0, false
	}
	return binary.BigEndian.Uint32(m.raw), true
}

type readvertiseAnswerTransport struct {
	*answerTransport
	optIn bool
}

func (t *readvertiseAnswerTransport) FilterReadvertise(pluginName, _ string) (bool, bool) {
	return t.optIn, pluginName == answerPlugin
}

// TestOrdinaryRefreshDenialWithdrawsHeldRoute proves AC-7 ordinary refresh
// denial on both the originate rail and the forward rail: a held route denied
// by current export policy emits ONE bare withdrawal with writer-owned
// ReplayTransition ("policy-withdrawn") and ReplayPriorReceipt (S), spares
// unheld or replaced/foreign-owned keys, and emits nothing on repeated denial.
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
		owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("rib")), ctx.Done(), ctx.Done())
		require.NoError(t, err)
		ctx = plugin.WithOriginProducerContext(ctx, owner, nil)
		boundSender, err := plugin.SenderOf(keytest.Default("rib")).WithDestination(destPeer.sourceOwner, destSession.connectionID)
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

// TestRefreshDeniedDesiredSourceLifetime proves the full AC-7 lifecycle:
// permit -> deny -> deny -> permit for configured, IPv6 MP, ADD-PATH, and
// direct-origin outputs; output cut invalidation (including B announce+withdraw
// returning to absence); tampered W/cut and tampered commit body refusal;
// source/recipe/origin revocation; CurrentExportOffer renewal (winning role,
// absent role, revoked enrollment, same-address successor/retired session);
// and status/cancel/ack reconciliation without writer-retained candidate bytes.
func TestRefreshDeniedDesiredSourceLifetime(t *testing.T) {
	t.Run("permit-deny-deny-permit configured IPv4 + ADD-PATH and IPv6 MP", func(t *testing.T) {
		peer, api := setupReplayTestPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)
		sender := boundOperatorSender(t, peer)

		// Configure both IPv4 ADD-PATH static route and IPv6 MP static route.
		peer.settings.StaticRoutes = []StaticRoute{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")), PathID: 7},
			{Prefix: netip.MustParsePrefix("2001:db8::/32"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8::1"))},
		}
		peer.configuredRecipeEpoch.Store(1)

		var deny atomic.Bool
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if deny.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		for _, tc := range []struct {
			name   string
			fam    family.Family
			item   nlri.NLRI
			nh     string
			txBase uint64
		}{
			{name: "ipv4-addpath", fam: family.IPv4Unicast, item: ipv4PrefixNLRI(t, "192.0.2.0/24", 7, true), nh: "192.0.2.1", txBase: 10},
			{name: "ipv6-mp", fam: family.IPv6Unicast, item: ipv6PrefixNLRI(t, "2001:db8::/32"), nh: "2001:db8::1", txBase: 20},
		} {
			baseCount := len(*sent)
			batch := singleRouteBatch(tc.fam, tc.item, tc.nh)
			require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
			require.Len(t, *sent, baseCount+1)
			heldS := (*sent)[baseCount].msgID

			// 1. Policy -> DENY. offer(T1, S) prepares bare withdrawal with ZERO wire output!
			deny.Store(true)
			offer1 := batch
			offer1.SentOwnerMessage = heldS
			offer1.ReplayControl = bgptypes.ReplayControl{
				Action:        bgptypes.ReplayActionOffer,
				TxID:          tc.txBase + 1,
				ConfiguredKey: true,
			}
			out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer1, sender)
			require.NoError(t, err)
			require.Len(t, *sent, baseCount+1, "offer must write nothing on TCP")
			require.NotNil(t, out1.ReplayResult)
			require.Equal(t, rpc.ReplayPhasePrepared, out1.ReplayResult.Phase)
			require.True(t, out1.ReplayResult.Denied)
			require.NotEmpty(t, out1.ReplayResult.Candidate)
			require.Equal(t, uint32(0), out1.Announced)
			require.Equal(t, uint32(0), out1.Withdrawn)

			// status(T1) reports Prepared with StatusOnly=true and ZERO candidate bytes from writer!
			statusOut, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: tc.txBase + 1},
			}, sender)
			require.NoError(t, err)
			require.Equal(t, rpc.ReplayPhasePrepared, statusOut.ReplayResult.Phase)
			require.True(t, statusOut.ReplayResult.StatusOnly)
			require.Nil(t, statusOut.ReplayResult.Candidate, "writer must not retain candidate bytes")

			// Tampered candidate byte in commit(T1) MUST be refused!
			badCand := bytes.Clone(out1.ReplayResult.Candidate)
			badCand[len(badCand)-1] ^= 0x01
			_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{
					Action:    bgptypes.ReplayActionCommit,
					TxID:      tc.txBase + 1,
					Cut:       out1.ReplayResult.Cut,
					HasCut:    true,
					Digest:    out1.ReplayResult.Digest,
					Candidate: badCand,
				},
			}, sender)
			require.ErrorIs(t, err, errReplayDigestMismatch)
			require.Len(t, *sent, baseCount+1)

			// Exact commit(T1) emits ONE bare withdrawal with policy-withdrawn + prior S and mints signed W.
			commit1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{
					Action:    bgptypes.ReplayActionCommit,
					TxID:      tc.txBase + 1,
					Cut:       out1.ReplayResult.Cut,
					HasCut:    true,
					Digest:    out1.ReplayResult.Digest,
					Candidate: out1.ReplayResult.Candidate,
				},
			}, sender)
			require.NoError(t, err)
			require.Len(t, *sent, baseCount+2)
			require.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, (*sent)[baseCount+1].transition)
			require.Equal(t, heldS, (*sent)[baseCount+1].prior)
			require.Equal(t, rpc.ReplayPhaseCommitted, commit1.ReplayResult.Phase)
			require.True(t, commit1.ReplayResult.Denied)
			require.NotEmpty(t, commit1.ReplayResult.DenialReceipt)
			require.Equal(t, uint32(1), commit1.Withdrawn)
			certW := commit1.ReplayResult.DenialReceipt
			cutW := commit1.ReplayResult.Cut

			// ack(T1) frees register slot.
			_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: tc.txBase + 1},
			}, sender)
			require.NoError(t, err)

			// 2. Continued DENY: offer(T2, W, cutW) commits immediately with ZERO wire writes.
			offer2 := batch
			offer2.ReplayControl = bgptypes.ReplayControl{
				Action:        bgptypes.ReplayActionOffer,
				TxID:          tc.txBase + 2,
				Cut:           cutW,
				HasCut:        true,
				DenialReceipt: certW,
				ConfiguredKey: true,
			}
			out2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer2, sender)
			require.NoError(t, err)
			require.Len(t, *sent, baseCount+2, "continued denial must write nothing")
			require.Equal(t, rpc.ReplayPhaseCommitted, out2.ReplayResult.Phase)
			require.True(t, out2.ReplayResult.Denied)
			require.Zero(t, out2.ReplayResult.FinalMessageID)
			certW = out2.ReplayResult.DenialReceipt
			cutW = out2.ReplayResult.Cut

			_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: tc.txBase + 2},
			}, sender)
			require.NoError(t, err)

			// 3. Policy -> PERMIT: offer(T3, W, cutW) prepares restore; commit(T3) restores once with policy-restored!
			deny.Store(false)
			offer3 := batch
			offer3.ReplayControl = bgptypes.ReplayControl{
				Action:        bgptypes.ReplayActionOffer,
				TxID:          tc.txBase + 3,
				Cut:           cutW,
				HasCut:        true,
				DenialReceipt: certW,
				ConfiguredKey: true,
			}
			out3, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer3, sender)
			require.NoError(t, err)
			require.Equal(t, rpc.ReplayPhasePrepared, out3.ReplayResult.Phase)
			require.True(t, out3.ReplayResult.Restored)
			require.Len(t, *sent, baseCount+2)

			commit3, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{
					Action:    bgptypes.ReplayActionCommit,
					TxID:      tc.txBase + 3,
					Cut:       out3.ReplayResult.Cut,
					HasCut:    true,
					Digest:    out3.ReplayResult.Digest,
					Candidate: out3.ReplayResult.Candidate,
				},
			}, sender)
			require.NoError(t, err)
			require.Len(t, *sent, baseCount+3)
			require.Equal(t, bgptypes.ReplayTransitionPolicyRestored, (*sent)[baseCount+2].transition)
			require.Equal(t, heldS, (*sent)[baseCount+2].prior)
			require.Equal(t, rpc.ReplayPhaseCommitted, commit3.ReplayResult.Phase)
			require.True(t, commit3.ReplayResult.Restored)
			require.NotZero(t, commit3.ReplayResult.FinalMessageID)
			require.Equal(t, uint32(1), commit3.Announced)

			_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: tc.txBase + 3},
			}, sender)
			require.NoError(t, err)
		}
	})

	t.Run("intervening output cut and tampered W or cut refused", func(t *testing.T) {
		peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)
		sender := boundOperatorSender(t, peer)

		peer.settings.StaticRoutes = []StaticRoute{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
		}
		peer.configuredRecipeEpoch.Store(1)

		var deny atomic.Bool
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if deny.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		batchA := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false), "192.0.2.1")
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batchA, plugin.OperatorSender()))
		heldS := (*sent)[0].msgID

		deny.Store(true)
		offer1 := batchA
		offer1.SentOwnerMessage = heldS
		offer1.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1, ConfiguredKey: true}
		out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer1, sender)
		require.NoError(t, err)
		commit1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: out1.ReplayResult.Cut, HasCut: true,
				Digest: out1.ReplayResult.Digest, Candidate: out1.ReplayResult.Candidate,
			},
		}, sender)
		require.NoError(t, err)
		certW := commit1.ReplayResult.DenialReceipt
		cutW := commit1.ReplayResult.Cut
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
		}, sender)
		require.NoError(t, err)

		deny.Store(false)

		// Tampered W MAC byte MUST fail closed!
		tamperedW := certW[:len(certW)-1] + "0"
		if tamperedW == certW {
			tamperedW = certW[:len(certW)-1] + "1"
		}
		badOffer := batchA
		badOffer.ReplayControl = bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionOffer, TxID: 2, Cut: cutW, HasCut: true, DenialReceipt: tamperedW, ConfiguredKey: true,
		}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), badOffer, sender)
		require.ErrorIs(t, err, errReplayDenialCertInvalid)

		// Edited cut MUST fail closed!
		badCut := batchA
		badCut.ReplayControl = bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionOffer, TxID: 3, Cut: cutW + 1, HasCut: true, DenialReceipt: certW, ConfiguredKey: true,
		}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), badCut, sender)
		require.ErrorIs(t, err, errReplayCutMismatch)

		// Intervening same-key B announce + withdraw returning to absence moves outputCut and invalidates old W!
		batchB := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false), "192.0.2.2")
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batchB, plugin.OperatorSender()))
		require.NoError(t, api.WithdrawNLRIBatch(t.Context(), selector.All(), batchB, plugin.OperatorSender()))

		// Key is empty again, yet old W MUST be refused because outputCut advanced!
		staleOffer := batchA
		staleOffer.ReplayControl = bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionOffer, TxID: 4, Cut: cutW, HasCut: true, DenialReceipt: certW, ConfiguredKey: true,
		}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), staleOffer, sender)
		require.ErrorIs(t, err, errReplayCutMismatch)
	})

	t.Run("configured recipe removal revokes W restore", func(t *testing.T) {
		peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)
		sender := boundOperatorSender(t, peer)

		peer.settings.StaticRoutes = []StaticRoute{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
		}
		peer.configuredRecipeEpoch.Store(1)

		var deny atomic.Bool
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if deny.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false), "192.0.2.1")
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
		heldS := (*sent)[0].msgID

		deny.Store(true)
		offer1 := batch
		offer1.SentOwnerMessage = heldS
		offer1.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1, ConfiguredKey: true}
		out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer1, sender)
		require.NoError(t, err)
		commit1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: out1.ReplayResult.Cut, HasCut: true,
				Digest: out1.ReplayResult.Digest, Candidate: out1.ReplayResult.Candidate,
			},
		}, sender)
		require.NoError(t, err)
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
		}, sender)
		require.NoError(t, err)

		// Remove the configured static route while outputCut stays unchanged, then flip policy to permit.
		peer.settings.StaticRoutes = nil
		peer.configuredRecipeEpoch.Add(1)
		deny.Store(false)

		restoreOffer := batch
		restoreOffer.ReplayControl = bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionOffer, TxID: 2, Cut: commit1.ReplayResult.Cut, HasCut: true,
			DenialReceipt: commit1.ReplayResult.DenialReceipt, ConfiguredKey: true,
		}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), restoreOffer, sender)
		require.ErrorIs(t, err, errReplaySourceRevoked)
	})

	t.Run("renew via CurrentExportOffer, revocation, cancel/ack, and retired session", func(t *testing.T) {
		peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)
		sender := boundOperatorSender(t, peer)

		// Prepare a live received source peer for CurrentExportOffer renewal.
		srcSettings := NewPeerSettings(netip.MustParseAddr("10.0.0.9"), 65001, 65009, 0x0a000009)
		srcPeer := NewPeer(srcSettings)
		srcPeer.reactor = api.r
		srcPeer.state.Store(int32(PeerStateEstablished))
		srcPeer.forwardGeneration.Store(1)
		srcPeer.sourcePolicyEpoch.Store(1)
		srcCaps := []capability.Capability{capIPv4(), &capability.ASN4{ASN: 65001}}
		srcNeg := capability.Negotiate(srcCaps, srcCaps, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65009})
		srcPeer.negotiated.Store(NewNegotiatedCapabilities(srcNeg))
		srcPeer.setEncodingContexts(srcNeg)
		srcSession := srcPeer.newSession()
		srcPeer.session = srcSession
		srcPeer.refreshForwardFacts()
		api.r.peers[srcPeer.settings.PeerKey()] = srcPeer
		publishTestBusGraph(t, api.r)

		srcRelay := relaySourceForPeer(srcPeer, fwdContextIDWithASN4(srcPeer.recvContextID(), true), false)
		facts, err := newSourceReceiptFacts(&srcRelay, srcSession.connectionID)
		require.NoError(t, err)
		liveReceipt, err := sourceReceipts.issue(facts)
		require.NoError(t, err)
		defer liveReceipt.close()

		ab := attribute.NewBuilder()
		ab.SetOrigin(uint8(attribute.OriginIGP))
		ab.SetASPath([]uint32{65009})
		ab.SetNextHopAddr(netip.MustParseAddr("10.0.0.9"))
		attrBytes := ab.Build()

		pfx := ipv4PrefixNLRI(t, "203.0.113.0/24", 0, false)
		keyNLRI, _ := replayKeyNLRIBytes(pfx, false)

		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		// Winning role owner with CurrentExportOffer callback.
		ownerCtx, cancelOwner := context.WithCancel(t.Context())
		defer cancelOwner()
		var offerStatus atomic.Uint32
		offerStatus.Store(uint32(rpc.CurrentExportOfferOffered))

		rawOwner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("rs-exporter")), ownerCtx.Done(), ownerCtx.Done())
		require.NoError(t, err)
		rawOwner, err = rawOwner.WithConnection(func(_ context.Context, _ rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
			return nil, errors.New("unused")
		}, ownerCtx)
		require.NoError(t, err)
		exportOwner, err := rawOwner.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			st := rpc.CurrentExportOfferStatus(offerStatus.Load())
			out := &rpc.CurrentExportOfferOutput{
				Destination: in.Destination, DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
				TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
				Status: st,
			}
			if st == rpc.CurrentExportOfferOffered {
				out.Revision = 99
				out.Offer = &rpc.CurrentExportOfferPayload{
					SourceReceipt: liveReceipt.ID(),
					Route: rpc.StoredRoute{
						SourcePeer:         srcPeer.addrString,
						SourceOwner:        srcPeer.sourceOwner,
						SourceReceipt:      liveReceipt.ID(),
						SourceConnectionID: srcSession.connectionID,
						SourcePolicyEpoch:  1,
						Family:             family.IPv4Unicast.String(),
						NLRIHex:            hex.EncodeToString(keyNLRI),
						AttrHex:            hex.EncodeToString(attrBytes),
						NextHopHex:         "0a000009",
						MsgID:              77,
					},
				}
			}
			return out, nil
		})
		require.NoError(t, err)

		api.r.exportOfferOwnerSeam = func(_ *Peer, excluded string) (plugin.SelectedOwner, error) {
			if excluded == "rs-exporter" {
				return plugin.SelectedOwner{}, errors.New("excluded")
			}
			return exportOwner, nil
		}

		// 1. renew(T=1) -> Prepared -> cancel(T=1) -> commit(T=1) refused.
		renew1 := bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionRenew, TxID: 1, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
			},
		}
		out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew1, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhasePrepared, out1.ReplayResult.Phase)
		require.True(t, out1.ReplayResult.Restored)

		cancelOut, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCancel, TxID: 1},
		}, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhaseCancelled, cancelOut.ReplayResult.Phase)

		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: out1.ReplayResult.Cut, HasCut: true,
				Digest: out1.ReplayResult.Digest, Candidate: out1.ReplayResult.Candidate,
			},
		}, sender)
		require.ErrorIs(t, err, errReplayTxUnknown)

		// 2. Absent role -> renew(T=2) returns Canceled, no write!
		offerStatus.Store(uint32(rpc.CurrentExportOfferAbsent))
		renew2 := renew1
		renew2.ReplayControl.TxID = 2
		out2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew2, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhaseCancelled, out2.ReplayResult.Phase)

		// 3. Offered -> commit(T=3) restores once -> cancel(T=3) linearizes to Committed -> ack(T=3).
		offerStatus.Store(uint32(rpc.CurrentExportOfferOffered))
		renew3 := renew1
		renew3.ReplayControl.TxID = 3
		out3, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew3, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhasePrepared, out3.ReplayResult.Phase)

		commit3, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 3, Cut: out3.ReplayResult.Cut, HasCut: true,
				Digest: out3.ReplayResult.Digest, Candidate: out3.ReplayResult.Candidate,
			},
		}, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhaseCommitted, commit3.ReplayResult.Phase)
		require.True(t, commit3.ReplayResult.Restored)
		require.Len(t, *sent, 1)
		require.Equal(t, bgptypes.ReplayTransitionPolicyRestored, (*sent)[0].transition)

		// cancel after commit returns Committed (linearized!).
		cancelAfterCommit, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCancel, TxID: 3},
		}, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhaseCommitted, cancelAfterCommit.ReplayResult.Phase)
		require.Equal(t, commit3.ReplayResult.FinalMessageID, cancelAfterCommit.ReplayResult.FinalMessageID)

		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 3},
		}, sender)
		require.NoError(t, err)

		// 4. Revoked exporter enrollment between renew(T=4) and commit(T=4) fails closed!
		// Withdraw 203.0.113.0/24 so slot is absent again.
		require.NoError(t, api.WithdrawNLRIBatch(t.Context(), selector.Addr(peer.settings.Address), singleRouteBatch(family.IPv4Unicast, pfx, "10.0.0.9"), plugin.OperatorSender()))
		renew4 := renew1
		renew4.ReplayControl.TxID = 4
		out4, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew4, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhasePrepared, out4.ReplayResult.Phase)

		cancelOwner() // Exporter process dies before commit!
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 4, Cut: out4.ReplayResult.Cut, HasCut: true,
				Digest: out4.ReplayResult.Digest, Candidate: out4.ReplayResult.Candidate,
			},
		}, sender)
		require.ErrorIs(t, err, errReplaySourceRevoked)

		// 5. Retired session returns rpc.ErrTargetSessionRetired with NO ReplayResult (AC-14)!
		session.seal()
		retiredOut, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 4},
		}, sender)
		require.ErrorIs(t, err, rpc.ErrTargetSessionRetired)
		if retiredOut != nil {
			require.Nil(t, retiredOut.ReplayResult)
		}
	})
}

// TestOwnerExcludedReofferUsesCurrentExportInput verifies auxiliary bound
// command metadata through the actual export gate for fresh, stale without
// opted rail, opted-only stale, whole-chain stale (policy changed), and denial.
func TestOwnerExcludedReofferUsesCurrentExportInput(t *testing.T) {
	peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
	peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer.refreshForwardFacts()
	session := peer.currentSession()
	sent := captureReplaySentEvents(session)
	sender := boundOperatorSender(t, peer)

	// Install held route (sent view carries MED=200 while original pre-policy input carries MED=100).
	pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
	sentAttrs := attribute.NewBuilder()
	sentAttrs.SetOrigin(uint8(attribute.OriginIGP))
	sentAttrs.SetMED(200)
	baseBatch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{pfx},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
		Attrs:   sentAttrs,
	}
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), baseBatch, plugin.OperatorSender()))
	require.Len(t, *sent, 1)
	heldS := (*sent)[0].msgID

	// Original pre-policy attribute block (ORIGIN=IGP, AS_PATH=[65001], NEXT_HOP=192.0.2.1, MED=100).
	origBuilder := attribute.NewBuilder()
	origBuilder.SetOrigin(uint8(attribute.OriginIGP))
	origBuilder.SetASPath([]uint32{peer.settings.LocalAS})
	origBuilder.SetNextHopAddr(netip.MustParseAddr("192.0.2.1"))
	origBuilder.SetMED(100)
	origAttrs := origBuilder.Build()

	var (
		lastSeenMED uint32
		deny        bool
	)
	baseTransport := &answerTransport{
		reads: []string{rpc.FilterFieldRaw},
		sets:  []string{"med"},
		answer: func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if med, ok := decodeMEDValue(input.Raw); ok {
				lastSeenMED = med
			}
			if deny {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			// Add +10 to the MED it actually read so we can distinguish original input (100->110)
			// vs sent view (200->210) vs double application!
			return answerSet("med", strconv.FormatUint(uint64(lastSeenMED+10), 10))
		},
	}
	transport := &readvertiseAnswerTransport{answerTransport: baseTransport}
	api.r.filterTransportSeam = transport
	api.r.orderedEgressSteps = buildOrderedEgressSteps()
	peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
	peer.refreshForwardFacts()

	makeOffer := func(txID uint64, stale uint8) bgptypes.NLRIBatch {
		b := baseBatch
		b.Replay = bgptypes.ReplayRefresh
		b.Stale = stale
		b.SentOwnerMessage = heldS
		b.PrePolicy = wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailAnnounce,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         origAttrs,
		}
		b.ReplayControl = bgptypes.ReplayControl{
			Action:     bgptypes.ReplayActionOffer,
			TxID:       txID,
			StaleLevel: stale,
		}
		return b
	}

	// 1. Fresh (stale=0): runs export policy ONCE over original pre-policy input (MED=100 -> 110).
	transport.optIn = false
	deny = false
	outFresh, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), makeOffer(1, 0), sender)
	require.NoError(t, err)
	require.Equal(t, uint32(100), lastSeenMED, "fresh reoffer must evaluate original pre-policy input")
	gotMED, ok := decodeMEDValue(outFresh.ReplayResult.Candidate)
	require.True(t, ok)
	require.Equal(t, uint32(110), gotMED, "must apply policy once, not double-apply")
	_, _ = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
	}, sender)

	// 2. Stale without opted rail (stale=1, optIn=false): runs full export ONCE over original input (MED=100 -> 110).
	lastSeenMED = 0
	outStaleNoOpt, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), makeOffer(2, 1), sender)
	require.NoError(t, err)
	require.Equal(t, uint32(100), lastSeenMED, "stale without opted rail must evaluate original input")
	gotMED, ok = decodeMEDValue(outStaleNoOpt.ReplayResult.Candidate)
	require.True(t, ok)
	require.Equal(t, uint32(110), gotMED)
	_, _ = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 2},
	}, sender)

	// 3. Stale with opted-only rail (stale=1, optIn=true, unchanged policy): evaluates sent view (MED=200 -> 210).
	transport.optIn = true
	lastSeenMED = 0
	outOptedOnly, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), makeOffer(3, 1), sender)
	require.NoError(t, err)
	require.Equal(t, uint32(200), lastSeenMED, "opted-only stale rail must evaluate sent view")
	gotMED, ok = decodeMEDValue(outOptedOnly.ReplayResult.Candidate)
	require.True(t, ok)
	require.Equal(t, uint32(210), gotMED)
	_, _ = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 3},
	}, sender)

	// 4. Whole-chain stale (policy changed -> judgeAll=true): evaluates original pre-policy input (MED=100)!
	peer.mu.Lock()
	peer.noteExportPolicyChangeLocked()
	peer.mu.Unlock()
	peer.refreshForwardFacts()
	lastSeenMED = 0
	outWholeChain, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), makeOffer(4, 1), sender)
	require.NoError(t, err)
	require.Equal(t, uint32(100), lastSeenMED, "whole-chain stale (policy changed) must evaluate original pre-policy input")
	require.False(t, outWholeChain.ReplayResult.Denied)
	_, _ = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 4},
	}, sender)

	// 5. Denial case: distinguishes policy denial from permit.
	deny = true
	outDeny, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), makeOffer(5, 0), sender)
	require.NoError(t, err)
	require.Equal(t, rpc.ReplayPhasePrepared, outDeny.ReplayResult.Phase)
	require.True(t, outDeny.ReplayResult.Denied)
	require.False(t, bodyIsReachable(outDeny.ReplayResult.Candidate), "denied offer must stage a bare withdrawal")
}

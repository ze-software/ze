// Design: docs/architecture/api/process-protocol.md -- replay transaction validation, session token binding, withholding, GR leases, concurrency, canonical keys, incarnation floors, and stale-rail restores.
package reactor

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func setupReplayPeerWithRotatedToken(t *testing.T, addPathIPv4 bool, fams ...family.Family) (*Peer, *reactorAPIAdapter, plugin.Sender) {
	t.Helper()
	peer, _ := newInitialSyncPeer(t, true, fams...)
	caps := make([]capability.Capability, 0, len(fams)+2)
	for _, fam := range fams {
		caps = append(caps, &capability.Multiprotocol{
			AFI:  capability.AFI(fam.AFI),
			SAFI: capability.SAFI(fam.SAFI),
		})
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

	// Rotate initialReplay just as enterEstablished does on a real session so
	// session.initialReplay.Load() != session.connectionID.
	peer.takeInitialReplayReceipt()
	require.NotEqual(t, peer.currentSession().connectionID, peer.currentSession().initialReplay.Load())

	addTestPeerBusGrant(peer.settings, sendUpdateOnly("bgp-rib"))
	api := newSendPermissionReactor(t, peer)
	api.r.recentUpdates = newRecentUpdateCache(1024)
	api.r.attrModHandlers = attrModHandlersWithDefaults()
	peer.session.egressGatePeer = peer
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.refreshForwardFacts()

	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, peer.currentSession().initialReplay.Load())
	require.NoError(t, err)
	return peer, api, sender
}

func setupReplaySourcePeer(t *testing.T, api *reactorAPIAdapter, addr string, asn uint32, id uint32) (*Peer, *Session, *liveSourceReceipt) {
	t.Helper()
	srcSettings := NewPeerSettings(netip.MustParseAddr(addr), 65001, asn, id)
	srcPeer := NewPeer(srcSettings)
	srcPeer.reactor = api.r
	srcPeer.state.Store(int32(PeerStateEstablished))
	srcPeer.forwardGeneration.Store(1)
	srcPeer.sourcePolicyEpoch.Store(1)
	srcCaps := []capability.Capability{capIPv4(), &capability.ASN4{ASN: 65001}}
	srcNeg := capability.Negotiate(srcCaps, srcCaps, capability.PeerIdentity{LocalASN: 65001, PeerASN: asn})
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
	t.Cleanup(liveReceipt.close)
	return srcPeer, srcSession, liveReceipt
}

func requireValidReplayResult(t *testing.T, peer *Peer, out *rpc.UpdateRouteOutput, wantPhase rpc.ReplayPhase) *rpc.ReplayResult {
	t.Helper()
	require.NotNil(t, out)
	require.NoError(t, out.Validate(), "UpdateRouteOutput.Validate must accept every engine ReplayResult")
	require.NotNil(t, out.ReplayResult)
	require.Equal(t, wantPhase, out.ReplayResult.Phase)
	require.Equal(t, peer.addrString, out.ReplayResult.Destination)
	require.Equal(t, peer.currentSession().initialReplay.Load(), out.ReplayResult.DestinationSession)
	require.NotEmpty(t, out.ReplayResult.Digest)
	return out.ReplayResult
}

// TestReplayResultValidationAcrossAllPhasesAndControls proves B1 and B2: every
// ReplayResult returned by offer, commit, renew, status, cancel, and ack carries
// Destination, DestinationSession (session.initialReplay.Load(), not connectionID),
// Cut, and a valid hex Digest and passes UpdateRouteOutput.Validate().
//
// VALIDATES: B1 and B2 across every replay control verb and lifecycle phase,
// including rotated initialReplay != connectionID, canceled slots that were
// previously prepared with Denied/Restored outcome, and continued-denial commits.
// PREVENTS: opUpdateRoute rejecting valid replay transitions in output.Validate()
// or beginAdjOut rejecting commits because connectionID != initialReplay.
func TestReplayResultValidationAcrossAllPhasesAndControls(t *testing.T) {
	peer, api, sender := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
	session := peer.currentSession()
	sent := captureReplaySentEvents(session)

	// B2: a sender bound to physical connectionID instead of initialReplay MUST be rejected.
	staleSender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, session.connectionID)
	require.NoError(t, err)
	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 1},
	}, staleSender)
	require.ErrorIs(t, err, rpc.ErrTargetSessionRetired)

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

	// 1. status & cancel on unknown txID -> valid Cancelled ReplayResult.
	out, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 1},
	}, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, out, rpc.ReplayPhaseCancelled)

	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCancel, TxID: 2},
	}, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, out, rpc.ReplayPhaseCancelled)

	// Install held route.
	pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
	batch := singleRouteBatch(family.IPv4Unicast, pfx, "192.0.2.1")
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
	require.Len(t, *sent, 1)
	heldS := (*sent)[0].msgID

	// 2. offer with mismatched SentOwnerMessage -> valid Cancelled ReplayResult.
	mismatch := batch
	mismatch.SentOwnerMessage = heldS + 999
	mismatch.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 3, ConfiguredKey: true}
	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), mismatch, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, out, rpc.ReplayPhaseCancelled)

	// 3. offer(deny) -> Prepared -> status(Prepared) -> cancel(Prepared) -> status(Cancelled) must all validate!
	deny.Store(true)
	offerDeny := batch
	offerDeny.SentOwnerMessage = heldS
	offerDeny.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 4, ConfiguredKey: true}
	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerDeny, sender)
	require.NoError(t, err)
	prep := requireValidReplayResult(t, peer, out, rpc.ReplayPhasePrepared)
	require.True(t, prep.Denied)

	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 4},
	}, sender)
	require.NoError(t, err)
	statusPrep := requireValidReplayResult(t, peer, out, rpc.ReplayPhasePrepared)
	require.True(t, statusPrep.StatusOnly)
	require.Nil(t, statusPrep.Candidate)

	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCancel, TxID: 4},
	}, sender)
	require.NoError(t, err)
	cancelPrep := requireValidReplayResult(t, peer, out, rpc.ReplayPhaseCancelled)
	require.False(t, cancelPrep.Denied)

	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 4},
	}, sender)
	require.NoError(t, err)
	statusCancelled := requireValidReplayResult(t, peer, out, rpc.ReplayPhaseCancelled)
	require.False(t, statusCancelled.Denied)

	// 4. S -> W commit with rotated initialReplay -> valid Committed denial + valid ack.
	offerDeny.ReplayControl.TxID = 5
	out, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerDeny, sender)
	require.NoError(t, err)
	prep5 := requireValidReplayResult(t, peer, out, rpc.ReplayPhasePrepared)

	commit5, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 5, Cut: prep5.Cut, HasCut: true,
			Digest: prep5.Digest, Candidate: prep5.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	res5 := requireValidReplayResult(t, peer, commit5, rpc.ReplayPhaseCommitted)
	require.True(t, res5.Denied)
	require.NotEmpty(t, res5.DenialReceipt)

	ack5, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 5},
	}, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, ack5, rpc.ReplayPhaseCancelled)

	// 5. Continued denial W -> W immediate commit MUST carry valid Digest and pass Validate().
	offerW := batch
	offerW.ReplayControl = bgptypes.ReplayControl{
		Action: bgptypes.ReplayActionOffer, TxID: 6, Cut: res5.Cut, HasCut: true,
		DenialReceipt: res5.DenialReceipt, ConfiguredKey: true,
	}
	out6, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerW, sender)
	require.NoError(t, err)
	res6 := requireValidReplayResult(t, peer, out6, rpc.ReplayPhaseCommitted)
	require.True(t, res6.Denied)
	require.Zero(t, res6.FinalMessageID)
	require.NotEmpty(t, res6.DenialReceipt)

	ack6, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 6},
	}, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, ack6, rpc.ReplayPhaseCancelled)

	// 6. Configured renew under continued denial -> immediate Committed denial must pass Validate().
	keyNLRI, _ := replayKeyNLRIBytes(pfx, false)
	renewDeny := bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionRenew, TxID: 7, ConfiguredKey: true,
			Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
		},
	}
	out7, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renewDeny, sender)
	require.NoError(t, err)
	res7 := requireValidReplayResult(t, peer, out7, rpc.ReplayPhaseCommitted)
	require.True(t, res7.Denied)
	require.Zero(t, res7.FinalMessageID)

	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 7},
	}, sender)
	require.NoError(t, err)

	// 7. W -> S2 restore commit under rotated initialReplay -> valid Committed restore.
	deny.Store(false)
	offerRestore := batch
	offerRestore.ReplayControl = bgptypes.ReplayControl{
		Action: bgptypes.ReplayActionOffer, TxID: 8, Cut: res6.Cut, HasCut: true,
		DenialReceipt: res6.DenialReceipt, ConfiguredKey: true,
	}
	out8, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerRestore, sender)
	require.NoError(t, err)
	prep8 := requireValidReplayResult(t, peer, out8, rpc.ReplayPhasePrepared)
	require.True(t, prep8.Restored)

	commit8, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 8, Cut: prep8.Cut, HasCut: true,
			Digest: prep8.Digest, Candidate: prep8.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	res8 := requireValidReplayResult(t, peer, commit8, rpc.ReplayPhaseCommitted)
	require.True(t, res8.Restored)
	require.NotZero(t, res8.FinalMessageID)

	// 8. CurrentExportOffer renew receives initialReplay (not connectionID) in DestinationSession.
	var observedOfferSession uint64
	ownerCtx, cancelOwner := context.WithCancel(t.Context())
	defer cancelOwner()
	rawOwner, err := plugin.NewSelectedOwner(plugin.ProcessSender("rs-exporter"), ownerCtx.Done(), ownerCtx.Done())
	require.NoError(t, err)
	rawOwner, err = rawOwner.WithConnection(func(_ context.Context, _ rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
		return nil, errors.New("unused")
	}, ownerCtx)
	require.NoError(t, err)
	exportOwner, err := rawOwner.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
		observedOfferSession = in.DestinationSession
		return &rpc.CurrentExportOfferOutput{
			Destination: in.Destination, DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
			TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
			Status: rpc.CurrentExportOfferAbsent,
		}, nil
	})
	require.NoError(t, err)
	api.r.exportOfferOwnerSeam = func(_ *Peer, _ string) (plugin.SelectedOwner, error) { return exportOwner, nil }

	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 8},
	}, sender)
	require.NoError(t, err)

	renewAbsent, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionRenew, TxID: 9, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
		},
	}, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, renewAbsent, rpc.ReplayPhaseCancelled)
	require.Equal(t, session.initialReplay.Load(), observedOfferSession)
}

// TestReplayCommitWithheldDoesNotMarkCommitted proves B3: when writeRawUpdateBody
// withholds a candidate without returning a transport error, handleReplayCommit
// must not transition the slot to Committed, mint a denial receipt, or report
// Announced/Withdrawn counts.
//
// VALIDATES: B3 withheld commit returns errReplayWriteWithheld, cancels the slot,
// emits no TCP UPDATE, leaves Announced/Withdrawn at zero, and unblocks subsequent
// transactions.
// PREVENTS: falsely reporting Committed with a stale FinalMessageID when the
// destination writer suppressed the UPDATE.
func TestReplayCommitWithheldDoesNotMarkCommitted(t *testing.T) {
	peer, api, sender := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
	session := peer.currentSession()
	sent := captureReplaySentEvents(session)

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

	// Announce -> S -> deny -> commit(S->W) -> ack.
	pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
	batch := singleRouteBatch(family.IPv4Unicast, pfx, "192.0.2.1")
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
	heldS := (*sent)[0].msgID

	deny.Store(true)
	offerDeny := batch
	offerDeny.SentOwnerMessage = heldS
	offerDeny.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1, ConfiguredKey: true}
	out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerDeny, sender)
	require.NoError(t, err)
	prep1 := requireValidReplayResult(t, peer, out1, rpc.ReplayPhasePrepared)

	commit1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prep1.Cut, HasCut: true,
			Digest: prep1.Digest, Candidate: prep1.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	res1 := requireValidReplayResult(t, peer, commit1, rpc.ReplayPhaseCommitted)
	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
	}, sender)
	require.NoError(t, err)

	// Permit and prepare W->S2 restore.
	deny.Store(false)
	offerRestore := batch
	offerRestore.ReplayControl = bgptypes.ReplayControl{
		Action: bgptypes.ReplayActionOffer, TxID: 2, Cut: res1.Cut, HasCut: true,
		DenialReceipt: res1.DenialReceipt, ConfiguredKey: true,
	}
	out2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerRestore, sender)
	require.NoError(t, err)
	prep2 := requireValidReplayResult(t, peer, out2, rpc.ReplayPhasePrepared)
	sentBefore := len(*sent)

	// Force writeUpdateBody to withhold announcements via egressFinalAccepts
	// without failing the session or changing exportGeneration.
	session.egressFinalAccepts = func(filterapi.ExportKind) bool { return false }

	commit2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 2, Cut: prep2.Cut, HasCut: true,
			Digest: prep2.Digest, Candidate: prep2.Candidate,
		},
	}, sender)
	require.ErrorIs(t, err, errReplayWriteWithheld)
	require.Len(t, *sent, sentBefore, "withheld commit must emit nothing on TCP")
	if commit2 != nil {
		require.Nil(t, commit2.ReplayResult)
		require.Zero(t, commit2.Announced)
		require.Zero(t, commit2.Withdrawn)
	}

	// Reconciling status(2) must show Cancelled (never Committed or stale FinalMessageID).
	status2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 2},
	}, sender)
	require.NoError(t, err)
	resStatus := requireValidReplayResult(t, peer, status2, rpc.ReplayPhaseCancelled)
	require.Zero(t, resStatus.FinalMessageID)
	require.Empty(t, resStatus.DenialReceipt)
	require.False(t, resStatus.Denied)
	require.False(t, resStatus.Restored)

	// Restore egressFinalAccepts and confirm caller can immediately prepare tx 3 without conflict.
	session.egressFinalAccepts = nil
	offerRestore.ReplayControl.TxID = 3
	out3, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerRestore, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, out3, rpc.ReplayPhasePrepared)
}

// TestReplayCommitRenewGRLeasedSourceVerifiesRenewOwner proves B4: when a renewed
// received source is held alive only by a Graceful Restart retention lease on the
// exporting role process (slot.renewOwner), handleReplayCommit verifies the source
// against slot.renewOwner rather than the separate callerOwner.
//
// VALIDATES: B4 renew+commit succeeds when srcPeer has ended live delivery under
// GR and exportOwner (not callerOwner) holds the active retention lease.
// PREVENTS: falsely revoking valid GR-leased renewals at commit time.
func TestReplayCommitRenewGRLeasedSourceVerifiesRenewOwner(t *testing.T) {
	peer, api, _ := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
	session := peer.currentSession()
	sent := captureReplaySentEvents(session)

	srcPeer, srcSession, liveReceipt := setupReplaySourcePeer(t, api, "10.0.0.19", 65019, 0x0a000013)

	// Separate caller process ("bgp-rib") with NO GR lease on srcPeer.
	callerCtx, cancelCaller := context.WithCancel(t.Context())
	defer cancelCaller()
	callerOwner, err := plugin.NewSelectedOwner(plugin.ProcessSender("bgp-rib"), callerCtx.Done(), callerCtx.Done())
	require.NoError(t, err)
	ctx := plugin.WithOriginProducerContext(callerCtx, callerOwner, nil)
	callerSender, err := plugin.ProcessSender("bgp-rib").WithDestination(peer.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)

	// Separate exporting role process ("rs-exporter") that HOLDS the GR retention lease.
	exportCtx, cancelExport := context.WithCancel(t.Context())
	defer cancelExport()
	rawExport, err := plugin.NewSelectedOwner(plugin.ProcessSender("rs-exporter"), exportCtx.Done(), exportCtx.Done())
	require.NoError(t, err)
	rawExport, err = rawExport.WithConnection(func(_ context.Context, _ rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
		return nil, errors.New("unused")
	}, exportCtx)
	require.NoError(t, err)

	ab := attribute.NewBuilder()
	ab.SetOrigin(uint8(attribute.OriginIGP))
	ab.SetASPath([]uint32{65019})
	ab.SetNextHopAddr(netip.MustParseAddr("10.0.0.19"))
	attrBytes := ab.Build()
	pfx := ipv4PrefixNLRI(t, "203.0.113.0/24", 0, false)
	keyNLRI, _ := replayKeyNLRIBytes(pfx, false)

	exportOwner, err := rawExport.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
		return &rpc.CurrentExportOfferOutput{
			Destination: in.Destination, DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
			TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
			Status:   rpc.CurrentExportOfferOffered,
			Revision: 17,
			Offer: &rpc.CurrentExportOfferPayload{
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
					NextHopHex:         "0a000013",
					MsgID:              88,
				},
			},
		}, nil
	})
	require.NoError(t, err)

	// Acquire GR retention lease on exportOwner, then close srcPeer's live session.
	lease, err := sourceReceipts.acquire(liveReceipt.ID(), exportOwner)
	require.NoError(t, err)
	require.NoError(t, lease.retain())
	t.Cleanup(func() { require.NoError(t, lease.revoke(t.Context())) })

	srcPeer.state.Store(int32(PeerStateStopped))
	liveReceipt.close()
	require.False(t, forwardSourceCurrent(srcPeer, srcPeer.forwardGeneration.Load()))

	// Confirm callerOwner itself would fail verifyLiveSource while exportOwner succeeds.
	require.Error(t, sourceReceipts.verifyLiveSource(liveReceipt.ID(), srcPeer.sourceOwner, srcSession.connectionID, 1, callerOwner))
	require.NoError(t, sourceReceipts.verifyLiveSource(liveReceipt.ID(), srcPeer.sourceOwner, srcSession.connectionID, 1, exportOwner))

	exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}, peer)
	api.r.exportOfferOwnerSeam = func(_ *Peer, _ string) (plugin.SelectedOwner, error) { return exportOwner, nil }

	renewOut, err := api.AnnounceNLRIBatchResult(ctx, selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionRenew, TxID: 1, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
		},
	}, callerSender)
	require.NoError(t, err)
	prep := requireValidReplayResult(t, peer, renewOut, rpc.ReplayPhasePrepared)
	require.True(t, prep.Restored)

	commitOut, err := api.AnnounceNLRIBatchResult(ctx, selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prep.Cut, HasCut: true,
			Digest: prep.Digest, Candidate: prep.Candidate,
		},
	}, callerSender)
	require.NoError(t, err)
	committed := requireValidReplayResult(t, peer, commitOut, rpc.ReplayPhaseCommitted)
	require.True(t, committed.Restored)
	require.NotZero(t, committed.FinalMessageID)
	require.Len(t, *sent, 1)
	require.Equal(t, bgptypes.ReplayTransitionPolicyRestored, (*sent)[0].transition)

	adjKey, err := session.adjOutKeyFor(family.IPv4Unicast, keyNLRI, false, false)
	require.NoError(t, err)
	peer.adjOut.mu.Lock()
	entry := peer.adjOut.routes[adjKey]
	peer.adjOut.mu.Unlock()
	require.NotNil(t, entry)
	require.Equal(t, srcPeer, entry.owner.source)
}

// TestReplayOfferAndRenewLockReleaseRaces proves B5: handleReplayRenew checks
// findSlot in Step 1 for already-settled slots, and both handleReplayOffer Step 4
// and finishRenewPrepare re-check consumedFloor, findSlot, and hasUnresolvedOther
// after re-acquiring writeMu.
//
// VALIDATES: B5 idempotent renew on settled slots and refusal/preservation when
// ack, cancel, or another unresolved tx lands during the unlocked policy/RPC window.
// PREVENTS: clobbering committed/canceled slots or leaking a second unresolved tx
// per caller across writeMu release boundaries.
func TestReplayOfferAndRenewLockReleaseRaces(t *testing.T) {
	t.Run("renew Step 1 idempotent on committed and canceled slots", func(t *testing.T) {
		peer, api, sender := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
		peer.settings.StaticRoutes = []StaticRoute{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
		}
		peer.configuredRecipeEpoch.Store(1)
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
		keyNLRI, _ := replayKeyNLRIBytes(pfx, false)

		// Prepare and commit renew(T=1).
		renew1 := bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionRenew, TxID: 1, ConfiguredKey: true,
				Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
			},
		}
		out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew1, sender)
		require.NoError(t, err)
		prep1 := requireValidReplayResult(t, peer, out1, rpc.ReplayPhasePrepared)

		commit1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prep1.Cut, HasCut: true,
				Digest: prep1.Digest, Candidate: prep1.Candidate,
			},
		}, sender)
		require.NoError(t, err)
		res1 := requireValidReplayResult(t, peer, commit1, rpc.ReplayPhaseCommitted)

		// Repeating renew(T=1) even after removing recipe must return Committed from Step 1!
		peer.settings.StaticRoutes = nil
		repeat1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew1, sender)
		require.NoError(t, err)
		repRes := requireValidReplayResult(t, peer, repeat1, rpc.ReplayPhaseCommitted)
		require.Equal(t, res1.FinalMessageID, repRes.FinalMessageID)
		require.Equal(t, res1.Digest, repRes.Digest)

		// Ack T=1, then run renew(T=2) with absent configured recipe -> Cancelled.
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
		}, sender)
		require.NoError(t, err)

		renew2 := renew1
		renew2.ReplayControl.TxID = 2
		out2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew2, sender)
		require.NoError(t, err)
		res2 := requireValidReplayResult(t, peer, out2, rpc.ReplayPhaseCancelled)

		// Restore recipe, then repeat renew(T=2): Step 1 must return existing Cancelled!
		peer.settings.StaticRoutes = []StaticRoute{
			{Prefix: netip.MustParsePrefix("192.0.2.0/24"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
		}
		repeat2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), renew2, sender)
		require.NoError(t, err)
		repRes2 := requireValidReplayResult(t, peer, repeat2, rpc.ReplayPhaseCancelled)
		require.Equal(t, res2.Digest, repRes2.Digest)
	})

	t.Run("offer Step 4 re-checks consumedFloor, findSlot, and hasUnresolvedOther", func(t *testing.T) {
		peer, api, sender := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)

		var onFilter func()
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if onFilter != nil {
				fn := onFilter
				onFilter = nil
				fn()
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
		batch := singleRouteBatch(family.IPv4Unicast, pfx, "192.0.2.1")
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
		heldS := (*sent)[0].msgID

		// Case A: ack(10) runs while writeMu is released in Step 3 -> Step 4 refuses errReplayTxStale.
		onFilter = func() {
			_, ackErr := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 10},
			}, sender)
			require.NoError(t, ackErr)
		}
		offer10 := batch
		offer10.SentOwnerMessage = heldS
		offer10.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 10}
		_, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer10, sender)
		require.ErrorIs(t, err, errReplayTxStale)

		// Case B: another unresolved tx (12) is prepared while writeMu is released -> Step 4 refuses errReplayTxConflict.
		onFilter = func() {
			offer12 := batch
			offer12.SentOwnerMessage = heldS
			offer12.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 12}
			out12, prepErr := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer12, sender)
			require.NoError(t, prepErr)
			requireValidReplayResult(t, peer, out12, rpc.ReplayPhasePrepared)
		}
		offer11 := batch
		offer11.SentOwnerMessage = heldS
		offer11.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 11}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer11, sender)
		require.ErrorIs(t, err, errReplayTxConflict)

		// Clean up tx 12.
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 12},
		}, sender)
		require.NoError(t, err)

		// Case C: tx 13 is marked Cancelled while writeMu is released -> Step 4 returns Cancelled without clobbering.
		onFilter = func() {
			session.holdWrites()
			cut, _ := peer.adjOut.currentOutputCut(session)
			slot, allocErr := session.replayRegister.allocSlot("local", plugin.SelectedOwner{}, 13)
			require.NoError(t, allocErr)
			slot.markCancelled(session.initialReplay.Load(), peer.sourceOwner, cut)
			session.releaseWrites()
		}
		offer13 := batch
		offer13.SentOwnerMessage = heldS
		offer13.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 13}
		out13, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer13, sender)
		require.NoError(t, err)
		requireValidReplayResult(t, peer, out13, rpc.ReplayPhaseCancelled)
	})

	t.Run("finishRenewPrepare re-checks consumedFloor and hasUnresolvedOther", func(t *testing.T) {
		peer, api, sender := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
		srcPeer, srcSession, liveReceipt := setupReplaySourcePeer(t, api, "10.0.0.21", 65021, 0x0a000015)

		ab := attribute.NewBuilder()
		ab.SetOrigin(uint8(attribute.OriginIGP))
		ab.SetASPath([]uint32{65021})
		ab.SetNextHopAddr(netip.MustParseAddr("10.0.0.21"))
		attrBytes := ab.Build()
		pfx := ipv4PrefixNLRI(t, "203.0.113.0/24", 0, false)
		keyNLRI, _ := replayKeyNLRIBytes(pfx, false)

		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		var onOffer func()
		ownerCtx, cancelOwner := context.WithCancel(t.Context())
		defer cancelOwner()
		rawOwner, err := plugin.NewSelectedOwner(plugin.ProcessSender("rs-exporter"), ownerCtx.Done(), ownerCtx.Done())
		require.NoError(t, err)
		rawOwner, err = rawOwner.WithConnection(func(_ context.Context, _ rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
			return nil, errors.New("unused")
		}, ownerCtx)
		require.NoError(t, err)
		exportOwner, err := rawOwner.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			if onOffer != nil {
				fn := onOffer
				onOffer = nil
				fn()
			}
			return &rpc.CurrentExportOfferOutput{
				Destination: in.Destination, DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
				TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
				Status:   rpc.CurrentExportOfferOffered,
				Revision: 1,
				Offer: &rpc.CurrentExportOfferPayload{
					SourceReceipt: liveReceipt.ID(),
					Route: rpc.StoredRoute{
						SourcePeer: srcPeer.addrString, SourceOwner: srcPeer.sourceOwner,
						SourceReceipt: liveReceipt.ID(), SourceConnectionID: srcSession.connectionID,
						SourcePolicyEpoch: 1, Family: family.IPv4Unicast.String(),
						NLRIHex: hex.EncodeToString(keyNLRI), AttrHex: hex.EncodeToString(attrBytes),
						NextHopHex: "0a000015", MsgID: 44,
					},
				},
			}, nil
		})
		require.NoError(t, err)
		api.r.exportOfferOwnerSeam = func(_ *Peer, _ string) (plugin.SelectedOwner, error) { return exportOwner, nil }

		// Case A: ack(20) runs during CurrentExportOffer RPC -> finishRenewPrepare returns errReplayTxStale.
		onOffer = func() {
			_, ackErr := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 20},
			}, sender)
			require.NoError(t, ackErr)
		}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionRenew, TxID: 20, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
			},
		}, sender)
		require.ErrorIs(t, err, errReplayTxStale)

		// Case B: another tx (22) is prepared during CurrentExportOffer RPC -> finishRenewPrepare returns errReplayTxConflict.
		onOffer = func() {
			out22, prepErr := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{
					Action: bgptypes.ReplayActionRenew, TxID: 22, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
				},
			}, sender)
			require.NoError(t, prepErr)
			requireValidReplayResult(t, peer, out22, rpc.ReplayPhasePrepared)
		}
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionRenew, TxID: 21, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: keyNLRI,
			},
		}, sender)
		require.ErrorIs(t, err, errReplayTxConflict)
	})
}

// TestReplayAdjOutKeyAndLabeledWithdrawal proves Issue #1: adjOutKeyFor delegates
// to fwdPathKeyFor / nlrisplit.GetPrefixKey (preserving path.length even in the
// overflow branch) and synthesizeSingleKeyWithdrawal produces RFC 8277 Section 2.4
// 0x800000 compatibility withdrawals for labeled families.
//
// VALIDATES: Issue #1 overflow FlowSpec keys match fwdPathKeyFor; labeled SAFI 4
// announcements and withdrawals produce identical adjOutKey values and valid
// 0x800000 MP_UNREACH_NLRI withdrawals across offer -> commit -> restore.
// PREVENTS: adjOut lookup misses for large FlowSpec or labeled NLRIs and corrupt
// labeled withdrawals carrying announcement label stacks instead of 0x800000.
func TestReplayAdjOutKeyAndLabeledWithdrawal(t *testing.T) {
	t.Run("overflow FlowSpec key matches fwdPathKeyFor with length set", func(t *testing.T) {
		peer, _, _ := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
		session := peer.currentSession()

		// Build a 40-byte FlowSpec NLRI (> fwdPathNLRIMax=33) so it takes the overflow path.
		payload := bytes.Repeat([]byte{0x03, 0x81, 0x06}, 14) // 42 bytes
		rawFlowSpec := append([]byte{byte(len(payload))}, payload...)

		flowSpecFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
		var want fwdPathKey
		var scratch [nlrisplit.PrefixKeyScratchSize]byte
		require.NoError(t, fwdPathKeyFor(&want, flowSpecFam, 0, rawFlowSpec, false, scratch[:]))
		require.NotEmpty(t, want.overflow)
		require.Equal(t, uint16(len(payload)), want.length)

		got, err := session.adjOutKeyFor(flowSpecFam, rawFlowSpec, false, false)
		require.NoError(t, err)
		require.Equal(t, want, got.path)
		require.Equal(t, uint16(len(payload)), got.path.length)
	})

	t.Run("RFC 8277 labeled unicast key matching and 0x800000 withdrawal synthesis", func(t *testing.T) {
		labeledFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
		peer, api, sender := setupReplayPeerWithRotatedToken(t, false, labeledFam)
		session := peer.currentSession()
		sent := captureReplaySentEvents(session)

		// Single-label 192.0.2.0/24 (label=100, S=1 -> 0x000641) and 2-label stack (labels 100, 200).
		oneLabelNLRI := []byte{48, 0x00, 0x06, 0x41, 192, 0, 2}
		twoLabelNLRI := []byte{72, 0x00, 0x06, 0x40, 0x00, 0x0c, 0x81, 192, 0, 2}
		wantCompatNLRI := []byte{48, 0x80, 0x00, 0x00, 192, 0, 2}

		for _, raw := range [][]byte{oneLabelNLRI, twoLabelNLRI} {
			wdBody, err := synthesizeSingleKeyWithdrawal(labeledFam, raw, false)
			require.NoError(t, err)
			extracted, err := extractSingleKeyNLRI(wdBody, labeledFam, false, true)
			require.NoError(t, err)
			require.Equal(t, wantCompatNLRI, extracted, "RFC 8277 Section 2.4 withdrawal must carry 0x800000 compatibility label")

			annKey, err := session.adjOutKeyFor(labeledFam, raw, false, false)
			require.NoError(t, err)
			wdKey, err := session.adjOutKeyFor(labeledFam, extracted, false, true)
			require.NoError(t, err)
			require.Equal(t, annKey, wdKey, "labeled announce and withdrawal must map to the same adjOutKey")
		}

		// End-to-end S -> W -> S2 for labeled unicast through offer and commit.
		var deny atomic.Bool
		exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if deny.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}, peer)

		item, err := nlri.NewWireNLRI(labeledFam, bytes.Clone(oneLabelNLRI), false)
		require.NoError(t, err)
		batch := singleRouteBatch(labeledFam, item, "192.0.2.1")
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
		require.Len(t, *sent, 1)
		heldS := (*sent)[0].msgID

		deny.Store(true)
		offerDeny := batch
		offerDeny.SentOwnerMessage = heldS
		offerDeny.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1}
		out1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerDeny, sender)
		require.NoError(t, err)
		prep1 := requireValidReplayResult(t, peer, out1, rpc.ReplayPhasePrepared)
		require.True(t, prep1.Denied)

		extractedWD, err := extractSingleKeyNLRI(prep1.Candidate, labeledFam, false, true)
		require.NoError(t, err)
		require.Equal(t, wantCompatNLRI, extractedWD)

		commit1, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prep1.Cut, HasCut: true,
				Digest: prep1.Digest, Candidate: prep1.Candidate,
			},
		}, sender)
		require.NoError(t, err)
		res1 := requireValidReplayResult(t, peer, commit1, rpc.ReplayPhaseCommitted)
		require.True(t, res1.Denied)
		require.Len(t, *sent, 2)

		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
		}, sender)
		require.NoError(t, err)

		// Restore W -> S2 with the labeled route.
		deny.Store(false)
		offerRestore := batch
		offerRestore.ReplayControl = bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionOffer, TxID: 2, Cut: res1.Cut, HasCut: true,
			DenialReceipt: res1.DenialReceipt,
		}
		out2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offerRestore, sender)
		require.NoError(t, err)
		prep2 := requireValidReplayResult(t, peer, out2, rpc.ReplayPhasePrepared)
		require.True(t, prep2.Restored)

		commit2, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionCommit, TxID: 2, Cut: prep2.Cut, HasCut: true,
				Digest: prep2.Digest, Candidate: prep2.Candidate,
			},
		}, sender)
		require.NoError(t, err)
		res2 := requireValidReplayResult(t, peer, commit2, rpc.ReplayPhaseCommitted)
		require.True(t, res2.Restored)
		require.Len(t, *sent, 3)
	})
}

// TestReplayConsumedFloorPerIncarnationAndDeadSlotReclaim proves Issue #2:
// consumedFloor is scoped to the plugin incarnation (not just process name), and
// allocSlot reclaims Prepared/Committed slots owned by exited incarnations.
//
// VALIDATES: Issue #2 restarted plugin incarnation starting at txID=1 is not
// rejected by prior incarnation's consumedFloor, and exited incarnations leaving
// un-acked Prepared/Committed slots never exhaust the fixed-size register.
// PREVENTS: permanent errReplayTxStale or errReplayRegisterFull after plugin restarts.
func TestReplayConsumedFloorPerIncarnationAndDeadSlotReclaim(t *testing.T) {
	peer, api, _ := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
	session := peer.currentSession()
	sent := captureReplaySentEvents(session)

	exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}, peer)

	pfx := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
	batch := singleRouteBatch(family.IPv4Unicast, pfx, "192.0.2.1")
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
	heldS := (*sent)[0].msgID

	makeIncarnation := func() (context.Context, context.CancelFunc, plugin.Sender) {
		incCtx, cancel := context.WithCancel(t.Context())
		owner, err := plugin.NewSelectedOwner(plugin.ProcessSender("bgp-rib"), incCtx.Done(), incCtx.Done())
		require.NoError(t, err)
		ctx := plugin.WithOriginProducerContext(incCtx, owner, nil)
		sender, err := plugin.ProcessSender("bgp-rib").WithDestination(peer.sourceOwner, session.initialReplay.Load())
		require.NoError(t, err)
		return ctx, cancel, sender
	}

	// 1. Incarnation #1 acks txID=50; same incarnation cannot reuse txID=50.
	ctx1, cancel1, sender1 := makeIncarnation()
	ack1, err := api.AnnounceNLRIBatchResult(ctx1, selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 50},
	}, sender1)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, ack1, rpc.ReplayPhaseCancelled)

	staleOffer := batch
	staleOffer.SentOwnerMessage = heldS
	staleOffer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 50}
	_, err = api.AnnounceNLRIBatchResult(ctx1, selector.All(), staleOffer, sender1)
	require.ErrorIs(t, err, errReplayTxStale)
	cancel1()

	// Incarnation #2 of the SAME process name ("bgp-rib") starts at txID=1 -> must succeed!
	ctx2, cancel2, sender2 := makeIncarnation()
	defer cancel2()
	freshOffer := batch
	freshOffer.SentOwnerMessage = heldS
	freshOffer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1}
	out2, err := api.AnnounceNLRIBatchResult(ctx2, selector.All(), freshOffer, sender2)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, out2, rpc.ReplayPhasePrepared)
	cancel2()

	// 2. Crash more than sessionReplayRegisterSlots incarnations leaving un-acked
	// Prepared and Committed slots; a fresh live incarnation must reclaim dead slots.
	for i := range sessionReplayRegisterSlots + 2 {
		incCtx, cancelInc, incSender := makeIncarnation()
		offer := batch
		offer.SentOwnerMessage = heldS
		offer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1}
		out, prepErr := api.AnnounceNLRIBatchResult(incCtx, selector.All(), offer, incSender)
		require.NoError(t, prepErr, "iteration %d must reclaim dead slots instead of returning errReplayRegisterFull", i)
		prep := requireValidReplayResult(t, peer, out, rpc.ReplayPhasePrepared)
		if i%2 == 0 {
			// Leave half the dead incarnations in Committed phase (un-acked), half in Prepared.
			commitOut, commitErr := api.AnnounceNLRIBatchResult(incCtx, selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{
					Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prep.Cut, HasCut: true,
					Digest: prep.Digest, Candidate: prep.Candidate,
				},
			}, incSender)
			require.NoError(t, commitErr)
			res := requireValidReplayResult(t, peer, commitOut, rpc.ReplayPhaseCommitted)
			require.NotZero(t, res.FinalMessageID)
		}
		cancelInc()
	}

	// Final live incarnation succeeds cleanly.
	liveCtx, cancelLive, liveSender := makeIncarnation()
	defer cancelLive()
	finalOffer := batch
	finalOffer.SentOwnerMessage = heldS
	finalOffer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1}
	finalOut, err := api.AnnounceNLRIBatchResult(liveCtx, selector.All(), finalOffer, liveSender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, finalOut, rpc.ReplayPhasePrepared)
}

// TestReplayStaleRailRestorePreservesReceivedPeer proves Issue #3: a W-to-S2
// restoration of a received route evaluated on the stale rail (StaleLevel > 0,
// forwardRail == false) resolves and preserves receivedPeer/receivedGen so
// handleReplayCommit installs adjOutForwarded ownership instead of originated=true.
//
// VALIDATES: Issue #3 stale-rail W->S2 restore preserves entry.owner.source == srcPeer,
// entry.owner.sourceReceipt, and SENT event sourcePeer == srcPeer.addrString.
// PREVENTS: received routes restored via stale rail silently turning into locally
// originated routes in Adj-RIB-Out.
func TestReplayStaleRailRestorePreservesReceivedPeer(t *testing.T) {
	destPeer, api, _ := setupReplayPeerWithRotatedToken(t, false, family.IPv4Unicast)
	destSession := destPeer.currentSession()
	srcPeer, srcSession, liveReceipt := setupReplaySourcePeer(t, api, "10.0.0.25", 65025, 0x0a000019)

	type sentCapture struct {
		msgID      uint64
		transition string
		sourcePeer string
	}
	var sent []sentCapture
	destSession.onMessageReceived = func(_ *Session, _ netip.Addr, typ msgtype.MessageType, _ []byte, wu *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, _ map[string]any, sourcePeer string, _ uint64) bool {
		if typ != msgtype.TypeUPDATE || direction != rpc.DirectionSent || wu == nil {
			return false
		}
		var tr string
		if origin := wu.SentOrigin(); origin != nil {
			tr = origin.ReplayTransition
		}
		sent = append(sent, sentCapture{msgID: wu.MessageID(), transition: tr, sourcePeer: sourcePeer})
		return false
	}

	var deny atomic.Bool
	exportLibraryInputAnswer(t, api.r, func(_ rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		if deny.Load() {
			return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
		}
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}, destPeer)

	ab := attribute.NewBuilder()
	ab.SetOrigin(uint8(attribute.OriginIGP))
	ab.SetASPath([]uint32{65025})
	ab.SetNextHopAddr(netip.MustParseAddr("10.0.0.25"))
	attrBytes := ab.Build()
	pfx := ipv4PrefixNLRI(t, "198.51.100.0/24", 0, false)
	nlriBytes, _ := replayKeyNLRIBytes(pfx, false)

	// Install held received route under forward ownership.
	firstUpd := &message.Update{PathAttributes: attrBytes, NLRI: nlriBytes}
	firstOwner := fwdItem{
		peer: destPeer, session: destSession, authority: adjOutForwarded,
		receivedPeer: srcPeer, receivedGeneration: srcPeer.forwardGeneration.Load(),
		sourcePolicyEpoch: 1, sourceReceipt: liveReceipt.ID(), sourceMessageID: 66,
		sourcePeerStr: srcPeer.addrString,
	}
	require.NoError(t, destSession.sendUpdateCounted(t.Context(), firstUpd, nil, false, &firstOwner, (*Session).writeUpdatePreFiltered))
	require.Len(t, sent, 1)
	heldS := sent[0].msgID

	ctx := t.Context()
	callerOwner, err := plugin.NewSelectedOwner(plugin.ProcessSender("bgp-rib"), ctx.Done(), ctx.Done())
	require.NoError(t, err)
	ctx = plugin.WithOriginProducerContext(ctx, callerOwner, nil)
	sender, err := plugin.ProcessSender("bgp-rib").WithDestination(destPeer.sourceOwner, destSession.initialReplay.Load())
	require.NoError(t, err)

	// Step 1: Deny -> S -> W using forward rail.
	deny.Store(true)
	offerDeny := bgptypes.NLRIBatch{
		Family:            family.IPv4Unicast,
		NLRIs:             []nlri.NLRI{pfx},
		NextHop:           bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.25")),
		Attrs:             ab,
		SentOwnerMessage:  heldS,
		SourcePolicyEpoch: 1,
		DestinationOwner:  destPeer.sourceOwner,
		PrePolicy: wireu.PrePolicyInput{
			Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: attrBytes,
		},
		ReplaySource: bgptypes.ReplaySource{
			Peer: srcPeer.addrString, Owner: srcPeer.sourceOwner, ConnectionID: srcSession.connectionID, Message: 66,
		},
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1},
	}
	out1, err := api.AnnounceNLRIBatchResult(ctx, selector.All(), offerDeny, sender)
	require.NoError(t, err)
	prep1 := requireValidReplayResult(t, destPeer, out1, rpc.ReplayPhasePrepared)
	require.True(t, prep1.Denied)

	commit1, err := api.AnnounceNLRIBatchResult(ctx, selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prep1.Cut, HasCut: true,
			Digest: prep1.Digest, Candidate: prep1.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	res1 := requireValidReplayResult(t, destPeer, commit1, rpc.ReplayPhaseCommitted)
	require.NotEmpty(t, res1.DenialReceipt)
	_, err = api.AnnounceNLRIBatchResult(ctx, selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 1},
	}, sender)
	require.NoError(t, err)

	// Step 2: Permit -> W -> S2 restore on STALE RAIL (StaleLevel=1 => forwardRail=false).
	deny.Store(false)
	offerRestore := bgptypes.NLRIBatch{
		Family:            family.IPv4Unicast,
		NLRIs:             []nlri.NLRI{pfx},
		NextHop:           bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.25")),
		Wire:              attribute.NewAttributesWire(attrBytes, bgpctx.APIContextID),
		Stale:             1,
		SourcePolicyEpoch: 1,
		DestinationOwner:  destPeer.sourceOwner,
		PrePolicy: wireu.PrePolicyInput{
			Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: attrBytes,
		},
		ReplaySource: bgptypes.ReplaySource{
			Peer: srcPeer.addrString, Owner: srcPeer.sourceOwner, ConnectionID: srcSession.connectionID, Message: 66,
		},
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionOffer, TxID: 2, Cut: res1.Cut, HasCut: true,
			DenialReceipt: res1.DenialReceipt, StaleLevel: 1,
		},
	}
	out2, err := api.AnnounceNLRIBatchResult(ctx, selector.All(), offerRestore, sender)
	require.NoError(t, err)
	prep2 := requireValidReplayResult(t, destPeer, out2, rpc.ReplayPhasePrepared)
	require.True(t, prep2.Restored)

	commit2, err := api.AnnounceNLRIBatchResult(ctx, selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 2, Cut: prep2.Cut, HasCut: true,
			Digest: prep2.Digest, Candidate: prep2.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	res2 := requireValidReplayResult(t, destPeer, commit2, rpc.ReplayPhaseCommitted)
	require.True(t, res2.Restored)
	require.Len(t, sent, 3)
	require.Equal(t, bgptypes.ReplayTransitionPolicyRestored, sent[2].transition)
	require.Equal(t, srcPeer.addrString, sent[2].sourcePeer, "stale-rail restore must keep received source peer, not become originated")

	// Verify Adj-RIB-Out entry still attributes ownership to srcPeer (not nil/originated).
	adjKey, err := destSession.adjOutKeyFor(family.IPv4Unicast, nlriBytes, false, false)
	require.NoError(t, err)
	destPeer.adjOut.mu.Lock()
	entry := destPeer.adjOut.routes[adjKey]
	destPeer.adjOut.mu.Unlock()
	require.NotNil(t, entry)
	require.Equal(t, srcPeer, entry.owner.source, "stale-rail W->S2 restore must preserve receivedPeer ownership")
	require.Equal(t, srcPeer.forwardGeneration.Load(), entry.owner.generation)
	require.Equal(t, liveReceipt.ID(), entry.owner.sourceReceipt)

	// Confirm the restored body is still well-formed wire UPDATE.
	sec, err := wire.ParseUpdateSections(prep2.Candidate)
	require.NoError(t, err)
	require.NotEmpty(t, sec.NLRI(prep2.Candidate))
}

// Design: docs/architecture/plugin/rib-storage-design.md -- the pending desired store and which attached community raises the level
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE stays on a route that is further advertised
// Related: rib_replay_pending.go -- markPendingSourceStaleLocked and attachPendingSourceCommunityLocked
// Related: rib_source_commands.go -- the two source commands that call them
// Related: rfc9494_attach_community_level_test.go -- attachLevelRIB, the same commands over received and sent routes

package rib

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	pendingLLGRDestination = uint64(812) // the neighbor policy withdrew 60.0.0.0/8 from
	pendingLLGRSession     = uint64(912)
	pendingLLGRCut         = uint64(55)
	pendingLLGRProof       = "v1:proof-payload:deadbeef"
)

var (
	pendingLLGRAddress   = netip.MustParseAddr("192.0.2.12")
	pendingLLGRCommunity = []byte{0xff, 0xff, 0x00, 0x06}
)

// storePendingLLGR stores held, a copy sent to a neighbor, as the route export
// policy withdrew from pendingLLGRDestination.
func storePendingLLGR(t *testing.T, r *RIBManager, key ribOutKey, held ribOutEntry) replayPendingKey {
	t.Helper()
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	pending := pendingDesiredFromRibOut(pendingLLGRDestination, pendingLLGRSession, family.IPv4Unicast, key, held,
		pendingLLGRProof, pendingLLGRCut)
	require.NotNil(t, pending)
	r.storePendingDesiredLocked(pending)
	return pending.pendingKey()
}

// pendingLLGRRIB is attachLevelRIB whose sent copies record their export input,
// with 60.0.0.0/8 also withdrawn by policy from pendingLLGRDestination. The
// source is retained and nothing is stale yet. The copy that stays with
// attachLevelDestination is the never-withdrawn copy of the same route.
func pendingLLGRRIB(t *testing.T) (*RIBManager, replayPendingKey) {
	t.Helper()
	r := attachLevelRIB(t, func(t *testing.T, r *RIBManager) {
		t.Helper()
		for _, prefix := range []byte{attachLevelStale, attachLevelFresh} {
			held, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(prefix))
			require.True(t, present)
			held.SourcePeer = attachLevelAddress.String()
			held.InputKind, held.InputRail, held.InputASN4 = ribOutInputSharesSent, wireu.PrePolicyRailForward, true
			r.ribOut.Set(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(prefix), held)
		}
		grSourceCommandRun(t, r, "retain-routes", attachLevelSource, attachLevelConnection, "on-down", "families", "ipv4/unicast")
	})
	setReplayTxSupport(r, true)
	r.peerMu.Lock()
	r.peerUp[pendingLLGRDestination] = true
	r.peerMeta[pendingLLGRDestination] = &peerMetadata{
		Address: pendingLLGRAddress, Session: pendingLLGRSession,
		refreshOwner: pendingLLGRDestination, refreshSession: pendingLLGRSession,
	}
	r.peerMu.Unlock()
	t.Cleanup(func() {
		r.peerMu.Lock()
		defer r.peerMu.Unlock()
		r.retirePendingAllLocked()
	})
	key := attachLevelSentKey(attachLevelStale)
	held, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, key)
	require.True(t, present)
	return r, storePendingLLGR(t, r, key, held)
}

// markPendingLLGR marks the source's routes stale at level.
func markPendingLLGR(t *testing.T, r *RIBManager, level string) {
	t.Helper()
	grSourceCommandRun(t, r, "mark-stale", attachLevelSource, attachLevelConnection, "restart-time", "0", "stale-level", level)
}

// attachPendingLLGR attaches one community, in hex, to the source's stale routes.
func attachPendingLLGR(t *testing.T, r *RIBManager, community string) {
	t.Helper()
	grSourceCommandRun(t, r, "attach-community", attachLevelSource, attachLevelConnection,
		"family", "ipv4/unicast", "community", community)
}

// pendingLLGRRow answers the stale level and the export input of a pending row.
func pendingLLGRRow(t *testing.T, r *RIBManager, pk replayPendingKey) (level uint8, input []byte) {
	t.Helper()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	row, found := r.lookupPendingDesiredLocked(pk)
	require.True(t, found, "the pending row is kept")
	input, readable := row.asRibOutEntry().prePolicyAttributes()
	require.True(t, readable)
	return row.staleLevel, input
}

// replacePendingLLGRInput makes attrs the export input of a pending row.
func replacePendingLLGRInput(t *testing.T, r *RIBManager, pk replayPendingKey, attrs []byte) {
	t.Helper()
	handle, err := pool.RibOut.Intern(attrs)
	require.NoError(t, err)
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	row, found := r.lookupPendingDesiredLocked(pk)
	require.True(t, found)
	row.release()
	row.inputKind, row.inputHandle = ribOutInputDistinct, handle
}

// pendingLLGREngine answers replay controls as the reactor does for a policy
// that permits the route, and records each offer.
func pendingLLGREngine(t *testing.T, r *RIBManager) *[]rpc.UpdateRouteInput {
	t.Helper()
	offers := &[]rpc.UpdateRouteInput{}
	r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		if in.PeerMarker != "" {
			return &rpc.UpdateRouteOutput{}, nil
		}
		result := &rpc.ReplayResult{
			TxID: parseReplayTxID(t, in), Destination: pendingLLGRAddress.String(), DestinationSession: pendingLLGRSession,
			Cut: pendingLLGRCut, Digest: "cc33dd44",
		}
		answer := &rpc.UpdateRouteOutput{ReplayResult: result}
		switch action, _ := in.Meta[bgptypes.ReplayActionMeta].(string); action {
		case replayControlActionOffer:
			*offers = append(*offers, in)
			result.Phase, result.Restored = rpc.ReplayPhasePrepared, true
			result.Candidate = buildTestIPv4UpdateBody(nil, pendingLLGROffered(t, in), attachLevelNLRI(attachLevelStale))
		case replayControlActionCommit:
			answer.Announced = 1
			result.Phase, result.Restored = rpc.ReplayPhaseCommitted, true
			result.Cut, result.FinalMessageID = pendingLLGRCut+1, 9002
		case replayControlActionAck:
			result.Phase, result.StatusOnly = rpc.ReplayPhaseCancelled, true
			result.Cut = pendingLLGRCut + 1
		default:
			return nil, errors.New("unexpected replay action " + action)
		}
		return answer, nil
	}
	return offers
}

// pendingLLGROffered answers the export input an offer hands the engine.
func pendingLLGROffered(t *testing.T, offer rpc.UpdateRouteInput) []byte {
	t.Helper()
	text, isText := offer.Meta[bgptypes.PrePolicyAttributesMeta].(string)
	require.True(t, isText, "the offer names its export input")
	attrs, err := hex.DecodeString(text)
	require.NoError(t, err)
	return attrs
}

// refreshPendingLLGR delivers a ROUTE-REFRESH from pendingLLGRDestination.
func refreshPendingLLGR(t *testing.T, r *RIBManager) {
	t.Helper()
	r.handleRefreshStructured(&rpc.StructuredEvent{
		PeerOwner: pendingLLGRDestination, PeerAddress: pendingLLGRAddress.String(), DestinationSession: pendingLLGRSession,
		RawMessage: &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}},
	})
}

// receiveRefreshedLLGR delivers 60.0.0.0/8 again from the source's next session.
func receiveRefreshedLLGR(t *testing.T, r *RIBManager, connection, receipt, message uint64) {
	t.Helper()
	attrs := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref200)
	body := buildTestIPv4UpdateBody(nil, attrs, attachLevelNLRI(attachLevelStale))
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, encoding)
	wu.SetSourceOwner(attachLevelSource)
	wu.SetSourceReceipt(receipt)
	parsed, err := wu.Attrs()
	require.NoError(t, err)
	r.peerMu.Lock()
	r.peerUp[attachLevelSource] = true
	r.peerMeta[attachLevelSource] = &peerMetadata{Address: attachLevelAddress, ConnectionID: connection, Session: receipt}
	r.peerMu.Unlock()
	r.handleReceivedStructured(&rpc.StructuredEvent{
		ConnectionID: connection, EventType: rpc.EventKindUpdate, PeerOwner: attachLevelSource,
		PeerAddress: attachLevelAddress.String(), PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000, SourceReceipt: receipt,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: message, SourceReceipt: receipt, SourceOwner: attachLevelSource,
			RawBytes: body, WireUpdate: wu, AttrsWire: parsed,
		},
	})
}

// TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale withdraws a route from a
// neighbor by export policy, puts its source into LLGR through the registered
// source commands, and then lets policy permit the route.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-9, the
// bgp-rib half: the restore offers stale level 2 and the attributes of a copy
// that was never withdrawn, and the restored copy is stored at level 2.
// PREVENTS: a route policy held back during LLGR leaving as a fresh one, and a
// source command changing the row of another source or connection.
//
// RFC requirement: RFC9494-4.3-2 positive -- a route policy withdrew before `request bgp rib source mark-stale` at level 2 and `source attach-community ffff0006` is offered again, on a ROUTE-REFRESH and on `clear bgp rib out-excluding-owner`, at stale level 2 with COMMUNITIES equal to the never-withdrawn copy's, LLGR_STALE.
// RFC requirement: RFC9494-4.3-2 negative -- the same commands leave a pending row of another owner, and one of another connection of the same owner, at its own level with no LLGR_STALE, and a restore of the route the source sent again on its next session is offered with no stale level and no LLGR_STALE.
func TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale(t *testing.T) {
	for _, restore := range []struct {
		name string
		run  func(t *testing.T, r *RIBManager)
	}{
		{"route-refresh", refreshPendingLLGR},
		{"clear-out-excluding-owner", func(t *testing.T, r *RIBManager) {
			t.Helper()
			status, _, err := r.handleCommand("clear bgp rib out-excluding-owner", "*", []string{"owner", "999", "family", "ipv4/unicast"})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
		}},
	} {
		t.Run(restore.name, func(t *testing.T) {
			r, pk := pendingLLGRRIB(t)
			offers := pendingLLGREngine(t, r)
			markPendingLLGR(t, r, "2")
			attachPendingLLGR(t, r, "ffff0006")

			restore.run(t, r)

			require.Len(t, *offers, 1, "the permitted route is offered once")
			offer := (*offers)[0]
			require.Equal(t, storage.DepreferenceThreshold, offer.Meta[bgptypes.ReplayStaleLevelMeta])
			kept, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, pk.entry.key)
			require.True(t, present)
			want, readable := kept.prePolicyAttributes()
			require.True(t, readable)
			require.Equal(t, appendAttr(packTestRouteAttrs(&Route{NextHop: "192.0.2.9"}), 8, 0xc0, pendingLLGRCommunity), want,
				"the never-withdrawn copy carries LLGR_STALE")
			require.Equal(t, want, pendingLLGROffered(t, offer), "the restore offers the never-withdrawn copy's attributes")

			restored, present := r.ribOut.Get(pendingLLGRDestination, family.IPv4Unicast, pk.entry.key)
			require.True(t, present, "the committed restore is a sent copy")
			require.Equal(t, storage.DepreferenceThreshold, restored.StaleLevel)
			r.peerMu.RLock()
			_, stillPending := r.lookupPendingDesiredLocked(pk)
			r.peerMu.RUnlock()
			require.False(t, stillPending)
		})
	}

	t.Run("each-command", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		plain := packTestRouteAttrs(&Route{NextHop: "192.0.2.9"})

		attachPendingLLGR(t, r, "ffff0006")
		level, input := pendingLLGRRow(t, r, pk)
		require.Equal(t, storage.StaleLevelFresh, level, "a fresh row is skipped")
		require.Equal(t, plain, input)

		markPendingLLGR(t, r, "1")
		level, input = pendingLLGRRow(t, r, pk)
		require.Equal(t, uint8(1), level, "mark-stale reaches the row")
		require.Equal(t, plain, input)

		attachPendingLLGR(t, r, "fde80064")
		level, input = pendingLLGRRow(t, r, pk)
		require.Equal(t, uint8(1), level, "an ordinary community leaves the level")
		require.Equal(t, appendAttr(plain, 8, 0xc0, []byte{0xfd, 0xe8, 0x00, 0x64}), input)

		attachPendingLLGR(t, r, "ffff0006")
		level, input = pendingLLGRRow(t, r, pk)
		require.Equal(t, storage.DepreferenceThreshold, level, "LLGR_STALE raises the level")
		require.Contains(t, string(input), string(pendingLLGRCommunity))
	})

	t.Run("other-owner-and-connection", func(t *testing.T) {
		r, _ := pendingLLGRRIB(t)
		held, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(attachLevelStale))
		require.True(t, present)
		held.StaleLevel = 1
		otherOwner, otherConnection := held, held
		otherOwner.SourceOwner = attachLevelCompetitor
		otherConnection.SourceConnectionID = attachLevelConnection - 1
		rows := []replayPendingKey{
			storePendingLLGR(t, r, attachLevelSentKey(62), otherOwner),
			storePendingLLGR(t, r, attachLevelSentKey(63), otherConnection),
		}

		markPendingLLGR(t, r, "2")
		attachPendingLLGR(t, r, "ffff0006")

		for _, pk := range rows {
			level, input := pendingLLGRRow(t, r, pk)
			require.Equal(t, uint8(1), level, "%s keeps its level", pk.entry.key.Prefix)
			require.NotContains(t, string(input), string(pendingLLGRCommunity), "%s takes no community", pk.entry.key.Prefix)
		}
	})

	t.Run("source-refreshed-the-route", func(t *testing.T) {
		const connection, message = attachLevelConnection + 1, uint64(2060)
		r, pk := pendingLLGRRIB(t)
		offers := pendingLLGREngine(t, r)
		markPendingLLGR(t, r, "2")
		attachPendingLLGR(t, r, "ffff0006")

		receiveRefreshedLLGR(t, r, connection, attachLevelReceipt+1, message)
		refreshPendingLLGR(t, r)
		require.Empty(t, *offers, "the stale revision is no longer owed to the neighbor")

		// Policy denies the refreshed revision, the commands for the ended
		// connection run once more, and policy permits the route.
		sent, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, pk.entry.key)
		require.True(t, present)
		plain, err := pool.RibOut.Intern(packTestRouteAttrs(&Route{NextHop: "192.0.2.9"}))
		require.NoError(t, err)
		sent.AttrHandle, sent.StaleLevel = plain, storage.StaleLevelFresh
		sent.SourceConnectionID, sent.SourceMessageID = connection, message
		storePendingLLGR(t, r, pk.entry.key, sent)
		require.NoError(t, pool.RibOut.Release(plain))
		markPendingLLGR(t, r, "2")
		attachPendingLLGR(t, r, "ffff0006")

		refreshPendingLLGR(t, r)
		require.Len(t, *offers, 1)
		require.NotContains(t, (*offers)[0].Meta, bgptypes.ReplayStaleLevelMeta, "a fresh route is offered with no stale level")
		require.NotContains(t, string(pendingLLGROffered(t, (*offers)[0])), string(pendingLLGRCommunity))
	})
}

// TestPendingDesiredAttachCountsAndReleases checks both outcomes of attaching a
// community to a pending row's export input: a row that cannot take it is
// counted like a sent copy and left as it was, and a replaced input is released
// exactly once.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-9, the row.
// PREVENTS: an attachment answered as done with a route left without the
// community, and a pool reference leaked or dropped twice.
func TestPendingDesiredAttachCountsAndReleases(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		markPendingLLGR(t, r, "1")
		replacePendingLLGRInput(t, r, pk, unwalkableSentAttrs())

		status, _, err := r.handleCommand("request bgp rib source attach-community", "*",
			[]string{"owner", "801", "connection", "151", "family", "ipv4/unicast", "community", "ffff0006"})

		require.Equal(t, statusError, status)
		refusal, isOperatorError := errors.AsType[*opererr.Error](err)
		require.True(t, isOperatorError, "the refusal is an operator error: %v", err)
		require.Contains(t, refusal.Problem(), "0 received, 1 sent to neighbors")
		// The input cannot be read as attributes, so the row's own bytes are compared.
		r.peerMu.RLock()
		defer r.peerMu.RUnlock()
		row, found := r.lookupPendingDesiredLocked(pk)
		require.True(t, found, "the pending row is kept")
		require.Equal(t, uint8(1), row.staleLevel)
		stored, err := pool.RibOut.Get(row.inputHandle)
		require.NoError(t, err)
		require.Equal(t, unwalkableSentAttrs(), stored)
	})

	t.Run("released", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		baseline := pool.RibOut.Metrics().LiveSlots
		// No other entry of this process interns this input, so its slot is
		// the row's own.
		before := []byte{0x40, 3, 4, 203, 0, 113, 77}
		replacePendingLLGRInput(t, r, pk, before)
		require.Equal(t, baseline+1, pool.RibOut.Metrics().LiveSlots)

		r.peerMu.Lock()
		defer r.peerMu.Unlock()
		row, found := r.lookupPendingDesiredLocked(pk)
		if !found {
			t.Error("the pending row is gone")
			return
		}
		snapshot := row.clone()
		attached := row.attachCommunity(pendingLLGRCommunity)
		both := pool.RibOut.Metrics().LiveSlots
		held, _ := snapshot.asRibOutEntry().prePolicyAttributes()
		snapshot.release()
		own := pool.RibOut.Metrics().LiveSlots
		again := row.attachCommunity(pendingLLGRCommunity)
		r.removePendingDesiredLocked(pk)

		if !attached || !again {
			t.Errorf("attachCommunity answered %v then %v, want true twice", attached, again)
		}
		if !bytes.Equal(held, before) {
			t.Errorf("the snapshot's input became % x", held)
		}
		if both != baseline+2 {
			t.Errorf("%d live slots, want %d: the snapshot keeps the old input and the row owns the new one", both, baseline+2)
		}
		if own != baseline+1 {
			t.Errorf("%d live slots after the snapshot ended, want %d", own, baseline+1)
		}
		if after := pool.RibOut.Metrics().LiveSlots; after != baseline {
			t.Errorf("%d live slots after the row ended, want %d", after, baseline)
		}
	})
}

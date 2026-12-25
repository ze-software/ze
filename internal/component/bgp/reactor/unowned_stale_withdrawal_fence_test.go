// Design: docs/architecture/update-building.md -- unowned stale withdrawals fail closed to spare fresher local routes.
// Related: stale_export_stamp_test.go -- TestStaleRailAnswerAfterExportChange
// Related: filter_atomic_stale_failure_test.go -- TestAtomicRetirementStaleFailureKeepsRemovals
// Related: origin_runtime_direct_retirement_test.go -- TestOriginRuntimeDirectRegistryCannotWithdrawSelectedLocal
package reactor

import (
	"bytes"
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	unownedFenceNextHopV4    = "10.0.0.1"
	unownedFenceExportAttach = "bgp export"
	unownedFenceStaleMember  = "stale"
	unownedFenceWithdrawnV4  = "0004180a00000000"
)

// adjOutRouteSnapshot captures the fields of one Adj-RIB-Out entry needed to
// prove ownership fencing under writeMu without holding table.mu across assertions.
type adjOutRouteSnapshot struct {
	present      bool
	revision     uint64
	hasSource    bool
	selectedLive bool
}

func snapshotAdjOutRoute(t *testing.T, table *adjRIBOut, fam family.Family, raw []byte) adjOutRouteSnapshot {
	t.Helper()
	key := adjOutTestKey(t, fam, 0, raw, false)
	table.mu.Lock()
	defer table.mu.Unlock()
	entry := table.routes[key]
	if entry == nil {
		return adjOutRouteSnapshot{}
	}
	return adjOutRouteSnapshot{
		present:      true,
		revision:     entry.revision,
		hasSource:    entry.owner.source != nil,
		selectedLive: entry.hasSelection(),
	}
}

func markAdjOutRouteSelected(t *testing.T, table *adjRIBOut, fam family.Family, raw []byte) {
	t.Helper()
	key := adjOutTestKey(t, fam, 0, raw, false)
	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("bgp-rib")), lifetime.Done(), nil)
	require.NoError(t, err)
	table.mu.Lock()
	defer table.mu.Unlock()
	entry := table.routes[key]
	require.NotNil(t, entry, "Adj-RIB-Out must hold the route before marking it selected")
	table.setSelected(key, entry, selectedOutput{owner: owner, key: key.path, revision: 1})
}

func seedDirectLocalBatch(t *testing.T, f *staleChangeFixture, batch *bgptypes.NLRIBatch) uint64 {
	t.Helper()
	facts := announceFactsFor(f.peer, batch.Family, netip.MustParseAddr(unownedFenceNextHopV4), false, f.peer.negotiated.Load())
	seed, err := f.a.buildBatchAnnounceUpdate(make([]byte, message.MaxMsgLen), make([]byte, message.MaxMsgLen), batch, facts)
	require.NoError(t, err)
	gate := f.peer.session.egressRouteFilter
	f.peer.session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
		f.peer.session.gateGeneration = f.peer.exportGeneration.Load()
		return false, nil, nil
	}
	require.NoError(t, f.peer.session.SendUpdate(seed))
	f.peer.session.egressRouteFilter = gate
	receipt := f.peer.session.sentReceipt.MessageID()
	require.NotZero(t, receipt)
	return receipt
}

// TestUnownedStaleWithdrawalSparesFresherOriginatedRoute proves that a stale
// readvertisement batch carrying no sent receipt (SentOwnerMessage == 0) fails
// closed when export policy denies it, emitting zero wire withdrawal and leaving
// a fresher locally originated route (direct or RIB-selected) intact in Adj-RIB-Out,
// while an owned stale withdrawal carrying the matching sent receipt still
// withdraws the held route cleanly.
//
// VALIDATES: AC-1 -- unowned stale withdrawals fail closed across whole-chain
// reject and opted readvertise-member withdraw; owned exact-receipt stale
// withdrawals continue withdrawing the matching local revision.
// PREVENTS: an unowned stale withdrawal for an older locally originated route
// colliding with and withdrawing a fresher direct or RIB-selected local route
// under the same prefix key.
func TestUnownedStaleWithdrawalSparesFresherOriginatedRoute(t *testing.T) {
	modes := []struct {
		name   string
		reload bool
	}{
		{name: "whole-chain-reject", reload: true},
		{name: "member-withdraws", reload: false},
	}

	runCase := func(t *testing.T, selectedLocal, reload bool) {
		t.Helper()
		f := newStaleChangeFixture(t, true)
		revA := f.seedOwner(t)

		// Replace A (10.0.0.0/24) with fresher locally originated route B (MED=200).
		batchB := staleReadvertiseBatch(t)
		batchB.Attrs.SetMED(200)
		revB := seedDirectLocalBatch(t, f, &batchB)
		require.Greater(t, revB, revA)

		if selectedLocal {
			markAdjOutRouteSelected(t, f.peer.session.adjOut, family.IPv4Unicast, tenSlash24NLRI)
		}

		snap := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, tenSlash24NLRI)
		require.True(t, snap.present)
		require.Equal(t, revB, snap.revision)
		require.False(t, snap.hasSource)
		require.Equal(t, selectedLocal, snap.selectedLive)

		if reload {
			next := &PeerSettings{ExportPolicy: answerPolicyAt(t, unownedFenceExportAttach, routepolicy.FinalAccept, unownedFenceStaleMember, "ordinary")}
			mustApplyHotSwappableSettings(t, f.peer, next, exportPolicySwap)
			require.True(t, staleChainFor(f.peer, 0).judgeAll)
		} else {
			f.answers = map[string]rpc.FilterUpdateOutput{unownedFenceStaleMember: {Action: rpc.FilterWithdraw}}
			require.False(t, staleChainFor(f.peer, 0).judgeAll)
		}

		// Unowned stale batch for older route A (Stale > 0, SentOwnerMessage == 0).
		unownedBatch := staleReadvertiseBatch(t)
		unownedBatch.SentOwnerMessage = 0
		unownedBatch.Replay = bgptypes.ReplayRefresh

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&unownedBatch, netip.MustParseAddr(unownedFenceNextHopV4), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Zero(t, sent, "unowned stale withdrawal must fail closed without emitting")
		require.Equal(t, before, len(f.conn.written()), "unowned stale withdrawal must emit zero wire bytes")

		afterUnowned := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, tenSlash24NLRI)
		require.True(t, afterUnowned.present, "fresher locally originated route B must remain in Adj-RIB-Out")
		require.Equal(t, revB, afterUnowned.revision)
		require.Equal(t, selectedLocal, afterUnowned.selectedLive)

		// Positive usefulness: an owned stale withdrawal naming revB still withdraws B.
		ownedBatch := unownedBatch
		ownedBatch.SentOwnerMessage = revB
		beforeOwned := len(f.conn.written())
		sent, err = f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&ownedBatch, netip.MustParseAddr(unownedFenceNextHopV4), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent, "owned stale withdrawal with exact receipt revB must withdraw B")
		bodies := updateBodies(t, f.conn.written()[beforeOwned:])
		require.Len(t, bodies, 1)
		require.Equal(t, nlriHex(t, unownedFenceWithdrawnV4), bodies[0])
		require.Zero(t, f.heldRoutes(), "Adj-RIB-Out must be empty after owned stale withdrawal of revB")
	}

	t.Run("fresher-direct-local", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				runCase(t, false, mode.reload)
			})
		}
	})

	t.Run("fresher-selected-local", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				runCase(t, true, mode.reload)
			})
		}
	})
}

// TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute proves that an
// unowned stale batch (Stale > 0, SentOwnerMessage == 0) whose export filter
// returns an accepted marked subset keeping only sibling prefix B emits zero
// withdrawal for excluded prefix A, both when surviving B succeeds and when
// surviving B fails normalization, while an owned stale batch carrying A's
// exact receipt still withdraws A.
//
// VALIDATES: AC-2 -- unowned stale partial policy removals fail closed on both
// sendBatchUpdatePreFiltered (staleModify survivor succeeds) and
// sendStalePolicyRemovals (survivor normalization failure), while matching
// SentOwnerMessage == revB continues retiring excluded prefix A.
// PREVENTS: an unowned stale partial policy removal bypassing sendStaleWithdrawal
// to withdraw a fresher locally originated route under prefix A.
func TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute(t *testing.T) {
	first := []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 1}
	second := []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 2}
	global := netip.MustParseAddr("2001:db8::1")
	pair := append(global.AsSlice(), netip.MustParseAddr("fe80::1").AsSlice()...)

	cases := []struct {
		name               string
		failNormalization  bool
		survivorNextHopRaw []byte
	}{
		{name: "survivor-succeeds", failNormalization: false, survivorNextHopRaw: global.AsSlice()},
		{name: "survivor-fails-normalization", failNormalization: true, survivorNextHopRaw: pair},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := atomicAdmissionMPFixture(t)
			f.destination.session.adjOut = &f.destination.adjOut
			f.destination.reactor = f.r

			batch := staleReadvertiseBatch(t)
			batch.Family = family.IPv6Unicast
			batch.NextHop = bgptypes.NewNextHopExplicit(global)
			batch.NLRIs = nil
			for _, raw := range [][]byte{first, second} {
				prefix, err := nlri.NewWireNLRI(batch.Family, raw, false)
				require.NoError(t, err)
				batch.NLRIs = append(batch.NLRIs, prefix)
			}
			batch.Attrs.SetAtomicAggregate().SetMED(10)
			batch.Replay = bgptypes.ReplayRefresh
			batch.SentOwnerMessage = 0

			adapter := &reactorAPIAdapter{r: f.r}
			facts := announceFactsFor(f.destination, batch.Family, global, false, f.destination.negotiated.Load())

			// Seed locally originated routes for both A and B (MED=10 -> revA).
			seedAB := atomicRetirementMPNextHopBody(t, append(bytes.Clone(first), second...), global.AsSlice(), 10)
			require.NoError(t, f.destination.session.SendUpdate(ownershipWriterUpdate(t, seedAB)))
			revA := f.destination.session.sentReceipt.MessageID()
			require.NotZero(t, revA)

			// Replace prefix A with a fresher locally originated route (MED=20 -> revB > revA).
			seedAFresher := atomicRetirementMPNextHopBody(t, first, global.AsSlice(), 20)
			require.NoError(t, f.destination.session.SendUpdate(ownershipWriterUpdate(t, seedAFresher)))
			revB := f.destination.session.sentReceipt.MessageID()
			require.Greater(t, revB, revA)

			snapA := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv6Unicast, first)
			require.True(t, snapA.present)
			require.Equal(t, revB, snapA.revision)
			require.False(t, snapA.hasSource)

			// Export filter keeps only B, producing a marked policy removal for A.
			output := atomicRetirementMPNextHopBody(t, second, tc.survivorNextHopRaw, 77)
			exportLibraryAnswer(t, f.r, func(string) rpc.FilterUpdateOutput {
				return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: output}
			}, f.destination)
			f.destination.raiseExportPolicyFrom(revB + 1)
			if tc.failNormalization {
				// Off-link pair requires trimming; deleting its handler reaches
				// normalization failure after policy (sendStalePolicyRemovals path).
				delete(f.r.attrModHandlers, uint8(attribute.AttrMPReachNLRI))
			}

			// 1) Unowned stale batch (SentOwnerMessage == 0) must emit zero withdrawal for A.
			before := len(aigpSocketBodies(t, f.conn))
			sent, err := adapter.sendStaleReadvertiseUnit(t.Context(), announceTarget{peer: f.destination, session: f.destination.session},
				&batch, facts, message.MaxMsgLen, make([]byte, message.MaxMsgLen), make([]byte, message.MaxMsgLen))
			written := aigpSocketBodies(t, f.conn)[before:]

			if tc.failNormalization {
				require.False(t, sent)
				require.ErrorIs(t, err, errStaleReadvertiseBuildFailed)
				require.Empty(t, written, "unowned stale policy removal must emit zero wire bytes on normalization failure")
			} else {
				require.NoError(t, err)
				require.True(t, sent)
				require.Len(t, written, 1, "only surviving B should be written; unowned removal for A must not reach the wire")
				upd := wireu.NewWireUpdate(written[0], f.ctxID)
				withdrawn, wdErr := upd.MPUnreach()
				require.NoError(t, wdErr)
				require.Nil(t, withdrawn, "unowned stale policy removal must emit zero MP_UNREACH for A")
				announced, reachErr := upd.MPReach()
				require.NoError(t, reachErr)
				require.NotNil(t, announced)
				require.Equal(t, second, announced.NLRIBytes())
			}

			afterUnownedA := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv6Unicast, first)
			require.True(t, afterUnownedA.present, "prefix A's fresher local route must remain in Adj-RIB-Out")
			require.Equal(t, revB, afterUnownedA.revision)

			// 2) Positive usefulness: the same stale batch with SentOwnerMessage == revB withdraws A.
			owned := batch
			owned.SentOwnerMessage = revB
			beforeOwned := len(aigpSocketBodies(t, f.conn))
			sent, err = adapter.sendStaleReadvertiseUnit(t.Context(), announceTarget{peer: f.destination, session: f.destination.session},
				&owned, facts, message.MaxMsgLen, make([]byte, message.MaxMsgLen), make([]byte, message.MaxMsgLen))
			if tc.failNormalization {
				require.False(t, sent)
				require.ErrorIs(t, err, errStaleReadvertiseBuildFailed)
			} else {
				require.NoError(t, err)
				require.True(t, sent)
			}

			ownedWritten := aigpSocketBodies(t, f.conn)[beforeOwned:]
			require.Len(t, ownedWritten, 1, "owned stale partial removal with matching revB must emit A's withdrawal")
			upd := wireu.NewWireUpdate(ownedWritten[0], f.ctxID)
			withdrawn, wdErr := upd.MPUnreach()
			require.NoError(t, wdErr)
			require.NotNil(t, withdrawn)
			require.Equal(t, first, withdrawn.WithdrawnBytes())
			announced, reachErr := upd.MPReach()
			require.NoError(t, reachErr)
			require.Nil(t, announced)
			decoded, unpackErr := message.UnpackUpdate(ownedWritten[0])
			require.NoError(t, unpackErr)
			require.False(t, decoded.IsEndOfRIBAnyFamily())

			afterOwnedA := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv6Unicast, first)
			require.False(t, afterOwnedA.present, "owned stale partial removal with revB must remove A from Adj-RIB-Out")
		})
	}
}

// TestOwnRoutePolicyRemovalSparesSelectedLocal proves that a non-stale unowned
// partial policy removal (Session.writeOriginPolicyRemovals, where
// ownRouteWithdrawal == true and registryRetirement == false) spares both a
// RIB-selected local output and an unadvertised empty key while still
// withdrawing a sibling non-selected direct local route.
//
// VALIDATES: AC-3 -- adjOutWrite.allow spares entry.selection.owner.Done() != nil
// and entry == nil under ownRouteWithdrawal while retaining non-selected direct
// local retirement.
// PREVENTS: a non-stale writeOriginPolicyRemovals call removing a RIB-selected
// local output merely because entry.owner.source == nil, or emitting a spurious
// withdrawal for a prefix never advertised on the session.
func TestOwnRoutePolicyRemovalSparesSelectedLocal(t *testing.T) {
	f := newStaleChangeFixture(t, true)
	selectedPrefix := netip.MustParsePrefix("10.0.1.0/24")
	directPrefix := netip.MustParsePrefix("10.0.2.0/24")
	emptyPrefix := netip.MustParsePrefix("10.0.3.0/24")
	selectedWire := []byte{24, 10, 0, 1}
	directWire := []byte{24, 10, 0, 2}
	emptyWire := []byte{24, 10, 0, 3}

	seedPrefix := func(raw []byte) uint64 {
		t.Helper()
		wn, err := nlri.NewWireNLRI(family.IPv4Unicast, raw, false)
		require.NoError(t, err)
		batch := staleReadvertiseBatch(t)
		batch.Stale = 0
		batch.NLRIs = []nlri.NLRI{wn}
		return seedDirectLocalBatch(t, f, &batch)
	}

	revSelected := seedPrefix(selectedWire)
	revDirect := seedPrefix(directWire)
	markAdjOutRouteSelected(t, f.peer.session.adjOut, family.IPv4Unicast, selectedWire)

	snapSelected := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, selectedWire)
	require.True(t, snapSelected.present)
	require.False(t, snapSelected.hasSource)
	require.True(t, snapSelected.selectedLive)

	snapDirect := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, directWire)
	require.True(t, snapDirect.present)
	require.False(t, snapDirect.hasSource)
	require.False(t, snapDirect.selectedLive)

	snapEmpty := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, emptyWire)
	require.False(t, snapEmpty.present)

	require.Nil(t, f.peer.session.sentForward, "non-stale writeOriginPolicyRemovals must build ownRouteWithdrawal with registryRetirement == false")
	removalBody := makeUpdateBody(slices.Concat(selectedWire, directWire, emptyWire), nil, nil)

	before := len(f.conn.written())
	f.peer.session.writeMu.Lock()
	err := f.peer.session.writeOriginPolicyRemovals([][]byte{removalBody})
	f.peer.session.writeMu.Unlock()
	require.NoError(t, err)

	bodies := updateBodies(t, f.conn.written()[before:])
	require.Len(t, bodies, 1, "only the non-selected direct local route must be withdrawn")
	require.Equal(t, []netip.Prefix{directPrefix}, updatePrefixes(t, bodies[0], true),
		"RIB-selected local prefix %s and empty key %s must be spared while direct local prefix %s is withdrawn",
		selectedPrefix, emptyPrefix, directPrefix)
	require.Empty(t, updatePrefixes(t, bodies[0], false))

	afterSelected := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, selectedWire)
	require.True(t, afterSelected.present, "RIB-selected local output must remain in Adj-RIB-Out")
	require.Equal(t, revSelected, afterSelected.revision)
	require.True(t, afterSelected.selectedLive)

	afterDirect := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, directWire)
	require.False(t, afterDirect.present, "non-selected direct local route must be removed from Adj-RIB-Out")
	require.NotEqual(t, revSelected, revDirect)

	afterEmpty := snapshotAdjOutRoute(t, f.peer.session.adjOut, family.IPv4Unicast, emptyWire)
	require.False(t, afterEmpty.present, "empty key must remain absent from Adj-RIB-Out")
}

// TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes proves that an
// unowned stale batch (Stale > 0, SentOwnerMessage == 0) blocks every explicit
// withdrawal (WithdrawnRoutes or MP_UNREACH_NLRI) inside a FilterModify raw
// body and every follow policy removal on both the opted stale rail
// (sendStaleReadvertiseUnit) and the non-opted peer path
// (writeDirectAnnounceNLRIBatch, including PrePolicyRailAnnounce clearing
// Stale), sparing received routes, fresher local routes, and empty keys alike.
//
// VALIDATES: AC-1, AC-2 -- fwdItem.forbidWithdrawals enforces fail-closed
// withdrawal blocking under writeMu across both opted and non-opted stale rails.
// PREVENTS: an unowned stale FilterModify returning explicit WithdrawnRoutes or
// MP_UNREACH_NLRI, or a non-opted peer falling through writeDirectAnnounceNLRIBatch,
// from withdrawing received, fresher local, or unadvertised routes.
func TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes(t *testing.T) {
	t.Run("opted-rail/ipv4-explicit-withdrawn", func(t *testing.T) {
		f := newAIGPReplayFixture(t, nil)
		f.destination.session.adjOut = &f.destination.adjOut
		f.destination.reactor = f.r

		recvWire := []byte{24, 10, 50, 0}
		localWire := []byte{24, 10, 51, 0}
		emptyWire := []byte{24, 10, 52, 0}
		survWire := []byte{24, 10, 53, 0}
		survPrefix := netip.MustParsePrefix("10.53.0.0/24")

		require.NoError(t, ownershipWriterForward(t, f.destination, f.source, rfc4271ProofRelayBody(recvWire, true, 10), false))
		revRecv := f.destination.session.sentReceipt.MessageID()
		require.NoError(t, f.destination.session.SendUpdate(ownershipWriterUpdate(t, rfc4271ProofRelayBody(localWire, true, 20))))
		revLocal := f.destination.session.sentReceipt.MessageID()

		base, err := message.UnpackUpdate(rfc4271ProofRelayBody(survWire, true, 77))
		require.NoError(t, err)
		modifyRaw := makeUpdateBody(slices.Concat(recvWire, localWire, emptyWire), base.PathAttributes, survWire)
		exportLibraryAnswer(t, f.r, func(string) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: modifyRaw}
		}, f.destination)
		f.destination.raiseExportPolicyFrom(revLocal + 1)

		wn, err := nlri.NewWireNLRI(family.IPv4Unicast, survWire, false)
		require.NoError(t, err)
		batch := staleReadvertiseBatch(t)
		batch.NLRIs = []nlri.NLRI{wn}
		batch.Replay = bgptypes.ReplayRefresh
		batch.SentOwnerMessage = 0

		adapter := &reactorAPIAdapter{r: f.r}
		facts := announceFactsFor(f.destination, batch.Family, netip.MustParseAddr(unownedFenceNextHopV4), false, f.destination.negotiated.Load())
		before := len(aigpSocketBodies(t, f.conn))
		sent, sendErr := adapter.sendStaleReadvertiseUnit(t.Context(), announceTarget{peer: f.destination, session: f.destination.session},
			&batch, facts, message.MaxMsgLen, make([]byte, message.MaxMsgLen), make([]byte, message.MaxMsgLen))
		require.NoError(t, sendErr)
		require.True(t, sent)

		written := aigpSocketBodies(t, f.conn)[before:]
		require.Len(t, written, 1, "surviving announcement must be written without explicit withdrawals")
		require.Empty(t, updatePrefixes(t, written[0], true), "unowned stale FilterModify must emit zero WithdrawnRoutes")
		require.Equal(t, []netip.Prefix{survPrefix}, updatePrefixes(t, written[0], false))

		afterRecv := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv4Unicast, recvWire)
		require.True(t, afterRecv.present)
		require.True(t, afterRecv.hasSource)
		require.Equal(t, revRecv, afterRecv.revision)

		afterLocal := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv4Unicast, localWire)
		require.True(t, afterLocal.present)
		require.False(t, afterLocal.hasSource)
		require.Equal(t, revLocal, afterLocal.revision)

		require.False(t, snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv4Unicast, emptyWire).present)
	})

	t.Run("opted-rail/ipv6-explicit-mp-unreach", func(t *testing.T) {
		f := atomicAdmissionMPFixture(t)
		f.destination.session.adjOut = &f.destination.adjOut
		f.destination.reactor = f.r

		recvWire := []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 10}
		localWire := []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 11}
		emptyWire := []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 12}
		survWire := []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 13}
		global := netip.MustParseAddr("2001:db8::1")

		require.NoError(t, ownershipWriterForward(t, f.destination, f.source, atomicRetirementMPNextHopBody(t, recvWire, global.AsSlice(), 10), false))
		revRecv := f.destination.session.sentReceipt.MessageID()
		require.NoError(t, f.destination.session.SendUpdate(ownershipWriterUpdate(t, atomicRetirementMPNextHopBody(t, localWire, global.AsSlice(), 20))))
		revLocal := f.destination.session.sentReceipt.MessageID()

		base, err := message.UnpackUpdate(rfc4271ProofRelayBody(nil, true, 77))
		require.NoError(t, err)
		unreachUpd, err := message.UnpackUpdate(ownershipRailBody(family.IPv6Unicast, true, slices.Concat(recvWire, localWire, emptyWire), 0))
		require.NoError(t, err)
		attrs := slices.Concat(base.PathAttributes, buildMPReachSource(2, 1, global.AsSlice(), survWire), unreachUpd.PathAttributes)
		modifyRaw := makeUpdateBody(nil, attrs, nil)

		exportLibraryAnswer(t, f.r, func(string) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: modifyRaw}
		}, f.destination)
		f.destination.raiseExportPolicyFrom(revLocal + 1)

		wn, err := nlri.NewWireNLRI(family.IPv6Unicast, survWire, false)
		require.NoError(t, err)
		batch := staleReadvertiseBatch(t)
		batch.Family = family.IPv6Unicast
		batch.NextHop = bgptypes.NewNextHopExplicit(global)
		batch.NLRIs = []nlri.NLRI{wn}
		batch.Replay = bgptypes.ReplayRefresh
		batch.SentOwnerMessage = 0

		adapter := &reactorAPIAdapter{r: f.r}
		facts := announceFactsFor(f.destination, batch.Family, global, false, f.destination.negotiated.Load())
		before := len(aigpSocketBodies(t, f.conn))
		sent, sendErr := adapter.sendStaleReadvertiseUnit(t.Context(), announceTarget{peer: f.destination, session: f.destination.session},
			&batch, facts, message.MaxMsgLen, make([]byte, message.MaxMsgLen), make([]byte, message.MaxMsgLen))
		require.NoError(t, sendErr)
		require.True(t, sent)

		written := aigpSocketBodies(t, f.conn)[before:]
		require.Len(t, written, 1, "surviving IPv6 announcement must be written without MP_UNREACH")
		upd := wireu.NewWireUpdate(written[0], f.ctxID)
		withdrawn, wdErr := upd.MPUnreach()
		require.NoError(t, wdErr)
		require.Nil(t, withdrawn, "unowned stale FilterModify must emit zero MP_UNREACH_NLRI")
		announced, reachErr := upd.MPReach()
		require.NoError(t, reachErr)
		require.NotNil(t, announced)
		require.Equal(t, survWire, announced.NLRIBytes())

		afterRecv := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv6Unicast, recvWire)
		require.True(t, afterRecv.present)
		require.True(t, afterRecv.hasSource)
		require.Equal(t, revRecv, afterRecv.revision)

		afterLocal := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv6Unicast, localWire)
		require.True(t, afterLocal.present)
		require.False(t, afterLocal.hasSource)
		require.Equal(t, revLocal, afterLocal.revision)

		require.False(t, snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv6Unicast, emptyWire).present)
	})

	nonOptedCases := []struct {
		name               string
		withPrePolicyInput bool
	}{
		{name: "non-opted-peer/pre-policy-announce", withPrePolicyInput: true},
		{name: "non-opted-peer/no-pre-policy-rail", withPrePolicyInput: false},
	}
	for _, tc := range nonOptedCases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAIGPReplayFixture(t, nil)
			f.destination.session.adjOut = &f.destination.adjOut
			f.destination.reactor = f.r

			adapter := &reactorAPIAdapter{r: f.r}
			require.False(t, adapter.staleRailToward(f.destination), "peer must take the non-opted stale path")

			recvWire := []byte{24, 10, 60, 0}
			localWire := []byte{24, 10, 61, 0}
			emptyWire := []byte{24, 10, 62, 0}
			survWire := []byte{24, 10, 63, 0}
			survPrefix := netip.MustParsePrefix("10.63.0.0/24")

			require.NoError(t, ownershipWriterForward(t, f.destination, f.source, rfc4271ProofRelayBody(recvWire, true, 10), false))
			revRecv := f.destination.session.sentReceipt.MessageID()
			require.NoError(t, f.destination.session.SendUpdate(ownershipWriterUpdate(t, rfc4271ProofRelayBody(localWire, true, 20))))
			revLocal := f.destination.session.sentReceipt.MessageID()

			base, err := message.UnpackUpdate(rfc4271ProofRelayBody(survWire, true, 77))
			require.NoError(t, err)
			overrideBody := makeUpdateBody(slices.Concat(recvWire, localWire, emptyWire), base.PathAttributes, survWire)
			followBody := makeUpdateBody(slices.Concat(recvWire, localWire, emptyWire), nil, nil)

			gateCalled := false
			f.destination.session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
				gateCalled = true
				return false, overrideBody, [][]byte{followBody}
			}

			wn, err := nlri.NewWireNLRI(family.IPv4Unicast, survWire, false)
			require.NoError(t, err)
			batch := staleReadvertiseBatch(t)
			batch.NLRIs = []nlri.NLRI{wn}
			batch.Replay = bgptypes.ReplayRefresh
			batch.SentOwnerMessage = 0
			if tc.withPrePolicyInput {
				batch.PrePolicy = wireu.PrePolicyInput{
					Rail:               wireu.PrePolicyRailAnnounce,
					ASN4:               true,
					AttributesDistinct: true,
					Attributes:         bytes.Clone(base.PathAttributes),
				}
			}

			before := len(aigpSocketBodies(t, f.conn))
			var out rpc.UpdateRouteOutput
			err = adapter.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.destination}, &batch, plugin.Sender{}, nil, nil, PeerState(0), &out)
			require.NoError(t, err)
			require.True(t, gateCalled, "non-opted stale batch must reach the ordinary egress gate")

			written := aigpSocketBodies(t, f.conn)[before:]
			require.Len(t, written, 1, "only surviving announcement must reach the wire; both follow and override withdrawals must fail closed")
			require.Empty(t, updatePrefixes(t, written[0], true), "unowned stale batch on non-opted peer must emit zero withdrawals")
			require.Equal(t, []netip.Prefix{survPrefix}, updatePrefixes(t, written[0], false))

			afterRecv := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv4Unicast, recvWire)
			require.True(t, afterRecv.present)
			require.True(t, afterRecv.hasSource)
			require.Equal(t, revRecv, afterRecv.revision)

			afterLocal := snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv4Unicast, localWire)
			require.True(t, afterLocal.present)
			require.False(t, afterLocal.hasSource)
			require.Equal(t, revLocal, afterLocal.revision)

			require.False(t, snapshotAdjOutRoute(t, f.destination.session.adjOut, family.IPv4Unicast, emptyWire).present)
		})
	}
}

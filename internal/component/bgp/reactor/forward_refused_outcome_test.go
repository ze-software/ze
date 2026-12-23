// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: forward_failure_verdict_test.go -- the verdict for one destination
// Related: forward_refused_paths_test.go -- the refusals read on the wire
// Related: filter_failing_transport_test.go -- the export filter that cannot answer

package reactor

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedOutcomeA and refusedOutcomeB are the two IPv4 prefixes these tests
// relay, outside the range the rail fixture's fences use.
var (
	refusedOutcomeA = []byte{24, 203, 0, 113}
	refusedOutcomeB = []byte{24, 198, 18, 1}
)

// refusedOutcomeMixed returns body, an UPDATE that withdraws nothing, with
// withdrawn as its Withdrawn Routes field.
func refusedOutcomeMixed(t *testing.T, withdrawn, body []byte) []byte {
	t.Helper()
	require.Zero(t, binary.BigEndian.Uint16(body), "setup: the body has no Withdrawn Routes")
	out := []byte{0, byte(len(withdrawn))}
	out = append(out, withdrawn...)
	return append(out, body[2:]...)
}

// TestForwardTallyOutcome covers what one section of a fan-out reports.
//
// VALIDATES: a withdrawal sent in place of an announcement is reported as such,
// and never hides a message that was dropped.
// PREVENTS: a refused route read as delivered, and a dropped destination read
// as settled because another one was sent a withdrawal.
func TestForwardTallyOutcome(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tally forwardTally
		want  error
	}{
		{name: "one delivery", tally: forwardTally{owed: 1, dispatched: 1}},
		{name: "a delivery beside a drop", tally: forwardTally{owed: 2, dispatched: 1}},
		{name: "one refusal", tally: forwardTally{owed: 1, dispatched: 1, refused: 1}, want: errForwardWithdrawn},
		{name: "a refusal beside a delivery", tally: forwardTally{owed: 2, dispatched: 2, refused: 1}},
		{name: "a refusal beside a drop", tally: forwardTally{owed: 2, dispatched: 1, refused: 1}, want: errNoEstablishedPeersToForwardTo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.tally.outcome()
			if tc.want == nil {
				assert.NoError(t, got)
				return
			}
			assert.ErrorIs(t, got, tc.want)
		})
	}
}

// TestForwardSectionErrorsKeepTheRetry merges the sections of one UPDATE in
// both orders.
//
// VALIDATES: a section that is owed a retry outranks a refused one whichever
// comes first, and a policy suppression outranks neither.
// PREVENTS: a caller told that nothing is owed while one section was dropped.
func TestForwardSectionErrorsKeepTheRetry(t *testing.T) {
	refused := forwardResult{err: errForwardWithdrawn, dispatched: true}
	dropped := forwardResult{err: errNoEstablishedPeersToForwardTo}
	suppressed := forwardResult{err: errAllDestinationsSuppressed}
	for _, tc := range []struct {
		name  string
		parts []forwardResult
		want  error
	}{
		{name: "refused then dropped", parts: []forwardResult{refused, dropped}, want: errNoEstablishedPeersToForwardTo},
		{name: "dropped then refused", parts: []forwardResult{dropped, refused}, want: errNoEstablishedPeersToForwardTo},
		{name: "refused then suppressed", parts: []forwardResult{refused, suppressed}, want: errForwardWithdrawn},
		{name: "suppressed then refused", parts: []forwardResult{suppressed, refused}, want: errForwardWithdrawn},
		{name: "every section suppressed", parts: []forwardResult{suppressed, suppressed}, want: errAllDestinationsSuppressed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var result forwardResult
			for _, part := range tc.parts {
				result.mergeSection(part)
			}
			result.finishSections()
			assert.ErrorIs(t, result.outcome(), tc.want)
		})
	}
}

// TestForwardRefusedBesideDroppedDestination forwards one UPDATE to a
// destination it cannot be built for and to one that has no forwarding facts.
//
// VALIDATES: the first destination is sent the withdrawal, and the caller is
// told of the second one's drop, which is owed a retry.
// PREVENTS: errForwardWithdrawn hiding a destination that was sent nothing.
func TestForwardRefusedBesideDroppedDestination(t *testing.T) {
	ctx := bgpctx.EncodingContextForASN4(true)
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)

	dst := makeNextHopSelfIBGPPeer(t, "10.0.0.2", ctx, ctxID)
	f := newVerdictFixture(t, dst, modBufTestPayload(), ctxID)
	f.reactor.attrModHandlers = map[uint8]filterapi.AttrModHandler{}
	dropped := makeNextHopSelfIBGPPeer(t, "10.0.0.7", ctx, ctxID)
	f.reactor.peers[dropped.Settings().PeerKey()] = dropped
	dropped.fwdFacts.Store(nil)
	require.Nil(t, dropped.forwardFacts(), "setup: the second destination cannot be served")

	got := f.adapter.forwardUpdateCore(f.update, f.id, []*Peer{f.dst, dropped}, forwardSourceInfo{
		resolved: true, globalLocalAS: 65000,
	})
	require.ErrorIs(t, got, errNoEstablishedPeersToForwardTo, "the drop is owed a retry")
	assert.NotErrorIs(t, got, errForwardWithdrawn)

	f.reactor.fwdPool.Stop()
	sent := f.sent()
	require.Len(t, sent, 1)
	update, err := message.UnpackUpdate(sent[0])
	require.NoError(t, err)
	assert.Equal(t, []byte{24, 10, 0, 0}, update.WithdrawnRoutes, "the first destination still loses the old version")
	assert.Empty(t, update.NLRI)
}

// TestRelayCountsRefusedRouteAsSettled relays a stored route, then a version of
// it that is too large for the peer.
//
// VALIDATES: the relay answers success for the refused route, so its owner
// replays nothing and does not stop at that chunk, while the peer loses the
// version it held and the refusal is counted for `show doctor`.
// PREVENTS: bgp-rr, bgp-rs and bgp-adj-rib-in sending the same refused bytes
// again without end.
func TestRelayCountsRefusedRouteAsSettled(t *testing.T) {
	f := ownershipRailNew(t, nil)
	f.r.clock = clock.RealClock{}
	f.source.recvCtxID = f.ctxID
	// The source session is established before the first relay. The fixture does
	// this at its first publish, which is the marker below: the source's session
	// generation then changes while the withdrawal is queued, and the worker drops
	// the item as one of an ended session.
	captureRecoveryFixtureOrigin(t, f.source, f.source.currentSession(), f.ctxID)
	store := func(body []byte) rpc.StoredRoute {
		parsed, err := message.UnpackUpdate(body)
		require.NoError(t, err)
		_, _, nextHop, found := attribute.AttrFind(parsed.PathAttributes, attribute.AttrNextHop)
		require.True(t, found, "setup: the stored announcement has a next hop")
		return rpc.StoredRoute{SourcePeer: f.source.Settings().Address.String(),
			SourcePolicyEpoch: f.source.sourcePolicyEpoch.Load(), Family: family.IPv4Unicast.String(),
			AttrHex: hex.EncodeToString(parsed.PathAttributes), NLRIHex: hex.EncodeToString(refusedOutcomeA),
			NextHopHex: hex.EncodeToString(nextHop), MsgID: nextMsgID(), NLRIFraming: rpc.NLRIFramingPrefixOnly}
	}
	api := &reactorAPIAdapter{r: f.r}
	first := ownershipRailBody(family.IPv4Unicast, false, refusedOutcomeA, 1)
	require.NoError(t, api.RelayStoredRoute(f.destination.Settings().Address, []rpc.StoredRoute{store(first)}, plugin.OperatorSender()))
	f.await(t, 1, refusedOutcomeA)

	large := refusedUpdatePad(t, ownershipRailBody(family.IPv4Unicast, false, refusedOutcomeA, 2), 1100)
	require.Greater(t, message.HeaderLen+len(large), message.MaxMsgLen, "setup: the second version does not fit")
	require.NoError(t, api.RelayStoredRoute(f.destination.Settings().Address, []rpc.StoredRoute{store(large)}, plugin.OperatorSender()),
		"a refused route is settled")
	f.marker(t, "cached", 90)

	got := refusedUpdateEvents(t, f.conn.written(), f.destination.sendCtx.Load(), family.IPv4Unicast, message.MaxMsgLen)
	require.Len(t, got, 2, "the version that fits, then its withdrawal: %+v", got)
	assert.Equal(t, byte(1), got[0].origin)
	assert.True(t, got[1].withdraw)
	assert.Equal(t, got[0].key, got[1].key)
	assert.Equal(t, uint64(1), refusedPathCount(f.destination, forwardSizeExceeded))
}

// TestFailedExportPolicyStillSendsCarriedWithdrawals announces two prefixes to a
// peer, then relays UPDATEs while the peer's export filter cannot answer.
//
// VALIDATES: the withdrawals an UPDATE carries reach the peer, because export
// policy decides about announced routes only (RFC 4271 Section 9.1.3). The
// announced routes stay as they are: neither sent nor withdrawn, and reported
// as a drop. An UPDATE that only withdraws is a delivery. A prefix that is both
// withdrawn and announced is not withdrawn (RFC 4271 Section 4.3).
// PREVENTS: a peer keeping a route its source withdrew, because a filter was
// unavailable when the withdrawal passed.
func TestFailedExportPolicyStillSendsCarriedWithdrawals(t *testing.T) {
	fam := family.IPv4Unicast
	announceB := ownershipRailBody(fam, false, refusedOutcomeB, 2)
	for _, tc := range []struct {
		name     string
		body     []byte
		want     error
		withdraw bool
	}{
		{name: "withdraws A and announces B", body: refusedOutcomeMixed(t, refusedOutcomeA, announceB),
			want: errNoEstablishedPeersToForwardTo, withdraw: true},
		{name: "withdraws A only", body: ownershipRailBody(fam, true, refusedOutcomeA, 0), withdraw: true},
		{name: "announces B only", body: announceB, want: errNoEstablishedPeersToForwardTo},
		{name: "withdraws and announces B", body: refusedOutcomeMixed(t, refusedOutcomeB, announceB),
			want: errNoEstablishedPeersToForwardTo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			accepting := f.destination.settings.ExportPolicy
			f.send(t, "cached", f.source, f.ctxID, ownershipRailBody(fam, false, refusedOutcomeA, 1))
			f.send(t, "cached", f.source, f.ctxID, ownershipRailBody(fam, false, refusedOutcomeB, 1))
			f.await(t, 1, refusedOutcomeB)

			failing := failingAnswerTransport(errors.New("the filter plugin is gone"))
			f.r.filterTransportSeam = failing
			f.r.orderedEgressSteps = buildOrderedEgressSteps()
			f.destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
			f.destination.refreshForwardFacts()

			update := f.publish(t, f.source, f.ctxID, tc.body)
			info, err := originalCachedSource(update)
			require.NoError(t, err)
			got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
			require.NotZero(t, failing.calls(), "setup: the export filter was asked and failed")
			if tc.want == nil {
				require.NoError(t, got)
			} else {
				require.ErrorIs(t, got, tc.want, "the announced route was not sent, and the caller is told")
			}

			f.destination.settings.ExportPolicy = accepting
			f.destination.refreshForwardFacts()
			f.marker(t, "cached", 90)

			events := refusedUpdateEvents(t, f.conn.written(), f.destination.sendCtx.Load(), fam, message.MaxMsgLen)
			if !tc.withdraw {
				require.Len(t, events, 2, "nothing follows the two announcements: %+v", events)
				return
			}
			require.Len(t, events, 3, "the two announcements, then the withdrawal: %+v", events)
			assert.True(t, events[2].withdraw)
			assert.Equal(t, events[0].key, events[2].key, "A is withdrawn, and B keeps the version the peer holds")
		})
	}
}

// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: forward_refused_paths_test.go -- refusedPathCount, refusedPathAddAttr
// Related: forward_refused_outcome_test.go -- what one refused UPDATE reports to its caller
// Related: session_paths_limit_recovery_test.go -- recoveryLimitedRail

package reactor

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedSurvivorAttributes makes a survivor that no 4096-octet UPDATE carries.
func refusedSurvivorAttributes() []byte {
	return append(slices.Clone(rfc8212RecoveryAttributes), communitiesAttr(1100)...)
}

// TestPathsLimitRefusedSurvivorKeepsHeldPaths lets a peer hold two paths, its
// limit, then contests the route. The RIB ranks a path of another source first,
// which is too large for the peer, and one of the held paths second.
//
// VALIDATES: a survivor that cannot be sent takes no slot and outranks no held
// path (draft-abraitis-idr-addpath-paths-limit Section 3), so nothing is written
// and the peer keeps both paths.
// PREVENTS: the election withdrawing a held path in favor of one never sent.
func TestPathsLimitRefusedSurvivorKeepsHeldPaths(t *testing.T) {
	r, destination, _, conn := recoveryLimitedRail(t)
	// The rail changes the send context after the peer's forwarding facts were
	// built. A real session builds them after it negotiates ADD-PATH, and with the
	// old ones the forward rail writes NLRI with no Path Identifier.
	destination.refreshForwardFacts()
	source, _ := newAnnouncePeer(t, "192.0.2.10")
	source.recvCtxID = destination.sendContextID()
	r.peers[source.Settings().PeerKey()] = source
	held := [][]byte{{0, 0, 0, 0, 24, 192, 0, 2}, {0, 0, 0, 7, 24, 192, 0, 2}}
	for _, raw := range held {
		require.NoError(t, ownershipWriterForward(t, destination, source,
			ownershipRailBody(family.IPv4Unicast, false, raw, 0), false))
	}
	recoveryOwnerStart(t, r, destination)
	better, _ := newAnnouncePeer(t, "192.0.2.11")
	better.recvCtxID = destination.sendContextID()
	r.peers[better.Settings().PeerKey()] = better
	attachRecoveryOwner(t, r, source, better)
	original := captureRecoveryFixtureOrigin(t, better, better.currentSession(), destination.sendContextID())
	large := rfc8212RecoverySurvivor(original, better.advanceSourcePolicyEpoch(), []byte{0, 0, 0, 1, 24, 192, 0, 2}, 41)
	large.PathID, large.AddPath, large.Attributes = 1, true, refusedSurvivorAttributes()
	kept := ribevents.RecoveryRoute{Source: source.Settings().Address, SourceOwner: source.sourceOwner,
		NLRI: held[0], AddPath: true, Attributes: rfc8212RecoveryAttributes, NextHop: []byte{192, 0, 2, 1}}
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		outcomes := make([]ribevents.RecoveryOutcome, len(request.Keys))
		for i := range request.Keys {
			outcomes[i] = ribevents.RecoveryOutcome{NLRI: request.Keys[i].NLRI,
				Survivors: []ribevents.RecoveryRoute{large, kept}}
		}
		return outcomes, nil
	})
	t.Cleanup(owner.Close)
	setup := conn.written()
	require.Len(t, recoveryWrittenUpdates(t, setup), len(held), "setup: both paths fit the limit")

	require.NoError(t, ownershipWriterForward(t, destination, source,
		ownershipRailBody(family.IPv4Unicast, false, []byte{0, 0, 0, 9, 24, 192, 0, 2}, 0), false))

	lowEventually(t, func() bool { return refusedPathCount(destination, forwardSizeExceeded) != 0 },
		"the election meets the path that does not fit")
	lowEventually(t, func() bool {
		destination.adjOut.mu.Lock()
		defer destination.adjOut.mu.Unlock()
		return len(destination.adjOut.owed) == 0
	}, "the election is decided")
	require.Empty(t, recoveryWrittenUpdates(t, conn.written()[len(setup):]), "the peer keeps both paths it holds")
}

// TestRecoveryRefusedSurvivorYieldsToNext ends the source of a held route. The
// RIB ranks a route that is too large for the peer first and one that fits
// second.
//
// VALIDATES: the recovery election releases the withdrawal staged for the route
// it cannot send and announces the next one in place of the departed route.
// PREVENTS: a peer losing a prefix that another source can still serve.
func TestRecoveryRefusedSurvivorYieldsToNext(t *testing.T) {
	rail := newOwedRail(t)
	large := adjOutTestOtherSource(rail.r, rail.source)
	fits := rfc8212RecoverySource(rail.r, rail.source, "10.0.0.4", 0x01020304)
	attachRecoveryOwner(t, rail.r, rail.source, large, fits)
	p := []byte{24, 192, 0, 2}
	adjOutTestForward(t, rail.destination, rail.source, p, 11)
	before := len(recoveryWrittenUpdates(t, rail.conn.written()))
	survivor := func(source *Peer, message uint64) ribevents.RecoveryRoute {
		original := captureRecoveryFixtureOrigin(t, source, recoveryFixtureSession(t, source, rail.source.sendCtxID), rail.source.sendCtxID)
		return rfc8212RecoverySurvivor(original, source.advanceSourcePolicyEpoch(), p, message)
	}
	first, second := survivor(large, 21), survivor(fits, 31)
	first.Attributes = refusedSurvivorAttributes()

	rail.source.advanceForwardGeneration() // The holder's session ended.
	done := rail.departure(t, rail.source.Settings().Address, rail.source.sourceOwner, "192.0.2.0/24")
	rail.request(t)
	rail.release <- func(request ribevents.RecoveryRequest) []ribevents.RecoveryOutcome {
		outcomes := recoverySurvivorAnswer(request, p, first)
		for i := range outcomes {
			outcomes[i].Survivors = append(outcomes[i].Survivors, second)
		}
		return outcomes
	}

	require.NoError(t, departureResult(t, done))
	assert.Equal(t, uint64(1), refusedPathCount(rail.destination, forwardSizeExceeded))
	written := recoveryWrittenUpdates(t, rail.conn.written())[before:]
	require.Len(t, written, 1, "exactly one UPDATE: the replacement")
	assert.Equal(t, p, written[0].NLRI)
	entry, found := adjOutTestEntry(rail.destination)
	require.True(t, found)
	assert.Same(t, fits, entry.owner.source, "the peer holds the route that fits")
}

// TestForwardRefusedSectionBesideAnnouncedSection covers an UPDATE that is
// forwarded in sections, one announced and one refused.
//
// VALIDATES: the forward is a success when any section was announced, in either
// order, and a drop that is owed a retry still outranks it. A real mixed UPDATE
// with AIGP, whose IPv6 route needs a Path Identifier its lost source receipt
// cannot give, reports success because its IPv4 route was announced.
// PREVENTS: the forward command answering "route not announced" for an UPDATE
// that was partly announced.
func TestForwardRefusedSectionBesideAnnouncedSection(t *testing.T) {
	refused := forwardResult{err: errForwardWithdrawn, dispatched: true}
	announced := forwardResult{dispatched: true, announced: true}
	withdrawn := forwardResult{dispatched: true}
	dropped := forwardResult{err: errNoEstablishedPeersToForwardTo}
	for _, tc := range []struct {
		name  string
		parts []forwardResult
		want  error
	}{
		{name: "announced then refused", parts: []forwardResult{announced, refused}},
		{name: "refused then announced", parts: []forwardResult{refused, announced}},
		{name: "a section that only withdraws", parts: []forwardResult{withdrawn, refused}, want: errForwardWithdrawn},
		{name: "a drop beside them", parts: []forwardResult{announced, refused, dropped}, want: errNoEstablishedPeersToForwardTo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var result forwardResult
			for _, part := range tc.parts {
				result.mergeSection(part)
			}
			result.finishSections()
			if tc.want == nil {
				require.NoError(t, result.outcome())
				return
			}
			require.ErrorIs(t, result.outcome(), tc.want)
		})
	}

	t.Run("a mixed UPDATE with AIGP", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv6Unicast: true})
		ctxID, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		refusedUpdateNegotiate(f.destination, ctx, ctxID, family.IPv6Unicast, false)
		body := refusedPathAddAttr(t, ownershipRailBody(family.IPv4Unicast, false, refusedOutcomeA, 2),
			mixedReach(1, netip.MustParseAddr("2001:db8::1").AsSlice(), append([]byte{0, 0, 0, 7}, mixedV6Prefix...)))
		body = refusedPathAddAttr(t, body, mixedAttr(byte(attribute.AttrAIGP), []byte{1, 0, 11, 0, 0, 0, 0, 0, 0, 0, 5}))
		update := f.publish(t, f.source, ctxID, body)
		info, err := originalCachedSource(update)
		require.NoError(t, err)
		update.SourceReceipt = 0

		got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
		require.Equal(t, uint64(1), refusedPathCount(f.destination, forwardPathOriginMissing), "setup: the IPv6 section is refused")
		require.NoError(t, got, "the IPv4 section was announced")
		f.await(t, 2, refusedOutcomeA)
	})
}

// TestForwardTwoFamilyRefusalCountedOnce sends one UPDATE too large for the
// peer that announces an IPv6 route and withdraws an IPv4 one.
//
// VALIDATES: each path counts one refusal. The general rail judges the UPDATE
// whole, so it counts both routes; the fast rail judges it by section, so it
// counts only the announcement that did not fit.
// PREVENTS: the fast rail counting the refusal before it hands the UPDATE to the
// pass that judges it again and counts it too.
func TestForwardTwoFamilyRefusalCountedOnce(t *testing.T) {
	for _, tc := range []struct {
		path string
		want uint64
	}{
		{path: "cached", want: 2},
		{path: "direct", want: 1},
		{path: "handed-back", want: 2},
	} {
		t.Run(tc.path, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			refusedUpdateNegotiate(f.destination, f.destination.sendCtx.Load(), f.ctxID, family.IPv6Unicast, false)
			raw6 := ownershipRailNative(family.IPv6Unicast, 0, 1, false, 0)[4:]
			body := refusedPathAddAttr(t, ownershipRailBody(family.IPv6Unicast, false, raw6, 2),
				mixedAttr(byte(attribute.AttrMPUnreachNLRI), mixedUnreachValue(1, 1, syncOrderPrefixWire)))
			body = refusedUpdatePad(t, body, 1100)
			require.Greater(t, message.HeaderLen+len(body), message.MaxMsgLen, "setup: the UPDATE does not fit")
			if tc.path == "handed-back" {
				f.r.filterTransportSeam = &answerTransport{reads: []string{"prefix"}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
				}}
				f.destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, "refused-count")
				f.destination.refreshForwardFacts()
				update := f.publish(t, f.source, f.ctxID, body)
				skipped, _ := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
				require.Len(t, skipped, 1, "setup: the fast rail hands the destination back")
				require.NoError(t, (&reactorAPIAdapter{r: f.r}).ForwardUpdatesDirect([]uint64{f.id},
					[]netip.AddrPort{f.destination.Settings().PeerKey()}, "route-server", plugin.OperatorSender()))
			} else {
				f.send(t, tc.path, f.source, f.ctxID, body)
			}
			assert.Equal(t, tc.want, refusedPathCount(f.destination, forwardSizeExceeded))
		})
	}
}

// TestFailedExportFilterCountsAnnouncedOnly relays UPDATEs while the peer's
// export filter cannot answer.
//
// VALIDATES: the filter failure counts the announced route it kept back, and
// not the withdrawal that was still sent.
// PREVENTS: `show doctor` reporting a delivered withdrawal as a refused route.
func TestFailedExportFilterCountsAnnouncedOnly(t *testing.T) {
	fam := family.IPv4Unicast
	for _, tc := range []struct {
		name string
		body []byte
		want uint64
	}{
		{name: "withdraws A and announces B",
			body: refusedOutcomeMixed(t, refusedOutcomeA, ownershipRailBody(fam, false, refusedOutcomeB, 2)), want: 1},
		{name: "withdraws A only", body: ownershipRailBody(fam, true, refusedOutcomeA, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			failing := failingAnswerTransport(errors.New("the filter plugin is gone"))
			f.r.filterTransportSeam = failing
			f.r.orderedEgressSteps = buildOrderedEgressSteps()
			f.destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
			f.destination.refreshForwardFacts()
			update := f.publish(t, f.source, f.ctxID, tc.body)
			info, err := originalCachedSource(update)
			require.NoError(t, err)
			got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
			if tc.want == 0 {
				require.NoError(t, got, "a withdrawal is delivered whatever the policy would have answered")
			} else {
				require.ErrorIs(t, got, errNoEstablishedPeersToForwardTo)
			}
			require.NotZero(t, failing.calls(), "setup: the export filter was asked and failed")
			assert.Equal(t, tc.want, refusedPathCount(f.destination, filterMemberFailed))
		})
	}
}

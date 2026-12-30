// Design: docs/architecture/bgp/structural-forwarding.md -- a refresh and an export filter that gives no answer
// Related: refresh_filter_unanswered_test.go -- the same rules for a route that is not stale, and the replay transaction
// Related: reactor_api_batch.go -- the plain resend of a stale route
// Related: election_retained_test.go -- electionFixture, a client whose elections the test runs

package reactor

import (
	"bytes"
	"net/netip"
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
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// staleRefreshTransport is an electionFilterTransport whose filter runs on the stale
// rail when opted is set, as llgr-egress does.
type staleRefreshTransport struct {
	*electionFilterTransport
	opted bool
}

func (s *staleRefreshTransport) FilterReadvertise(pluginName, _ string) (readvertise, ok bool) {
	return s.opted, pluginName == answerPlugin
}

// newHangingStaleFilter is a filter that never answers, with on-error reject.
func newHangingStaleFilter(opted bool) *staleRefreshTransport {
	return &staleRefreshTransport{opted: opted, electionFilterTransport: newElectionFilterTransport(rpc.OnErrorReject,
		func(int, rpc.FilterUpdateInput) error { return errRefreshFilterHangs })}
}

// heldReceipt is the sent receipt of the one route that the client holds.
func (e *electionFixture) heldReceipt() uint64 {
	e.t.Helper()
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	require.Len(e.t, table.routes, 1, "the client holds the route")
	for _, entry := range table.routes {
		return entry.revision
	}
	return 0
}

// TestPlainResendWritesStaleRouteAtOnce resends a retained route of a source that is
// gone with one plain command, as clear bgp rib out does. A process that answers
// elections runs.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (z): a route that the client
// may hold is written, and one that a filter withdraws or rejects is withdrawn at
// once. Neither is left to an election. The sent event tells bgp-rib that the route is
// gone. A rejection outside a refresh writes nothing, as before.
// PREVENTS: a neighbor that drops at the EoRR a route that Ze records as sent.
// Method: the filter stands for llgr-egress.
// Break: drop the denyExpected call of sendBatchUpdatePreFiltered, and both denials are
// owed to an election. Answer false for staleSuppress of a refresh in applyStaleOutcome,
// and the rejected route is neither sent nor withdrawn.
func TestPlainResendWritesStaleRouteAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		action  rpc.FilterAction
		refresh bool
		want    string // "announce", "withdraw" or nothing.
	}{
		{"accepted", rpc.FilterAccept, true, "announce"},
		{"withdrawn", rpc.FilterWithdraw, true, "withdraw"},
		{"rejected", rpc.FilterReject, true, "withdraw"},
		{"rejected outside a refresh", rpc.FilterReject, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.kept, electionPrefix)
			e.retained(e.kept)
			require.True(t, e.session.recoveryOwedFor(e.kept.peer), "control: a process elects for the source")
			e.r.filterTransportSeam = &readvertiseAnswerTransport{optIn: true, answerTransport: &answerTransport{
				reads: []string{"prefix"}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					return rpc.FilterUpdateOutput{Action: tc.action}
				}}}
			receipt := e.heldReceipt()
			batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, electionPrefix, 0, false), e.kept.peer.addrString)
			batch.Attrs.AddCommunityValue(uint32(attribute.CommunityLLGRStale))
			batch.Stale = 2
			batch.SentOwnerMessage = receipt
			batch.SourcePolicyEpoch = e.kept.peer.sourcePolicyEpoch.Load()
			batch.Replay = bgptypes.ReplayRefresh
			if tc.refresh {
				batch.ReplayFilters = bgptypes.NewReplayFilters(false)
			}
			sender, err := plugin.OperatorSender().WithDestination(e.dst.sourceOwner, e.session.initialReplay.Load())
			require.NoError(t, err)
			sent := captureReplaySentEvents(e.session)
			offset := len(e.conn.written())

			_, err = (&reactorAPIAdapter{r: e.r}).AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
			require.Zero(t, e.owedCount(), "nothing is left to an election")
			bodies := updateBodies(t, e.conn.written()[offset:])
			if tc.want == "" {
				require.Empty(t, bodies)
				require.Equal(t, receipt, e.heldReceipt())
				return
			}
			require.NoError(t, err)
			require.Len(t, bodies, 1)
			require.Len(t, *sent, 1)
			if tc.want == "announce" {
				require.True(t, bodyIsReachable(bodies[0]))
				require.Empty(t, (*sent)[0].transition)
				require.Equal(t, receipt, e.heldReceipt())
				return
			}
			require.Len(t, updatePrefixes(t, bodies[0], true), 1)
			require.False(t, bodyIsReachable(bodies[0]))
			require.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, (*sent)[0].transition)
			require.Equal(t, receipt, (*sent)[0].prior, "bgp-rib drops the record of that receipt")
		})
	}
}

// TestRemovalOfPartlyDeniedResendIsWrittenAtOnce resends an UPDATE from which export
// policy took one route out, while a process answers elections.
//
// VALIDATES: AC-27 (z): the removal is written at once, and its sent event says so.
// PREVENTS: a denied part of a refresh being left to an election.
// Method: the call takes the removal as the stale rail hands it over, and announces a
// route that the client does not hold, which the writer leaves out.
// Break: drop the denyExpected call of policyRemovalItem.
func TestRemovalOfPartlyDeniedResendIsWrittenAtOnce(t *testing.T) {
	fam := family.IPv4Unicast
	e := newElectionFixture(t)
	e.hold(e.kept, electionPrefix)
	e.retained(e.kept)
	receipt := e.heldReceipt()
	batch := singleRouteBatch(fam, ipv4PrefixNLRI(t, "198.18.9.0/24", 0, false), e.kept.peer.addrString)
	batch.Stale = 2
	batch.SentOwnerMessage = receipt
	batch.Replay = bgptypes.ReplayRefresh
	batch.ReplayFilters = bgptypes.NewReplayFilters(false)
	target := announceTarget{peer: e.dst, session: e.session,
		destinationOwner: e.dst.sourceOwner, destinationSession: e.session.initialReplay.Load()}
	body := ownershipRailBody(fam, false, electionNLRI("198.18.9.0/24"), 1)
	kept, err := message.UnpackUpdate(body)
	require.NoError(t, err)
	removal := ownershipRailBody(fam, true, electionNLRI(electionPrefix), 0)
	sent := captureReplaySentEvents(e.session)
	offset := len(e.conn.written())

	require.NoError(t, target.sendBatchUpdatePreFiltered(t.Context(), kept, body, message.MaxMsgLen, false, &batch, [][]byte{removal}))
	require.Zero(t, e.owedCount(), "nothing is left to an election")
	bodies := updateBodies(t, e.conn.written()[offset:])
	require.Len(t, bodies, 1)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix(electionPrefix)}, updatePrefixes(t, bodies[0], true))
	require.Len(t, *sent, 1)
	require.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, (*sent)[0].transition)
	require.Equal(t, receipt, (*sent)[0].prior)
}

// TestStaleResendGoesOnPastUnansweredRoute resends three stale routes, one per
// UPDATE, through a filter that gives no answer about the first.
//
// VALIDATES: AC-27 (aa): a refresh offers the routes behind it and keeps the failure.
// A filter that hangs is asked once for the whole command. Any other batch stops at
// the failure, as before.
// PREVENTS: one unanswered route keeping back the others of its command.
// Break: answer true for every batch in staleStopsBatch. Drop the allowance in
// staleChainForBatch, and the filter that hangs is asked three times.
func TestStaleResendGoesOnPastUnansweredRoute(t *testing.T) {
	for _, rail := range []struct {
		name  string
		opted bool
	}{{"the filter runs on the stale rail", true}, {"no filter runs on the stale rail", false}} {
		resend := func(t *testing.T, ask func(int, rpc.FilterUpdateInput) error, filters *bgptypes.ReplayFilters) (sent, calls int, err error) {
			t.Helper()
			f := newStaleChangeFixture(t, true, "med")
			f.peer.settings.GroupUpdates = false
			staleBatchThreeRoutes(t, f)
			target := announceTarget{peer: f.peer, session: f.peer.session}
			send := f.a.sendStaleReadvertise
			if rail.opted {
				f.batch.SentOwnerMessage = f.seedOwner(t)
			} else {
				target = staleRefusedReceived(t, f)
				f.batch.PrePolicy.AttributesDistinct = true
				send = f.a.sendStaleForwardWithoutOptedRail
			}
			f.batch.ReplayFilters = filters
			transport := &staleRefreshTransport{opted: rail.opted, electionFilterTransport: newElectionFilterTransport(rpc.OnErrorReject, ask)}
			f.a.r.filterTransportSeam = transport
			before := len(f.conn.written())
			sent, err = send(t.Context(), target, &f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
			require.Len(t, updateBodies(t, f.conn.written()[before:]), sent, "one message per route")
			require.Equal(t, 3, f.heldRoutes(), "no route is withdrawn")
			return sent, transport.calls(), err
		}
		first := func(question int, _ rpc.FilterUpdateInput) error {
			if question == 1 {
				return errElectionFilterSilent
			}
			return nil
		}
		t.Run(rail.name+"/refresh", func(t *testing.T) {
			sent, calls, err := resend(t, first, bgptypes.NewReplayFilters(false))
			require.ErrorIs(t, err, errStaleReadvertiseFilterFailed)
			require.Equal(t, 2, sent, "the two other routes")
			require.Equal(t, 3, calls)
		})
		t.Run(rail.name+"/refresh with a filter that hangs", func(t *testing.T) {
			filters := bgptypes.NewReplayFilters(false)
			sent, calls, err := resend(t, func(int, rpc.FilterUpdateInput) error { return errRefreshFilterHangs }, filters)
			require.ErrorIs(t, err, errStaleReadvertiseFilterFailed)
			require.Zero(t, sent)
			require.Equal(t, 1, calls)
			require.True(t, filters.TimedOut())
			require.ErrorIs(t, filters.Settle(nil), rpc.ErrExportFilterUnanswered)
		})
		t.Run(rail.name+"/no refresh", func(t *testing.T) {
			sent, calls, err := resend(t, first, nil)
			require.ErrorIs(t, err, errStaleReadvertiseFilterFailed)
			require.Zero(t, sent)
			require.Equal(t, 1, calls)
		})
	}
}

// requireUnansweredOffer proves that the offer that gave err and used filters failed
// because the filter behind transport did not answer in time.
func requireUnansweredOffer(t *testing.T, err error, filters *bgptypes.ReplayFilters, transport *staleRefreshTransport) {
	t.Helper()
	require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
	require.NotContains(t, err.Error(), "was not asked")
	require.True(t, filters.TimedOut(), "the answer says that the filter did not answer in time")
	require.Equal(t, 1, transport.calls())
}

// TestReplayRailsNoteFilterThatHangs offers or renews one route on each rail of the
// replay transactions through a filter that never answers.
//
// VALIDATES: AC-27 (aa): each rail reports the filter to bgp-rib, by the cause of its
// own and by filter-timed-out.
// PREVENTS: a rail that asks the filter again for each route of a refresh, 5 seconds
// each under the reactor's lock.
// Break: the first case, chain.allowance in evaluateOriginatedUpdatePlan. The second,
// staleChainSnap.allowance in handleReplayOffer. The third and the fourth, the
// allowance that handleReplayRenew passes for a configured and for a received route.
func TestReplayRailsNoteFilterThatHangs(t *testing.T) {
	t.Run("offer of a stale route Ze originates", func(t *testing.T) {
		f := newRefreshFilterFixture(t, rpc.OnErrorReject, answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter))
		transport := newHangingStaleFilter(true)
		f.api.r.filterTransportSeam = transport
		filters := bgptypes.NewReplayFilters(false)
		batch := f.route(refreshFilterFirst)
		batch.Stale = 1
		batch.SentOwnerMessage = f.held[refreshFilterFirst]
		batch.ReplayFilters = filters
		batch.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1, StaleLevel: 1}
		_, err := f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, boundOperatorSender(t, f.peer))
		requireUnansweredOffer(t, err, filters, transport)
	})
	t.Run("offer of a stale received route under a newer policy", func(t *testing.T) {
		peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
		session := peer.currentSession()
		source, sourceSession, receipt := setupReplaySourcePeer(t, api, "10.0.0.25", 65025, 0x0a000019)
		sent := captureReplaySentEvents(session)
		builder := attribute.NewBuilder()
		builder.SetOrigin(uint8(attribute.OriginIGP))
		builder.SetASPath([]uint32{65025})
		builder.SetNextHopAddr(netip.MustParseAddr("10.0.0.25"))
		attrs := builder.Build()
		route := ipv4PrefixNLRI(t, "198.51.100.0/24", 0, false)
		key, _ := replayKeyNLRIBytes(route, false)
		owner := fwdItem{peer: peer, session: session, authority: adjOutForwarded,
			receivedPeer: source, receivedGeneration: source.forwardGeneration.Load(),
			sourcePolicyEpoch: 1, sourceReceipt: receipt.ID(), sourceMessageID: 66, sourcePeerStr: source.addrString}
		require.NoError(t, session.sendUpdateCounted(t.Context(), &message.Update{PathAttributes: attrs, NLRI: bytes.Clone(key)},
			nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdatePreFiltered))
		require.Len(t, *sent, 1)
		held := (*sent)[0].msgID

		transport := newHangingStaleFilter(true)
		api.r.filterTransportSeam = transport
		peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
		peer.refreshForwardFacts()
		peer.raiseExportPolicyFrom(held + 1)
		filters := bgptypes.NewReplayFilters(false)
		_, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{route}, Attrs: builder,
			NextHop:          bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.25")),
			SentOwnerMessage: held, SourcePolicyEpoch: 1, DestinationOwner: peer.sourceOwner, Stale: 1,
			PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: attrs},
			ReplaySource: bgptypes.ReplaySource{Peer: source.addrString, Owner: source.sourceOwner,
				ConnectionID: sourceSession.connectionID, Message: 66},
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1, StaleLevel: 1},
			ReplayFilters: filters,
		}, sender)
		requireUnansweredOffer(t, err, filters, transport)
	})
	t.Run("renewal of a configured route", func(t *testing.T) {
		peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
		peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("192.0.2.0/24", "192.0.2.1")}
		peer.configuredRecipeEpoch.Store(1)
		transport := newHangingStaleFilter(false)
		api.r.filterTransportSeam = transport
		peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
		peer.refreshForwardFacts()
		key, _ := replayKeyNLRIBytes(ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false), false)
		filters := bgptypes.NewReplayFilters(false)
		_, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{ReplayFilters: filters,
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionRenew, TxID: 1, ConfiguredKey: true,
				Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: key}}, sender)
		requireUnansweredOffer(t, err, filters, transport)
	})
	t.Run("renewal of a received route", func(t *testing.T) {
		transport := newHangingStaleFilter(false)
		filters := bgptypes.NewReplayFilters(false)
		run := renewStale(t, false, 0, func(r *Reactor, batch *bgptypes.NLRIBatch) {
			r.filterTransportSeam = transport
			batch.ReplayFilters = filters
		})
		requireUnansweredOffer(t, run.err, filters, transport)
	})
}

// TestQueuedResendCarriesItsAllowance queues a resend behind the forwards that wait
// for the client.
//
// VALIDATES: the item that the worker judges later has the allowance of its refresh.
// PREVENTS: 5 seconds for each queued route when a filter hangs.
// Break: drop item.refresh in queueBehindForwards.
func TestQueuedResendCarriesItsAllowance(t *testing.T) {
	queued := make(chan *filterAllowance, 1)
	_, _, destination, _, _ := newSyncOrderRailWith(t, func(_ fwdKey, items []fwdItem) {
		for i := range items {
			if items[i].expectedMessage != 0 {
				queued <- items[i].refresh
			}
		}
	})
	destination.testInitialSync().sendingInitialRoutes.Store(0) // The queue is held until then.
	update, err := message.UnpackUpdate(ownershipRailBody(family.IPv4Unicast, false, electionNLRI(electionPrefix), 1))
	require.NoError(t, err)
	filters := bgptypes.NewReplayFilters(true)
	target := announceTarget{peer: destination, session: destination.currentSession()}
	require.NoError(t, target.queueBehindForwards(5, 1, bgptypes.ReplayRefresh, false, false, filters)(t.Context(), update, message.MaxMsgLen, false))
	lowEventually(t, func() bool { return len(queued) == 1 }, "the worker gets the item")
	allowance := <-queued
	require.NotNil(t, allowance)
	require.Same(t, filters, allowance.refresh)
	require.True(t, allowance.exhausted())
}

// TestRetiredSessionOutranksUnansweredFilter ends the session of an offer whose filter
// did not answer either.
//
// VALIDATES: AC-27 (aa): the caller learns that the session ended, and not that its
// neighbor still holds the route.
// PREVENTS: a refresh that is reported as failed for a session that is gone.
// Break: call Settle for every error in AnnounceNLRIBatchResult.
func TestRetiredSessionOutranksUnansweredFilter(t *testing.T) {
	peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
	filters := bgptypes.NewReplayFilters(false)
	filters.NoteUnanswered(exportLibraryFilter, true)
	peer.currentSession().seal()
	_, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{ReplayFilters: filters,
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 1}}, sender)
	require.ErrorIs(t, err, rpc.ErrTargetSessionRetired)
	require.NotErrorIs(t, err, rpc.ErrExportFilterUnanswered)
}

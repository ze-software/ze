// Design: docs/architecture/bgp/structural-forwarding.md -- a refresh and an export filter that gives no answer
// Related: filter_allowance.go -- what a refresh waits for such filters
// Related: election_filter_test.go -- electionFilterTransport, and the same rule in an election

package reactor

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errRefreshFilterHangs is what the plugin server answers for a question that
// reached its time limit. No test waits for it.
var errRefreshFilterHangs = fmt.Errorf("filter-update: %w", context.DeadlineExceeded)

// The three routes that the client of a refreshFilterFixture holds.
const (
	refreshFilterFirst  = "192.0.2.0/24"
	refreshFilterSecond = "198.51.100.0/24"
	refreshFilterThird  = "203.0.113.0/24"
)

// refreshFilterFixture is one client that holds three routes, and the filter
// plugin that its export policy asks. The filter accepts until failure is set.
type refreshFilterFixture struct {
	t         *testing.T
	api       *reactorAPIAdapter
	peer      *Peer
	transport *electionFilterTransport
	sent      *[]capturedReplaySent
	held      map[string]uint64 // The sent receipt of each route.
	failure   error
	tx        uint64
}

func newRefreshFilterFixture(t *testing.T, onError rpc.OnErrorPolicy, policy filterapi.Policy) *refreshFilterFixture {
	t.Helper()
	peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
	f := &refreshFilterFixture{t: t, api: api, peer: peer, sent: captureReplaySentEvents(peer.currentSession()), held: make(map[string]uint64)}
	f.transport = newElectionFilterTransport(onError, func(int, rpc.FilterUpdateInput) error { return f.failure })
	api.r.filterTransportSeam = f.transport
	api.r.orderedEgressSteps = buildOrderedEgressSteps()
	peer.settings.ExportPolicy = policy
	peer.refreshForwardFacts()
	for i, prefix := range []string{refreshFilterFirst, refreshFilterSecond, refreshFilterThird} {
		require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), f.route(prefix), plugin.OperatorSender()))
		require.Len(t, *f.sent, i+1)
		f.held[prefix] = (*f.sent)[i].msgID
	}
	f.transport.sent = nil
	return f
}

func (f *refreshFilterFixture) route(prefix string) bgptypes.NLRIBatch {
	return singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(f.t, prefix, 0, false), "10.0.0.1")
}

// refreshOffer is one way bgp-rib offers a held route again.
type refreshOffer struct {
	name        string
	transaction bool
}

// refreshOffers are the resend of a held route and the offer of a replay
// transaction, which prepares the route and writes nothing.
var refreshOffers = []refreshOffer{{name: "resend"}, {name: "transaction", transaction: true}}

// offer offers prefix again. filters is what the offer says about the filters of
// plugins, nil for a request that says nothing.
func (f *refreshFilterFixture) offer(way refreshOffer, prefix string, filters *bgptypes.ReplayFilters) (*rpc.UpdateRouteOutput, error) {
	f.t.Helper()
	batch := f.route(prefix)
	batch.SentOwnerMessage = f.held[prefix]
	batch.ReplayFilters = filters
	if !way.transaction {
		batch.Replay = bgptypes.ReplayRefresh
		return f.api.AnnounceNLRIBatchResult(f.t.Context(), selector.All(), batch, plugin.OperatorSender())
	}
	f.tx++
	batch.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: f.tx, ConfiguredKey: true}
	sender := boundOperatorSender(f.t, f.peer)
	output, err := f.api.AnnounceNLRIBatchResult(f.t.Context(), selector.All(), batch, sender)
	if err == nil {
		// The next offer is refused while this transaction is open.
		_, ackErr := f.api.AnnounceNLRIBatchResult(f.t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: f.tx}}, sender)
		require.NoError(f.t, ackErr)
	}
	return output, err
}

// requireOffered fails unless the route of the last offer goes to the client:
// written by a resend, prepared by a transaction. before is the number of
// messages the client had been sent.
func (f *refreshFilterFixture) requireOffered(way refreshOffer, output *rpc.UpdateRouteOutput, before int) {
	f.t.Helper()
	if way.transaction {
		require.NotNil(f.t, output.ReplayResult)
		require.Equal(f.t, rpc.ReplayPhasePrepared, output.ReplayResult.Phase)
		require.False(f.t, output.ReplayResult.Denied)
		require.True(f.t, bodyIsReachable(output.ReplayResult.Candidate))
		return
	}
	require.Len(f.t, *f.sent, before+1)
	require.True(f.t, bodyIsReachable((*f.sent)[before].body))
}

// TestRefreshStopsAskingFilterThatHangs offers the routes of one refresh through
// an export filter that gives no answer.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (aa): the first question
// that reaches its time limit is the last one of its offer, the answer says so,
// and an offer with skip-plugin-filters asks no plugin. With on-error reject the
// route is neither sent nor withdrawn and the failure names the filter. With
// accept it is sent. A filter that fails at once is asked for each route.
// PREVENTS: 5 seconds under the reactor's lock for each route of a refresh, and a
// missing answer that reads as a denial.
// Break: return false for a refresh in filterAllowance.exhausted, and every
// question is asked.
func TestRefreshStopsAskingFilterThatHangs(t *testing.T) {
	oneFilter := func(t *testing.T) filterapi.Policy {
		t.Helper()
		return answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
	}
	for _, way := range refreshOffers {
		t.Run(way.name+"/on-error reject", func(t *testing.T) {
			f := newRefreshFilterFixture(t, rpc.OnErrorReject, oneFilter(t))
			f.failure = errRefreshFilterHangs
			before := len(*f.sent)

			first := bgptypes.NewReplayFilters(false)
			output, err := f.offer(way, refreshFilterFirst, first)
			require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
			require.ErrorContains(t, err, exportLibraryFilter)
			require.NotContains(t, err.Error(), "was not asked")
			require.Equal(t, err.Error(), output.Failure)
			require.Nil(t, output.ReplayResult, "a route no filter judged is not prepared")
			require.True(t, first.TimedOut())
			require.Equal(t, 1, f.transport.calls())

			later := bgptypes.NewReplayFilters(true)
			_, err = f.offer(way, refreshFilterSecond, later)
			require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
			require.ErrorContains(t, err, "was not asked, because an earlier filter did not answer in time")
			require.False(t, later.TimedOut(), "this offer waited for nothing")
			require.Equal(t, 1, f.transport.calls(), "the plugin is not asked again")

			_, err = f.offer(way, refreshFilterThird, nil)
			require.NotErrorIs(t, err, errRefreshFilterSkipped)
			require.Equal(t, 2, f.transport.calls(), "a request that says nothing asks the filter")
			require.Len(t, *f.sent, before, "no route was sent or withdrawn")

			f.failure = nil // The next refresh, once the filter answers.
			output, err = f.offer(way, refreshFilterFirst, bgptypes.NewReplayFilters(false))
			require.NoError(t, err)
			f.requireOffered(way, output, before)
		})
		t.Run(way.name+"/two filters with on-error accept", func(t *testing.T) {
			f := newRefreshFilterFixture(t, rpc.OnErrorAccept,
				answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter, "second"))
			f.failure = errRefreshFilterHangs
			before := len(*f.sent)

			first := bgptypes.NewReplayFilters(false)
			output, err := f.offer(way, refreshFilterFirst, first)
			require.NoError(t, err)
			f.requireOffered(way, output, before)
			require.True(t, first.TimedOut(), "the answer says so for a route that was sent too")
			require.Equal(t, 1, f.transport.calls(), "two filters that hang cost one wait")

			before = len(*f.sent)
			output, err = f.offer(way, refreshFilterSecond, bgptypes.NewReplayFilters(true))
			require.NoError(t, err)
			f.requireOffered(way, output, before)
			require.Equal(t, 1, f.transport.calls())
		})
		t.Run(way.name+"/a filter that fails at once", func(t *testing.T) {
			f := newRefreshFilterFixture(t, rpc.OnErrorReject, oneFilter(t))
			f.failure = errElectionFilterSilent
			for i, prefix := range []string{refreshFilterFirst, refreshFilterSecond} {
				filters := bgptypes.NewReplayFilters(false)
				_, err := f.offer(way, prefix, filters)
				require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
				require.False(t, filters.TimedOut())
				require.Equal(t, i+1, f.transport.calls(), "each route is judged")
			}
		})
		t.Run(way.name+"/no plugin filter", func(t *testing.T) {
			f := newRefreshFilterFixture(t, rpc.OnErrorReject, answerPolicyWithAutoNextHop(t, routepolicy.FinalAccept))
			f.failure = errRefreshFilterHangs
			before := len(*f.sent)
			output, err := f.offer(way, refreshFilterFirst, bgptypes.NewReplayFilters(true))
			require.NoError(t, err)
			f.requireOffered(way, output, before)
			require.Zero(t, f.transport.calls())
		})
		t.Run(way.name+"/a rejection", func(t *testing.T) {
			f := newRefreshFilterFixture(t, rpc.OnErrorReject, oneFilter(t))
			f.api.r.filterTransportSeam = &answerTransport{reads: []string{"prefix"},
				answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
				}}
			before := len(*f.sent)
			filters := bgptypes.NewReplayFilters(false)
			output, err := f.offer(way, refreshFilterFirst, filters)
			require.NoError(t, err, "the filter answered")
			require.False(t, filters.TimedOut())
			if way.transaction {
				require.True(t, output.ReplayResult.Denied)
				return
			}
			require.Len(t, *f.sent, before+1)
			require.Equal(t, bgptypes.ReplayTransitionPolicyWithdrawn, (*f.sent)[before].transition)
		})
	}
}

// newHangingForwardFilter is an export filter that never answers, for the chain of
// newPrePolicyRailFixture, whose attachment carries the prefix alone.
func newHangingForwardFilter(onError rpc.OnErrorPolicy) *electionFilterTransport {
	transport := newElectionFilterTransport(onError, func(int, rpc.FilterUpdateInput) error { return errRefreshFilterHangs })
	transport.reads = []string{"prefix"}
	return transport
}

// TestRefreshOfReceivedRouteStopsAskingFilterThatHangs is the same rule for a
// route that Ze received and forwards again, which another rail judges.
//
// VALIDATES: AC-27 (aa): the forward rail waits once too, and names the filter.
// PREVENTS: the cause lost behind the forward rail's own error.
// Break: drop the refresh member from the relayReplay of replayForwardInput.
func TestRefreshOfReceivedRouteStopsAskingFilterThatHangs(t *testing.T) {
	raw := []byte{24, 198, 51, 44}
	f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
	records := recordSentPrePolicy(f.destination.session)
	forwardPrePolicyRail(t, f, "general", prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop), nil)
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, awaitSentPrePolicy(t, records))
	offer := func(transport *electionFilterTransport, filters *bgptypes.ReplayFilters) error {
		f.r.filterTransportSeam = transport
		again := batch
		again.ReplayFilters = filters
		_, err := (&reactorAPIAdapter{r: f.r}).AnnounceNLRIBatchResult(t.Context(),
			selector.Addr(f.destination.Settings().Address), again, plugin.OperatorSender())
		return err
	}

	rejects := newHangingForwardFilter(rpc.OnErrorReject)
	first := bgptypes.NewReplayFilters(false)
	err := offer(rejects, first)
	require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
	require.ErrorContains(t, err, "prepolicy-rail")
	require.True(t, first.TimedOut())
	require.Equal(t, 1, rejects.calls())
	err = offer(rejects, bgptypes.NewReplayFilters(true))
	require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
	require.ErrorContains(t, err, "was not asked")
	require.Equal(t, 1, rejects.calls())

	accepts := newHangingForwardFilter(rpc.OnErrorAccept)
	require.NoError(t, offer(accepts, bgptypes.NewReplayFilters(true)))
	awaitSentPrePolicy(t, records)
	require.Zero(t, accepts.calls(), "the route is sent without that filter's changes")
}

// TestForwardReplayPlanIsNotDeniedByMissingAnswer plans the transactional replay of
// a received route whose export filter fails, and then one whose filter rejects it.
//
// VALIDATES: AC-27 (aa): only a filter that answered denies a route.
// PREVENTS: a prepared withdrawal of a route that no filter judged.
// Break: in forwardUpdateSection, make the condition of the step that could not run
// "srcInfo.recovery != nil". The plan is then denied.
func TestForwardReplayPlanIsNotDeniedByMissingAnswer(t *testing.T) {
	raw := []byte{24, 198, 51, 45}
	f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
	records := recordSentPrePolicy(f.destination.session)
	forwardPrePolicyRail(t, f, "general", prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop), nil)
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, awaitSentPrePolicy(t, records))
	plan := func(transport filterTransport) (replayForwardPlan, error) {
		f.r.filterTransportSeam = transport
		again := batch
		again.ReplayFilters = bgptypes.NewReplayFilters(false)
		return (&reactorAPIAdapter{r: f.r}).planForwardReplay(t.Context(), selector.Addr(f.destination.Settings().Address),
			f.destination, f.destination.currentSession(), &again, plugin.OperatorSender(), plugin.SelectedOwner{},
			0, 0, 0, 0, 0, 0, false)
	}

	silent := newHangingForwardFilter(rpc.OnErrorReject)
	unjudged, err := plan(silent)
	require.Error(t, err)
	require.NotErrorIs(t, err, errAllDestinationsSuppressed)
	require.Equal(t, 1, silent.calls())
	require.False(t, unjudged.denied)
	require.Empty(t, unjudged.bodies)

	denied, err := plan(&answerTransport{reads: []string{"prefix"}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
	}})
	require.NoError(t, err)
	require.True(t, denied.denied, "a rejection is a denial")
}

// TestRefreshAnnouncesLongLivedRoute offers a retained route of a source that is
// gone, in its long-lived period, to a client. A process that answers elections
// runs.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (z): a refresh writes the
// route at once, also when the client holds the same bytes, and writes the
// withdrawal at once for a client that may not hold the route. Neither is left to
// an election, whose answer would write nothing between the markers.
// PREVENTS: a neighbor that removes at the EoRR a route Ze records as sent.
// Method: the filter stands for llgr-egress. Each offer is prepared and committed,
// as bgp-rib does.
// Break: in the adjOutExpected case of adjOutWrite.allow, take the owed branch for
// w.isBoundExpected() too.
func TestRefreshAnnouncesLongLivedRoute(t *testing.T) {
	// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
	// route is further advertised"
	stale := []byte{0xFF, 0xFF, 0x00, 0x06}
	e := newElectionFixture(t)
	e.hold(e.kept, electionPrefix)
	e.retained(e.kept)
	verdict := rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	e.r.filterTransportSeam = &readvertiseAnswerTransport{optIn: true, answerTransport: &answerTransport{
		reads: []string{"prefix"}, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput { return verdict }}}
	api := &reactorAPIAdapter{r: e.r}
	sender, err := plugin.OperatorSender().WithDestination(e.dst.sourceOwner, e.session.initialReplay.Load())
	require.NoError(t, err)

	tx := uint64(0)
	refresh := func() [][]byte {
		t.Helper()
		tx++
		table := &e.dst.adjOut
		table.mu.Lock()
		require.Len(t, table.routes, 1, "the client holds the route")
		var receipt uint64
		for _, entry := range table.routes {
			receipt = entry.revision
		}
		table.mu.Unlock()
		batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, electionPrefix, 0, false), e.kept.peer.addrString)
		batch.Attrs.AddCommunityValue(uint32(attribute.CommunityLLGRStale))
		batch.Stale = 2
		batch.SentOwnerMessage = receipt
		batch.SourcePolicyEpoch = e.kept.peer.sourcePolicyEpoch.Load()
		batch.ReplayFilters = bgptypes.NewReplayFilters(false)
		batch.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: tx, StaleLevel: 2}
		offered, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhasePrepared, offered.ReplayResult.Phase)

		offset := len(e.conn.written())
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			SourcePolicyEpoch: batch.SourcePolicyEpoch,
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCommit, TxID: tx, HasCut: true,
				Cut: offered.ReplayResult.Cut, Digest: offered.ReplayResult.Digest, Candidate: offered.ReplayResult.Candidate}}, sender)
		require.NoError(t, err)
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: tx}}, sender)
		require.NoError(t, err)
		require.Zero(t, e.owedCount(), "nothing is left to an election")
		return updateBodies(t, e.conn.written()[offset:])
	}

	first := refresh()
	require.Len(t, first, 1)
	require.True(t, bodyIsReachable(first[0]))
	require.True(t, bytes.Contains(first[0], stale), "the route carries LLGR_STALE: % x", first[0])
	require.Equal(t, first, refresh(), "the client holds these bytes, and gets them again")

	verdict.Action = rpc.FilterWithdraw
	withdrawal := refresh()
	require.Len(t, withdrawal, 1)
	require.False(t, bodyIsReachable(withdrawal[0]))
	require.Len(t, updatePrefixes(t, withdrawal[0], true), 1)
}

// Design: docs/architecture/bgp/structural-forwarding.md -- a refresh and an export filter that gives no answer
// Related: refresh_filter_unanswered_test.go -- refreshFilterFixture, one route in each offer
// Related: filter_library.go -- materializeGroupedLibraryChain and runPostPassAcrossGroups, the rules under test
// Related: ../policychain/statement_group_failure_test.go -- the outcome of the grouped run itself

package reactor

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// groupPluginFilter is the plugin's filter that groupPolicy puts behind the statement.
const groupPluginFilter = "behind"

// The two routes of the one UPDATE that a grouped refresh offers.
const (
	groupFirst  = "192.0.2.0/25"
	groupSecond = "198.51.100.0/25"
)

// groupPolicy is an export policy of one statement, whose rule applies to prefix
// alone and leaves every other route to the plugin's filter behind it.
func groupPolicy(t *testing.T, prefix string, rule map[string]any) filterapi.Policy {
	t.Helper()
	rule["when"] = map[string]any{"prefix": map[string]any{prefix: map[string]any{}}}
	reg, err := routepolicy.NewRegistry(routepolicy.Instance{
		Name: "GROUP",
		Type: routepolicy.StatementFilterType,
		Config: map[string]any{
			"rule":    map[string]any{"one": rule},
			"default": "continue",
		},
	})
	require.NoError(t, err)
	members := []policychain.Member{{Name: "GROUP"}, {Name: groupPluginFilter, Plugin: answerPlugin}}
	refs := []routepolicy.Ref{{Name: "GROUP"}, {Name: answerPlugin + ":" + groupPluginFilter}}
	chain, err := policychain.Compile("bgp export", reg, members, routepolicy.FinalAccept, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	return mustPolicy(t, refs, routepolicy.FinalAccept).WithLibrary(chain)
}

// groupTransport is a filter that respond answers, by the number of the question
// from 1. It runs again over a rewritten body when judges is set.
type groupTransport struct {
	*answerTransport
	judges  bool
	respond func(question int) (rpc.FilterUpdateOutput, error)
	reactor *Reactor // Set by groupOffer.
}

func newGroupTransport(judges bool, respond func(int) (rpc.FilterUpdateOutput, error)) *groupTransport {
	return &groupTransport{answerTransport: &answerTransport{reads: []string{"prefix"}, sets: []string{"med"}},
		judges: judges, respond: respond}
}

func (g *groupTransport) FilterJudgesFinal(pluginName, _ string) (judgesFinal, ok bool) {
	return g.judges, pluginName == answerPlugin
}

func (g *groupTransport) CallFilterUpdate(_ context.Context, _ string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	input, err := route.Input()
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	g.sent = append(g.sent, rpc.FilterUpdateInput{Filter: input.Filter})
	question := len(g.sent)
	g.mu.Unlock()
	answer, err := g.respond(question)
	if err != nil {
		return nil, err
	}
	return &answer, nil
}

// groupOffer gives the client groupFirst and groupSecond in one UPDATE, puts policy
// and transport in place, and offers the two again in one command of a refresh. It
// returns the messages that the offer wrote.
func groupOffer(t *testing.T, policy filterapi.Policy, transport *groupTransport, filters *bgptypes.ReplayFilters) ([]capturedReplaySent, error) {
	t.Helper()
	f := newRefreshFilterFixture(t, rpc.OnErrorReject, answerPolicyWithAutoNextHop(t, routepolicy.FinalAccept))
	transport.reactor = f.api.r
	f.peer.settings.GroupUpdates = true
	batch := f.route(groupFirst)
	batch.NLRIs = append(batch.NLRIs, ipv4PrefixNLRI(t, groupSecond, 0, false))
	before := len(*f.sent)
	require.NoError(t, f.api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
	require.Len(t, *f.sent, before+1, "setup: one UPDATE carries both routes")
	require.Len(t, updatePrefixes(t, (*f.sent)[before].body, false), 2)
	batch.SentOwnerMessage = (*f.sent)[before].msgID

	f.peer.settings.ExportPolicy = policy
	f.peer.refreshForwardFacts()
	f.api.r.filterTransportSeam = transport
	batch.Replay = bgptypes.ReplayRefresh
	batch.ReplayFilters = filters
	before = len(*f.sent)
	_, err := f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, plugin.OperatorSender())
	return (*f.sent)[before:], err
}

// TestUnansweredPrefixWithdrawsNothing sends one UPDATE of two routes through an
// export policy that rejects one of them and cannot judge the other, because a
// plugin's filter gives no answer.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (aa): the peer keeps both
// routes that it holds. A refresh fails and names the filter. A live forward is
// reported as a drop.
// PREVENTS: the rejection of one route withdrawing the other, which no filter
// denied.
// Break: in policychain.Chain.RunGrouped, answer lastRejectOutcome for a failed
// prefix. For the refresh, also drop the noteUnanswered call of
// materializeGroupedLibraryChain: the offer then succeeds.
func TestUnansweredPrefixWithdrawsNothing(t *testing.T) {
	silent := func(int) (rpc.FilterUpdateOutput, error) { return rpc.FilterUpdateOutput{}, errRefreshFilterHangs }
	t.Run("refresh", func(t *testing.T) {
		for _, denied := range []string{groupFirst, groupSecond} {
			filters := bgptypes.NewReplayFilters(false)
			transport := newGroupTransport(false, silent)
			sent, err := groupOffer(t, groupPolicy(t, denied, map[string]any{"action": "deny"}), transport, filters)
			require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
			require.ErrorContains(t, err, groupPluginFilter)
			require.NotContains(t, err.Error(), "was not asked")
			require.True(t, filters.TimedOut())
			require.Equal(t, 1, transport.calls(), "the denied route never reaches the filter")
			require.Empty(t, sent, "nothing is sent or withdrawn when %s is the denied route", denied)
		}
	})
	t.Run("live forward", func(t *testing.T) {
		fam := family.IPv4Unicast
		f := ownershipRailNew(t, nil)
		accepting := f.destination.settings.ExportPolicy
		f.send(t, "cached", f.source, f.ctxID, ownershipRailBody(fam, false, refusedOutcomeA, 1))
		f.send(t, "cached", f.source, f.ctxID, ownershipRailBody(fam, false, refusedOutcomeB, 1))
		f.await(t, 1, refusedOutcomeB)

		transport := newGroupTransport(false, silent)
		f.r.filterTransportSeam = transport
		f.r.orderedEgressSteps = buildOrderedEgressSteps()
		f.destination.settings.ExportPolicy = groupPolicy(t, staleBatchPrefix(refusedOutcomeB).String(), map[string]any{"action": "deny"})
		f.destination.refreshForwardFacts()

		both := append(append([]byte(nil), refusedOutcomeA...), refusedOutcomeB...)
		update := f.publish(t, f.source, f.ctxID, ownershipRailBody(fam, false, both, 2))
		info, err := originalCachedSource(update)
		require.NoError(t, err)
		got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
		require.NotZero(t, transport.calls(), "setup: the export filter was asked and failed")
		require.ErrorIs(t, got, errNoEstablishedPeersToForwardTo, "the routes were not sent, and the caller is told")

		f.destination.settings.ExportPolicy = accepting
		f.destination.refreshForwardFacts()
		f.marker(t, "cached", 90)
		events := refusedUpdateEvents(t, f.conn.written(), f.destination.sendCtx.Load(), fam, message.MaxMsgLen)
		require.Len(t, events, 2, "nothing follows the two announcements: %+v", events)
	})
}

// TestRefreshNamesTheFilterThatHung judges one offer prefix by prefix. The filter
// hangs on the first route and is passed over on the second.
//
// VALIDATES: AC-27 (aa): the error says that the filter did not answer. A filter
// that no question reached is reported as not asked.
// PREVENTS: the filter to repair being named as one that Ze never asked.
// Break: in askedAtAll, let the last failure of the filter decide.
func TestRefreshNamesTheFilterThatHung(t *testing.T) {
	for _, tc := range []struct {
		name string
		skip bool
		want int
	}{{"asked once", false, 1}, {"never asked", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			transport := newGroupTransport(false, func(int) (rpc.FilterUpdateOutput, error) {
				return rpc.FilterUpdateOutput{}, errRefreshFilterHangs
			})
			// The rule reads the prefix, so each route is judged alone, and both go on.
			sent, err := groupOffer(t, groupPolicy(t, groupFirst, map[string]any{"action": "continue"}), transport,
				bgptypes.NewReplayFilters(tc.skip))
			require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
			require.Equal(t, tc.want, transport.calls())
			require.Empty(t, sent)
			if tc.skip {
				require.ErrorContains(t, err, "was not asked")
				return
			}
			require.NotContains(t, err.Error(), "was not asked")
		})
	}
}

// TestUnansweredGroupFailsTheUpdate offers two routes to which export policy gives
// different attributes. The filter judges each rewritten UPDATE again, and accepts
// the first one.
//
// VALIDATES: AC-27 (aa): a second UPDATE that the filter does not judge fails the
// offer, and the client keeps both routes. One whose change cannot be built is no
// announcement of the other route either. One that the filter rejects is withdrawn
// alone.
// PREVENTS: a route withdrawn as a denied one because no filter answered for it.
// Method: the filter is asked for each route, and then for each rewritten UPDATE, so
// its fourth question is about the second one.
// Break: in runPostPassAcrossGroups, make either failure go on with the next group.
func TestUnansweredGroupFailsTheUpdate(t *testing.T) {
	accept := rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	marks := func(t *testing.T) filterapi.Policy {
		t.Helper()
		return groupPolicy(t, groupFirst, map[string]any{
			"set": map[string]any{"community-add": []any{"65000:10"}}, "action": "continue"})
	}
	t.Run("no answer", func(t *testing.T) {
		transport := newGroupTransport(true, func(question int) (rpc.FilterUpdateOutput, error) {
			if question == 4 {
				return rpc.FilterUpdateOutput{}, errElectionFilterSilent
			}
			return accept, nil
		})
		sent, err := groupOffer(t, marks(t), transport, bgptypes.NewReplayFilters(false))
		require.Equal(t, 4, transport.calls())
		require.ErrorIs(t, err, rpc.ErrExportFilterUnanswered)
		require.ErrorContains(t, err, groupPluginFilter)
		require.Empty(t, sent, "neither route is sent or withdrawn")
	})
	t.Run("a change that cannot be built", func(t *testing.T) {
		var transport *groupTransport
		transport = newGroupTransport(true, func(question int) (rpc.FilterUpdateOutput, error) {
			if question == 4 {
				delete(transport.reactor.attrModHandlers, uint8(attribute.AttrMED))
				return answerSet("med", "200"), nil
			}
			return accept, nil
		})
		sent, err := groupOffer(t, marks(t), transport, bgptypes.NewReplayFilters(false))
		require.Equal(t, 4, transport.calls())
		require.NotErrorIs(t, err, rpc.ErrExportFilterUnanswered, "the filter answered")
		for _, wrote := range sent {
			require.False(t, bodyIsReachable(wrote.body), "the UPDATE is refused whole")
		}
	})
	t.Run("a rejection", func(t *testing.T) {
		transport := newGroupTransport(true, func(question int) (rpc.FilterUpdateOutput, error) {
			if question == 4 {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
			}
			return accept, nil
		})
		sent, err := groupOffer(t, marks(t), transport, bgptypes.NewReplayFilters(false))
		require.NoError(t, err)
		var announced, withdrawn []string
		for _, wrote := range sent {
			for _, prefix := range updatePrefixes(t, wrote.body, false) {
				announced = append(announced, prefix.String())
			}
			for _, prefix := range updatePrefixes(t, wrote.body, true) {
				withdrawn = append(withdrawn, prefix.String())
			}
		}
		require.Equal(t, []string{groupFirst}, announced)
		require.Equal(t, []string{groupSecond}, withdrawn)
	})
}

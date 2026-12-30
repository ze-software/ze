// Design: docs/architecture/api/process-protocol.md -- skip-plugin-filters and filter-timed-out of a refresh offer
// Related: replay_filters.go -- replayFiltersOf and noteFilterTimeout
// Related: cursor_test.go -- cursorTestCtx

package update

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestReplayFiltersOfNamesRefreshOffers reads the request metadata of each kind of
// replay.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (aa): the offer of a
// refresh, and no other request, carries what it says about the filters of
// plugins. skip-plugin-filters is the bool true on such an offer, and everything
// else is refused.
// PREVENTS: a peer-up replay or an ordinary command that stops asking its export
// filters, and a value that is ignored although the caller relies on it.
// Break: return false for ReplayRefresh in replaysForRefresh.
func TestReplayFiltersOfNamesRefreshOffers(t *testing.T) {
	bound, err := plugin.OperatorSender().WithDestination(17, 71)
	require.NoError(t, err)
	const (
		skip      = bgptypes.SkipPluginFiltersMeta
		notOffer  = "only on the offer of a refresh"
		malformed = "must be the boolean true"
	)
	for _, tc := range []struct {
		name    string
		meta    map[string]any
		unbound bool
		offer   bool
		skips   bool
		refused string
	}{
		{name: "a held route on one session", meta: map[string]any{"replay": true}, offer: true},
		{name: "the same after a filter hung", meta: map[string]any{"replay": true, skip: true}, offer: true, skips: true},
		{name: "a replay transaction", meta: map[string]any{bgptypes.ReplayActionMeta: "offer"}, unbound: true, offer: true},
		{name: "a transaction after a filter hung", meta: map[string]any{bgptypes.ReplayActionMeta: "offer", skip: true}, offer: true, skips: true},
		{name: "a replay to several sessions", meta: map[string]any{"replay": true}, unbound: true},
		{name: "an unbound replay that names the value", meta: map[string]any{"replay": true, skip: true}, unbound: true, offer: true, skips: true},
		{name: "no metadata"},
		{name: "a drain", meta: map[string]any{"replay": bgptypes.MetaReplayDrain}},
		{name: "a peer-up replay", meta: map[string]any{"replay": true, bgptypes.InitialReplayMeta: "5"}},
		{name: "a policy reconciliation", meta: map[string]any{"replay": true, bgptypes.ReconcileMeta: true}},
		{name: "the value on a command", meta: map[string]any{skip: true}, refused: notOffer},
		{name: "the value on a drain", meta: map[string]any{"replay": bgptypes.MetaReplayDrain, skip: true}, refused: notOffer},
		{name: "the value on a peer-up replay", meta: map[string]any{"replay": true, bgptypes.InitialReplayMeta: "5", skip: true}, refused: notOffer},
		{name: "false", meta: map[string]any{"replay": true, skip: false}, refused: malformed},
		{name: "a string", meta: map[string]any{"replay": true, skip: "true"}, refused: malformed},
		{name: "a number", meta: map[string]any{"replay": true, skip: float64(1)}, refused: malformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &plugindispatch.CommandContext{Meta: tc.meta, Sender: bound}
			if tc.unbound {
				ctx.Sender = plugin.OperatorSender()
			}
			filters, err := replayFiltersOf(ctx)
			if tc.refused != "" {
				require.ErrorContains(t, err, tc.refused)
				require.Nil(t, filters)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.offer, filters != nil)
			if tc.offer {
				require.Equal(t, tc.skips, filters.Exhausted())
				require.False(t, filters.TimedOut(), "nothing was asked yet")
			}
		})
	}
}

// TestRefreshOfferCarriesItsFilterState sends one held route again through the
// command that bgp-rib uses.
//
// VALIDATES: AC-27 (aa): the batch the reactor receives carries the state of the
// offer, and the value reaches it. A command that is no refresh carries none.
// PREVENTS: a value that Ze accepts and then drops.
// Break: leave ReplayFilters out of the announce batch in dispatchNLRIGroups.
func TestRefreshOfferCarriesItsFilterState(t *testing.T) {
	args := strings.Fields("origin igp as-path [65010] next-hop 192.0.2.10 nlri add 10.0.0.0/24")
	send := func(t *testing.T, meta map[string]any) *bgptypes.ReplayFilters {
		t.Helper()
		ctx := cursorTestCtx(t)
		ctx.Meta = meta
		_, err := handleUpdateCursor(ctx, args)
		require.NoError(t, err)
		reactor := cursorTestReactor(t, ctx)
		require.Len(t, reactor.announceCalls, 1)
		return reactor.announceCalls[0].ReplayFilters
	}
	filters := send(t, map[string]any{"replay": true, bgptypes.SentOwnerMessageMeta: "91", bgptypes.SkipPluginFiltersMeta: true})
	require.NotNil(t, filters)
	require.True(t, filters.Exhausted())
	require.Nil(t, send(t, nil), "an ordinary command asks every filter")
}

// TestFilterTimeoutIsAnswered notes the time limit in the answer of an offer.
//
// VALIDATES: AC-27 (aa): the answer says that a filter did not answer in time,
// also beside a route that was sent.
// PREVENTS: bgp-rib waiting again for a filter that hangs.
// Break: drop the assignment in noteFilterTimeout.
func TestFilterTimeoutIsAnswered(t *testing.T) {
	answer := func(filters *bgptypes.ReplayFilters) bool {
		result := &plugin.RouteResult{Announced: 1}
		noteFilterTimeout(&plugin.Response{Status: plugin.StatusDone, Data: result}, filters)
		return result.FilterTimedOut
	}
	hung := bgptypes.NewReplayFilters(false)
	hung.NoteTimeout()
	require.True(t, answer(hung))
	require.False(t, answer(bgptypes.NewReplayFilters(false)))
	require.False(t, answer(bgptypes.NewReplayFilters(true)), "an offer that asked nothing met no time limit")
	require.False(t, answer(nil))
	noteFilterTimeout(nil, hung)
}

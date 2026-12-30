// Design: docs/architecture/api/process-protocol.md -- skip-plugin-filters and filter-timed-out of a refresh offer
// Related: update_text.go -- DispatchNLRIGroups, which carries the value to the engine and back
package update

import (
	"errors"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// replayFiltersOf answers what the refresh offer of ctx says about the filters of
// plugins, nil for a request that is no offer of a refresh. Those are:
//   - a replay transaction control (replay-action);
//   - a replay of a held route (replay true) that is bound to one destination
//     session, or that carries the value itself.
//
// A peer-up replay, a drain and a policy reconciliation are none, and neither is
// an unbound replay, which can reach several sessions. The value on any other
// request, or with any content but the bool true, is refused: Ze would ask the
// filters although the caller said not to.
func replayFiltersOf(ctx *plugindispatch.CommandContext) (*bgptypes.ReplayFilters, error) {
	raw, skip := ctx.Meta[bgptypes.SkipPluginFiltersMeta]
	if skip {
		if raw != any(true) {
			return nil, errors.New(`meta["` + bgptypes.SkipPluginFiltersMeta + `"] must be the boolean true`)
		}
	}
	if !replaysForRefresh(ctx.Meta) {
		if skip {
			return nil, errors.New(`meta["` + bgptypes.SkipPluginFiltersMeta + `"] is accepted only on the offer of a refresh`)
		}
		return nil, nil //nolint:nilnil // nil is the named answer: the request is no offer of a refresh
	}
	if !skip {
		if !hasReplayActionMeta(ctx.Meta) {
			if _, session := ctx.Sender.Destination(); session == 0 {
				return nil, nil //nolint:nilnil // as above
			}
		}
	}
	return bgptypes.NewReplayFilters(skip), nil
}

// replaysForRefresh reports whether meta offers a held route again for a refresh.
// DispatchNLRIGroups refuses malformed values of these keys itself.
func replaysForRefresh(meta map[string]any) bool {
	if hasReplayActionMeta(meta) {
		return true
	}
	if _, peerUp := meta[bgptypes.InitialReplayMeta]; peerUp {
		return false
	}
	if reconcile, ok := meta[bgptypes.ReconcileMeta].(bool); ok {
		if reconcile {
			return false
		}
	}
	kind, ok := bgptypes.ReplayKindFromMetaValue(meta["replay"])
	return ok && kind == bgptypes.ReplayRefresh
}

// noteFilterTimeout says in resp that a filter did not answer in time, whether the
// routes were sent or not.
func noteFilterTimeout(resp *plugin.Response, filters *bgptypes.ReplayFilters) {
	if !filters.TimedOut() {
		return
	}
	if resp == nil {
		return
	}
	if result, ok := resp.Data.(*plugin.RouteResult); ok {
		result.FilterTimedOut = true
	}
}

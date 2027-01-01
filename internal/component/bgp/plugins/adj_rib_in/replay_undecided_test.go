// Design: docs/architecture/plugin/rib-storage-design.md -- source-policy lifecycle owner
// Related: replay_page.go -- buildReplayPage and buildFamilyReplayPage, under test
// Related: rib.go -- walkReplayRoutesLocked and selfReplayRoutes, under test

package adj_rib_in

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// buildReplayRoutes is selfReplayRoutes for the tests that ask only which routes a
// replay carries. A source that is missing is no error to them.
func (r *AdjRIBInManager) buildReplayRoutes(target netip.Addr, fromIndex uint64, cut replayCut) ([]rpc.StoredRoute, uint64) {
	routes, last, _ := r.selfReplayRoutes(target, fromIndex, cut) //nolint:errcheck // the missing source is the subject of TestReplayPageNamesTheUndecidedSource
	return routes, last
}

// TestReplayPageNamesTheUndecidedSource reads both forms of a replay page for a third
// peer in each phase of a change of the import policy of a source.
//
// VALIDATES: the page names the source from apply until the change is aborted or
// accepted, and only when the page lacks a route of it that the reader still asks for.
// After an abort the page holds the routes again. After an acceptance it is complete
// without them.
// PREVENTS: a client that comes up during a change that is then aborted, and never gets
// the routes of that source.
func TestReplayPageNamesTheUndecidedSource(t *testing.T) {
	for name, form := range map[string]struct {
		args, past, below []string
		routes            int
	}{
		"sequence": {args: []string{"10.0.0.3", "0"}, past: []string{"10.0.0.3", "3"}, below: []string{"10.0.0.3", "0", "99"}, routes: 3},
		"family": {args: []string{"10.0.0.3", "0", "family", "ipv4/unicast"}, past: []string{"10.0.0.3", "102:3", "family", "ipv4/unicast"},
			below: []string{"10.0.0.3", "0", "99", "family", "ipv4/unicast"}, routes: 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdjSourcePolicyFixture(t)
			read := func(args []string) (undecided string, ofSource int) {
				_, answer, err := f.r.replayRoutesCommand(args)
				require.NoError(t, err)
				page, ok := answer.(ribevents.ReplayPage)
				require.True(t, ok)
				for i := range page.Routes {
					if page.Routes[i].SourcePeer == f.source.String() {
						ofSource++
					}
				}
				return page.Undecided, ofSource
			}
			expect := func(phase, undecided string, ofSource int) {
				t.Helper()
				gotUndecided, gotRoutes := read(form.args)
				require.Equal(t, undecided, gotUndecided, phase)
				require.Equal(t, ofSource, gotRoutes, phase)
			}
			expect("before", "", form.routes)
			require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyPrepare, "tx1", f.source, 5, 0))
			expect("prepared", "", form.routes)
			require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyApply, "tx1", f.source, 5, 6))
			expect("applied", f.source.String(), 0)
			undecided, _ := read(form.past)
			require.Empty(t, undecided, "the reader already has the routes of the source")
			undecided, _ = read(form.below)
			require.Empty(t, undecided, "the live path carries the routes of the source")
			require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyAbort, "tx1", f.source, 5, 7))
			expect("aborted", "", form.routes)

			require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyPrepare, "tx2", f.source, 7, 0))
			require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyApply, "tx2", f.source, 7, 8))
			expect("applied again", f.source.String(), 0)
			require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyFinalize, "tx2", f.source, 7, 0))
			expect("accepted", "", 0)
		})
	}
}

// TestReplayPeerRefusesAnUndecidedSource asks this plugin to replay by itself while the
// import policy of a source is being changed.
//
// VALIDATES: the command is refused, names the source, and relays nothing.
// PREVENTS: an answer that counts a part of the table as a replay.
func TestReplayPeerRefusesAnUndecidedSource(t *testing.T) {
	f := newAdjSourcePolicyFixture(t)
	relayed := 0
	f.r.routeRelayer = func(_ string, routes []rpc.StoredRoute) error {
		relayed += len(routes)
		return nil
	}
	require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyPrepare, "tx1", f.source, 5, 0))
	require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyApply, "tx1", f.source, 5, 6))
	status, _, err := f.r.replayCommand([]string{"10.0.0.3"})
	require.Equal(t, statusError, status)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Problem(), f.source.String())
	require.Zero(t, relayed)

	require.NoError(t, runSourcePolicy(t, f.r, rpc.SourcePolicyAbort, "tx1", f.source, 5, 7))
	_, _, err = f.r.replayCommand([]string{"10.0.0.3"})
	require.NoError(t, err)
	require.Equal(t, 4, relayed)
}

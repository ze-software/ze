// Design: docs/architecture/bgp/structural-forwarding.md -- "The limit of the fence"
// Related: reactor_api_selected.go -- SelectRoutes, the rail that does not wait for the fence

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSelectedOutputPassesTheReplayFence writes a selected route without the mark of
// the initial update while the replay fence is up.
//
// VALIDATES: the route is written at once and the fence stays up.
// PREVENTS: a circle in which the worker of bgp-rib waits for a later route, that route
// for the fence, and the fence for the report of the same worker.
func TestSelectedOutputPassesTheReplayFence(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	later := f.route(t, 1, "192.0.2.79", 0, false)
	require.False(t, later.Route.InitialUpdate)
	newTimedFence(t, f.peer, selectedWriterProcess)
	require.True(t, f.peer.forwardOrderHold(false), "setup: the fence holds a live forward")

	output, err := f.send(t, t.Context(), later)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, output.Results[0].Outcome)
	require.True(t, f.peer.initialUpdateOwed.Load(), "the write lowered no fence")
}

// Design: docs/architecture/plugin/rib-storage-design.md -- what a settlement waits for beside a postponed refresh.
// Related: rib_selected_barrier.go -- settledLocked, eventsSettledLocked, outputSettledLocked.
// Related: rib_source_output_ended_test.go -- grSourceCleanupRoutes, grSourceCleanupStart.
package rib

import (
	"context"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPostponedRefreshHoldsNoSettlement purges the stale route of a source while the
// engine refuses the BoRR of a neighbor that holds it, because no End-of-RIB has left.
// With manual-eor that lasts until somebody asks for the marker.
//
// VALIDATES: the purge withdraws the route from that neighbor, answers without an error
// and releases the source lease once. An event settlement ends too. A caller that asks
// for the refresh itself still waits for it.
// PREVENTS: a purge that is refused, a source lease that is kept, and a commit of the
// export policy of another neighbor that fails, for as long as Ze may send no BoRR.
// MUTATION: settleEvents with settledLocked, or outputSettledLocked that asks for an
// empty refreshOrder.
func TestPostponedRefreshHoldsNoSettlement(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r, calls, routes := grSourceCleanupRoutes(t)
	peer := netip.MustParseAddr("192.0.2.250")
	const owner, session uint64 = 1250, 3250
	var withdrawn atomic.Uint32
	dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		for i := range input.Routes {
			if input.Routes[i].Kind == rpc.SelectedRouteAbsent {
				withdrawn.Add(1)
			}
		}
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	r.selectedDispatch = dispatcher
	t.Cleanup(func() { require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx))) })
	refused := make(chan struct{}, 1)
	require.NoError(t, dispatcher.setRefreshSender(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		select {
		case refused <- struct{}{}:
		default:
		}
		output := selectedRefreshReceipt(input)
		output.Outcome, output.FailureCause = rpc.SelectedRefreshOutcomeUnspecified, rpc.SelectedFailureEndOfRIBNotSent
		refusal := output.Err()
		return output, refusal
	}))
	require.NoError(t, dispatcher.publish(&routes[0]))
	require.NoError(t, dispatcher.destinationOwnerUp(peer, owner, session))
	require.NoError(t, dispatcher.barrier(ctx))
	require.NoError(t, dispatcher.requestRefresh(peer, owner, session, family.IPv4Unicast))
	selectedDispatchAwait(t, ctx, refused)

	require.NoError(t, selectedDispatchAwait(t, ctx, grSourceCleanupStart(t, r, "purge-stale")), "the purge waited for the refresh")
	require.Equal(t, uint32(1), withdrawn.Load(), "the neighbor held the route, so it is told that the route is gone")
	require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8230), "the source right is released once the withdrawal left")

	// Longer than the second between two tries, so one try may run meanwhile.
	settle, cancelSettle := context.WithTimeout(ctx, 2*time.Second)
	defer cancelSettle()
	require.NoError(t, r.settleEvents(settle), "an event settlement waited for the refresh")

	asked, cancelAsked := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancelAsked()
	require.ErrorIs(t, dispatcher.barrier(asked), context.DeadlineExceeded, "the refresh is still owed to a caller that asked for it")
}

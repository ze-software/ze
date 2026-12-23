// Design: docs/architecture/plugin/rib-storage-design.md -- scoped origin admission.
// Related: rib_origins_test.go -- the other origin admissions
package rib

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedDispatchAnswer answers input as written, except the origin receipt
// names and any received route, which do not fit in a message of the peer.
func refusedDispatchAnswer(input rpc.SelectRoutesInput, receipt uint64) *rpc.SelectRoutesOutput {
	output := selectedDispatchAnswer(input, rpc.SelectedWritten)
	for i := range input.Routes {
		route := &input.Routes[i]
		if route.Kind == rpc.SelectedRouteReceived || route.Kind == rpc.SelectedRouteOrigin && route.OriginReceipt == receipt {
			output.Results[i].Outcome, output.Results[i].Refusal = rpc.SelectedRefused, rpc.SelectedRefusalSize
		}
	}
	return output
}

// TestRIBOriginRefusedAnswersTheCaller replaces an announced origin with a
// version the writer refuses, then announces another route.
//
// VALIDATES: the caller gets the refusal, the refused version is offered once and
// not kept, and the next route is announced.
// PREVENTS: a permanent refusal retried every second, and the refused version
// winning a later election.
func TestRIBOriginRefusedAnswersTheCaller(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.231")
	writes := make(chan rpc.SelectRoutesInput, 8)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		writes <- in
		return refusedDispatchAnswer(in, 931), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.destinationOwnerUp(peer, 341, 441))
	first := originIntakeFixture(peer, 341, 930, 231)
	_, err = d.originIntake(ctx, first)
	require.NoError(t, err)
	selectedDispatchAwait(t, ctx, writes)

	second := rpc.CloneOriginIntake(first)
	second.OriginReceipt = 931
	_, err = d.originIntake(ctx, second)
	require.ErrorContains(t, err, "any earlier version of it was withdrawn")
	require.Equal(t, uint64(931), selectedDispatchAwait(t, ctx, writes).Routes[0].OriginReceipt)
	require.NoError(t, d.barrier(ctx))
	require.Empty(t, writes, "the refused version is not offered again")
	d.mu.Lock()
	require.Empty(t, d.origins)
	d.mu.Unlock()

	output, err := d.originIntake(ctx, originIntakeFixture(peer, 341, 932, 232))
	require.NoError(t, err)
	require.Equal(t, uint32(1), output.Announced)
}

// TestRIBOriginRefusedWithNoCallerIsNotElected admits an origin while the peer has
// no session. The first session refuses it, and the second one takes it.
//
// VALIDATES: the first session is offered the origin once, then sent the learned
// route behind it, and the second session is sent the origin.
// PREVENTS: a peer left with no route while the RIB holds one it can be sent, and
// a refusal that outlives its session.
// Break: remove the refused check of electOriginLocked for the first half, and the
// call of reofferRefusedOriginsLocked in destinationOwnerUp for the second.
func TestRIBOriginRefusedWithNoCallerIsNotElected(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.234")
	writes := make(chan rpc.SelectRoutesInput, 8)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		writes <- in
		output := selectedDispatchAnswer(in, rpc.SelectedWritten)
		for i := range in.Routes {
			if in.DestinationSession == 443 && in.Routes[i].Kind == rpc.SelectedRouteOrigin {
				output.Results[i].Outcome, output.Results[i].Refusal = rpc.SelectedRefused, rpc.SelectedRefusalSize
			}
		}
		return output, nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	learned := selectedDispatchRoute(234, 834)
	require.NoError(t, d.publish(&learned))
	_, err = d.originIntake(ctx, originIntakeFixture(peer, 344, 941, 234))
	require.NoError(t, err)

	require.NoError(t, d.destinationOwnerUp(peer, 344, 443))
	require.NoError(t, d.barrier(ctx))
	require.Equal(t, uint64(941), selectedDispatchAwait(t, ctx, writes).Routes[0].OriginReceipt)
	require.Equal(t, rpc.SelectedRouteReceived, selectedDispatchAwait(t, ctx, writes).Routes[0].Kind)
	require.Empty(t, writes, "the refused origin is not offered again")

	require.NoError(t, d.destinationDown(ctx, peer, 443))
	require.NoError(t, d.destinationOwnerUp(peer, 344, 444))
	require.NoError(t, d.barrier(ctx))
	require.Equal(t, uint64(941), selectedDispatchAwait(t, ctx, writes).Routes[0].OriginReceipt)
}

// TestSelectedDispatchRefusedRouteIsSettled publishes a received route the writer
// refuses.
//
// VALIDATES: the refusal settles the route, so nothing is owed to the peer.
// PREVENTS: a refusal kept as pending work, which the worker's timer retries.
func TestSelectedDispatchRefusedRouteIsSettled(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.232")
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return refusedDispatchAnswer(in, 0), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	route := selectedDispatchRoute(233, 833)
	require.NoError(t, d.publish(&route))
	require.NoError(t, d.destinationUp(peer, 442))
	require.NoError(t, d.barrier(ctx, peer))
	d.mu.Lock()
	defer d.mu.Unlock()
	destination := d.destinations[selectedDestinationID{peer: peer, session: 442}]
	require.Empty(t, destination.pending)
	require.False(t, destination.acknowledged[route.key].possible, "the peer holds no version")
}

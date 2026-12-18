// Design: docs/architecture/plugin/rib-storage-design.md -- the count of an origin whose session ended.
// Related: rib_origins.go -- originResult reads what the writer answered for the admission.
package rib

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// originBarrierHold stops the caller of originIntake inside its barrier, after
// the barrier found the output unsettled and before it waits for the change.
// Done is read there and nowhere earlier in an announcement, and d.mu is free.
type originBarrierHold struct {
	context.Context
	entered chan struct{}
	resume  chan struct{}
	once    sync.Once
}

func (hold *originBarrierHold) Done() <-chan struct{} {
	hold.once.Do(func() {
		close(hold.entered)
		<-hold.resume
	})
	return hold.Context.Done()
}

type originIntakeAnswer struct {
	output *rpc.UpdateRouteOutput
	err    error
}

// VALIDATES: an announcement the writer confirmed is counted when the session
// ends before the RIB builds its answer. Method: the caller is held in its
// barrier while the write completes and the destination is removed.
// PREVENTS: UpdateRoute answering 0 announced routes for a route the peer
// received, because the peer closed the session right after receiving it.
func TestRIBOriginCountsAWriteWhoseSessionEndedBeforeTheAnswer(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.241")
	release := make(chan struct{})
	d, err := newSelectedDispatch(ctx, func(work context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		select {
		case <-release:
		case <-work.Done():
			return nil, work.Err()
		}
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.destinationOwnerUp(peer, 341, 441))

	hold := &originBarrierHold{Context: ctx, entered: make(chan struct{}), resume: make(chan struct{})}
	var resumed sync.Once
	resume := func() { resumed.Do(func() { close(hold.resume) }) }
	t.Cleanup(resume)
	answered := make(chan originIntakeAnswer, 1)
	go func() {
		output, failure := d.originIntake(hold, originIntakeFixture(peer, 341, 941, 241))
		answered <- originIntakeAnswer{output: output, err: failure}
	}()
	selectedDispatchAwait(t, ctx, hold.entered)
	close(release)
	require.NoError(t, d.barrier(ctx, peer), "the writer confirmed the route while the session was up")
	require.NoError(t, d.destinationDown(ctx, peer, 441))
	resume()

	answer := selectedDispatchAwait(t, ctx, answered)
	require.NoError(t, answer.err)
	require.Equal(t, uint32(1), answer.output.Announced)
	require.Equal(t, rpc.RouteAdmissionSelected, answer.output.Admissions[0].Disposition)
	require.Empty(t, answer.output.Warnings)
}

// VALIDATES: when the session ends while the write is in flight, the count
// follows what the writer answered: a confirmed write counts, a refused one does
// not, and a lost answer counts nothing and says that the outcome is unknown.
// Method: the sender ends the session, waits until its own call is canceled, and
// only then answers.
// PREVENTS: dropping a receipt the writer did give, and a bare zero in place of
// an outcome nobody knows.
func TestRIBOriginCountFollowsTheAnswerOfACanceledWrite(t *testing.T) {
	for _, test := range []struct {
		name      string
		outcome   rpc.SelectedRouteOutcome
		lost      bool
		announced uint32
	}{
		{name: "written", outcome: rpc.SelectedWritten, announced: 1},
		{name: "unchanged", outcome: rpc.SelectedUnchanged, announced: 1},
		{name: "suppressed", outcome: rpc.SelectedSuppressed},
		{name: "held back", outcome: rpc.SelectedHeldBack},
		{name: "answer lost", lost: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			peer := netip.MustParseAddr("192.0.2.242")
			ended := make(chan error, 1)
			var d *selectedDispatch
			d, err := newSelectedDispatch(ctx, func(work context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				go func() { ended <- d.destinationDown(ctx, peer, 442) }()
				<-work.Done()
				if test.lost {
					return nil, work.Err()
				}
				return selectedDispatchAnswer(input, test.outcome), nil
			}, nil, nil)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
			require.NoError(t, d.destinationOwnerUp(peer, 342, 442))

			output, err := d.originIntake(ctx, originIntakeFixture(peer, 342, 942, 242))
			require.NoError(t, err)
			require.NoError(t, selectedDispatchAwait(t, ctx, ended))
			require.Equal(t, test.announced, output.Announced)
			require.Equal(t, rpc.RouteAdmissionRetained, output.Admissions[0].Outcome)
			if test.lost {
				require.Len(t, output.Warnings, 1)
				require.Contains(t, output.Warnings[0], "192.0.2.242")
				return
			}
			require.Empty(t, output.Warnings)
		})
	}
}

// VALIDATES: an announcement to a peer with no session counts nothing and
// carries no warning: no write was attempted, so zero is the true count.
func TestRIBOriginWithNoSessionCountsNothing(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.243")
	d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })

	output, err := d.originIntake(ctx, originIntakeFixture(peer, 343, 943, 243))
	require.NoError(t, err)
	require.Zero(t, output.Announced)
	require.Empty(t, output.Warnings)
}

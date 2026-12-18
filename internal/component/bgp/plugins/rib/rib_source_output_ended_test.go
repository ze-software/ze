// Design: docs/architecture/plugin/rib-storage-design.md -- source cleanup and ended destinations.
// Related: rib_source_output_physical_test.go -- the same cleanup against a live held writer.
package rib

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectedSessionEndedAnswer is the engine's typed answer for a destination
// whose Session has ended: no route receipt, and the cause that says why.
func selectedSessionEndedAnswer() *rpc.SelectRoutesOutput {
	return &rpc.SelectRoutesOutput{Results: []rpc.SelectedRouteResult{}, FailureCause: rpc.SelectedFailureSessionEnded}
}

// grSourceCleanupStart runs one registered source command the way the GR
// plugin does inside its DOWN handler. The cleanup cancels the dispatcher, so a
// command that never settles is joined before the test ends.
func grSourceCleanupStart(t *testing.T, r *RIBManager, operation string) <-chan error {
	t.Helper()
	result, joined := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(joined)
		_, _, err := r.handleCommand("request bgp rib source "+operation, "*", []string{"owner", "1230", "connection", "41"})
		result <- err
	}()
	t.Cleanup(func() {
		r.selectedDispatch.cancel()
		<-joined
	})
	return result
}

// VALIDATES: a source cleanup command completes while a destination whose
// Session the engine already ended still waits for its DOWN, whether that
// destination is the source itself or a second peer that dropped with it. The
// live destination still receives its withdrawal first, and the source lease is
// released once. The ended destination is sent nothing after the refusal.
// PREVENTS: the circular wait in which bgp-gr's DOWN handler waits for this
// command, the command waits for the ended destination, and only bgp-rib's DOWN,
// queued behind bgp-gr, could end it.
func TestGRSourceCleanupSkipsEndedDestination(t *testing.T) {
	source := netip.MustParseAddr("192.0.2.248")
	for _, ended := range []struct {
		name  string
		peer  netip.Addr
		owner uint64
	}{
		{"source", source, 1230},
		{"second-peer", netip.MustParseAddr("192.0.2.250"), 1250},
	} {
		for _, operation := range []string{"purge-stale", "release-routes"} {
			t.Run(ended.name+"/"+operation, func(t *testing.T) {
				ctx := selectedDispatchContext(t)
				r, calls := sourceLeaseTestRIB(t, true)
				sourceLeaseReceive(t, r, source, 1230, 8230, false, false)
				r.peerUp[1230] = true
				grSourceCommandRun(t, r, "retain-routes", 1230, 41, "on-down", "families", "ipv4/unicast")
				grSourceCommandRun(t, r, "mark-stale", 1230, 41, "restart-time", "0")
				routes, err := r.advertiseSnapshot()
				require.NoError(t, err)
				require.Len(t, routes, 1)

				live := netip.MustParseAddr("192.0.2.249")
				var sessionEnded atomic.Bool
				var refused, withdrawn atomic.Uint32
				dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
					if sessionEnded.Load() && input.Destination == ended.peer.String() {
						refused.Add(1)
						return selectedSessionEndedAnswer(), nil
					}
					if input.Destination == live.String() && input.Routes[0].Kind == rpc.SelectedRouteAbsent {
						withdrawn.Add(1)
					}
					return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
				}, nil, nil)
				require.NoError(t, err)
				r.selectedDispatch = dispatcher
				t.Cleanup(func() { require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx))) })
				require.NoError(t, dispatcher.publish(&routes[0]))
				require.NoError(t, dispatcher.destinationOwnerUp(ended.peer, ended.owner, 3230))
				require.NoError(t, dispatcher.destinationUp(live, 2230))
				require.NoError(t, dispatcher.barrier(ctx))

				sessionEnded.Store(true)
				result := grSourceCleanupStart(t, r, operation)
				require.NoError(t, selectedDispatchAwait(t, ctx, result), "an ended Session owes the source nothing")
				require.Equal(t, uint32(1), withdrawn.Load(), "the live destination's withdrawal settled before the command answered")
				require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8230), "the source right is released once its live output settled")

				// A later change leaves the ended Session alone, and neither an
				// event settlement nor an origin join waits for it.
				next := selectedDispatchRoute(9, 77)
				require.NoError(t, dispatcher.publish(&next))
				require.NoError(t, r.settleEvents(ctx))
				require.NoError(t, dispatcher.originBarrier(ctx, originScope{peer: ended.peer, owner: ended.owner}, routes[0].key))
				require.Equal(t, uint32(1), refused.Load(), "a definite refusal is not retried")
				require.Empty(t, dispatcher.doctorFailures(), "an ordinary close is not a selected-output fault")

				// Its DOWN still retires the worker.
				require.NoError(t, dispatcher.destinationDown(ctx, ended.peer, 3230))
				dispatcher.mu.Lock()
				require.NotContains(t, dispatcher.destinations, selectedDestinationID{peer: ended.peer, session: 3230})
				dispatcher.mu.Unlock()
			})
		}
	}
}

// grSourceCleanupRoutes installs one stale route of the source peer 1230 and
// returns its elected capture, ready to publish to a dispatcher.
func grSourceCleanupRoutes(t *testing.T) (*RIBManager, *sourceLeaseCalls, []advertiseRoute) {
	t.Helper()
	r, calls := sourceLeaseTestRIB(t, true)
	sourceLeaseReceive(t, r, netip.MustParseAddr("192.0.2.248"), 1230, 8230, false, false)
	r.peerUp[1230] = true
	grSourceCommandRun(t, r, "retain-routes", 1230, 41, "on-down", "families", "ipv4/unicast")
	grSourceCommandRun(t, r, "mark-stale", 1230, 41, "restart-time", "0")
	routes, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Len(t, routes, 1)
	return r, calls, routes
}

// VALIDATES: the successor Session of an ended destination, at the same address
// and of the same owner, is a live destination of its own. The cleanup passes
// over the ended Session and still joins the successor's withdrawal, and the
// source lease waits for it.
// PREVENTS: the ended Session's refusal reaching the successor's worker, which
// would release the source while the successor's peer still holds its route.
func TestGRSourceCleanupJoinsSuccessorOfEndedDestination(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r, calls, routes := grSourceCleanupRoutes(t)
	peer := netip.MustParseAddr("192.0.2.250")
	const owner, ended, successor uint64 = 1250, 3250, 3251
	var sessionEnded atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		if input.DestinationSession == ended && sessionEnded.Load() {
			return selectedSessionEndedAnswer(), nil
		}
		if input.DestinationSession == successor && input.Routes[0].Kind == rpc.SelectedRouteAbsent {
			enterOnce.Do(func() { close(entered) })
			<-release
		}
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	r.selectedDispatch = dispatcher
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx)))
	})
	require.NoError(t, dispatcher.publish(&routes[0]))
	require.NoError(t, dispatcher.destinationOwnerUp(peer, owner, ended))
	require.NoError(t, dispatcher.destinationOwnerUp(peer, owner, successor))
	require.NoError(t, dispatcher.barrier(ctx))

	sessionEnded.Store(true)
	result := grSourceCleanupStart(t, r, "purge-stale")
	selectedDispatchAwait(t, ctx, entered)
	for {
		dispatcher.mu.Lock()
		passed := dispatcher.destinations[selectedDestinationID{peer: peer, session: ended}].sessionEnded()
		changed := dispatcher.changed
		dispatcher.mu.Unlock()
		if passed {
			break
		}
		selectedDispatchAwait(t, ctx, changed)
	}

	// The successor's withdrawal is held at the writer, so it alone is owed.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	owed := dispatcher.settleSourceDestinations(canceled, dispatcher.admittedDestinations())
	require.ErrorIs(t, owed, context.Canceled)
	require.ErrorContains(t, owed, "Session 3251")
	require.NotContains(t, owed.Error(), "Session 3250")
	require.Error(t, dispatcher.sourceReleaseReady(dispatcher.admittedDestinations()), "the successor still holds the source's route")
	require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8230))

	releaseOnce.Do(func() { close(release) })
	require.NoError(t, selectedDispatchAwait(t, ctx, result))
	require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8230))
	dispatcher.mu.Lock()
	defer dispatcher.mu.Unlock()
	require.NoError(t, dispatcher.destinations[selectedDestinationID{peer: peer, session: successor}].retired)
}

// VALIDATES: a worker retired by the wider update-route cause, which does not
// prove that the Session ended, keeps what it owes until its DOWN. A source
// cleanup and an event settlement read the refusal at once, the source lease
// stays held, and the doctor still reports the destination. An origin join waits
// for the DOWN instead, and succeeds once it arrives. DOWN also lets the lease go.
// PREVENTS: a source released, with no finding raised, while a peer whose
// Session can still be established keeps the source's route; an announcement, a
// withdrawal or an origin-distance change refused because one session is ending.
func TestGRSourceCleanupKeepsDestinationRetiredByWiderCause(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r, calls, routes := grSourceCleanupRoutes(t)
	peer := netip.MustParseAddr("192.0.2.250")
	const owner, session uint64 = 1250, 3250
	dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	r.selectedDispatch = dispatcher
	t.Cleanup(func() { require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx))) })
	require.NoError(t, dispatcher.setRefreshWriters(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		return selectedRefreshReceipt(input), nil
	}, func(_ context.Context, input rpc.SelectRefreshInput, _ *selectedConfiguredRefresh) error {
		output := &rpc.UpdateRouteOutput{Failure: "outbound work belongs to a retired session", FailureCause: rpc.UpdateRouteFailureTargetRetired}
		return classifyRetiredSession(input.DestinationSession, output, output.Err())
	}))
	require.NoError(t, dispatcher.publish(&routes[0]))
	require.NoError(t, dispatcher.destinationOwnerUp(peer, owner, session))
	require.NoError(t, dispatcher.barrier(ctx, peer))
	require.NoError(t, dispatcher.requestRefresh(peer, owner, session, family.IPv4Unicast))
	require.ErrorIs(t, dispatcher.barrier(ctx, peer), rpc.ErrTargetSessionRetired)

	refusals := map[string]error{
		"source cleanup":   selectedDispatchAwait(t, ctx, grSourceCleanupStart(t, r, "purge-stale")),
		"event settlement": r.settleEvents(ctx),
	}
	for caller, refusal := range refusals {
		require.ErrorIs(t, refusal, rpc.ErrTargetSessionRetired, caller)
		require.NotErrorIs(t, refusal, context.DeadlineExceeded, caller)
	}
	require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8230), "the source right is held while the peer can keep the route")
	require.Len(t, dispatcher.doctorFailures(), 1, "output that is still owed is a finding")
	dispatcher.mu.Lock()
	reported := dispatcher.reportCauseLocked()
	dispatcher.mu.Unlock()
	require.ErrorIs(t, reported, rpc.ErrTargetSessionRetired)

	// The origin join neither refuses nor passes over the worker: it waits.
	scope := originScope{peer: peer, owner: owner}
	joined := make(chan error, 1)
	go func() { joined <- dispatcher.originBarrier(ctx, scope, routes[0].key) }()
	bounded, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, dispatcher.originBarrier(bounded, scope, routes[0].key), context.DeadlineExceeded)
	require.Empty(t, joined, "the origin join answered before DOWN")

	require.NoError(t, dispatcher.destinationDown(ctx, peer, session))
	require.NoError(t, selectedDispatchAwait(t, ctx, joined), "DOWN settles the origin join")
	require.NoError(t, r.settleEvents(ctx))
	require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8230), "DOWN ends the obligation")
}

// VALIDATES: a destination that never held the source's route, and whose only
// outstanding work is its own readiness report, does not hold a source cleanup.
// PREVENTS: the same circular wait for a peer that drops during its initial
// sync: the engine refuses its readiness report until its DOWN arrives.
func TestGRSourceCleanupIgnoresUnreportedReadiness(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r, calls := sourceLeaseTestRIB(t, true)
	source := netip.MustParseAddr("192.0.2.248")
	sourceLeaseReceive(t, r, source, 1230, 8230, false, false)
	r.peerUp[1230] = true
	grSourceCommandRun(t, r, "retain-routes", 1230, 41, "on-down", "families", "ipv4/unicast")
	grSourceCommandRun(t, r, "mark-stale", 1230, 41, "restart-time", "0")
	routes, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Len(t, routes, 1)

	reporting, release := make(chan struct{}), make(chan struct{})
	var reportOnce, releaseOnce sync.Once
	var sent atomic.Uint32
	dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		sent.Add(1)
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, func(context.Context, string, uint64) error {
		reportOnce.Do(func() { close(reporting) })
		<-release
		return errors.New("plugin session ready names a retired session")
	}, nil)
	require.NoError(t, err)
	r.selectedDispatch = dispatcher
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx)))
	})
	require.NoError(t, dispatcher.destinationUp(netip.MustParseAddr("192.0.2.250"), 2250))
	selectedDispatchAwait(t, ctx, reporting)
	require.NoError(t, dispatcher.publish(&routes[0]))

	result := grSourceCleanupStart(t, r, "purge-stale")
	for {
		dispatcher.mu.Lock()
		removed, changed := len(dispatcher.current) == 0, dispatcher.changed
		dispatcher.mu.Unlock()
		if removed {
			break
		}
		selectedDispatchAwait(t, ctx, changed)
	}
	releaseOnce.Do(func() { close(release) })
	require.NoError(t, selectedDispatchAwait(t, ctx, result), "a readiness report carries no route of the source")
	require.Zero(t, sent.Load(), "the destination never held the source's route")
	require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8230))
}

// VALIDATES: a caller that asked an ended Session for a refresh still learns it
// was refused, when the refusal answers the refresh marker itself, and also when
// the Session's DOWN removed the worker before the caller looked.
// PREVENTS: the source cleanup's "nothing is owed" answer, or the DOWN's removal
// of the worker, reaching a refresh caller, which would count a destination it
// never refreshed.
func TestSelectedRefreshMarkerReportsEndedSession(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.251")
	dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx))) })
	var markers atomic.Uint32
	require.NoError(t, dispatcher.setRefreshSender(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		markers.Add(1)
		return &rpc.SelectRefreshOutput{Destination: input.Destination, PeerOwner: input.PeerOwner,
			DestinationSession: input.DestinationSession, Family: input.Family, Action: input.Action,
			FailureCause: rpc.SelectedFailureSessionEnded}, nil
	}))
	require.NoError(t, dispatcher.destinationUp(peer, 2251))
	require.NoError(t, dispatcher.barrier(ctx, peer))
	destination, err := dispatcher.requestRefreshTarget(peer, 2251, 2251, family.IPv4Unicast)
	require.NoError(t, err)
	require.ErrorIs(t, dispatcher.barrierDestinations(ctx, []*selectedDestination{destination}), rpc.ErrTargetSessionRetired)
	require.Equal(t, uint32(1), markers.Load(), "a definite refusal is not retried")
	require.NoError(t, dispatcher.destinationDown(ctx, peer, 2251))
	require.ErrorIs(t, dispatcher.barrierDestinations(ctx, []*selectedDestination{destination}), rpc.ErrTargetSessionRetired,
		"DOWN does not turn the refusal into a refresh")
}

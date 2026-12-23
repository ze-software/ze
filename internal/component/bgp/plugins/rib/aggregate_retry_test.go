// Design: docs/architecture/plugin/rib-storage-design.md -- an aggregate a peer was not sent is offered again
// Related: aggregate_retry.go -- announceAggregateToPeer, retryAggregates, offerRefusedAggregates
// Related: aggregate_standing.go -- noteAggregateNotSent, dropAggregateUnsent
//
// VALIDATES: an announcement that failed is sent again, one the writer refused
// waits for a changed export policy, and the peer keeps the learned route of the
// prefix meanwhile.
// PREVENTS: a peer left with neither the aggregate nor the learned route.

package rib

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// failingAggregateRIB is a RIB whose engine fails every announcement to the
// observer while failing is true.
func failingAggregateRIB(t *testing.T) (r *RIBManager, clk *sim.FakeClock, log *aggPeerLog, failing *bool) {
	t.Helper()
	r, _, _, log = newAggregatePeerTestRIB(t)
	clk = sim.NewFakeClock(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	r.deferClk = clk
	failing = new(bool)
	*failing = true
	log.refuse = func(rpc.UpdateRouteInput) error {
		if *failing {
			return errors.New("the peer did not answer in time")
		}
		return nil
	}
	return r, clk, log, failing
}

// Fails when announceAggregateToPeer does not record the failure, and when
// dueAggregateRetries hands an announcement out before its time.
func TestAggregateThatFailedToReachAPeerIsSentAgain(t *testing.T) {
	r, clk, log, failing := failingAggregateRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	*failing = false

	next := r.retryAggregates(context.Background())
	require.Empty(t, log.verbs(), "it was sent again without a pause")
	require.Equal(t, clk.Now().Add(aggregateRetryDelay), next)

	clk.Add(aggregateRetryDelay)
	require.True(t, r.retryAggregates(context.Background()).IsZero(), "a delivered aggregate is still owed")
	require.Equal(t, []string{"add"}, log.verbs()[aggObserverAddr.String()])
}

// Fails when dropAggregateRetry does not end what is owed. The peer stays a holder
// because its withdrawal fails too, so it would be asked again at once, for ever.
func TestAggregateThatWentIsNotSentAgain(t *testing.T) {
	r, clk, log, failing := failingAggregateRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
	*failing = false
	log.reset()

	clk.Add(aggregateRetryDelay)
	require.True(t, r.retryAggregates(context.Background()).IsZero())
	require.Empty(t, log.verbs())
}

// Fails when consumeExportPolicy does not call offerRefusedAggregates, and when
// a refusal is retried by time alone.
func TestRefusedAggregateIsOfferedAgainAfterAPolicyChange(t *testing.T) {
	r, clk, log, failing := failingAggregateRIB(t)
	ctx := selectedDispatchContext(t)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return selectedDispatchAnswer(in, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	r.selectedDispatch = d
	log.refuse = func(input rpc.UpdateRouteInput) error {
		if !*failing {
			return nil
		}
		// What the writer's refusal records before the command answers.
		d.mu.Lock()
		d.noteAggregateUnsentLocked(originScope{peer: aggObserverAddr, owner: aggObserverOwner},
			advertiseKey{family: aggregateFamily(aggTestPrefix), prefix: aggTestPrefix}, true)
		d.mu.Unlock()
		return errors.New("the writer refused " + input.Command)
	}
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	*failing = false

	clk.Add(10 * aggregateRetryDelay)
	require.True(t, r.retryAggregates(context.Background()).IsZero(), "time alone made a refused aggregate due")
	require.Empty(t, log.verbs())

	require.True(t, r.consumeExportPolicy(aggObserverAddr, true, true, 1, rpc.ReasonExportPolicyAll))
	require.True(t, r.retryAggregates(context.Background()).IsZero())
	require.Equal(t, []string{"add"}, log.verbs()[aggObserverAddr.String()])
}

// Fails when noteAggregateNotSent does not record the peer or does not offer it
// the learned route, and when dropAggregateUnsent does not take it back.
func TestPeerKeepsTheLearnedRouteWhileItsAggregateIsOwed(t *testing.T) {
	ctx := selectedDispatchContext(t)
	d, key, sent := heldBackDispatch(t, ctx, 246, 0)
	peer := netip.MustParseAddr("192.0.2.246")
	scope := originScope{peer: peer, owner: 356}
	require.NoError(t, d.destinationOwnerUp(peer, 356, 456))
	sent()
	d.setAggregateStanding(key, true)
	require.Equal(t, []rpc.SelectedRouteKind{rpc.SelectedRouteAbsent}, sent()[peer.String()])

	require.False(t, d.noteAggregateNotSent(scope, key), "a failure was read as a refusal")
	require.Equal(t, []rpc.SelectedRouteKind{rpc.SelectedRouteReceived}, sent()[peer.String()], "the peer was left with neither route")

	d.dropAggregateUnsent(scope, key)
	require.Equal(t, []rpc.SelectedRouteKind{rpc.SelectedRouteAbsent}, sent()[peer.String()],
		"a peer the aggregate is now withheld from kept the learned route")
}

// Fails when the policy change drops the record of the refusal
// (reofferRefusedOriginsLocked): the learned route is then withdrawn, and the
// peer has neither route until the aggregate is sent.
func TestPolicyChangeLeavesTheLearnedRouteOfARefusedAggregate(t *testing.T) {
	ctx := selectedDispatchContext(t)
	d, key, sent := heldBackDispatch(t, ctx, 247, 922)
	peer := netip.MustParseAddr("192.0.2.247")
	require.NoError(t, d.destinationOwnerUp(peer, 357, 457))
	aggregate := originIntakeFixture(peer, 357, 922, 247)
	aggregate.Producer.Name = pluginName
	_, err := d.originIntake(ctx, aggregate)
	require.Error(t, err)
	d.setAggregateStanding(key, true)
	sent()

	require.NoError(t, d.reofferExportPolicy(peer, 457, true))
	require.Equal(t, []rpc.SelectedRouteKind{rpc.SelectedRouteReceived}, sent()[peer.String()])
	learned := selectedDispatchRoute(247, 851)
	require.NoError(t, d.publish(&learned))
	require.Equal(t, []rpc.SelectedRouteKind{rpc.SelectedRouteReceived}, sent()[peer.String()],
		"a new version of the learned route found the peer held back")
}

// Fails when noteOriginDeliveriesLocked does not end the record on a write: the
// peer would be sent the learned route beside the aggregate.
func TestWrittenAggregateEndsTheLearnedRouteAgain(t *testing.T) {
	ctx := selectedDispatchContext(t)
	d, key, sent := heldBackDispatch(t, ctx, 248, 0)
	peer := netip.MustParseAddr("192.0.2.248")
	require.NoError(t, d.destinationOwnerUp(peer, 358, 458))
	d.setAggregateStanding(key, true)
	d.noteAggregateNotSent(originScope{peer: peer, owner: 358}, key)
	require.NotEmpty(t, sent()[peer.String()])

	aggregate := originIntakeFixture(peer, 358, 923, 248)
	aggregate.Producer.Name = pluginName
	_, err := d.originIntake(ctx, aggregate)
	require.NoError(t, err)
	require.Equal(t, []rpc.SelectedRouteKind{rpc.SelectedRouteOrigin}, sent()[peer.String()],
		"the learned route was withdrawn before the aggregate replaced it")
	d.mu.Lock()
	defer d.mu.Unlock()
	require.True(t, d.learnedHeldBackLocked(originScope{peer: peer, owner: 358}, key))
}

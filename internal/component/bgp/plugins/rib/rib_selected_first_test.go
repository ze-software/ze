// Design: docs/architecture/plugin/rib-storage-design.md -- when the selected output of a session is reported as ready.
// Related: rib_selected_first.go -- the first keys, the hold for the aggregates, the postponed refresh.
package rib

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// loneFirstRoute fills three quarters of a request, so no two of them, and no
// later route beside two of them, share one batch.
func loneFirstRoute(last byte, receipt uint64) advertiseRoute {
	route := selectedDispatchRoute(last, receipt)
	route.route.Attributes = bytes.Repeat([]byte{0xff}, rpc.MaxMessageSize/8*3)
	return route
}

// batchNames answers whether input carries route.
func batchNames(input rpc.SelectRoutesInput, route *advertiseRoute) bool {
	return slices.ContainsFunc(input.Routes, func(sent rpc.SelectedRoute) bool {
		return bytes.Equal(sent.KeyNLRI, route.keyNLRI)
	})
}

// TestReadyIgnoresKeysAfterTheSessionStart publishes a new route in every write of a
// session with three first routes, so the worker always has a key to write.
//
// VALIDATES: child 2 AC-2 (b), AC-3 (a): the first three batches carry the first
// routes, each marked as part of the initial update. The report comes while routes
// are still published. A later route carries no mark.
// PREVENTS: a report, and an End-of-RIB behind it, that has no latest time while
// routes change, and a replay fence that a stream of new keys keeps up for ever.
func TestReadyIgnoresKeysAfterTheSessionStart(t *testing.T) {
	const laterMax = 200
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.101")
	var d *selectedDispatch
	var mu sync.Mutex
	var batches []rpc.SelectRoutesInput
	published, publishedAtReport := 0, 0
	reported := false
	ready := make(chan struct{})
	d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		mu.Lock()
		defer mu.Unlock()
		batches = append(batches, input)
		if !reported && published < laterMax {
			published++
			later := selectedDispatchRoute(byte(10+published), 0x2020)
			if err := d.publish(&later); err != nil {
				return nil, err
			}
		}
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, func(context.Context, string, uint64) error {
		mu.Lock()
		defer mu.Unlock()
		reported, publishedAtReport = true, published
		close(ready)
		return nil
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	first := []advertiseRoute{loneFirstRoute(1, 0x2010), loneFirstRoute(2, 0x2010), loneFirstRoute(3, 0x2010)}
	for i := range first {
		require.NoError(t, d.publish(&first[i]))
	}
	require.NoError(t, d.destinationUp(peer, 1101))
	selectedDispatchAwait(t, ctx, ready)
	require.NoError(t, d.barrier(ctx, peer))

	mu.Lock()
	defer mu.Unlock()
	require.Less(t, publishedAtReport, laterMax, "the report waited for the routes to stop changing")
	require.Greater(t, len(batches), len(first))
	for i, batch := range batches {
		for _, sent := range batch.Routes {
			isFirst := slices.ContainsFunc(first, func(route advertiseRoute) bool { return bytes.Equal(route.keyNLRI, sent.KeyNLRI) })
			require.Equal(t, i < len(first), isFirst, "batch %d: the first routes go before every later one", i)
			require.Equal(t, isFirst, sent.Route.InitialUpdate, "batch %d: only a first route is part of the initial update", i)
		}
	}
}

// TestEverySettledFirstKeyLeavesTheReport ends what is owed for a first key in each
// way there is, while a later route is pending behind it.
//
// VALIDATES: child 2 AC-2 (b), AC-3 (a): each way lets the report go. A stale
// revision does not: the key is written again first.
// PREVENTS: a session that is never reported because one first route was refused,
// withdrawn or replaced by an aggregate.
func TestEverySettledFirstKeyLeavesTheReport(t *testing.T) {
	type step struct {
		d     *selectedDispatch
		input rpc.SelectRoutesInput
		sent  *advertiseRoute // the first route in input
		other *advertiseRoute // the first route that is still pending
		write int             // counts from 1
	}
	answer := func(outcome rpc.SelectedRouteOutcome) func(step) (*rpc.SelectRoutesOutput, error) {
		return func(s step) (*rpc.SelectRoutesOutput, error) {
			output := selectedDispatchAnswer(s.input, outcome)
			for i := range output.Results {
				if output.Results[i].Outcome == rpc.SelectedRefused {
					output.Results[i].Refusal = rpc.SelectedRefusalSize
				}
			}
			return output, nil
		}
	}
	for _, tc := range []struct {
		name   string
		answer func(step) (*rpc.SelectRoutesOutput, error)
		writes int // of a first key, before the report
		// beside says that a first write fails, so the later route leaves before it.
		beside bool
	}{
		{"written", answer(rpc.SelectedWritten), 2, false},
		{"unchanged", answer(rpc.SelectedUnchanged), 2, false},
		{"refused by policy, or its family was not negotiated", answer(rpc.SelectedSuppressed), 2, false},
		{"refused by the writer", answer(rpc.SelectedRefused), 2, false},
		{"held back behind a direct route", answer(rpc.SelectedHeldBack), 2, false},
		{"withdrawn before its write", func(s step) (*rpc.SelectRoutesOutput, error) {
			return selectedDispatchAnswer(s.input, rpc.SelectedWritten), s.d.remove(s.other.key)
		}, 1, false},
		{"held back behind an aggregate", func(s step) (*rpc.SelectRoutesOutput, error) {
			s.d.setAggregateStanding(s.other.key, true)
			return selectedDispatchAnswer(s.input, rpc.SelectedWritten), nil
		}, 1, false},
		{"withdrawn after a write without an answer", func(s step) (*rpc.SelectRoutesOutput, error) {
			if s.write != 1 {
				return selectedDispatchAnswer(s.input, rpc.SelectedWritten), nil
			}
			if err := s.d.remove(s.sent.key); err != nil {
				return nil, err
			}
			return nil, errors.New("the answer was lost")
		}, 2, true}, // The withdrawal and the other route share the second write.
		{"replaced during its write", func(s step) (*rpc.SelectRoutesOutput, error) {
			next := selectedDispatchRoute(s.sent.keyNLRI[3], 0x2099)
			return selectedDispatchAnswer(s.input, rpc.SelectedWritten), s.d.publish(&next)
		}, 2, false},
		{"stale once, then written", func(s step) (*rpc.SelectRoutesOutput, error) {
			output := selectedDispatchAnswer(s.input, rpc.SelectedWritten)
			if s.write == 1 {
				output.Results[0].Outcome = rpc.SelectedStaleRevision
				output.Results[0].CurrentRevision++
			}
			return output, nil
		}, 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			peer := netip.MustParseAddr("192.0.2.102")
			first := [2]advertiseRoute{loneFirstRoute(1, 0x2110), loneFirstRoute(2, 0x2110)}
			later := selectedDispatchRoute(9, 0x2120)
			var d *selectedDispatch
			writes, writesAtReport := 0, 0 // worker only, read after the report
			ready, release := make(chan struct{}), make(chan struct{})
			d, err := newSelectedDispatch(ctx, func(work context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				if batchNames(input, &later) {
					// A key that was published later is still without an answer.
					select {
					case <-release:
					case <-work.Done():
						return nil, work.Err()
					}
					return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
				}
				writes++
				if writes == 1 {
					if err := d.publish(&later); err != nil {
						return nil, err
					}
				}
				s := step{d: d, input: input, sent: &first[0], other: &first[1], write: writes}
				if !batchNames(input, s.sent) {
					s.sent, s.other = s.other, s.sent
				}
				return tc.answer(s)
			}, func(context.Context, string, uint64) error {
				writesAtReport = writes
				close(ready)
				return nil
			}, nil)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
			for i := range first {
				require.NoError(t, d.publish(&first[i]))
			}
			require.NoError(t, d.destinationUp(peer, 1102))
			if tc.beside {
				close(release)
				selectedDispatchAwait(t, ctx, ready)
			} else {
				selectedDispatchAwait(t, ctx, ready)
				close(release)
			}
			require.Equal(t, tc.writes, writesAtReport)
			require.NoError(t, d.barrier(ctx, peer))
		})
	}
}

// TestFailingFirstKeyHoldsNoLaterRoute lets the one first route of a session fail
// until a later route was written.
//
// VALIDATES: the later route leaves beside the first one, without the mark of the
// initial update, and the session is reported only after the first one was answered.
// The status keeps the cause of the failure meanwhile.
// PREVENTS: one route whose export filter does not answer holding back every change
// and withdrawal of a neighbor, and a report that skips a first route.
func TestFailingFirstKeyHoldsNoLaterRoute(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.103")
	first, later := selectedDispatchRoute(1, 0x2210), selectedDispatchRoute(2, 0x2220)
	unanswered := errors.New("the export filter did not answer")
	var d *selectedDispatch
	var heal atomic.Bool
	attempts := 0 // worker only
	order := make(chan string, 8)
	failedAgain := make(chan struct{}, 1)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		if !batchNames(input, &first) {
			if input.Routes[0].Route.InitialUpdate {
				return nil, errors.New("a later route is marked as part of the initial update")
			}
			order <- "later"
			return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
		}
		if len(input.Routes) != 1 {
			return nil, errors.New("a later route shares the batch of a first one")
		}
		if heal.Load() {
			order <- "first"
			return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
		}
		attempts++
		if attempts == 1 {
			if err := d.publish(&later); err != nil {
				return nil, err
			}
		}
		if attempts == 2 {
			failedAgain <- struct{}{}
		}
		return nil, unanswered
	}, func(context.Context, string, uint64) error {
		order <- "ready"
		return nil
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.publish(&first))
	require.NoError(t, d.destinationUp(peer, 1103))

	require.Equal(t, "later", selectedDispatchAwait(t, ctx, order))
	selectedDispatchAwait(t, ctx, failedAgain)
	status := d.unsettledStatus()
	require.Len(t, status, 1)
	require.False(t, status[0].Ready)
	require.Contains(t, status[0].Failure, unanswered.Error(), "the later write hid why the first route waits")

	heal.Store(true)
	require.Equal(t, "first", selectedDispatchAwait(t, ctx, order))
	require.Equal(t, "ready", selectedDispatchAwait(t, ctx, order))
}

// TestRefusedReportHoldsNoRoute refuses the first report of a session and publishes
// a route meanwhile.
//
// VALIDATES: the route is written before the second report.
// PREVENTS: a report that goes in front of every batch and stops them when it fails.
func TestRefusedReportHoldsNoRoute(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.104")
	later := selectedDispatchRoute(2, 0x2320)
	var d *selectedDispatch
	reports := 0 // worker only
	order := make(chan string, 8)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		order <- "later"
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, func(context.Context, string, uint64) error {
		reports++
		if reports == 1 {
			order <- "refused"
			return errors.Join(errors.New("the engine refused the report"), d.publish(&later))
		}
		order <- "ready"
		return nil
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.destinationUp(peer, 1104))
	for _, want := range []string{"refused", "later", "ready"} {
		require.Equal(t, want, selectedDispatchAwait(t, ctx, order))
	}
	require.NoError(t, d.barrier(ctx, peer))
}

// TestRefusedRefreshHoldsNoRoute asks for a refresh after the readiness report, while the
// engine refuses its BoRR because no End-of-RIB has left. With manual-eor that lasts
// until somebody asks for the marker. Two new routes and a withdrawal come meanwhile.
//
// VALIDATES: child 2 invariant 8 and design point 10: the three changes leave as ordinary
// UPDATEs before the End-of-RIB does. The refresh stays queued, and its refusal stays the
// failure of the neighbor. The BoRR is asked for again and is accepted only after the
// End-of-RIB (RFC 7313 Section 4). The refresh then sends every current route.
// PREVENTS: a neighbor that gets no new route for as long as Ze may send no BoRR.
// MUTATION: postponeRefreshLocked answers false once the Session has reported.
func TestRefusedRefreshHoldsNoRoute(t *testing.T) {
	family.RegisterTestFamilies()
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.106")
	writes := make(chan rpc.SelectRoutesInput, 64)
	refused, accepted := make(chan struct{}, 1), make(chan rpc.SelectedRefreshAction, 4)
	var markerLeft atomic.Bool
	d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		writes <- input
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.setRefreshSender(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		output := selectedRefreshReceipt(input)
		if markerLeft.Load() {
			accepted <- input.Action
			return output, nil
		}
		select {
		case refused <- struct{}{}:
		default:
		}
		output.Outcome, output.FailureCause = rpc.SelectedRefreshOutcomeUnspecified, rpc.SelectedFailureEndOfRIBNotSent
		refusal := output.Err()
		return output, refusal
	}))
	gone, kept := selectedDispatchRoute(6, 0x2510), selectedDispatchRoute(7, 0x2520)
	require.NoError(t, d.publish(&gone))
	require.NoError(t, d.publish(&kept))
	require.NoError(t, d.destinationUp(peer, 1106))
	require.NoError(t, d.barrier(ctx, peer))
	for len(writes) != 0 {
		<-writes
	}
	require.NoError(t, d.requestRefresh(peer, 1106, 1106, family.IPv4Unicast))
	selectedDispatchAwait(t, ctx, refused)

	// No two of the new routes share a batch, so one batch for each try is not enough.
	first, second := loneFirstRoute(8, 0x2530), loneFirstRoute(9, 0x2540)
	require.NoError(t, d.publish(&first))
	require.NoError(t, d.publish(&second))
	require.NoError(t, d.remove(gone.key))
	left := map[string]bool{}
	for len(left) != 3 {
		batch := selectedDispatchAwait(t, ctx, writes)
		require.False(t, batch.Refresh, "a batch of the refresh left before its BoRR")
		for name, route := range map[string]*advertiseRoute{"first": &first, "second": &second, "withdrawal": &gone} {
			if batchNames(batch, route) {
				left[name] = true
			}
		}
	}
	require.Empty(t, accepted, "no BoRR leaves before the End-of-RIB")
	for {
		d.mu.Lock()
		destination := d.destinations[selectedDestinationID{peer: peer, session: 1106}]
		owed := len(destination.pending) + len(destination.inFlight)
		queued, failure, changed := slices.Contains(destination.refreshOrder, family.IPv4Unicast) || destination.refreshActive != nil, destination.failure, d.changed
		d.mu.Unlock()
		if owed != 0 || failure == nil {
			selectedDispatchAwait(t, ctx, changed)
			continue
		}
		require.True(t, queued, "the refresh is still owed")
		require.ErrorIs(t, failure, rpc.ErrEndOfRIBNotSent, "a route that left hid why the refresh waits")
		break
	}

	markerLeft.Store(true)
	require.Equal(t, rpc.SelectedRefreshBegin, selectedDispatchAwait(t, ctx, accepted))
	require.NoError(t, d.barrier(ctx, peer))
	require.Equal(t, rpc.SelectedRefreshEnd, selectedDispatchAwait(t, ctx, accepted))
	for _, route := range []*advertiseRoute{&kept, &first, &second} {
		sent := false
		for range len(writes) {
			batch := <-writes
			require.True(t, batch.Refresh)
			require.False(t, batchNames(batch, &gone), "the refresh sent the withdrawn route")
			sent = sent || batchNames(batch, route)
			writes <- batch
		}
		require.True(t, sent, "the refresh sends every current route")
	}
}

// TestRefreshBeforeMarkerDoesNotHoldReady asks for two refreshes while the first
// route of a session is written. The engine refuses the BoRR of IPv4 until the report,
// because the End-of-RIB of IPv4 waits for that report. It accepts the one of IPv6.
//
// VALIDATES: child 2 AC-8: the report follows the first route and the whole IPv6
// refresh. The IPv4 refresh is asked for once before the report, and runs after it.
// PREVENTS: a circle in which the End-of-RIB waits for the report, the report for the
// refresh, and the refresh for the End-of-RIB.
func TestRefreshBeforeMarkerDoesNotHoldReady(t *testing.T) {
	family.RegisterTestFamilies()
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.105")
	entered, release := make(chan struct{}), make(chan struct{})
	order := make(chan string, 16)
	markerLeft := false // worker only
	writes := 0         // worker only
	d, err := newSelectedDispatch(ctx, func(work context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		writes++
		if writes == 1 {
			close(entered)
			select {
			case <-release:
			case <-work.Done():
				return nil, work.Err()
			}
		}
		name := "route"
		if input.Refresh {
			name = "replay"
		}
		order <- name
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, func(context.Context, string, uint64) error {
		markerLeft = true
		order <- "ready"
		return nil
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.setRefreshSender(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		name := input.Family + " begin"
		if input.Action == rpc.SelectedRefreshEnd {
			name = input.Family + " end"
		}
		if input.Family == "ipv4/unicast" && !markerLeft {
			order <- name + " refused"
			// The answer of a forked bgp-rib. The typed error is the same on both.
			output := selectedRefreshReceipt(input)
			output.Outcome, output.FailureCause = rpc.SelectedRefreshOutcomeUnspecified, rpc.SelectedFailureEndOfRIBNotSent
			refusal := output.Err()
			return output, refusal
		}
		order <- name
		return selectedRefreshReceipt(input), nil
	}))
	route := selectedDispatchRoute(5, 0x2410)
	require.NoError(t, d.publish(&route))
	require.NoError(t, d.destinationUp(peer, 1105))
	selectedDispatchAwait(t, ctx, entered)
	require.NoError(t, d.requestRefresh(peer, 1105, 1105, family.IPv4Unicast))
	require.NoError(t, d.requestRefresh(peer, 1105, 1105, family.IPv6Unicast))
	close(release)
	for _, want := range []string{"route", "ipv4/unicast begin refused", "ipv6/unicast begin", "ipv6/unicast end",
		"ready", "ipv4/unicast begin", "replay", "ipv4/unicast end"} {
		require.Equal(t, want, selectedDispatchAwait(t, ctx, order))
	}
	require.NoError(t, d.barrier(ctx, peer))
	require.Empty(t, order)
}

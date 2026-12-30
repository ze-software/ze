// Design: docs/architecture/update-building.md -- an election takes a filter that gives no answer as a refusal
// Related: filter_allowance.go -- what one round waits for such filters
// Related: election_retained_test.go -- the fixture

package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errElectionFilterSilent = errors.New("the filter did not answer")

// electionFilterTransport asks ask about each question, by its number from 1.
// An error is a filter that gave no answer, and nil accepts the route.
type electionFilterTransport struct {
	*answerTransport
	onError rpc.OnErrorPolicy
	ask     func(question int, input rpc.FilterUpdateInput) error
}

func newElectionFilterTransport(onError rpc.OnErrorPolicy, ask func(int, rpc.FilterUpdateInput) error) *electionFilterTransport {
	return &electionFilterTransport{answerTransport: &answerTransport{reads: []string{"prefix", "as-path"}},
		onError: onError, ask: ask}
}

func (f *electionFilterTransport) FilterDeclaration(plugin, _ string) (reads, sets []string, onError rpc.OnErrorPolicy, ok bool) {
	return f.reads, nil, f.onError, plugin == answerPlugin
}

func (f *electionFilterTransport) FilterOnError(_, _ string) rpc.OnErrorPolicy { return f.onError }

func (f *electionFilterTransport) CallFilterUpdate(_ context.Context, _ string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	input, err := route.Input()
	if err != nil {
		return nil, err
	}
	input.Fields = append(json.RawMessage(nil), input.Fields...)
	f.mu.Lock()
	f.sent = append(f.sent, input)
	question := len(f.sent)
	f.mu.Unlock()
	if err := f.ask(question, input); err != nil {
		return nil, err
	}
	return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
}

// TestElectionPassesOverRouteItsFilterDidNotJudge gives an election an export
// filter that does not answer.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (k) and (w): the
// filter's on-error decides about that route alone. With reject the election
// tries the next route and then withdraws, the prefix is no longer owed, and the
// session stays up. With accept the route is sent.
// PREVENTS: one filter that does not answer resetting the client's session,
// which costs the client every other route too.
func TestElectionPassesOverRouteItsFilterDidNotJudge(t *testing.T) {
	start := func(t *testing.T, onError rpc.OnErrorPolicy, ask func(int, rpc.FilterUpdateInput) error) (*electionFixture, *electionFilterTransport) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		transport := newElectionFilterTransport(onError, ask)
		e.r.filterTransportSeam = transport
		e.ranked = []endedReloadSource{e.kept, e.other}
		return e, transport
	}
	t.Run("the first route only", func(t *testing.T) {
		e, transport := start(t, rpc.OnErrorReject, func(question int, _ rpc.FilterUpdateInput) error {
			if question == 1 {
				return errElectionFilterSilent
			}
			return nil
		})
		announced, withdrawn := e.elect(electionPrefix)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.other.peer, e.holder())
		require.Equal(t, 2, transport.calls())
	})
	t.Run("each route", func(t *testing.T) {
		e, _ := start(t, rpc.OnErrorReject, func(int, rpc.FilterUpdateInput) error { return errElectionFilterSilent })
		_, record := recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		table := &e.dst.adjOut
		table.mu.Lock()
		decided := record.doneCh() // What a departure waits for.
		table.mu.Unlock()
		announced, withdrawn := e.settle()
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
		select {
		case <-decided:
		default:
			t.Fatal("the departure that owes this prefix would wait for ever")
		}
		require.False(t, e.session.tearingDown.Load(), "the session stays up")
	})
	t.Run("on-error accept", func(t *testing.T) {
		e, _ := start(t, rpc.OnErrorAccept, func(int, rpc.FilterUpdateInput) error { return errElectionFilterSilent })
		announced, withdrawn := e.elect(electionPrefix)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.kept.peer, e.holder())
	})
}

// TestLimitedElectionKeepsPathsOverUnjudgedRoute contests a route at a client
// that holds its limit of two paths. The best path's filter does not answer.
//
// VALIDATES: AC-27 (k) at a client with a PATHS-LIMIT: the refused path takes no
// slot, nothing is written, and the session stays up.
// PREVENTS: a held path withdrawn for one that is never sent.
func TestLimitedElectionKeepsPathsOverUnjudgedRoute(t *testing.T) {
	r, destination, _, conn := recoveryLimitedRail(t)
	transport := newElectionFilterTransport(rpc.OnErrorReject, func(int, rpc.FilterUpdateInput) error { return errElectionFilterSilent })
	r.filterTransportSeam = transport
	r.orderedEgressSteps = []orderedEgressStep{{name: policyChainStepName}}
	destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
	destination.refreshForwardFacts()
	source, _ := newAnnouncePeer(t, "192.0.2.10")
	source.recvCtxID = destination.sendContextID()
	r.peers[source.Settings().PeerKey()] = source
	held := [][]byte{{0, 0, 0, 0, 24, 192, 0, 2}, {0, 0, 0, 7, 24, 192, 0, 2}}
	for _, raw := range held {
		require.NoError(t, ownershipWriterForward(t, destination, source, ownershipRailBody(family.IPv4Unicast, false, raw, 0), false))
	}
	recoveryOwnerStart(t, r, destination)
	better, _ := newAnnouncePeer(t, "192.0.2.11")
	better.recvCtxID = destination.sendContextID()
	r.peers[better.Settings().PeerKey()] = better
	attachRecoveryOwner(t, r, source, better)
	original := captureRecoveryFixtureOrigin(t, better, better.currentSession(), destination.sendContextID())
	unjudged := rfc8212RecoverySurvivor(original, better.advanceSourcePolicyEpoch(), []byte{0, 0, 0, 1, 24, 192, 0, 2}, 41)
	unjudged.PathID, unjudged.AddPath = 1, true
	kept := ribevents.RecoveryRoute{Source: source.Settings().Address, SourceOwner: source.sourceOwner,
		NLRI: held[0], AddPath: true, Attributes: rfc8212RecoveryAttributes, NextHop: []byte{192, 0, 2, 1}}
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		outcomes := make([]ribevents.RecoveryOutcome, len(request.Keys))
		for i := range request.Keys {
			outcomes[i] = ribevents.RecoveryOutcome{NLRI: request.Keys[i].NLRI,
				Survivors: []ribevents.RecoveryRoute{unjudged, kept}}
		}
		return outcomes, nil
	})
	t.Cleanup(owner.Close)
	setup := len(conn.written())
	require.NoError(t, ownershipWriterForward(t, destination, source,
		ownershipRailBody(family.IPv4Unicast, false, []byte{0, 0, 0, 9, 24, 192, 0, 2}, 0), false))
	lowEventually(t, func() bool {
		destination.adjOut.mu.Lock()
		defer destination.adjOut.mu.Unlock()
		return len(destination.adjOut.owed) == 0
	}, "the election is decided")
	require.NotZero(t, transport.calls(), "the filter was asked about the best path")
	require.Empty(t, recoveryWrittenUpdates(t, conn.written()[setup:]), "the peer keeps both paths it holds")
	require.False(t, destination.currentSession().tearingDown.Load())
}

// TestElectionStopsAskingFilterThatHangs gives one election round an export
// filter that uses time and gives no answer.
//
// VALIDATES: AC-27 (y): one round has 5 seconds for questions that end without
// an answer. Then it asks no plugin's filter, each filter's own on-error
// applies, and the round writes. The next round asks again. A filter that
// answers costs nothing, however slow it is.
// PREVENTS: a client that holds dead routes for 5 seconds a question.
// Method: the filter moves the session's fake clock, so no test waits.
func TestElectionStopsAskingFilterThatHangs(t *testing.T) {
	prefixes := []string{"198.18.2.0/24", "198.18.5.0/24", "198.18.6.0/24"}
	start := func(t *testing.T, onError rpc.OnErrorPolicy, takes func(question int) time.Duration, answers bool, filters ...string) (*electionFixture, *electionFilterTransport) {
		e := newElectionFixture(t)
		e.hold(e.live, prefixes...)
		clock := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
		e.session.clock = clock
		transport := newElectionFilterTransport(onError, func(question int, _ rpc.FilterUpdateInput) error {
			clock.Add(takes(question))
			if answers {
				return nil
			}
			return errElectionFilterSilent
		})
		e.r.filterTransportSeam = transport
		if len(filters) != 0 {
			e.dst.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, filters...)
			e.dst.refreshForwardFacts()
		}
		e.ranked = []endedReloadSource{e.kept, e.other}
		return e, transport
	}
	always := func(d time.Duration) func(int) time.Duration { return func(int) time.Duration { return d } }

	t.Run("a filter that hangs", func(t *testing.T) {
		e, transport := start(t, rpc.OnErrorReject, always(rpc.FilterUpdateTimeout), false)
		announced, withdrawn := e.elect(prefixes...)
		require.Empty(t, announced)
		require.ElementsMatch(t, prefixes, withdrawn)
		require.Equal(t, 1, transport.calls(), "one question used the whole allowance")
		require.Len(t, e.asked, 1, "one admission decides every prefix")
		require.False(t, e.session.tearingDown.Load())

		e.elect(prefixes...)
		require.Equal(t, 2, transport.calls(), "a later round has an allowance of its own")
	})
	t.Run("failures add up", func(t *testing.T) {
		e, transport := start(t, rpc.OnErrorReject, func(question int) time.Duration {
			return time.Duration(2*question) * time.Second // 2 seconds, then 4.
		}, false)
		_, withdrawn := e.elect(prefixes...)
		require.ElementsMatch(t, prefixes, withdrawn)
		require.Equal(t, 2, transport.calls())
	})
	t.Run("a filter that fails at once", func(t *testing.T) {
		e, transport := start(t, rpc.OnErrorReject, always(0), false)
		_, withdrawn := e.elect(prefixes...)
		require.ElementsMatch(t, prefixes, withdrawn)
		require.Equal(t, 2*len(prefixes), transport.calls(), "each route is judged")
	})
	t.Run("a slow filter that answers", func(t *testing.T) {
		e, transport := start(t, rpc.OnErrorReject, always(4*time.Second), true)
		announced, withdrawn := e.elect(prefixes...)
		require.ElementsMatch(t, prefixes, announced)
		require.Empty(t, withdrawn)
		require.Equal(t, len(prefixes), transport.calls())
	})
	t.Run("two filters with on-error accept", func(t *testing.T) {
		e, transport := start(t, rpc.OnErrorAccept, always(rpc.FilterUpdateTimeout), false, exportLibraryFilter, "second")
		announced, withdrawn := e.elect(prefixes...)
		require.ElementsMatch(t, prefixes, announced, "the routes go without the filters' changes")
		require.Empty(t, withdrawn)
		require.Equal(t, 1, transport.calls())
	})
	t.Run("a client with a PATHS-LIMIT", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 2)
		e.give(e.live)
		clock := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
		e.session.clock = clock
		transport := newElectionFilterTransport(rpc.OnErrorReject, func(int, rpc.FilterUpdateInput) error {
			clock.Add(rpc.FilterUpdateTimeout)
			return errElectionFilterSilent
		})
		e.r.filterTransportSeam = transport
		e.ranked = []endedReloadSource{e.kept, e.other}
		e.owe()
		require.Empty(t, e.decide(), "a refused path takes no slot")
		e.requireHolds(e.live)
		require.Equal(t, 1, transport.calls())
	})
	t.Run("a forward that no election offers", func(t *testing.T) {
		var live forwardSourceInfo
		require.Nil(t, live.filterAllowance())
		require.False(t, live.filterAllowance().exhausted())
		transport := newElectionFilterTransport(rpc.OnErrorReject, func(int, rpc.FilterUpdateInput) error { return errElectionFilterSilent })
		caller := libraryCaller{api: transport}
		// Only its constructors make a usable FilterRoute: the zero value has no input.
		route := rpc.InputFilterRoute(&rpc.FilterUpdateInput{Filter: exportLibraryFilter})
		for range 3 {
			_, err := caller.CallFilter(answerPlugin, &route)
			require.ErrorIs(t, err, errElectionFilterSilent, "a live forward asks each time")
		}
		require.Equal(t, 3, transport.calls())
	})
}

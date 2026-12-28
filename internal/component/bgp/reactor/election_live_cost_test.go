// Design: docs/architecture/update-building.md -- owed keys and the recovery worker
// Related: recovery_owed.go -- recoveryWorker.round, the election under test
// Related: relay_recovery.go -- the lookup of the source, the admission and its settlement
// Related: election_live_cost_norace_test.go -- the allocation bounds
// Related: election_live_cost_race_test.go -- the same subtest under -race, skipped
package reactor

import (
	"bytes"
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// Upper bounds on what one client pays when no source is retained. Each number
// is counted by electionLiveRail.settle on the code before retained routes took
// part in elections, and every subtest logs the numbers it counted.
const (
	// electionRecordsPerPrefixMax bounds the owed records of one prefix: the
	// client's owed set after the event, before any round.
	electionRecordsPerPrefixMax = 1
	// electionLookupsMax bounds the requests to bgp-rib for one event, whatever
	// the number of prefixes (up to recoveryLookupKeysMax).
	electionLookupsMax = 1
	// electionKeysPerPrefixMax bounds how often those requests name one prefix.
	electionKeysPerPrefixMax = 1
	// electionRoundsMax bounds the worker rounds until nothing is owed.
	electionRoundsMax = 1
	// electionUpdatesMax bounds the UPDATEs the client is sent for one event.
	electionUpdatesMax = 1
)

// electionStuckRounds ends a settle whose keys never leave the owed set.
const electionStuckRounds = 8

// The received message IDs of the two sources' routes.
const (
	electionHeldMessage  uint64 = 11
	electionOtherMessage uint64 = 21
)

// electionLiveRail is an owedRail with a second live source, whose recovery
// worker the test drives itself: no round starts until settle calls it, so
// every count is exact without a wait. Not safe for concurrent use.
type electionLiveRail struct {
	*owedRail
	other  *Peer
	worker *recoveryWorker
	// held and elected answer a lookup with the first source's route, and with
	// the second one's.
	held, elected owedAnswer
	// answer is the RIB's answer to the next lookups; nil answers WITHDRAW.
	answer owedAnswer
	asked  []ribevents.RecoveryRequest
}

// electionCost is what one event cost one client.
type electionCost struct {
	records, lookups, keys, rounds, updates int
}

func newElectionLiveRail(t *testing.T) *electionLiveRail {
	t.Helper()
	owed := newOwedRail(t)
	rail := &electionLiveRail{owedRail: owed, other: adjOutTestOtherSource(owed.r, owed.source)}
	contextID := owed.source.sendCtxID
	source := captureRecoveryFixtureOrigin(t, owed.source, owed.source.currentSession(), contextID)
	other := captureRecoveryFixtureOrigin(t, rail.other, recoveryFixtureSession(t, rail.other, contextID), contextID)
	attachRecoveryOwner(t, owed.r, owed.source, rail.other)
	rail.held = owedSurvivorMessage(source, owed.source.sourcePolicyEpoch.Load(), syncOrderPrefixWire, electionHeldMessage)
	rail.elected = owedSurvivorMessage(other, rail.other.sourcePolicyEpoch.Load(), syncOrderPrefixWire, electionOtherMessage)

	// The rail's own worker ends here, and one that nothing runs takes its
	// place, so the writer still owes to it and the test runs its rounds.
	session := owed.destination.currentSession()
	session.joinRecovery()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan struct{})
	close(done) // joinRecovery waits for no goroutine: there is none.
	rail.worker = &recoveryWorker{adapter: &reactorAPIAdapter{r: owed.r}, peer: owed.destination, session: session,
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: done}
	session.recovery.Store(rail.worker)

	// Replaces the rail's gated lookup. It runs on the goroutine of settle.
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		seen := request
		seen.Keys = slices.Clone(request.Keys)
		rail.asked = append(rail.asked, seen)
		if rail.answer != nil {
			return rail.answer(request), nil
		}
		return recoveryWithdrawAnswer(request), nil
	})
	t.Cleanup(owner.Close)
	return rail
}

// settle runs event, then the worker's rounds until the client is owed
// nothing, and counts both. A round returns after the forward worker wrote and
// settled its decision, so nothing is left running when it does.
func (rail *electionLiveRail) settle(t *testing.T, event func(), answer owedAnswer) electionCost {
	t.Helper()
	rail.answer, rail.asked = answer, nil
	before := len(recoveryWrittenUpdates(t, rail.conn.written()))
	event()
	cost := electionCost{records: len(rail.owed())}
	for len(rail.owed()) != 0 {
		require.Less(t, cost.rounds, electionStuckRounds, "the client's keys never left the owed set")
		_, err := rail.worker.round()
		require.NoError(t, err)
		cost.rounds++
	}
	rail.worker.releaseIdleBuffers() // As run does before it parks.
	cost.lookups = len(rail.asked)
	for i := range rail.asked {
		cost.keys += len(rail.asked[i].Keys)
	}
	cost.updates = len(recoveryWrittenUpdates(t, rail.conn.written())) - before
	return cost
}

// endSource ends the first source's session and owes its route at the client,
// as recoverNLRIBatch does for the departure command of bgp-rs and bgp-rr.
func (rail *electionLiveRail) endSource(t *testing.T) {
	t.Helper()
	rail.source.advanceForwardGeneration()
	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, RecoverySource: rail.source.Settings().Address,
		RecoverySourceOwner: rail.source.sourceOwner, RecoveryGeneration: adjOutEverySession,
		NLRIs: []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(syncOrderPrefix), 0, false)}}
	records, err := oweDeparture(rail.destination, rail.destination.currentSession(), &batch)
	require.NoError(t, err)
	require.Len(t, records, 1)
}

// TestElectionAmongLiveSourcesCostsNothingMore fixes what a client of a route
// server or reflector costs the reactor when a route it holds goes and no
// source is retained.
//
// VALIDATES: a withdrawal, the end of a source with nothing retained and a
// contesting announcement owe, ask, rank and send no more, and the withdrawal
// and the election's decision allocate no more, than before retained routes
// took part in elections.
// PREVENTS: a note, a write token or a second round for an election whose
// sources are all live.
// Method: the real writer owes the key and the real worker round asks the
// lookup double, stages, admits and writes. The test calls each round itself,
// so the counts need no wait and depend on neither time nor scheduling.
func TestElectionAmongLiveSourcesCostsNothingMore(t *testing.T) {
	p := syncOrderPrefixWire
	const burst = 8
	many := make([]byte, 0, 4*burst)
	for i := range burst {
		many = append(many, 24, 192, 0, byte(i))
	}
	cases := []struct {
		name     string
		prefixes int
		announce func(t *testing.T, rail *electionLiveRail)
		event    func(t *testing.T, rail *electionLiveRail)
		answer   func(rail *electionLiveRail) owedAnswer
		// departed reports that the lookup must exclude the first source.
		departed bool
		// announced and withdrawn are what the election sends the client.
		announced, withdrawn []byte
	}{
		{
			name: "withdrawal-with-another-live-source", prefixes: 1,
			event:     func(t *testing.T, rail *electionLiveRail) { rail.forward(t, true, p) },
			answer:    func(rail *electionLiveRail) owedAnswer { return rail.elected },
			announced: p,
		},
		{
			name: "withdrawal-with-no-other-source", prefixes: 1,
			event:     func(t *testing.T, rail *electionLiveRail) { rail.forward(t, true, p) },
			answer:    func(*electionLiveRail) owedAnswer { return nil },
			withdrawn: p,
		},
		{
			name: "source-ends-with-nothing-retained", prefixes: 1,
			event:     func(t *testing.T, rail *electionLiveRail) { rail.endSource(t) },
			answer:    func(rail *electionLiveRail) owedAnswer { return rail.elected },
			departed:  true,
			announced: p,
		},
		{
			name: "worse-announcement-keeps-the-held-route", prefixes: 1,
			event: func(t *testing.T, rail *electionLiveRail) {
				adjOutTestForward(t, rail.destination, rail.other, p, electionOtherMessage)
			},
			answer: func(rail *electionLiveRail) owedAnswer { return rail.held },
		},
		{
			name: "one-withdrawal-of-many-prefixes", prefixes: burst,
			announce:  func(t *testing.T, rail *electionLiveRail) { rail.forward(t, false, many) },
			event:     func(t *testing.T, rail *electionLiveRail) { rail.forward(t, true, many) },
			answer:    func(*electionLiveRail) owedAnswer { return nil },
			withdrawn: many,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rail := newElectionLiveRail(t)
			if tc.announce != nil {
				tc.announce(t, rail)
			} else {
				adjOutTestForward(t, rail.destination, rail.source, p, electionHeldMessage)
			}
			before := len(recoveryWrittenUpdates(t, rail.conn.written()))
			require.Equal(t, 1, before, "the client holds the first source's route")

			cost := rail.settle(t, func() { tc.event(t, rail) }, tc.answer(rail))
			t.Logf("MEASURED for %d prefix(es): owed records %d, lookups %d, keys asked %d, rounds %d, UPDATEs %d",
				tc.prefixes, cost.records, cost.lookups, cost.keys, cost.rounds, cost.updates)

			// The outcome first: a bound holds for nothing when no election ran.
			require.Equal(t, tc.prefixes, cost.records, "every prefix is owed to an election")
			require.NotEmpty(t, rail.asked, "the election asked bgp-rib")
			for _, key := range rail.asked[0].Keys {
				if tc.departed {
					require.Equal(t, []uint64{rail.source.sourceOwner}, key.Excluded)
				} else {
					require.Empty(t, key.Excluded, "every live source takes part")
				}
			}
			var announced, withdrawn []byte
			for _, update := range recoveryWrittenUpdates(t, rail.conn.written())[before:] {
				announced = append(announced, update.NLRI...)
				withdrawn = append(withdrawn, update.WithdrawnRoutes...)
			}
			require.Equal(t, electionPrefixes(tc.announced), electionPrefixes(announced))
			require.Equal(t, electionPrefixes(tc.withdrawn), electionPrefixes(withdrawn))

			require.LessOrEqual(t, cost.records, tc.prefixes*electionRecordsPerPrefixMax)
			require.LessOrEqual(t, cost.lookups, electionLookupsMax)
			require.LessOrEqual(t, cost.keys, tc.prefixes*electionKeysPerPrefixMax)
			require.LessOrEqual(t, cost.rounds, electionRoundsMax)
			require.LessOrEqual(t, cost.updates, electionUpdatesMax)
		})
	}
	t.Run("allocations", func(t *testing.T) {
		rail := newElectionLiveRail(t)
		adjOutTestForward(t, rail.destination, rail.source, p, electionHeldMessage)
		assertElectionLiveAllocs(t, rail)
	})
}

// electionPrefixes sorts the IPv4 /24 NLRIs of raw, because the owed set has
// no order between prefixes.
func electionPrefixes(raw []byte) [][]byte {
	prefixes := make([][]byte, 0, len(raw)/4)
	for prefix := range slices.Chunk(raw, 4) {
		prefixes = append(prefixes, prefix)
	}
	slices.SortFunc(prefixes, bytes.Compare)
	return prefixes
}

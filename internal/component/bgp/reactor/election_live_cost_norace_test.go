//go:build !race

// Design: docs/architecture/update-building.md -- owed keys and the recovery worker
// Related: election_live_cost_test.go -- the subtest that calls this
// Related: election_live_cost_race_test.go -- the same subtest under -race, skipped

package reactor

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// Upper bounds on allocations. Each is minAllocsPerRun of its cycle, the lowest
// of three samples of 100 cycles, without -race and with the garbage collector
// off, on the code before retained routes took part in elections (2026-12-28, arm64). Both include
// the constant cost of the test's own forward (ownershipWriterForward).
const (
	// electionWithdrawalAllocsMax: the final writer takes one forwarded
	// withdrawal of a held route and owes the key.
	electionWithdrawalAllocsMax = 3
	// electionDecisionAllocsMax: the same withdrawal, then the round's decision
	// on this goroutine: snapshot, source receipts, the elected route's lookup
	// and build, admission, packing and settlement.
	electionDecisionAllocsMax = 27
)

// assertElectionLiveAllocs measures the withdrawal and the decision against
// their bounds. The client MUST hold the first source's route.
//
// It counts no whole worker round: a round also waits for the plugin's event
// queue and hands its write to the forward pool, whose goroutines allocate on
// their own schedule. The decision runs the round's own functions in the
// round's order and leaves out only those two waits, the RIB's answer (built
// once) and the socket write. A retained source would add its cost in the
// functions that are kept.
func assertElectionLiveAllocs(t *testing.T, rail *electionLiveRail) {
	t.Helper()
	// A collection empties the sync.Pools the path reuses.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	table := &rail.destination.adjOut
	session, worker := rail.destination.currentSession(), rail.worker
	body := ownershipRailBody(family.IPv4Unicast, true, syncOrderPrefixWire, 0)
	outcomes := rail.elected(ribevents.RecoveryRequest{Family: family.IPv4Unicast,
		Keys: []ribevents.RecoveryKey{{NLRI: syncOrderPrefixWire}}})
	sender := plugin.SenderOf("bgp-rib")

	// owe forwards the withdrawal and takes the owed key as a round does. The
	// route stays in the client's table, because nothing replaces it here, so
	// the next cycle starts from the same state.
	owe := func() []recoveryOwedKey {
		if err := ownershipWriterForward(t, rail.destination, rail.source, body, false); err != nil {
			t.Fatal(err)
		}
		_, chunk, more := worker.snapshotChunk(worker.snapshotBuf, 1)
		if len(chunk) != 1 {
			t.Fatalf("the withdrawal owed %d keys, want 1", len(chunk))
		}
		if more {
			t.Fatal("an earlier cycle left its key owed")
		}
		return chunk
	}
	reuse := func(chunk []recoveryOwedKey) {
		clear(chunk)
		worker.snapshotBuf = chunk[:0]
	}

	withdrawal := func() {
		chunk := owe()
		table.mu.Lock()
		table.removeOwed(chunk[0].key, chunk[0].record)
		table.mu.Unlock()
		reuse(chunk)
	}

	decision := func() {
		chunk := owe()
		admission := worker.adapter.newRecoveryAdmission(worker.ctx, rail.destination, session, worker.takeAdmitKeys(1))
		if _, err := drainRecoverySources(worker.ctx, admission.sources.receipts); err != nil {
			t.Fatal(err)
		}
		admission.keys[0] = recoveryAdmitKey{key: chunk[0].key, record: chunk[0].record, epoch: chunk[0].epoch}
		admission.items, admission.itemKeys = worker.takeItems(1), worker.takeItemKeys(1)
		if err := worker.adapter.queueRecoveryOutcome(&outcomes[0], 0, family.IPv4Unicast, admission, sender); err != nil {
			t.Fatal(err)
		}
		admission.mark(0)
		session.writeMu.Lock()
		admitted := admission.admit(session)
		sections, _ := recoveryBucketMerge(admission, fwdBucketMaxBodySize(false))
		admission.settle()
		session.writeMu.Unlock()
		if !admitted {
			t.Fatal("the admission was refused")
		}
		if admission.keys[0].outcome != recoveryKeyWrite {
			t.Fatalf("the elected route's outcome is %d, want a write", admission.keys[0].outcome)
		}
		if admission.keys[0].candidate.source != rail.other {
			t.Fatal("the decision did not elect the other live source")
		}
		if len(sections) != 1 {
			t.Fatalf("the decision writes %d sections, want 1", len(sections))
		}
		rail.r.fwdPool.releaseRecoveryItems(admission)
		reuse(chunk)
	}

	check := func(name string, limit float64, cycle func()) {
		got := minAllocsPerRun(cycle)
		require.Empty(t, rail.owed(), "every cycle settles the key it owed")
		t.Logf("MEASURED %s = %.0f", name, got)
		if got > limit {
			t.Errorf("one cycle allocated %.0f times, want at most %s = %.0f", got, name, limit)
		}
	}
	check("electionWithdrawalAllocsMax", electionWithdrawalAllocsMax, withdrawal)
	check("electionDecisionAllocsMax", electionDecisionAllocsMax, decision)
}

//go:build race

// Design: docs/architecture/update-building.md -- owed keys and the recovery worker
// Related: election_live_cost_test.go -- the subtest that calls this
// Related: election_live_cost_norace_test.go -- the allocation bounds this file stands in for

package reactor

import "testing"

// assertElectionLiveAllocs skips the subtest that calls it: the race detector
// drops a quarter of sync.Pool puts at random, and the writer and the relay
// build take their state from sync.Pools, so a count taken under it is not this
// build's. MUST be called from its own t.Run subtest, so the counts of records,
// lookups, rounds and UPDATEs still run.
func assertElectionLiveAllocs(t *testing.T, _ *electionLiveRail) {
	t.Helper()
	t.Skip("allocation counts under -race are the detector's: run without -race (election_live_cost_norace_test.go)")
}

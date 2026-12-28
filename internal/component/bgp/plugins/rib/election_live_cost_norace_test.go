//go:build !race

// Design: docs/architecture/plugin/rib-storage-design.md -- source-DOWN replacement, the election a client's owed key asks for
// Related: election_live_cost_test.go -- the subtest that calls this
// Related: election_live_cost_race_test.go -- the same subtest under -race, skipped

package rib

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// Upper bounds on the allocations of one recoveryRoutes call for one key. Each
// is the lowest of three testing.AllocsPerRun samples of 100 calls, without
// -race and with the garbage collector off, on the code before retained routes
// took part in elections (2026-12-28, arm64).
const (
	// electionTwoSurvivorsAllocsMax: two live sources, both in the answer.
	electionTwoSurvivorsAllocsMax = 23
	// electionNoSurvivorAllocsMax: one source excluded, the other down with
	// nothing retained, so the answer is WITHDRAW.
	electionNoSurvivorAllocsMax = 6
)

// assertElectionLiveAllocs measures the two elections against their bounds. r
// MUST hold request's prefix from the two live sources 101 and 102. The count
// is stable because recoveryRoutes runs on this goroutine and takes nothing
// from a sync.Pool while no receive validator is registered.
func assertElectionLiveAllocs(t *testing.T, r *RIBManager, request ribevents.RecoveryRequest) {
	t.Helper()
	require.False(t, ribevents.ValidationEnabled(), "a receive validator adds a pooled question to every election")
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	elect := func(survivors int) float64 {
		run := func() {
			outcomes, err := r.recoveryRoutes(request)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(outcomes[0].Survivors); got != survivors {
				t.Fatalf("the election answered %d survivors, want %d", got, survivors)
			}
		}
		best := testing.AllocsPerRun(100, run)
		// AllocsPerRun counts the whole process, so a background goroutine can
		// raise one sample. What the election allocates is in every sample.
		for range 2 {
			best = min(best, testing.AllocsPerRun(100, run))
		}
		return best
	}
	check := func(name string, got, limit float64) {
		t.Logf("MEASURED %s = %.0f", name, got)
		if got > limit {
			t.Errorf("one election allocated %.0f times, want at most %s = %.0f", got, name, limit)
		}
	}

	check("electionTwoSurvivorsAllocsMax", elect(2), electionTwoSurvivorsAllocsMax)

	r.peerUp[102] = false
	request.Keys = []ribevents.RecoveryKey{recoveryKey(request.Keys[0].NLRI, 101)}
	check("electionNoSurvivorAllocsMax", elect(0), electionNoSurvivorAllocsMax)
}

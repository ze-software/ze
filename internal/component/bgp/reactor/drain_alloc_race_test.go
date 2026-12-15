//go:build race

// Design: docs/architecture/update-building.md — BGP graceful-shutdown stop-drain reactor unit tests
// Related: drain_test.go — TestBGPDrainWriteIdleIsOneLoad, which calls this from its alloc subtests
// Related: drain_alloc_norace_test.go — the allocation comparison this file stands in for

package reactor

import "testing"

// assertDrainedWriteAddsNoAllocs skips the subtest that calls it under the
// race detector, which drops a quarter of sync.Pool puts at random: every
// writeUpdateBody, drained or undrained, takes an adjOutWrite from
// adjOutWritePool, whose New allocates the struct and ten maps, so the floored
// AllocsPerRun samples of either side flip at random and the difference
// belongs to the detector, not to this build. The comparison runs in
// every build without -race. MUST be called from its own t.Run subtest, so the
// skip leaves the wire assertions of the enclosing test running.
func assertDrainedWriteAddsNoAllocs(t *testing.T, _, _ float64, _ string) {
	t.Helper()
	t.Skip("allocation counts under -race are the detector's: run without -race (drain_alloc_norace_test.go)")
}

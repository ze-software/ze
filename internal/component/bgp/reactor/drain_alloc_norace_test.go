//go:build !race

// Design: docs/architecture/update-building.md — BGP graceful-shutdown stop-drain reactor unit tests
// Related: drain_test.go — TestBGPDrainWriteIdleIsOneLoad, which measures the counts compared here
// Related: drain_alloc_race_test.go — the same comparison under -race, skipped

package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// assertDrainedWriteAddsNoAllocs fails t when a drained writeUpdateBody
// allocated more than the undrained one. It is compiled only without -race:
// every writeUpdateBody, drained or undrained, takes an adjOutWrite from
// adjOutWritePool, a sync.Pool whose New allocates the struct and ten maps,
// and the race detector drops a quarter of sync.Pool puts at random, so under
// -race the floored AllocsPerRun samples flip at random and a difference
// between the two belongs to the detector.
func assertDrainedWriteAddsNoAllocs(t *testing.T, drained, undrained float64, msg string) {
	t.Helper()
	assert.LessOrEqual(t, drained, undrained, msg)
}

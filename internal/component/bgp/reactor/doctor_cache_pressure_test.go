// Design: docs/architecture/doctor-and-health-checks.md -- recent UPDATE ownership in the running reactor
package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/sim"
)

// VALIDATES: a real safety-valve eviction remains visible after the cache
// returns below its soft limit. The report expires once the valve interval
// has passed without another forced eviction.
func TestDoctorCacheForceEviction(t *testing.T) {
	r := New(&Config{})
	cache := newRecentUpdateCache(50)
	r.recentUpdates = cache
	clk := sim.NewFakeClock(time.Now())
	cache.SetClock(clk)
	cache.setSafetyValveDuration(time.Minute)
	cache.RegisterConsumer("slow")
	cache.Add(newTestUpdate(10))
	cache.Activate(10, 1)
	cache.Add(newTestUpdate(20))
	cache.Activate(20, 0)
	clk.Add(time.Minute + time.Second)
	cache.runGapScan()
	require.False(t, cache.Contains(10))
	snapshot := r.doctorSnapshot()
	row, reported := findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPCachePressure, "evict")
	require.True(t, reported)
	assert.Contains(t, row.Message, "10")
	assert.Contains(t, row.Message, "50")
	assert.Equal(t, fixCachePressure, row.Fix)
	clk.Add(time.Minute + time.Second)
	snapshot = r.doctorSnapshot()
	_, reported = findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPCachePressure, "")
	assert.False(t, reported)
}

// VALIDATES: an outstanding recipient is named only after its actual
// delivery and until that consumer's acknowledgement. A consumer whose
// delivery was refused and an unrelated registered subscriber owe nothing.
func TestDoctorCacheNamesOnlyOwedRecipients(t *testing.T) {
	r := New(&Config{})
	c := newRecentUpdateCache(1)
	r.recentUpdates = c
	for _, proc := range []string{"fast", "slow", "filtered", "refused"} {
		c.RegisterConsumer(proc)
	}
	c.setConsumerUnordered("fast")
	for _, id := range []uint64{1, 2} {
		c.Add(newTestUpdate(id))
		c.NoteCacheDelivery(id, "fast", true)
		require.NoError(t, c.Ack(id, "fast"))
		c.NoteCacheDelivery(id, "slow", true)
		c.NoteCacheDelivery(id, "refused", true)
		c.NoteCacheDelivery(id, "refused", false)
		c.Activate(id, 2)
	}
	snapshot := r.doctorSnapshot()
	row, ok := findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPCachePressure, "slow")
	require.True(t, ok)
	for _, proc := range []string{"fast", "filtered", "refused"} {
		assert.NotContains(t, row.Message, proc)
	}
	require.NoError(t, c.Ack(2, "slow"))
	snapshot = r.doctorSnapshot()
	_, ok = findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPCachePressure, "")
	assert.False(t, ok)
}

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

// VALIDATES: NoteCacheDeliveries reserves the exact same eligible recipients as
// individual NoteCacheDelivery calls while respecting missing, aborted,
// already-activated (non-pending), consumerFloor, and ordered/unordered
// pluginLastAck guards under one cache mutex acquisition.
// PREVENTS: batching cache reservations from bypassing eligibility guards or
// differing from single-recipient reservation behavior.
func TestNoteCacheDeliveriesMatchesSingleDeliveryGuards(t *testing.T) {
	setup := func() *RecentUpdateCache {
		c := newRecentUpdateCache(16)
		c.RegisterConsumer("eligible")
		c.RegisterConsumer("floored")
		c.RegisterConsumer("ordered-acked")
		c.RegisterConsumer("unordered-acked")
		c.setConsumerUnordered("unordered-acked")

		// Seed floor and lastAck state:
		// - floored has floor 5 (ids <= 5 skipped, id 6 eligible)
		// - ordered-acked has lastAck 5 (ids <= 5 skipped, id 6 eligible)
		// - unordered-acked has lastAck 5 (all pending ids still eligible)
		c.mu.Lock()
		c.consumerFloor["floored"] = 5
		c.pluginLastAck["ordered-acked"] = 5
		c.pluginLastAck["unordered-acked"] = 5
		c.mu.Unlock()

		// id 4: pending, <= floor and <= lastAck
		c.Add(newTestUpdate(4))
		// id 5: aborted, must be ignored
		c.Add(newTestUpdate(5))
		c.abortPublication(5)
		// id 6: pending, > floor and > lastAck
		c.Add(newTestUpdate(6))
		// id 7: already activated (pending == false), must be ignored
		c.Add(newTestUpdate(7))
		c.Activate(7, 1)
		return c
	}

	ids := []uint64{3, 4, 5, 6, 7} // id 3 is missing from cache
	names := []string{"eligible", "floored", "ordered-acked", "unordered-acked"}

	single := setup()
	for _, id := range ids {
		for _, name := range names {
			single.NoteCacheDelivery(id, name, true)
		}
	}

	batched := setup()
	batched.NoteCacheDeliveries(ids, names)

	owed := func(c *RecentUpdateCache, id uint64) []string {
		c.mu.RLock()
		defer c.mu.RUnlock()
		e, ok := c.entries.Get(id)
		if !ok {
			return nil
		}
		return c.owedCacheNames(id, e)
	}

	for _, id := range ids {
		assert.Equal(t, owed(single, id), owed(batched, id), "owed recipients diverged for UPDATE %d", id)
	}
	assert.Equal(t, []string{"eligible", "unordered-acked"}, owed(batched, 4))
	assert.Empty(t, owed(batched, 5), "aborted UPDATE must not record recipients")
	assert.Equal(t, []string{"eligible", "floored", "ordered-acked", "unordered-acked"}, owed(batched, 6))
	assert.Empty(t, owed(batched, 7), "non-pending activated UPDATE must not record recipients")

	assert.True(t, batched.SameCacheTracker(batched))
	assert.False(t, batched.SameCacheTracker(single))
	assert.False(t, batched.SameCacheTracker(nil))
}

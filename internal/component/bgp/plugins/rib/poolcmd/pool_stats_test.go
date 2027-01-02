package poolcmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestHandlePoolStats verifies the pool-stats handler returns a well-formed
// response whose pool rows match the reported count and carry the expected
// per-pool keys.
//
// VALIDATES: pool-stats (ze-bgp:pool-stats) lives in the RIB command owner and
// returns per-attribute-pool occupancy plus aggregate totals.
// PREVENTS: pool-stats regressing to the central metrics verb, or returning a
// row count inconsistent with the "count" field.
func TestHandlePoolStats(t *testing.T) {
	ctx := &plugindispatch.CommandContext{}
	resp, err := handlePoolStats(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map data")

	rows, ok := data["pools"].([]map[string]any)
	require.True(t, ok, "expected []map[string]any in pools field")
	assert.Equal(t, len(rows), data["count"], "count must match pool row length")

	// Aggregate totals are always present, even with zero pools.
	for _, key := range []string{
		"total-live-slots", "total-waiting-slots", "total-free-slots",
		"total-live-bytes", "total-waiting-bytes", "total-free-bytes",
		"total-intern", "total-hits",
	} {
		_, present := data[key]
		assert.True(t, present, "missing aggregate key %q", key)
	}

	// Each row names its pool and reports a formatted dedup rate.
	for _, row := range rows {
		assert.Contains(t, row, "name")
		for _, key := range []string{
			"live-slots", "waiting-slots", "free-slots", "live-bytes", "waiting-bytes", "free-bytes", "intern", "hits",
		} {
			assert.Contains(t, row, key)
		}
		rate, ok := row["dedup-rate"].(string)
		require.True(t, ok, "dedup-rate must be a formatted string")
		assert.Contains(t, rate, "%")
	}
}

// TestPoolStatsNamesEveryPool verifies every pool row carries the name
// declared beside the pool, one row per pool, and none reads "unknown".
//
// VALIDATES: pool-stats names its last pool (rib-out) instead of "unknown".
// PREVENTS: a pool added to the pool package and reported without a name.
func TestPoolStatsNamesEveryPool(t *testing.T) {
	resp, err := handlePoolStats(&plugindispatch.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map data")
	rows, ok := data["pools"].([]map[string]any)
	require.True(t, ok, "expected []map[string]any in pools field")

	named := pool.AllNamedPools()
	require.Len(t, rows, len(named))
	for i, row := range rows {
		assert.Equal(t, named[i].Name(), row["name"])
		assert.NotEqual(t, "unknown", row["name"])
	}
	assert.Equal(t, "rib-out", rows[len(rows)-1]["name"])
}

// TestDedupRateIsTheShareOfRepeats gives the rate figures with a known answer.
//
// VALIDATES: dedup-rate is the percentage of stored values that were there already,
// with one decimal, and 0.0% before anything was stored.
// PREVENTS: an operator who reads the share of new values, or a fraction, as the rate.
func TestDedupRateIsTheShareOfRepeats(t *testing.T) {
	for _, row := range []struct {
		stored, hits uint64
		want         string
	}{
		{stored: 3, hits: 2, want: "66.7%"},
		{stored: 2, hits: 1, want: "50.0%"},
		{stored: 3, hits: 0, want: "0.0%"},
		{stored: 0, hits: 0, want: "0.0%"},
	} {
		assert.Equal(t, row.want, formatDedup(attrtable.Figures{Stored: row.stored, Hits: row.hits}), "%d stored, %d there already", row.stored, row.hits)
	}
}

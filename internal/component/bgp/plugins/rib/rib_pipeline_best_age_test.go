// Design: docs/architecture/plugin/rib-storage-design.md -- helpers for best-row age tests
// Related: rib_pipeline_best_age_null_test.go -- TestBestRowAgeNull, which reads the aged route
// Related: rib_pipeline_age_test.go -- the received row, which does carry the age

package rib

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// bestRowsUnder answers the rows `show rib bgp | best` writes with args, read
// from the envelope member key.
func bestRowsUnder(t *testing.T, r *RIBManager, args []string, key string) []map[string]any {
	t.Helper()
	var answer map[string][]map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, r.bestPipeline("*", ribPipe(args...))), &answer))
	rows, ok := answer[key]
	require.True(t, ok, "expected rows under %q, got %v", key, answer)
	require.Len(t, rows, 1, "one route was stored, so one best row is expected")
	return rows
}

// seedAgedBestRoute stores one route, lets thirty seconds pass on the route
// clock, and proves the received row of that route answers the age. A best row
// with null `age` is then the best source's decision, and not a route that holds
// no time.
func seedAgedBestRoute(t *testing.T) *RIBManager {
	t.Helper()
	r := newTestRIBManager(t)
	hand := startRouteAgeClock(r)
	injectRouteAgeRoute(t, r)
	hand.advance(30 * time.Second)
	require.Equal(t, float64(30), receivedRouteRow(t, r)[rowKeyAge],
		"the stored route holds a time, so its received row carries the age")
	return r
}

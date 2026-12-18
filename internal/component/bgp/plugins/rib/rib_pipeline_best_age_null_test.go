// Design: docs/architecture/plugin/rib-storage-design.md -- a best row writes `age` null
// Related: rib_pipeline_best.go -- bestSource.Next, which takes no reading of the route clock
// Related: rib_pipeline_best_age_test.go -- seedAgedBestRoute, the aged route both read

package rib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestBestRowAgeNull reads the row `show rib bgp | best` writes for a route
// whose received row carries an age, streamed and collapsed.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3 and C-11: every `| best` row carries
// the `age` key as JSON null, in the streamed walk and in the document a
// bounded walk collapses to, and no age among its attributes, while the
// received row of the same winning path carries its age (seedAgedBestRoute).
// PREVENTS: the best row answering the age of the winning route's attributes,
// which a reader takes for the time the path has been best, and the key going
// missing from a best row (E-1: every core key is present).
func TestBestRowAgeNull(t *testing.T) {
	r := seedAgedBestRoute(t)

	collapsed := bestRowsUnder(t, r, nil, showRowsEnvelopeKey)[0]

	records, isWalk := r.bestPipeline("*", ribPipe()).(sdk.Records)
	require.True(t, isWalk, "| best with no terminal answers a walk")
	streamedRows, isList := drainShowRecords(t, records)[showRowsEnvelopeKey].([]any)
	require.True(t, isList, "the walk answers under routes")
	require.Len(t, streamedRows, 1, "one route was stored, so one best row is expected")
	streamed, isRow := streamedRows[0].(map[string]any)
	require.True(t, isRow)

	for name, row := range map[string]map[string]any{"collapsed": collapsed, "streamed": streamed} {
		require.Equal(t, "10.0.0.0/24", row[rowKeyPrefix], name)
		age, present := row[rowKeyAge]
		assert.True(t, present, "%s: a best row carries the age key", name)
		assert.Nil(t, age, "%s: a best row states no age", name)
		attributes, ok := row[rowKeyAttributes].(map[string]any)
		require.True(t, ok, "%s: the best row carries the winning route's attributes, got %v", name, row)
		assert.NotContains(t, attributes, rowKeyAge, name)
	}
}

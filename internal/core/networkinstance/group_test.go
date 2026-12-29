// Design: docs/architecture/api/process-protocol.md -- a batch that mixes network instances is applied one instance at a time
// Related: group.go -- GroupByInstance

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type groupedItem struct {
	instance string
	number   int
}

func groupedInstance(item *groupedItem) string { return item.instance }

// VALIDATES: a mixed batch gives one group for each instance, in the order the
// instances first appear, with the order of the batch kept inside each group.
// PREVENTS: an older verdict of a route applied after a newer one, or an item
// lost between two groups.
// Method: two instances interleaved, and the batches that need no split.
func TestGroupByInstance(t *testing.T) {
	t.Parallel()

	assert.Empty(t, GroupByInstance(nil, groupedInstance))

	single := []groupedItem{{"red", 1}, {"red", 2}}
	groups := GroupByInstance(single, groupedInstance)
	require.Len(t, groups, 1)
	assert.Equal(t, "red", groups[0].Instance)
	assert.Same(t, &single[0], &groups[0].Items[0], "a batch of one instance is not copied")

	mixed := []groupedItem{{"red", 1}, {"", 2}, {"red", 3}, {"blue", 4}, {"", 5}}
	assert.Equal(t, []Group[groupedItem]{
		{Instance: "red", Items: []groupedItem{{"red", 1}, {"red", 3}}},
		{Instance: "", Items: []groupedItem{{"", 2}, {"", 5}}},
		{Instance: "blue", Items: []groupedItem{{"blue", 4}}},
	}, GroupByInstance(mixed, groupedInstance))
}

// Design: docs/architecture/fleet-interface.md -- the count of devices whose result the hub does not know

package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTaskCountsUnknownResults checks that the count a retry runs on is read whole.
//
// VALIDATES: a task carries the failed and the unknown results apart.
// PREVENTS: a retry dialog that counts the failed devices only.
func TestTaskCountsUnknownResults(t *testing.T) {
	detail, err := taskFor(t.Context(), pagedTaskViewer(), "T-1", "")
	require.NoError(t, err)
	assert.Equal(t, 2, detail.Task.Failed)
	assert.Equal(t, 1, detail.Task.Unknown)
}

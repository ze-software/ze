// Design: docs/architecture/api/process-protocol.md -- the network instance of an event the daemon emits
// Related: events.go -- RouteChangeBatch.EventNetworkInstance

package redistevents

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/events"
)

// VALIDATES: a batch with a route of another table than the main one belongs to
// no pinned endpoint, and a batch of the main table is of the default instance.
// PREVENTS: an endpoint pinned to `default` that is sent the routes of a VRF.
//
// MUTATION: in RouteChangeBatch.EventNetworkInstance, answer true for every table.
func TestRouteChangeBatchStatesItsInstance(t *testing.T) {
	t.Parallel()
	batch := func(tables ...uint32) *RouteChangeBatch {
		b := &RouteChangeBatch{}
		for _, table := range tables {
			b.Entries = append(b.Entries, RouteChangeEntry{Table: table})
		}
		return b
	}
	for _, tc := range []struct {
		payload  *RouteChangeBatch
		confined bool
	}{
		{nil, true},
		{batch(), true},
		{batch(254, 254), true},
		{batch(1001), false},
		{batch(254, 1001), false},
	} {
		instance, confined := events.PayloadNetworkInstance(tc.payload)
		assert.Empty(t, instance)
		assert.Equal(t, tc.confined, confined)
	}
}

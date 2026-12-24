// Design: docs/architecture/core-design.md -- a redistributed route states its routing table

package connected

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// TestConnectedStatesMainTable announces, replays and withdraws the prefix of one
// address.
//
// VALIDATES: K-9 (1) -- each of the three states 254.
// PREVENTS: the prefix lost to redistribution, because an entry with no table is
// dropped.
//
// MUTATION: remove Table from the entry of announceID, and it is red.
func TestConnectedStatesMainTable(t *testing.T) {
	bus := &recordingBus{}
	obs := newRouteObserver(bus)
	obs.handleAddrAdded(makePayload("10.0.0.1", 24))
	require.NoError(t, obs.reemitAll(7))
	obs.handleAddrRemoved(makePayload("10.0.0.1", 24))

	var actions []redistevents.RouteAction
	for _, event := range bus.events() {
		batch, ok := event.payload.(*redistevents.RouteChangeBatch)
		require.True(t, ok)
		for _, entry := range batch.Entries {
			actions = append(actions, entry.Action)
			require.Equal(t, networkinstance.DefaultTableID, entry.Table, "action %v", entry.Action)
		}
	}
	require.Equal(t, []redistevents.RouteAction{redistevents.ActionAdd, redistevents.ActionAdd, redistevents.ActionRemove}, actions)
}

package static

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// TestStaticStatesMainTable announces, replays and withdraws one static route of
// the main table, which has table 0 in the configuration of the plugin.
//
// VALIDATES: K-9 (1) -- each of the three states 254.
// PREVENTS: the route lost to redistribution, because an entry with no table is
// dropped.
//
// MUTATION: write r.Table as the table in emitRouteChangeID, and it is red.
func TestStaticStatesMainTable(t *testing.T) {
	bus := &staticRecordingBus{}
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })
	rm := newTestRouteManager(&mockStaticBackend{})
	require.NoError(t, rm.applyRoutes([]staticRoute{{Prefix: netip.MustParsePrefix("192.0.2.0/24"), Action: actionBlackhole}}))
	rm.reemitAll(7)
	require.NoError(t, rm.applyRoutes(nil))

	var actions []redistevents.RouteAction
	for _, batch := range bus.events() {
		for _, entry := range batch.Entries {
			actions = append(actions, entry.Action)
			require.Equal(t, networkinstance.DefaultTableID, entry.Table, "action %v", entry.Action)
		}
	}
	require.Equal(t, []redistevents.RouteAction{redistevents.ActionAdd, redistevents.ActionAdd, redistevents.ActionRemove}, actions)
}

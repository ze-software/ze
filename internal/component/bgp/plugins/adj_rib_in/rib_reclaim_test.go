// Design: docs/architecture/plugin/rib-storage-design.md -- the store gives memory back on withdrawal and disconnect.
// Related: received_routes.go -- removeInstalled, which takes a route out of the store.
// Related: retained_validation.go -- retireValidationConnectionLocked, which takes a connection's routes out.
package adj_rib_in

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// recordChunksHeld counts the chunks of route records a peer's table holds.
func recordChunksHeld(table *receivedTable) int {
	chunks := 0
	for class := range table.logs {
		chunks += len(table.logs[class].order)
	}
	return chunks
}

// TestRemoveInstalledDrainsPeerMapAndAllowsReuse verifies that withdrawing all
// installed routes of a peer empties its table, which gives back every chunk of
// route records, and leaves it usable for a later route.
//
// VALIDATES: removeInstalled removes every withdrawn key, so the table's length
// reaches 0 and it holds no chunk, while the table stays for later routes.
// PREVENTS: Regression where draining all routes leaves stale entries, keeps
// their memory, or breaks a store after mass withdrawal.
func TestRemoveInstalledDrainsPeerMapAndAllowsReuse(t *testing.T) {
	r := newTestManager(t)
	peer := receivedPeer{address: netip.MustParseAddr("192.0.2.10"), owner: 7}
	k1 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.1.0.0/24")}
	k2 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.2.0.0/24")}

	r.mu.Lock()
	routes := routesFrom(t, r, peer)
	routes.Put(k1, 1, &hexRoute{ConnectionID: 11, SourceOwner: 7, Family: family.IPv4Unicast, MsgID: 1})
	routes.Put(k2, 2, &hexRoute{ConnectionID: 11, SourceOwner: 7, Family: family.IPv4Unicast, MsgID: 2})

	r.removeInstalled(peer, k1)
	require.Contains(t, r.store.tables, peer, "the peer's table stays while routes remain")
	assert.Equal(t, 1, routes.Len())

	r.removeInstalled(peer, k2)
	require.Contains(t, r.store.tables, peer, "the peer's table remains usable for a later route")
	assert.Equal(t, 0, routes.Len(), "a drained table reports length 0")
	assert.Zero(t, recordChunksHeld(r.store.table(peer)), "a drained table gives its chunks back")
	routes.Put(k1, 3, &hexRoute{ConnectionID: 11, SourceOwner: 7, Family: family.IPv4Unicast, MsgID: 3})
	assert.Equal(t, 1, routes.Len())
	r.mu.Unlock()
}

// TestRetireValidationConnectionDrainsPeerMap verifies that an authenticated
// peer DOWN drains all installed routes of the retiring connection, which gives
// back every chunk of route records.
//
// VALIDATES: retireValidationConnectionLocked removes every route for the
// retiring connection via removeInstalled.
// PREVENTS: Routes of a retiring connection staying in the store after the peer
// disconnects.
func TestRetireValidationConnectionDrainsPeerMap(t *testing.T) {
	r := newTestManager(t)
	source := receivedPeer{address: netip.MustParseAddr("192.0.2.20"), owner: 9}
	k1 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.10.0.0/24")}
	k2 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.11.0.0/24")}

	r.mu.Lock()
	routes := routesFrom(t, r, source)
	routes.Put(k1, 1, &hexRoute{ConnectionID: 21, SourceOwner: 9, Family: family.IPv4Unicast, MsgID: 1})
	routes.Put(k2, 2, &hexRoute{ConnectionID: 21, SourceOwner: 9, Family: family.IPv4Unicast, MsgID: 2})
	table := r.store.table(source)

	r.retireValidationConnectionLocked(source, 21, nil)
	assert.Equal(t, 0, routes.Len(), "retiring connection with no retained families must drain the peer's table")
	assert.Zero(t, recordChunksHeld(table), "a drained table gives its chunks back")
	r.mu.Unlock()
}

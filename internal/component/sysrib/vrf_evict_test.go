// Design: docs/architecture/rib/unified-locrib.md -- evict empty non-default table resolvers and projection stores.

package sysrib

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSysRIBEvictsDeletedTableResolver verifies that removing all routes from
// a non-default network instance table evicts its nhResolvers.others entry
// once no tracked dependents remain, while keeping DefaultTableID and active
// sibling tables intact, and lazily recreates the resolver if routes return.
//
// VALIDATES: spec-vrf-5-dynamic AC-4, Phase 4 (sysrib resolver eviction &
// projection store cleanup).
// PREVENTS: stale non-default table resolvers and empty projection stores
// accumulating across dynamic VRF delete/recreate cycles.
func TestSysRIBEvictsDeletedTableResolver(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, networkinstance.DefaultTableID, "10.0.0.0/24", locrib.Path{NextHop: netip.MustParseAddr("192.0.2.1")})
		f.insert(t, redTable, "10.1.0.0/24", locrib.Path{NextHop: netip.MustParseAddr("192.0.2.10")})
		f.insert(t, blueTable, "10.2.0.0/24", locrib.Path{NextHop: netip.MustParseAddr("192.0.2.20")})

		require.Eventually(t, func() bool {
			r := f.client.rib.resolvers.Load()
			return r != nil && r.held(redTable) != nil && r.held(blueTable) != nil
		}, 5*time.Second, 10*time.Millisecond, "both non-default resolvers should materialize lazily")

		// Remove all routes in redTable; its empty resolver must be evicted.
		f.remove(t, redTable, "10.1.0.0/24")
		require.Eventually(t, func() bool {
			r := f.client.rib.resolvers.Load()
			return r.held(redTable) == nil
		}, 5*time.Second, 10*time.Millisecond, "emptied redTable resolver must be evicted")

		r := f.client.rib.resolvers.Load()
		assert.NotNil(t, r.held(networkinstance.DefaultTableID), "main resolver must never be evicted")
		assert.NotNil(t, r.held(blueTable), "active sibling resolver must remain")

		// Recreate redTable with routes: resolver lazily materializes again.
		f.insert(t, redTable, "10.1.1.0/24", locrib.Path{NextHop: netip.MustParseAddr("192.0.2.11")})
		require.Eventually(t, func() bool {
			return f.client.rib.resolvers.Load().held(redTable) != nil
		}, 5*time.Second, 10*time.Millisecond, "recreated redTable resolver should materialize cleanly")
	})

	t.Run("selectedProjection drops empty table family store on remove", func(t *testing.T) {
		p := projectionFixture(t)
		entry := projectionEntry("10.50.0.0/24")
		entry.TableID = redTable

		_, err := p.Apply(projectionPage(2, rpc.RouteViewPhaseSnapshot, true, entry))
		require.NoError(t, err)
		require.NotNil(t, p.current[projectionIndex{table: redTable, family: family.IPv4Unicast}])

		withdraw := entry
		withdraw.Action = rpc.RouteViewActionWithdraw
		withdraw.Path = rpc.RouteViewPath{}
		_, err = p.Apply(projectionPage(3, rpc.RouteViewPhaseDelta, true, withdraw))
		require.NoError(t, err)
		assert.NotContains(t, p.current, projectionIndex{table: redTable, family: family.IPv4Unicast})
	})

	t.Run("retiredSysRIBTableIDs ignores default and deduplicates VRF tables", func(t *testing.T) {
		raw := []byte(`[
			{"root":"rib","network-instance":"default","table":254},
			{"root":"rib","network-instance":"vrf-red","table":1001},
			{"root":"rib","network-instance":"vrf-red","table":1001},
			{"root":"rib","network-instance":"vrf-blue","table":1002}
		]`)
		tables, err := retiredSysRIBTableIDs(raw)
		require.NoError(t, err)
		assert.Equal(t, []uint32{1001, 1002}, tables)
	})
}

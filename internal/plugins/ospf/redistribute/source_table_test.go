// Design: docs/architecture/ospf/ospf-10-as-external-asbr.md -- per-VRF OSPF redistribution source.
// Related: source.go -- RegisterOSPFSources, NewSourceForTable, emitDeltaForTable, Replay.

package ospfredistribute

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/plugins/ospf/spf"
)

// TestOSPFSourceForTable proves that RegisterOSPFSources sets InstanceRoutes:
// true and NewSourceForTable stamps the owning VRF routing table on live adds,
// changes, withdrawals, and Replay batches without leaking into table 254.
//
// VALIDATES: spec-vrf-4f Phase 4 / AC-1 / AC-4 / K-9 -- per-table OSPF source
// table stamping on live deltas and replay, plus InstanceRoutes: true.
// PREVENTS: named-VRF OSPF routes landing in table 254 or losing their table ID
// on replay.
func TestOSPFSourceForTable(t *testing.T) {
	RegisterOSPFSources()
	decl, ok := configredist.LookupSource("ospf")
	require.True(t, ok, "ospf source must be registered")
	assert.True(t, decl.InstanceRoutes, "ospf redistribute source must set InstanceRoutes: true")

	bus := newReplayBus()
	const redTable uint32 = 1001
	srcDefault := NewSourceForTable(bus, networkinstance.DefaultTableID)
	srcRed := NewSourceForTable(bus, redTable)
	require.Equal(t, networkinstance.DefaultTableID, srcDefault.Table())
	require.Equal(t, redTable, srcRed.Table())

	unsubDefault := srcDefault.SubscribeReplay()
	defer unsubDefault()
	unsubRed := srcRed.SubscribeReplay()
	defer unsubRed()

	pfxDefault := netip.MustParsePrefix("10.1.0.0/24")
	pfxRed := netip.MustParsePrefix("10.2.0.0/24")
	pfxRedWithdrawn := netip.MustParsePrefix("10.3.0.0/24")

	srcDefault.OnSPFChange(spf.RouteDelta{
		Added: []spf.RouteEntry{extRoute(pfxDefault.String(), 10, "10.0.0.2", spf.RouteIntraArea)},
	})
	srcRed.OnSPFChange(spf.RouteDelta{
		Added: []spf.RouteEntry{
			extRoute(pfxRed.String(), 20, "10.0.1.2", spf.RouteIntraArea),
			extRoute(pfxRedWithdrawn.String(), 30, "10.0.1.2", spf.RouteIntraArea),
		},
	})
	srcRed.OnSPFChange(spf.RouteDelta{
		Changed: []spf.RouteEntry{extRoute(pfxRed.String(), 25, "10.0.1.2", spf.RouteIntraArea)},
		Removed: []netip.Prefix{pfxRedWithdrawn},
	})

	live := bus.recorded()
	require.Len(t, live, 3)
	require.Len(t, live[0].entries, 1)
	assert.Equal(t, networkinstance.DefaultTableID, live[0].entries[0].Table)
	assert.Equal(t, pfxDefault, live[0].entries[0].Prefix)

	for _, e := range live[1].entries {
		assert.Equal(t, redTable, e.Table)
	}
	require.Len(t, live[2].entries, 2)
	for _, e := range live[2].entries {
		assert.Equal(t, redTable, e.Table)
	}
	byPrefix := entrySet(live[2].entries)
	assert.Equal(t, redistevents.ActionAdd, byPrefix[pfxRed].Action)
	assert.Equal(t, uint32(25), byPrefix[pfxRed].Metric)
	assert.Equal(t, redistevents.ActionRemove, byPrefix[pfxRedWithdrawn].Action)
	assert.Equal(t, redTable, byPrefix[pfxRedWithdrawn].Table)

	// Replay emits each source's live set stamped with its own routing table.
	requestReplay(t, bus, 42)
	all := bus.recorded()
	require.Len(t, all, 5)
	replayTables := make(map[uint32]map[netip.Prefix]redistevents.RouteChangeEntry)
	for _, b := range all[3:] {
		assert.Equal(t, uint64(42), b.replayID)
		for _, e := range b.entries {
			if replayTables[e.Table] == nil {
				replayTables[e.Table] = make(map[netip.Prefix]redistevents.RouteChangeEntry)
			}
			replayTables[e.Table][e.Prefix] = e
		}
	}
	assert.Contains(t, replayTables[networkinstance.DefaultTableID], pfxDefault)
	assert.NotContains(t, replayTables[networkinstance.DefaultTableID], pfxRed)
	assert.Contains(t, replayTables[redTable], pfxRed)
	assert.NotContains(t, replayTables[redTable], pfxRedWithdrawn)
	assert.NotContains(t, replayTables[redTable], pfxDefault)
}

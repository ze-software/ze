// Design: docs/architecture/core-design.md -- FIB dummy route table, one route per table and prefix
// Related: fibdummy.go -- applyBatch, which refuses a change with no table

package fibdummy

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

// TestDummyHoldsOneRoutePerTable holds one prefix in the main table and in the
// table of a network instance, then withdraws the instance's.
//
// VALIDATES: AC-15 -- `show fib dummy` has a row for each table, 254 and 1001,
// and one after the withdrawal.
// PREVENTS: an update or a withdrawal in one table adding or removing the row of
// another.
func TestDummyHoldsOneRoutePerTable(t *testing.T) {
	prefix, gateway := netip.MustParsePrefix("10.0.0.0/8"), netip.MustParseAddr("192.0.2.1")
	change := func(action routeaction.Action, table uint32) sysribevents.BestChangeEntry {
		return sysribevents.BestChangeEntry{Action: action, Prefix: prefix, NextHop: gateway, TableID: table}
	}
	f := newDummyFIB(time.Unix(0, 0))
	f.applyBatch(&sysribevents.BestChangeBatch{Changes: []sysribevents.BestChangeEntry{
		change(routeaction.Add, 254), change(routeaction.Add, 1001), change(routeaction.Update, 254),
	}})
	rows := f.routeRows()
	require.Len(t, rows, 2)
	assert.Equal(t, uint32(254), rows[0].Table)
	assert.Equal(t, uint32(1001), rows[1].Table)

	f.applyBatch(&sysribevents.BestChangeBatch{Changes: []sysribevents.BestChangeEntry{change(routeaction.Withdraw, 1001)}})
	rows = f.routeRows()
	require.Len(t, rows, 1)
	assert.Equal(t, uint32(254), rows[0].Table)
}

// TestFIBWritersRefuseTablelessEntry updates and withdraws a held main-table
// prefix without naming a table, twice.
//
// VALIDATES: AC-17 -- the held route stays, each change is counted in
// invalid-changes, and the reason is reported once, beside the one of an invalid
// prefix.
// PREVENTS: a route with no table held as, or removed from, the main table. Red
// before: the update replaced the main route and the withdrawal removed it.
func TestFIBWritersRefuseTablelessEntry(t *testing.T) {
	var reasons []string
	f := newDummyFIB(time.Unix(0, 0))
	f.onInvalidChange = func(reason string) { reasons = append(reasons, reason) }
	prefix, gateway := netip.MustParsePrefix("10.0.0.0/8"), netip.MustParseAddr("192.0.2.1")
	f.applyBatch(&sysribevents.BestChangeBatch{Changes: []sysribevents.BestChangeEntry{
		{Action: routeaction.Add, Prefix: prefix, NextHop: gateway, TableID: 254},
		{Action: routeaction.Add},
	}})
	held := f.routeRows()
	require.Len(t, held, 1)

	tableless := &sysribevents.BestChangeBatch{Changes: []sysribevents.BestChangeEntry{
		{Action: routeaction.Update, Prefix: prefix, NextHop: gateway.Next()},
		{Action: routeaction.Withdraw, Prefix: prefix},
	}}
	f.applyBatch(tableless)
	f.applyBatch(tableless)
	assert.Equal(t, held, f.routeRows())
	assert.Equal(t, uint64(5), f.counters().InvalidChanges)
	assert.Equal(t, []string{reasonInvalidPrefix, reasonNoTable}, reasons)
}

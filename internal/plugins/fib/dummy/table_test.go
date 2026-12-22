// Design: docs/architecture/core-design.md -- FIB dummy route table, one route per table and prefix
// Related: fibdummy.go -- namedTable, which reads an absent table as the main one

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
// and one after the withdrawal. A change that names no table is for 254.
// PREVENTS: main split in two rows, 0 and 254. Red before: a change that named
// no table was held under table 0.
func TestDummyHoldsOneRoutePerTable(t *testing.T) {
	prefix, gateway := netip.MustParsePrefix("10.0.0.0/8"), netip.MustParseAddr("192.0.2.1")
	change := func(action routeaction.Action, table uint32) sysribevents.BestChangeEntry {
		return sysribevents.BestChangeEntry{Action: action, Prefix: prefix, NextHop: gateway, TableID: table}
	}
	f := newDummyFIB(time.Unix(0, 0))
	f.applyBatch(&sysribevents.BestChangeBatch{Changes: []sysribevents.BestChangeEntry{
		change(routeaction.Add, 254), change(routeaction.Add, 1001), change(routeaction.Update, 0),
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

// Design: docs/architecture/rib/unified-locrib.md -- kernel route redistribution
// Related: kernel_test.go -- the capturing bus and the importer's other filters

package kernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
)

// TestKernelImporterAnnouncesMainTableOnly holds one prefix in the kernel's main
// table and in table 1001, both written by another program.
//
// VALIDATES: spec-vrf-2-route-tables AC-11 -- only the main-table route is
// announced, and the removal of the table 1001 route leaves the main-table
// announcement in place until the importer itself withdraws it.
// PREVENTS: a kernel route of another table being announced as a main-table
// route, and its removal withdrawing a main-table announcement.
func TestKernelImporterAnnouncesMainTableOnly(t *testing.T) {
	const instanceTable uint32 = 1001
	bus, unsub := newCapturingBus()
	defer unsub()
	importer := newRouteObserver(bus)

	main := routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.7.0.0/16"),
		NextHop:  netip.MustParseAddr("192.0.2.1"),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	}
	other := main
	other.TableID = instanceTable
	other.NextHop = netip.MustParseAddr("198.51.100.1")

	importer.handleRouteEvent(main)
	require.Len(t, bus.batches, 1, "the main-table route is the default instance's to import")
	require.Len(t, bus.batches[0].Entries, 1)
	require.Equal(t, redistevents.ActionAdd, bus.batches[0].Entries[0].Action)
	require.Equal(t, main.Prefix, bus.batches[0].Entries[0].Prefix)
	require.Equal(t, main.NextHop, bus.batches[0].Entries[0].NextHop)

	importer.handleRouteEvent(other)
	require.Len(t, bus.batches, 1, "a route added in table 1001 is not a main-table route")

	other.Action = routewatch.ActionRemove
	importer.handleRouteEvent(other)
	require.Len(t, bus.batches, 1, "a route removed from table 1001 withdraws no main-table announcement")

	// The importer still holds the main-table announcement: its stop withdraws
	// that one prefix, once.
	importer.withdrawAll()
	require.Len(t, bus.batches, 2)
	require.Len(t, bus.batches[1].Entries, 1)
	require.Equal(t, redistevents.ActionRemove, bus.batches[1].Entries[0].Action)
	require.Equal(t, main.Prefix, bus.batches[1].Entries[0].Prefix)
}

// Design: docs/architecture/rib/unified-locrib.md -- kernel route redistribution
// Related: main_table_test.go -- the same filter for a prefix that is in both tables

package kernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
)

// TestInstanceDefaultRouteNotImported adds and removes the default route of an uplink in a
// named network instance, before and after the router has one of its own.
//
// VALIDATES: spec-vrf-3-linux-instances step 5 -- a default route in the table of an
// instance is not announced, and its removal withdraws nothing.
// PREVENTS: the uplink of an instance announced to the BGP peers of the router as its own
// default route.
// MUTATION: remove the test of ev.TableID in handleRouteEvent, and it is red.
func TestInstanceDefaultRouteNotImported(t *testing.T) {
	for _, tt := range []struct{ prefix, uplink, own string }{
		{"0.0.0.0/0", "192.0.2.1", "198.51.100.1"},
		{"::/0", "fe80::1", "2001:db8::1"},
	} {
		t.Run(tt.prefix, func(t *testing.T) {
			bus, unsub := newCapturingBus()
			defer unsub()
			importer := newRouteObserver(bus)
			learned := routewatch.RouteEvent{
				Prefix:   netip.MustParsePrefix(tt.prefix),
				NextHop:  netip.MustParseAddr(tt.uplink),
				Protocol: 16,
				TableID:  1001,
				Action:   routewatch.ActionAdd,
			}
			removed := learned
			removed.Action = routewatch.ActionRemove
			own := learned
			own.NextHop, own.TableID = netip.MustParseAddr(tt.own), networkinstance.DefaultTableID

			importer.handleRouteEvent(learned)
			importer.handleRouteEvent(removed)
			require.Empty(t, bus.batches, "the default route of an instance was announced")

			importer.handleRouteEvent(own)
			require.Len(t, bus.batches, 1, "the default route of the router is announced")
			require.Len(t, bus.batches[0].Entries, 1)
			require.Equal(t, redistevents.ActionAdd, bus.batches[0].Entries[0].Action)
			require.Equal(t, own.NextHop, bus.batches[0].Entries[0].NextHop)

			importer.handleRouteEvent(learned)
			importer.handleRouteEvent(removed)
			require.Len(t, bus.batches, 1, "the default route of an instance changed that of the router")
		})
	}
}

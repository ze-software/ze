// Design: docs/architecture/core-design.md -- a redistributed route states its routing table

package isisredistribute

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
)

// TestISISStatesMainTable emits, in each address family, a route that was added,
// one whose first next hop is not supported, which is sent as a removal, and one
// that was removed. A replay sends the entries this conversion made.
//
// VALIDATES: K-9 (1) -- each entry states 254.
// PREVENTS: the route lost to redistribution, because an entry with no table is
// dropped.
//
// MUTATION: remove Table from either entry of addEntry, or from the removal in
// emitDeltaFamily, and it is red.
func TestISISStatesMainTable(t *testing.T) {
	for afi, prefixes := range map[family.AFI][3]string{
		family.AFIIPv4: {"10.1.0.0/24", "10.2.0.0/24", "10.3.0.0/24"},
		family.AFIIPv6: {"2001:db8:1::/64", "2001:db8:2::/64", "2001:db8:3::/64"},
	} {
		delta := spf.RouteDelta{
			Added: []spf.RouteEntry{
				{Prefix: netip.MustParsePrefix(prefixes[0]), Metric: 10, Level: spf.Level1},
				{Prefix: netip.MustParsePrefix(prefixes[1]), Metric: 10, Level: spf.Level1, NextHops: []spf.NextHop{{Unsupported: true}}},
			},
			Removed: []netip.Prefix{netip.MustParsePrefix(prefixes[2])},
		}
		var entries []redistevents.RouteChangeEntry
		emitDeltaFamily(delta, testProtocolID(), afi, networkinstance.DefaultTableID, func(b *redistevents.RouteChangeBatch) {
			entries = append(entries, b.Entries...)
		})
		if len(entries) != 3 {
			t.Fatalf("AFI %d: %d entries, want 3", afi, len(entries))
		}
		for _, entry := range entries {
			if entry.Table != networkinstance.DefaultTableID {
				t.Fatalf("%v of %v states table %d, want %d", entry.Action, entry.Prefix, entry.Table, networkinstance.DefaultTableID)
			}
		}
	}
}

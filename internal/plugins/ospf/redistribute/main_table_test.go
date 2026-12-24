// Design: docs/architecture/core-design.md -- a redistributed route states its routing table

package ospfredistribute

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	ospfredistevents "github.com/ze-software/ze/internal/plugins/ospf/redistribute/events"
	"github.com/ze-software/ze/internal/plugins/ospf/spf"
)

// TestOSPFStatesMainTable emits a route that was added, one that changed and one
// that was removed. A replay sends the entries this conversion made.
//
// VALIDATES: K-9 (1) -- each entry states 254.
// PREVENTS: the route lost to redistribution, because an entry with no table is
// dropped.
//
// MUTATION: remove Table from addEntry, or from the removal in emitDelta, and it
// is red.
func TestOSPFStatesMainTable(t *testing.T) {
	var got []capturedBatch
	emitDelta(spf.RouteDelta{
		Added:   []spf.RouteEntry{extRoute("10.10.0.0/24", 10, "10.0.0.2", spf.RouteIntraArea)},
		Changed: []spf.RouteEntry{extRoute("10.20.0.0/24", 20, "10.0.0.2", spf.RouteIntraArea)},
		Removed: []netip.Prefix{netip.MustParsePrefix("10.30.0.0/24")},
	}, ospfredistevents.ProtocolID, capture(&got))
	require.Len(t, got, 1)
	require.Len(t, got[0].entries, 3)
	for _, entry := range got[0].entries {
		require.Equal(t, networkinstance.DefaultTableID, entry.Table, "%v", entry.Prefix)
	}
}

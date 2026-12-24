// Design: docs/architecture/core-design.md -- a redistributed route states its routing table

package redistribute

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// TestBGPProducerStatesMainTable converts a best path that was added, one that
// changed and one that was withdrawn.
//
// VALIDATES: K-9 (1) -- each entry of the BGP producer states 254.
// PREVENTS: every BGP route lost to redistribution, because an entry with no
// table is dropped.
//
// MUTATION: remove Table from the entry convertBestChange returns, and it is red.
func TestBGPProducerStatesMainTable(t *testing.T) {
	for _, action := range []routeaction.Action{routeaction.Add, routeaction.Update, routeaction.Withdraw} {
		entry, ok := convertBestChange(&ribevents.BestChangeEntry{Action: action, Prefix: netip.MustParsePrefix("192.0.2.0/24")})
		require.True(t, ok)
		require.Equal(t, networkinstance.DefaultTableID, entry.Table, "action %v", action)
	}
}

// TestOriginAdmissionTableIsMainTable admits a route of the main table into BGP
// and asks for its withdrawal with three tables.
//
// VALIDATES: AC-102 -- a route admitted with 254 is withdrawn with 254, and its
// published record states 254.
// PREVENTS: a withdrawal that finds no record because the two name the main table
// in two ways, which leaves the route with the peers.
//
// MUTATION: remove table from the key that retiring builds, and it is red.
func TestOriginAdmissionTableIsMainTable(t *testing.T) {
	t.Cleanup(redistevents.PreserveForTest())
	records := newBGPAcceptedRecords()
	entry := bgpAcceptedFixtureEntry(t)
	entry.Table = networkinstance.DefaultTableID
	record, _, err := records.offer(family.IPv4Unicast, entry)
	require.NoError(t, err)
	require.Equal(t, networkinstance.DefaultTableID, record.snapshot.Table)

	removal := configredist.RouteRemoval{Prefix: entry.Prefix, Protocol: entry.Protocol, SourceInstance: entry.SourceInstance}
	for _, other := range []uint32{0, 1001} {
		removal.Table = other
		found, err := records.retiring(family.IPv4Unicast, removal)
		require.NoError(t, err)
		require.Empty(t, found, "table %d holds no such route", other)
	}
	removal.Table = networkinstance.DefaultTableID
	found, err := records.retiring(family.IPv4Unicast, removal)
	require.NoError(t, err)
	require.Equal(t, []*bgpAcceptedRecord{record}, found)
}

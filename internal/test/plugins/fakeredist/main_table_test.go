package fakeredist

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// TestFakeredistStatesMainTable emits an add and a remove.
//
// VALIDATES: K-9 (1) -- the test producer states 254, as a real one does.
// PREVENTS: every redistribution test that uses it going red, because an entry
// with no table is dropped.
//
// MUTATION: remove Table from the entry of emitOnce, and it is red.
func TestFakeredistStatesMainTable(t *testing.T) {
	bus := resetBus(t)
	prefix := netip.MustParsePrefix("10.0.0.0/24")
	for _, action := range []redistevents.RouteAction{redistevents.ActionAdd, redistevents.ActionRemove} {
		_, err := emitOnce(action, family.IPv4Unicast, prefix, netip.Addr{}, 0)
		require.NoError(t, err)
	}
	records := bus.records()
	require.Len(t, records, 2)
	for _, record := range records {
		require.Len(t, record.entries, 1)
		require.Equal(t, networkinstance.DefaultTableID, record.entries[0].Table)
	}
}

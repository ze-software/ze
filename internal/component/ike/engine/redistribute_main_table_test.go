// Design: docs/architecture/core-design.md -- a redistributed route states its routing table
// Related: redistribute.go -- the emitters under test

package engine

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestChildSARoutesStateMainTable announces and withdraws the remote prefix of one
// Child SA.
//
// VALIDATES: K-9 (1) -- both entries state 254.
// PREVENTS: the tunnel route lost to redistribution, because an entry with no
// table is dropped.
//
// MUTATION: remove Table from the entry of emitRouteChange, and it is red.
func TestChildSARoutesStateMainTable(t *testing.T) {
	bus := &sourceIdentityBus{}
	child := rekeyTestChild(t, "10.255.2.0/24")
	emitRouteAdd(bus, child, slogutil.DiscardLogger())
	emitRouteRemove(bus, child, slogutil.DiscardLogger())
	require.Len(t, bus.entries, 2)
	require.Equal(t, redistevents.ActionAdd, bus.entries[0].Action)
	require.Equal(t, redistevents.ActionRemove, bus.entries[1].Action)
	for _, entry := range bus.entries {
		require.Equal(t, networkinstance.DefaultTableID, entry.Table, "action %v", entry.Action)
	}
}

// Design: docs/architecture/fib/README.md -- FIB P4 plugin, the main table only
// Related: fibp4.go -- inMainTable, which decides what the switch has a place for

package fibp4

import (
	"bytes"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

// TestP4RefusesOtherTable sends one prefix in the main table and in the table
// of a network instance.
//
// VALIDATES: fib-p4 programs the main table's route, 254 and an absent table
// alike, refuses the instance's and logs its prefix and table.
// PREVENTS: an instance's route, or its withdrawal, taking the place of the
// main table's. Red before: the last change of the prefix won.
func TestP4RefusesOtherTable(t *testing.T) {
	var logged bytes.Buffer
	previous := logger()
	setLogger(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { setLogger(previous) })

	prefix := netip.MustParsePrefix("10.0.0.0/8")
	mainHop, instanceHop := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	for _, mainTable := range []uint32{0, 254} {
		logged.Reset()
		backend := newMockBackend()
		f := newFIBP4(backend)
		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, Prefix: prefix, NextHop: mainHop, TableID: mainTable},
			{Action: routeaction.Add, Prefix: prefix, NextHop: instanceHop, TableID: 1001},
			{Action: routeaction.Withdraw, Prefix: prefix, TableID: 1001},
		}))
		assert.Equal(t, map[string]string{prefix.String(): mainHop.String()}, backend.added)
		assert.Empty(t, backend.deleted)
		assert.Equal(t, map[string]string{prefix.String(): mainHop.String()}, f.installed)
		assert.Contains(t, logged.String(), "table=1001")
		assert.Contains(t, logged.String(), prefix.String())
	}
}

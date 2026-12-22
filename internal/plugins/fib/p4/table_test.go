// Design: docs/architecture/fib/README.md -- FIB P4 plugin, the main table only
// Related: fibp4.go -- processEvent, which decides what the switch has a place for

package fibp4

import (
	"bytes"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

// TestP4RefusesOtherTable sends one prefix in the main table and in the table
// of a network instance.
//
// VALIDATES: fib-p4 programs the main table's route, refuses the instance's and
// logs its prefix and table.
// PREVENTS: an instance's route, or its withdrawal, taking the place of the
// main table's. Red before: the last change of the prefix won.
func TestP4RefusesOtherTable(t *testing.T) {
	var logged bytes.Buffer
	previous := logger()
	setLogger(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { setLogger(previous) })

	prefix := netip.MustParsePrefix("10.0.0.0/8")
	mainHop, instanceHop := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	backend := newMockBackend()
	f := newFIBP4(backend)
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, Prefix: prefix, NextHop: mainHop, TableID: 254},
		{Action: routeaction.Add, Prefix: prefix, NextHop: instanceHop, TableID: 1001},
		{Action: routeaction.Withdraw, Prefix: prefix, TableID: 1001},
	}))
	assert.Equal(t, map[string]string{prefix.String(): mainHop.String()}, backend.added)
	assert.Empty(t, backend.deleted)
	assert.Equal(t, map[string]string{prefix.String(): mainHop.String()}, f.installed)
	assert.Contains(t, logged.String(), "table=1001")
	assert.Contains(t, logged.String(), prefix.String())
}

// TestFIBWritersRefuseTablelessEntry updates and withdraws a prefix without
// naming a table while the switch holds the main table's route to it.
//
// VALIDATES: AC-17 -- the switch keeps the main route, the log and the doctor
// finding say that the route names no table, and the withdrawal clears the
// finding.
// PREVENTS: a route with no table written to, or removed from, the main table.
// Red before: the update replaced the main route and the withdrawal removed it.
func TestFIBWritersRefuseTablelessEntry(t *testing.T) {
	var logged bytes.Buffer
	previous := logger()
	setLogger(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { setLogger(previous) })

	prefix := netip.MustParsePrefix("10.0.0.0/8")
	backend := newMockBackend()
	f := newFIBP4(backend)
	f.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.1"), TableID: 254},
		{Action: routeaction.Update, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.2")},
	}))
	want := map[string]string{prefix.String(): "192.0.2.1"}
	assert.Equal(t, want, f.installed)
	assert.Empty(t, backend.replaced)
	assert.Contains(t, logged.String(), "names no route table")
	assert.Contains(t, logged.String(), codeRouteRefused)
	findings := f.refused.findings()
	require.Len(t, findings, 1)
	assert.Equal(t, codeRouteRefused, findings[0].Code)
	assert.Contains(t, findings[0].Message, "10.0.0.0/8 was refused")
	assert.Contains(t, findings[0].Message, "names no route table")
	assert.Equal(t, "ze show plugin list", findings[0].Fix)

	f.processEvent(makeSysribPayload([]incomingChange{{Action: routeaction.Withdraw, Prefix: prefix}}))
	assert.Empty(t, backend.deleted, "a withdrawal without a table removes nothing")
	assert.Equal(t, want, f.installed)
	assert.Empty(t, f.refused.findings())
}

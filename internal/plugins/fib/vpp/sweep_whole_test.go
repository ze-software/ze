// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the stale IP route sweep, for tests of one sweep
// Related: routesource.go -- sweepTables, sweepInstanceRoutes, sweepHiddenRoutes

package fibvpp

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/replay"
)

// everyTable is the sweep of a router with no named instance.
func everyTable(uint32) bool { return true }

// sweepStaleRoutes runs the whole sweep of a router with no named instance, for
// the tests of what one sweep does to VPP.
func (f *fibVPP) sweepStaleRoutes() {
	f.sweepInstanceRoutes(everyTable)
	f.sweepHiddenRoutes(context.Background(), everyTable)
}

// sweepForTable sweeps every table under the guard on the VPP table ipTableID.
func (s *routeSource) sweepForTable(ipTableID uint32) { s.sweepTables(ipTableID, everyTable) }

// answerFirstReplay answers the request a running writer sent as it started, as
// the system RIB does. The writer waits for it, so after it labelSweepDelay alone
// times the sweep of a router whose BGP waits for nothing. The caller MUST be in
// a synctest bubble with the writer.
func answerFirstReplay(t *testing.T, f *fibVPP) {
	t.Helper()
	synctest.Wait()
	_, err := sysribevents.ReplayComplete.Emit(getEventBus(), &replay.Request{ReplayID: f.sysribReplayToken})
	require.NoError(t, err)
	synctest.Wait()
}
